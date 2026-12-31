package editor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type gitPreferences struct {
	Checks                         gitCommitChecks
	Rebase, ShowUpdates, AutoFetch bool
	Protected                      string
}

type gitActivityState struct {
	hosting     *gitHostingDialog
	receipt     *gitOperationNotice
	checks      *gitChecksDialog
	console     gitConsole
	projects    gitProjectHistory
	partial     *gitPartialDialog
	action      *gitRepoDialog
	pushBatch   *gitPushBatch
	picker      *gitPushPicker
	preferences gitPreferences
	page        string
	selected    gitOperationNotice
	report      *gitReviewState
	reportFiles *gitReviewState
	allFiles    bool
	historyList ui.ListState
	search      ui.Field
	retry       *gitOperationNotice
	collapsed   bool
	fetch       *ui.EffectState[string, int]
	nextFetch   time.Time
	fetched     map[string]time.Time
}

type gitSyncReport struct {
	base, head, revision, branch, url string
	source, method                    string
	commits, files, tags              int
	kind                              gitNoticeAction
}

func gitCommitReport(ctx context.Context, git, root string) *gitSyncReport {
	head, err := gitBranchCommit(ctx, git, root, "HEAD")
	if err != nil {
		return nil
	}
	return &gitSyncReport{head: head, revision: head, kind: gitNoticeCommit, commits: 1}
}

func gitRangeReport(ctx context.Context, git, root, base, head, tip string, kind gitNoticeAction) *gitSyncReport {
	report := &gitSyncReport{kind: kind, base: base, head: head, revision: tip, files: -1, commits: -1}
	if base != "" {
		report.revision = base + ".." + tip
	}
	count, err := runGitCommand(ctx, git, root, "rev-list", "--count", report.revision, "--")
	if err == nil {
		report.commits, _ = strconv.Atoi(strings.TrimSpace(count))
	}
	var paths string
	if base == "" {
		paths, err = runGitCommand(ctx, git, root, "ls-tree", "-r", "--name-only", "-z", head)
	} else {
		paths, err = runGitCommand(ctx, git, root, "diff", "--name-only", "--find-renames", "-z", base, head, "--")
	}
	if err == nil {
		report.files = strings.Count(paths, "\x00")
	}
	return report
}

func gitUpdateReport(ctx context.Context, git, root, before, ref string, update gitPullResult) *gitSyncReport {
	head, err := gitBranchCommit(ctx, git, root, ref)
	if err != nil {
		return nil
	}
	tip := update.tip
	if tip == "" {
		tip = head
	}
	report := gitRangeReport(ctx, git, root, before, head, tip, gitNoticeUpdate)
	report.source, report.method = update.source, update.method
	if ref != "HEAD" {
		report.branch = strings.TrimPrefix(ref, "refs/heads/")
	}
	return report
}

func (r gitSyncReport) summary() string {
	short := r.head[:min(8, len(r.head))]
	if r.kind == gitNoticeCommit {
		return r.branch + " · " + short
	}
	if r.tags > 0 {
		return r.branch + " · " + gitPushCount(r.commits, r.tags)
	}
	if r.base == r.head {
		return r.branch + " · " + uiText("已是最新版本")
	}
	if r.commits < 0 || r.files < 0 {
		return r.branch + " · " + short
	}
	return r.branch + " · " + fmt.Sprintf(uiText("%d 条提交 · %d 个文件"), r.commits, r.files)
}

func (m *editorApp) attachGitReport(notice *gitOperationNotice, result gitResult) {
	r := result.report
	if r == nil || result.fail != "" {
		return
	}
	if r.branch == "" {
		r.branch = result.status.branch
	}
	notice.report, notice.next = r, r.kind
	notice.note = strings.TrimSpace(r.summary() + "\n" + notice.note)
	if r.kind == gitNoticePushed && r.base == r.head && r.tags > 0 {
		notice.next = gitNoticeNone
	}
	if r.kind == gitNoticeCommit && m.tools.git.pushAfterCommit == "" {
		status := result.status
		branch := status.branchRef()
		remote := branchRemote(gitWorkspaceRepository{remotes: status.remotes}, branch)
		if target := gitPushTarget(branch, remote); target != "" && remote != "" && status.branch != "" && !strings.HasPrefix(status.branch, "HEAD ") {
			notice.next = gitNoticePush
			notice.push = gitPushDestination{ref: "refs/heads/" + status.branch, remote: remote, target: "refs/heads/" + target, until: r.head, upstream: status.mapping}
		}
	}
}

func (m *editorApp) openGitReport(notice gitOperationNotice) {
	r := notice.report
	if r == nil {
		return
	}
	if diff := m.tools.git.review; diff != nil && diff.auditOnly {
		m.closeGitInlineDiff()
	}
	m.openGitDockedLog(notice.root, "")
	activity := &m.gitActivity
	activity.page, activity.selected = "report", notice
	activity.allFiles, activity.reportFiles = false, nil
	s := &gitReviewState{open: true, history: true, docked: true, root: notice.root}
	s.logQuery.reference = r.revision
	s.logQuery.single = r.kind == gitNoticeCommit
	s.loadLog(false)
	activity.report = s
}

func (m *editorApp) gitActivityBody(c ui.C) bool {
	a := &m.gitActivity
	if a.page == "" {
		return false
	}
	ui.Row(c.Part("pages")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		for _, item := range []struct{ id, label string }{{"", "提交记录"}, {"report", "本次更新"}, {"history", "操作记录"}, {"console", "控制台"}, {"projects", "跨仓库日志"}} {
			if item.id == "projects" && (a.page == "report" || len(m.gitPanelProjects()) < 2) {
				continue
			}
			if item.id == "console" && a.page == "report" && c.Bounds().Width < 980 {
				continue
			}
			label := uiText(item.label)
			if item.id == "report" && a.selected.report != nil && a.selected.report.kind != gitNoticeUpdate {
				label = uiText("提交详情")
			}
			var update *gitOperationNotice
			if item.id == "report" && a.report == nil {
				for _, v := range slices.Backward(m.gitOperations.items) {
					if v.next == gitNoticeUpdate && v.report != nil {
						update = &v
						break
					}
				}
			}
			button := ui.Button(c.Key(item.id), label).Ghost().Height(26).Disabled(item.id == "report" && a.report == nil && update == nil)
			if a.page == item.id {
				button.Secondary()
			}
			if button.Clicked() {
				if update != nil {
					c.After(func() { m.openGitReport(*update) })
				} else if item.id == "projects" {
					c.After(m.loadGitProjectHistory)
				} else {
					a.page = item.id
				}
			}
		}
		if a.page == "report" && a.selected.report != nil {
			r := a.selected.report
			ui.Text(c, r.summary()).Muted().Grow(1).MinWidth(0).Ellipsis()
			if r.url != "" && ui.Button(c.Part("web"), uiText("在远端查看")).Ghost().Height(26).Clicked() {
				c.After(func() { _ = app.OpenURL(r.url) })
			}
		}
		if a.page == "history" {
			ui.TextField(c.Part("filter"), &a.search, uiText("搜索 Git 操作"), uiText("操作、仓库或结果")).Height(27).Grow(1).MinWidth(80)
		}
	})
	if a.page == "console" {
		m.gitConsoleView(c.Part("console-body"))
		return true
	}
	if a.page == "projects" {
		m.gitProjectHistoryView(c.Part("project-body"))
		return true
	}
	if a.page == "history" {
		filter := strings.ToLower(strings.TrimSpace(a.search.Text()))
		var entries []gitOperationNotice
		for _, item := range slices.Backward(m.gitOperations.items) {
			if strings.Contains(strings.ToLower(item.title+" "+item.root+" "+item.note+" "+item.problem+" "+item.details), filter) {
				entries = append(entries, item)
			}
		}
		ui.List(c.Part("timeline"), &a.historyList, len(entries), func(row ui.ListRow) {
			entry := entries[row.Index]
			row.Element.Height(53).Children(func() {
				ui.Row(row.C).Fill().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(row.C, entry.at.Format("15:04:05")).Muted().FontSize(12)
					ui.Column(row.C).Grow(1).MinWidth(0).Children(func() {
						title := ui.Text(row.C, entry.title+" · "+m.gitRepositoryLabel(entry.root)).FillWidth().Ellipsis()
						detail := entry.note
						if entry.problem != "" {
							title.Color(m.theme.Danger)
							detail = entry.problem
						}
						ui.Text(row.C, detail).FillWidth().Ellipsis().Muted().FontSize(12)
					})
					if entry.report != nil && entry.next == gitNoticePush && ui.Button(row.C.Part("view"), uiText("查看提交")).Ghost().Clicked() {
						row.C.After(func() { m.openGitReport(entry) })
					}
					if entry.next != gitNoticeNone && ui.Button(row.C.Part("follow"), entry.actionLabel()).Outline().Disabled(!m.canFollowGitNotice(entry)).Clicked() {
						row.C.After(func() { m.followGitNotice(entry) })
					}
					if ui.Button(row.C.Part("detail"), uiText("详情")).Ghost().Clicked() {
						row.C.After(func() {
							for i, v := range slices.Backward(m.gitOperations.items) {
								if entry.toast == v.toast {
									m.gitOperations.selected = len(m.gitOperations.items) - 1 - i
									m.gitOperations.open = true
									break
								}
							}
						})
					}
				})
			})
		}).FillWidth().Grow(1).MinHeight(0).Scrollbars().Label(uiText("Git 操作记录"))
		return true
	}
	if a.page != "report" || a.report == nil {
		return false
	}
	s := a.report
	r := a.selected.report
	if group := a.selected.updates; group != nil {
		ui.Row(c.Part("batch-results")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
			root := a.selected.root
			if ui.Select(c.Part("batch-repository"), &root, group.roots, m.gitRepositoryLabel).
				Label(uiText("本批更新的仓库")).Width(220).Height(27).Changed() {
				for _, entry := range group.items {
					if entry.root == root {
						entry.updates = group
						c.After(func() { m.openGitReport(entry) })
						break
					}
				}
			}
			ui.Text(c, fmt.Sprintf(uiText("%d 个仓库已更新 · %d 个待处理"), len(group.roots), group.failed)).Muted().FontSize(12)
			if group.failed > 0 && m.gitBatch != nil && m.gitBatch.report == group &&
				ui.Button(c.Part("batch-details"), uiText("查看待处理仓库")).Ghost().Height(26).Clicked() {
				c.After(func() { m.gitBatch.open = true })
			}
		})
	}
	if r != nil && r.base != "" && r.base != r.head {
		ui.Row(c.Part("result-view")).FillWidth().Items(ui.Center).Gap(6).Children(func() {
			commits := ui.Button(c.Part("commits-view"), uiText("本次提交")).Ghost().Height(27)
			files := ui.Button(c.Part("files-view"), uiText("全部文件")).Ghost().Height(27)
			if a.allFiles {
				files.Secondary()
			} else {
				commits.Secondary()
			}
			if commits.Clicked() {
				c.After(func() { a.allFiles = false })
			}
			if files.Clicked() {
				c.After(func() {
					a.allFiles = true
					m.closeGitInlineDiff()
					if a.reportFiles == nil {
						a.reportFiles = &gitReviewState{root: s.root, auditOnly: true, fixedComparison: true,
							commitPair: &[2]gitCommitRecord{{hash: r.base, subject: uiText("更新前")}, {hash: r.head, subject: uiText("更新后")}}}
						a.reportFiles.readCommitComparison()
					}
				})
			}
			if r.source != "" {
				detail := gitPullMethodLabel(r.method) + " · " + r.source
				ui.Text(c, detail).Grow(1).MinWidth(0).Ellipsis().Muted().FontSize(12).
					Hit(ui.ID(c.Part("update-source")), detail).Tooltip(detail)
			}
		})
	}
	if a.allFiles && a.reportFiles != nil {
		m.updateGitReview(c.Part("report-file-effects"), a.reportFiles, m.invalidator.Invalidate)
		m.gitReviewBody(c.Part("report-all-files"), a.reportFiles, false)
		return true
	}
	m.updateGitReview(c.Part("report-effects"), s, m.invalidator.Invalidate)
	if s.log != nil {
		ui.Text(c, uiText("正在读取提交记录…")).Muted()
	}
	if s.problem != "" {
		ui.Wrap(c, s.problem).Color(m.theme.Danger)
	}
	ui.Row(c.Part("changes")).FillWidth().Grow(1).MinHeight(0).Gap(10).Children(func() {
		ui.Column(c.Part("commits")).Grow(1).MinWidth(0).FillHeight().Children(func() {
			m.gitLogTable(c.Part("table"), s)
			if s.logHasMore && ui.Button(c.Part("more"), uiText("加载更多提交")).Ghost().Disabled(s.log != nil).Clicked() {
				c.After(func() { s.loadLog(true) })
			}
		})
		ui.Column(c.Part("files")).Grow(1).MinWidth(0).FillHeight().Children(func() { m.gitLogDetails(c.Part("details"), s) })
	})
	return true
}

func (m *editorApp) updateAutoFetch(c ui.C) {
	a := &m.gitActivity
	if a.fetch != nil {
		ui.Effect(c, a.fetch, 0)
		if root, err, done := a.fetch.Take(); done {
			a.fetch = nil
			if err == nil {
				a.markFetched(root)
				m.workspaceToolbar.git.refreshRepository(root, nil)
			} else {
				m.addGitNotice(gitOperationNotice{action: "后台获取", root: root, problem: err.Error()})
			}
		}
		return
	}
	if !a.preferences.AutoFetch || m.tools.git.request != nil || a.pushBatch != nil || a.action != nil || m.workspaceToolbar.git.confirm != nil {
		return
	}
	now := time.Now()
	if now.Before(a.nextFetch) {
		if c.Canvas() != nil {
			c.Canvas().RequestFrameIn(time.Until(a.nextFetch))
		}
		return
	}
	root := m.tools.git.snapshot.root
	if root == "" {
		root = m.workspaceToolbar.git.root
	}
	if root == "" {
		return
	}
	a.nextFetch = now.Add(20 * time.Minute)
	a.fetch = ui.NewEffect[string, int](func(ctx context.Context) (string, error) {
		git, err := exec.LookPath(toolName("git.exe"))
		if err != nil {
			return root, err
		}
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		_, err = runGitCommand(m.gitCommandContext(ctx), git, root, "fetch", "--all")
		if err != nil {
			return root, errors.New(uiText("后台获取失败，请手动获取并检查远程配置"))
		}
		return root, err
	})
	m.invalidator.Invalidate()
}

func (a *gitActivityState) markFetched(root string) {
	if a.fetched == nil {
		a.fetched = make(map[string]time.Time)
	}
	a.fetched[root] = time.Now()
}

func (m *editorApp) saveGitOptions(batch *gitBatchUpdate) bool {
	batch.options.Protected = strings.TrimSpace(batch.protected.Text())
	batch.options.Checks = m.gitActivity.preferences.Checks
	if err := m.saveGitPreferences(batch.options); err != nil {
		batch.problem = err.Error()
		return false
	}
	return true
}

func (m *editorApp) saveGitPreferences(options gitPreferences) error {
	if options == m.gitActivity.preferences {
		return nil
	}
	if m.dataDirectory != "" {
		preferences, err := m.allApplicationPreferences()
		if err == nil {
			preferences.Git = options
			err = preferences.save(m.dataDirectory)
		}
		if err != nil {
			return err
		}
		if m.desktop != nil {
			m.desktop.preferences.Git = options
			for _, window := range m.desktop.store.windows {
				window.gitActivity.preferences = options
			}
		}
	}
	m.gitActivity.preferences = options
	return nil
}
