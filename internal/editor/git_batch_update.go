package editor

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitBatchRepository struct {
	root, branch, tracking, operation, problem string
	ahead, behind                              int
	known, selected                            bool
}

func (repo gitBatchRepository) canUpdate() bool {
	return repo.problem == "" && repo.branch != "" && !strings.HasPrefix(repo.branch, "HEAD ") && repo.tracking != "" && repo.operation == ""
}

type gitBatchOutcome struct {
	root   string
	result gitResult
	after  gitBatchRepository
}

type gitBatchUpdate struct {
	open     bool
	project  string
	roots    []string
	rows     []gitBatchRepository
	outcomes []gitBatchOutcome
	list     ui.ListState
	read     *ui.EffectState[[]gitBatchRepository, int]
	problem  string
}

func readGitBatchRepositories(ctx context.Context, roots []string) ([]gitBatchRepository, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	overview, err := readGitRepositoryOverview(ctx, roots)
	if err != nil {
		return nil, err
	}
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return nil, err
	}
	rows := make([]gitBatchRepository, 0, len(roots))
	for _, root := range roots {
		repo := gitBatchRepository{root: root}
		i := slices.IndexFunc(overview.repositories, func(status gitStatus) bool { return editorPathsEqual(root, status.root) })
		if i < 0 {
			repo.problem = uiText("无法读取仓库状态")
			rows = append(rows, repo)
			continue
		}
		rows = append(rows, gitBatchRepoStatus(ctx, git, overview.repositories[i], false))
	}
	return rows, nil
}

func gitBatchRepoStatus(ctx context.Context, git string, status gitStatus, selected bool) gitBatchRepository {
	repo := gitBatchRepository{root: status.root, branch: status.branch, tracking: status.tracking, operation: status.operation}
	if status.hasConflicts() && repo.operation == "" {
		repo.problem = uiText("检测到 Git 冲突，请逐个解决冲突文件。")
	}
	if repo.canUpdate() {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		output, err := runGitCommand(ctx, git, repo.root, "rev-list", "--left-right", "--count", "@{upstream}...HEAD", "--")
		if values := strings.Fields(output); err == nil && len(values) == 2 {
			repo.behind, _ = strconv.Atoi(values[0])
			repo.ahead, _ = strconv.Atoi(values[1])
			repo.known = true
		}
		repo.selected = selected
	}
	return repo
}

func (batch *gitBatchUpdate) refresh() {
	roots := slices.Clone(batch.roots)
	batch.problem = ""
	batch.read = ui.NewEffect[[]gitBatchRepository, int](func(ctx context.Context) ([]gitBatchRepository, error) {
		return readGitBatchRepositories(ctx, roots)
	})
}

func (m *editorApp) openGitBatchUpdate() {
	roots := m.gitPanelProjects()
	project := m.currentToolbarProject()
	if len(roots) < 2 || project == "" || m.tools.git.request != nil {
		return
	}
	m.workspaceToolbar.git.open = false
	if m.gitBatch == nil || m.gitBatch.project != project || !slices.Equal(m.gitBatch.roots, roots) {
		m.gitBatch = &gitBatchUpdate{project: project, roots: slices.Clone(roots)}
		m.gitBatch.refresh()
	}
	m.gitBatch.open = true
}

func (m *editorApp) startGitBatchUpdate(batch *gitBatchUpdate) {
	git := &m.tools.git
	if git.request != nil || batch.project != m.currentToolbarProject() {
		return
	}
	var selected []gitBatchRepository
	for _, repo := range batch.rows {
		if repo.selected && repo.canUpdate() {
			selected = append(selected, repo)
		}
	}
	if len(selected) == 0 {
		return
	}
	hashes := make(map[string][32]byte)
	files := make(map[string][]string)
	skipped := make(map[string]string)
	for _, tab := range m.tabs {
		path := tab.doc.path
		if path == "" {
			continue
		}
		var root string
		for _, candidate := range batch.roots {
			if len(candidate) > len(root) && gitPathWithin(candidate, path) {
				root = candidate
			}
		}
		if root == "" {
			continue
		}
		if tab.modified() || tab.hasResultDraft() || tab.savingText != nil || tab.source.text != nil && tab.source.text.CompositionActive() {
			skipped[root] = uiText("请先保存或关闭有未保存修改的标签：") + tab.title()
			continue
		}
		if aiTextTab(tab) {
			hashes[path] = tab.doc.diskHash
			files[root] = append(files[root], path)
		}
	}
	batch.outcomes = nil
	git.fileHashes, git.requestAction = hashes, gitPullBatch
	git.commitAI = gitCommitAIState{}
	git.request = ui.NewEffect[gitResult, int](func(ctx context.Context) (gitResult, error) {
		return runGitBatchUpdate(ctx, selected, files, skipped), nil
	})
}

func runGitBatchUpdate(ctx context.Context, repositories []gitBatchRepository, files map[string][]string, skipped map[string]string) gitResult {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	out := gitResult{action: gitPullBatch}
	git, gitErr := exec.LookPath(toolName("git.exe"))
	for _, repo := range repositories {
		result := gitResult{action: gitPull, fail: skipped[repo.root]}
		if result.fail == "" {
			switch {
			case gitErr != nil:
				result.fail = gitErr.Error()
			case ctx.Err() != nil:
				result.fail = ctx.Err().Error()
			default:
				check, stop := context.WithTimeout(ctx, 15*time.Second)
				status, err := readGitStatus(check, git, repo.root)
				stop()
				switch {
				case err != nil:
					result.fail = err.Error()
				case !editorPathsEqual(status.root, repo.root):
					result.fail = uiText("Git 仓库路径已变更")
				case status.operation != "" || status.hasConflicts():
					result.fail = uiText("请先完成或中止当前 Git 操作")
					result.status, result.statusValid = status, true
				case status.branch != repo.branch || status.tracking != repo.tracking:
					result.fail = uiText("分支或上游已变化，请重新发起拉取。")
					result.status, result.statusValid = status, true
				default:
					result = runProjectGit(ctx, repo.root, gitPull, repo.branch+"\x00"+repo.tracking, nil, files[repo.root])
				}
			}
		}
		item := gitBatchOutcome{root: repo.root, result: result}
		if result.statusValid {
			item.after = gitBatchRepoStatus(ctx, git, result.status, repo.selected)
		}
		out.batch = append(out.batch, item)
	}
	return out
}

func (m *editorApp) finishGitBatch(result gitResult, hashes map[string][32]byte) {
	git := &m.tools.git
	batch := m.gitBatch
	if batch != nil {
		batch.outcomes = result.batch
		for _, item := range result.batch {
			if i := slices.IndexFunc(batch.rows, func(repo gitBatchRepository) bool { return editorPathsEqual(repo.root, item.root) }); i >= 0 && item.after.root != "" {
				batch.rows[i] = item.after
			}
		}
	}
	for _, item := range result.batch {
		current := item.result
		label := m.gitRepositoryLabel(item.root)
		notice := gitOperationNotice{root: item.root, action: string(gitPullBatch)}
		if current.fail != "" {
			notice.details = current.fail
			reason := current.fail
			if current.status.hasConflicts() {
				reason = uiText("检测到 Git 冲突，请逐个解决冲突文件。")
			} else if current.pullBlocked != nil {
				reason = uiText("本地改动阻止了拉取")
			}
			notice.problem, notice.next = label+" · "+reason, gitNoticeBatch
		} else {
			notice.note = label
		}
		m.addGitNotice(notice)
		if current.statusValid {
			m.cacheGitStatus(current.status, time.Now())
			if editorPathsEqual(git.snapshot.root, item.root) {
				git.snapshot, git.rows = current.status, nil
				git.setDefaultRemote()
			}
			m.workspaceToolbar.git.refreshRepository(item.root, &current.status)
		}
		m.refreshGitFiles(current, hashes)
	}
	m.syncGitOverviewStatuses()
	m.checkFiles = true
	m.invalidator.Invalidate()
}

func (m *editorApp) openGitBatchOutcome(root string) {
	batch := m.gitBatch
	git := &m.tools.git
	if batch == nil || batch.project != m.currentToolbarProject() || git.request != nil {
		return
	}
	i := slices.IndexFunc(batch.outcomes, func(item gitBatchOutcome) bool { return editorPathsEqual(root, item.root) })
	if i < 0 {
		return
	}
	item := batch.outcomes[i].result
	batch.open = false
	m.workspaceToolbar.git.open = false
	m.openProjectGit(root)
	m.workspaceToolbar.git.selectRepository(root)
	if git.snapshot.hasConflicts() {
		git.conflicts.open = true
	} else if item.pullBlocked != nil && git.snapshot.branch == item.status.branch && git.snapshot.tracking == item.status.tracking {
		git.pullBlock = gitPullBlockDialog{open: true, paths: item.pullBlocked, branch: git.snapshot.branch,
			upstream: git.snapshot.tracking, details: item.fail}
	}
	git.issue = item.fail
	m.invalidator.Invalidate()
}

func (m *editorApp) gitBatchDialog(c ui.C) {
	batch := m.gitBatch
	if batch == nil || !batch.open {
		return
	}
	if batch.read != nil {
		ui.Effect(c.Part("read"), batch.read, 0)
		if rows, err, done := batch.read.Take(); done {
			batch.read = nil
			if err != nil {
				batch.problem = err.Error()
			} else {
				for i, row := range rows {
					j := slices.IndexFunc(batch.rows, func(previous gitBatchRepository) bool { return editorPathsEqual(previous.root, row.root) })
					if j >= 0 && row.canUpdate() {
						rows[i].selected = batch.rows[j].selected
					}
				}
				batch.rows = rows
			}
		}
	}
	git := &m.tools.git
	busy := git.request != nil || batch.read != nil
	description := uiText("选择要更新的仓库。待拉取和待推送数量依据本地上游引用。")
	ui.ModalWith(c, &batch.open, uiText("批量更新仓库"), ui.ModalSpec{Width: 750, Description: description, NoClose: git.request != nil}, func() {
		if batch.problem != "" {
			ui.Wrap(c, batch.problem).FillWidth().Color(m.theme.Danger)
		}
		if busy {
			ui.Text(c, uiText("正在读取 Git…")).Muted()
		}
		rows := batch.rows
		ui.List(c.Part("repositories"), &batch.list, len(rows), func(row ui.ListRow) {
			repo := &rows[row.Index]
			label := m.gitRepositoryLabel(repo.root)
			outcome := slices.IndexFunc(batch.outcomes, func(item gitBatchOutcome) bool { return editorPathsEqual(item.root, repo.root) })
			height := float32(48)
			if outcome >= 0 {
				height = 75
			}
			row.Element.Height(height).Children(func() {
				ui.Row(row.C).FillWidth().FillHeight().Items(ui.Center).Gap(8).Children(func() {
					ui.Checkbox(row.C.Part("select"), &repo.selected, "").Label(uiText("选择更新") + " · " + label).
						Disabled(busy || !repo.canUpdate())
					ui.Column(row.C).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(row.C, label).Bold().FillWidth().Ellipsis()
						state := repo.branch
						switch {
						case repo.problem != "":
							state = repo.problem
						case repo.operation != "":
							state += " · " + uiText("有 Git 操作进行中")
						case repo.tracking == "":
							state += " · " + uiText("没有上游")
						case repo.known:
							state += " · " + fmt.Sprintf(uiText("待拉取 %d · 待推送 %d"), repo.behind, repo.ahead)
						default:
							state += " · " + uiText("提交计数暂不可用")
						}
						ui.Text(row.C, state).FillWidth().Ellipsis().Muted().FontSize(12)
						if outcome >= 0 {
							result := batch.outcomes[outcome].result
							label := uiText("已更新")
							color := m.theme.Success
							if result.fail != "" {
								label, color = result.fail, m.theme.Danger
							}
							ui.Text(row.C, label).FillWidth().Ellipsis().Color(color).FontSize(12)
						}
					})
					if outcome >= 0 {
						result := batch.outcomes[outcome].result
						action := "打开仓库"
						if result.status.hasConflicts() {
							action = "查看冲突"
						} else if result.pullBlocked != nil {
							action = "查看受影响文件"
						}
						if ui.Button(row.C.Part("outcome"), uiText(action)+" · "+label).Ghost().Height(28).Disabled(busy).Clicked() {
							c.After(func() { m.openGitBatchOutcome(repo.root) })
						}
					}
				})
			})
		}).FillWidth().Height(float32(min(len(rows), 6) * 75)).Scrollbars().Label(uiText("Git 仓库"))
	}, func() {
		if ui.Button(c.Part("all"), uiText("全选可更新仓库")).Ghost().Disabled(busy || len(batch.rows) == 0).Clicked() {
			c.After(func() {
				for i := range batch.rows {
					batch.rows[i].selected = batch.rows[i].canUpdate()
				}
			})
		}
		if ui.Button(c.Part("refresh"), uiText("刷新 Git 状态")).Ghost().Disabled(busy).Clicked() {
			c.After(batch.refresh)
		}
		if ui.Button(c.Part("close"), uiText("关闭")).Ghost().Disabled(git.request != nil).Clicked() {
			c.After(func() { batch.open = false })
		}
		ready := !busy && slices.ContainsFunc(batch.rows, func(repo gitBatchRepository) bool { return repo.selected && repo.canUpdate() })
		if ui.Button(c.Part("update"), uiText("更新所选仓库")).Disabled(!ready).Clicked() {
			c.After(func() { m.startGitBatchUpdate(batch) })
		}
	})
}
