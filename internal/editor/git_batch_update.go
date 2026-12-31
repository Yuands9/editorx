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
	source                                     gitFetchSource
	rebase                                     bool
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

type gitUpdateBatchReport struct {
	items  []gitOperationNotice
	roots  []string
	failed int
}

type gitBatchUpdate struct {
	settings, rebase bool
	progress         chan gitBatchOutcome
	protected        ui.Field
	options          gitPreferences
	current          string
	open             bool
	project          string
	roots            []string
	rows             []gitBatchRepository
	outcomes         []gitBatchOutcome
	report           *gitUpdateBatchReport
	list             ui.ListState
	read             *ui.EffectState[[]gitBatchRepository, int]
	problem          string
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
	repo := gitBatchRepository{root: status.root, branch: status.branch, tracking: status.tracking, operation: status.operation, source: status.trackingSource()}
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
	m.openGitUpdates("")
}

func (m *editorApp) openGitUpdateOptions() {
	m.openGitUpdates(m.tools.git.snapshot.root)
}

func (m *editorApp) openGitUpdates(current string) {
	roots := m.gitPanelProjects()
	project := m.currentToolbarProject()
	if current != "" && !slices.Contains(roots, current) {
		roots = append(slices.Clone(roots), current)
	}
	if len(roots) == 0 || m.tools.git.request != nil {
		return
	}
	m.workspaceToolbar.git.open = false
	if current != "" || m.gitBatch == nil || m.gitBatch.project != project || !slices.Equal(m.gitBatch.roots, roots) {
		m.gitBatch = &gitBatchUpdate{project: project, roots: slices.Clone(roots), current: current, options: m.gitActivity.preferences}
		m.gitBatch.refresh()
	}
	m.gitBatch.settings = false
	m.gitBatch.rebase = m.gitActivity.preferences.Rebase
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
			repo.rebase = batch.rebase
			selected = append(selected, repo)
		}
	}
	if len(selected) == 0 {
		return
	}
	if len(selected) == 1 && selected[0].root == batch.current {
		repo := selected[0]
		action := gitPull
		if repo.rebase {
			action = gitPullRebase
		}
		if !editorPathsEqual(repo.root, git.snapshot.root) {
			batch.problem = uiText("Git 仓库路径已变更")
			return
		}
		m.startGit(action, gitPullSelection(repo.branch, repo.tracking, repo.source), nil)
		batch.open = git.request == nil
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
	progress := make(chan gitBatchOutcome, len(selected))
	batch.progress = progress
	git.fileHashes, git.requestAction = hashes, gitPullBatch
	git.commitAI = gitCommitAIState{}
	git.request = ui.NewEffect[gitResult, int](func(ctx context.Context) (gitResult, error) {
		return runGitBatchUpdate(m.gitCommandContext(ctx), selected, files, skipped, progress), nil
	})
}

func runGitBatchUpdate(ctx context.Context, repositories []gitBatchRepository, files map[string][]string, skipped map[string]string, progress chan<- gitBatchOutcome) gitResult {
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
				case status.trackingSource().key != repo.source.key:
					result.fail = uiText("远程获取地址已变化，请刷新后重新确认拉取来源。")
				default:
					action := gitPull
					if repo.rebase {
						action = gitPullRebase
					}
					result = runProjectGit(ctx, repo.root, action, gitPullSelection(repo.branch, repo.tracking, repo.source), nil, files[repo.root])
				}
			}
		}
		item := gitBatchOutcome{root: repo.root, result: result}
		if result.statusValid {
			item.after = gitBatchRepoStatus(ctx, git, result.status, repo.selected)
		}
		out.batch = append(out.batch, item)
		progress <- item
	}
	return out
}

func (m *editorApp) finishGitBatch(result gitResult, hashes map[string][32]byte) {
	git := &m.tools.git
	var firstUpdate *gitOperationNotice
	batch := m.gitBatch
	group := &gitUpdateBatchReport{}
	if batch != nil {
		batch.outcomes = result.batch
		batch.report = group
		batch.progress = nil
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
			group.failed++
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
			m.refreshChangedGitLog(item.root)
			m.attachGitReport(&notice, current)
			if notice.report != nil {
				group.items = append(group.items, notice)
				group.roots = append(group.roots, item.root)
				notice.updates = group
			}
			if firstUpdate == nil && notice.report != nil && notice.report.head != notice.report.base {
				firstUpdate = &notice
			}
			m.gitActivity.markFetched(item.root)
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
	if m.gitActivity.preferences.ShowUpdates && firstUpdate != nil && group.failed == 0 {
		if batch != nil {
			batch.open = false
		}
		m.openGitReport(*firstUpdate)
	}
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
		git.pullBlock = newGitPullBlock(item, item.fail)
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
					} else if row.canUpdate() && row.root == batch.current {
						rows[i].selected = true
					}
				}
				batch.rows = rows
			}
		}
	}
	git := &m.tools.git
	busy := git.request != nil || batch.read != nil
	if batch.progress != nil {
		for len(batch.progress) > 0 {
			batch.outcomes = append(batch.outcomes, <-batch.progress)
		}
		if c.Canvas() != nil {
			c.Canvas().RequestFrameIn(250 * time.Millisecond)
		}
	}
	method := func(rebase bool) string {
		if rebase {
			return uiText("变基更新")
		}
		return uiText("合并更新")
	}
	if batch.settings {
		ui.ModalWith(c, &batch.open, uiText("更新设置"), ui.ModalSpec{Width: min(540, c.Bounds().Width-24)}, func() {
			ui.Text(c, uiText("默认更新方式")).Muted()
			ui.Select(c.Part("default-method"), &batch.options.Rebase, []bool{false, true}, method).FillWidth()
			ui.Checkbox(c.Part("auto-view"), &batch.options.ShowUpdates, uiText("更新后打开变更"))
			ui.Checkbox(c.Part("auto-fetch"), &batch.options.AutoFetch, uiText("每 20 分钟后台获取"))
			ui.Text(c, uiText("额外保护分支")).Muted()
			ui.TextField(c.Part("protected"), &batch.protected, uiText("额外保护分支"), uiText("保护 main、master，可追加 release/*, stable")).FillWidth()
			if batch.problem != "" {
				ui.Wrap(c, batch.problem).FillWidth().Color(m.theme.Danger)
			}
		}, func() {
			if ui.Button(c.Part("back"), uiText("返回")).Ghost().Clicked() {
				batch.settings, batch.problem = false, ""
			}
			if ui.Button(c.Part("save"), uiText("保存选项")).Clicked() && m.saveGitOptions(batch) {
				batch.rebase, batch.settings, batch.problem = batch.options.Rebase, false, ""
			}
		})
		return
	}
	description := uiText("选择要更新的仓库。待拉取和待推送数量依据本地上游引用。")
	ui.ModalWith(c, &batch.open, uiText("批量更新仓库"), ui.ModalSpec{Width: min(750, c.Bounds().Width-24), Description: description, NoClose: git.request != nil}, func() {
		ui.Flow(c.Part("strategy")).FillWidth().Gap(12).Children(func() {
			ui.Text(c, uiText("本次更新方式")).Muted()
			ui.Select(c.Part("method"), &batch.rebase, []bool{false, true}, method).Label(uiText("更新方式")).Width(120).Disabled(busy)
			if ui.Button(c.Part("settings"), uiText("更新设置")).Ghost().Disabled(busy).Clicked() {
				batch.options = m.gitActivity.preferences
				batch.protected.SetText(batch.options.Protected)
				batch.settings = true
			}
		})
		if last := m.gitActivity.fetched[batch.current]; !last.IsZero() {
			ui.Text(c, uiText("上次获取")+" · "+last.Format(time.DateTime)).Muted()
		}
		if batch.problem != "" {
			ui.Wrap(c, batch.problem).FillWidth().Color(m.theme.Danger)
		}
		if batch.progress != nil {
			ui.Text(c, fmt.Sprintf(uiText("仓库更新进度 %d / %d"), len(batch.outcomes), cap(batch.progress))).Muted()
		} else if busy {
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
						title := label
						if repo.source.label != "" {
							title += "  ·  " + repo.source.label
						}
						ui.Text(row.C, title).Bold().FillWidth().Ellipsis().Hit(ui.ID(row.C.Part("source")), title).Tooltip(title)
						state := repo.branch
						if repo.tracking != "" {
							state += " → " + repo.tracking
						}
						switch {
						case repo.problem != "":
							state = repo.problem
						case repo.operation != "":
							state += " · " + uiText("有 Git 操作进行中")
						case repo.tracking == "":
							state += " · " + uiText("没有上游")
						case repo.known:
							state += " · " + fmt.Sprintf(uiText("待拉取 %d · 待推送 %d"), repo.behind, repo.ahead)
							if last := m.gitActivity.fetched[repo.root]; !last.IsZero() && repo.root != batch.current {
								state += " · " + uiText("上次获取") + " " + last.Format("15:04")
							}
						default:
							state += " · " + uiText("提交计数暂不可用")
						}
						ui.Text(row.C, state).FillWidth().Ellipsis().Muted().FontSize(12)
						if outcome >= 0 {
							result := batch.outcomes[outcome].result
							label := uiText("已更新")
							if result.report != nil {
								label = result.report.summary()
							}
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
						if result.report != nil && result.fail == "" {
							action = "查看本次更新"
						}
						if result.status.hasConflicts() {
							action = "查看冲突"
						} else if result.pullBlocked != nil {
							action = "查看受影响文件"
						}
						if ui.Button(row.C.Part("outcome"), uiText(action)+" · "+label).Ghost().Height(28).Disabled(busy).Clicked() {
							c.After(func() {
								if result.report != nil && result.fail == "" {
									batch.open = false
									m.openGitReport(gitOperationNotice{root: repo.root, report: result.report, updates: batch.report})
									return
								}
								m.openGitBatchOutcome(repo.root)
							})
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
		count := 0
		for _, repo := range batch.rows {
			if repo.selected && repo.canUpdate() {
				count++
			}
		}
		if ui.Button(c.Part("update"), fmt.Sprintf(uiText("更新 %d 个仓库"), count)).Disabled(busy || count == 0).Clicked() {
			c.After(func() { m.startGitBatchUpdate(batch) })
		}
	})
}
