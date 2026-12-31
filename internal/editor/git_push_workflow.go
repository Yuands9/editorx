package editor

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

func gitBranchProtected(rules, branch string) bool {
	if branch == "main" || branch == "master" {
		return true
	}
	for rule := range strings.SplitSeq(rules, ",") {
		if matched, err := path.Match(strings.TrimSpace(rule), branch); err != nil || matched {
			return true
		}
	}
	return false
}

func gitWebLink(address, action, ref, file string) string {
	if strings.HasPrefix(address, "git@") {
		host, path, ok := strings.Cut(strings.TrimPrefix(address, "git@"), ":")
		if !ok {
			return ""
		}
		address = "ssh://" + host + "/" + path
	}
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "ssh") {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host != "github.com" && host != "gitlab.com" && host != "cnb.cool" {
		return ""
	}
	path := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	if !strings.Contains(path, "/") || strings.Contains(path, "..") {
		return ""
	}
	base := (&url.URL{Scheme: "https", Host: host, Path: "/" + path}).String()
	if action == "repo" {
		return base
	}
	if host != "github.com" {
		base += "/-"
	}
	switch action {
	case "commit":
		return base + "/commit/" + url.PathEscape(ref)
	case "file":
		if !filepath.IsLocal(file) {
			return ""
		}
		parts := strings.Split(filepath.ToSlash(file), "/")
		for i, part := range parts {
			parts[i] = url.PathEscape(part)
		}
		return base + "/blob/" + url.PathEscape(ref) + "/" + strings.Join(parts, "/")
	case "request":
		switch host {
		case "github.com":
			return base + "/compare/" + url.PathEscape(ref) + "?expand=1"
		case "gitlab.com":
			return base + "/merge_requests/new?merge_request%5Bsource_branch%5D=" + url.QueryEscape(ref)
		case "cnb.cool":
			return base + "/pulls"
		}
	}
	return ""
}

func (s *gitReviewState) loadGitRange(base, head string) {
	*s = gitReviewState{root: s.root, auditOnly: true, revision: head, parent: base}
	root := s.root
	s.files = ui.NewEffect[gitCommitFiles, int](func(ctx context.Context) (gitCommitFiles, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if base != "" {
			comparison, err := readGitCommitComparison(ctx, root, [2]gitCommitRecord{{hash: base}, {hash: head}})
			return gitCommitFiles{parent: base, changes: comparison.changes}, err
		}
		git, err := exec.LookPath(toolName("git.exe"))
		if err != nil {
			return gitCommitFiles{}, err
		}
		output, err := runGitCommand(ctx, git, root, "ls-tree", "-r", "--name-only", "-z", head)
		var files gitCommitFiles
		for name := range strings.SplitSeq(output, "\x00") {
			if name != "" {
				files.changes = append(files.changes, gitChange{path: name, status: "A"})
			}
		}
		return files, err
	})
}

func (m *editorApp) gitRejectedPushActions(c ui.C, dialog *gitBranchActionDialog, notice gitOperationNotice, busy bool) {
	upstream := strings.TrimPrefix(notice.push.upstream.local, "refs/remotes/")
	allowed := dialog.repo.head == dialog.branch.name && upstream != "" && dialog.repo.tracking == upstream && notice.push.remote == notice.push.upstream.remote && notice.push.target == notice.push.upstream.ref && dialog.repo.operation == "" && notice.push.addressKey == ""
	ui.Flow(c).FillWidth().Gap(8).Children(func() {
		if ui.Button(c.Part("compare-remote"), notice.next.label()).Secondary().Height(28).Disabled(busy).Clicked() {
			c.After(func() { m.followGitNotice(notice) })
		}
		if notice.push.until != "" && ui.Button(c.Part("compare-all"), uiText("比对整个分支")).Outline().Height(28).Disabled(busy).Clicked() {
			c.After(func() {
				notice.push.until = ""
				m.followGitNotice(notice)
			})
		}
		for _, option := range []struct {
			label  string
			action gitAction
		}{{"合并更新", gitPull}, {"变基更新", gitPullRebase}} {
			if ui.Button(c.Key(option.label), uiText(option.label)).Outline().Height(28).Disabled(busy || !allowed).Clicked() {
				c.After(func() {
					if !m.bindToolbarGit(dialog.repo) {
						return
					}
					m.startGit(option.action, dialog.repo.head+"\x00"+upstream, nil)
					if m.tools.git.request != nil {
						notice.next = gitNoticePreviewPush
						m.gitActivity.retry = &notice
						m.workspaceToolbar.git.confirm = nil
					}
				})
			}
		}
		if !gitBranchProtected(m.gitActivity.preferences.Protected, strings.TrimPrefix(notice.push.target, "refs/heads/")) && ui.Button(c.Part("force"), uiText("预览安全强推…")).Ghost().Disabled(busy).Clicked() {
			c.After(func() {
				dialog.push.options.force = true
				dialog.push.options.protected = m.gitActivity.preferences.Protected
				dialog.previewPush()
			})
		}
		if !allowed {
			ui.Text(c, uiText("请选择当前分支的上游后更新")).Muted()
		} else {
			ui.Text(c, uiText("更新成功后返回推送审阅")).Muted()
		}
	})
}

type gitPushRow struct {
	status                gitStatus
	root, branch, problem string
	review                gitPushReview
	checked, done         bool
}

type gitPushBatch struct {
	open    bool
	rows    []*gitPushRow
	index   int
	list    ui.ListState
	read    *ui.EffectState[[]*gitPushRow, int]
	push    *ui.EffectState[gitResult, int]
	queue   []*gitPushRow
	problem string
}

func (m *editorApp) openGitPushBatch() {
	roots := m.gitPanelProjects()
	if len(roots) == 0 || m.tools.git.request != nil {
		return
	}
	m.workspaceToolbar.git.open = false
	batch := &gitPushBatch{open: true}
	m.gitActivity.pushBatch = batch
	batch.read = ui.NewEffect[[]*gitPushRow, int](func(ctx context.Context) ([]*gitPushRow, error) {
		git, err := exec.LookPath(toolName("git.exe"))
		if err != nil {
			return nil, err
		}
		var rows []*gitPushRow
		for _, root := range roots {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			row := &gitPushRow{root: root}
			rows = append(rows, row)
			status, err := readGitStatus(ctx, git, root)
			if err != nil {
				row.problem = err.Error()
				continue
			}
			row.branch = status.branch
			row.status = status
			if status.operation != "" || status.hasConflicts() || status.tracking == "" || !editorPathsEqual(root, status.root) {
				row.problem = uiText("请先检查分支与上游")
				continue
			}
			branch := status.branchRef()
			remote := branchRemote(gitWorkspaceRepository{remotes: status.remotes}, branch)
			target := gitPushTarget(branch, remote)
			if target == "" || !slices.Contains(status.remotes, remote) {
				row.problem = uiText("请先检查分支与上游")
				continue
			}
			plan, err := readGitPushPlan(ctx, root, "refs/heads/"+status.branch, remote, target)
			if err != nil {
				row.problem = uiText(err.Error())
				continue
			}
			if plan.upstream != status.mapping {
				row.problem = uiText("无法确认上游映射，请检查远程配置。")
				continue
			}
			row.review.plan = &plan
			row.review.diff = gitReviewState{root: root, auditOnly: true}
		}
		return rows, nil
	})
}

func (m *editorApp) gitBatchPushDialog(c ui.C) {
	b := m.gitActivity.pushBatch
	if b == nil {
		return
	}
	if b.read != nil {
		ui.Effect(c.Part("prepare"), b.read, 0)
		if rows, err, ok := b.read.Take(); ok {
			b.read = nil
			if err != nil {
				b.problem = err.Error()
			} else {
				b.rows = rows
			}
		}
	}
	if b.push != nil {
		ui.Effect(c.Part("push"), b.push, 0)
		if result, err, ok := b.push.Take(); ok {
			row := b.queue[0]
			if err != nil {
				result.fail = err.Error()
			}
			row.problem, row.checked, row.done = result.fail, false, result.fail == "" || result.report != nil
			notice := gitOperationNotice{action: string(gitPushBranch), root: row.root, problem: result.fail, note: result.note}
			row.review.checks = result.pushChecks
			if result.fail != "" && !row.done {
				// The effect itself may fail before Git returns a receipt.
				if len(row.review.checks) == 0 {
					plan := row.review.plan
					for _, address := range plan.addresses {
						row.review.checks = append(row.review.checks, gitPushCheck{address: address, state: uiText("尚未核实")})
					}
					result.pushTarget = plan.destination()
					result.pushTarget.until = plan.head
					result.pushTarget.retry = plan.retryScope(row.review.checks)
					if len(row.review.checks) == 1 {
						result.pushTarget.addressKey = row.review.checks[0].address.key
					}
				}
				notice.push, notice.next, notice.details = result.pushTarget, gitNoticePreviewPush, result.note
				row.review.notice = notice
			}
			m.attachGitReport(&notice, result)
			m.addGitNotice(notice)
			if result.statusValid {
				m.cacheGitStatus(result.status, time.Now())
				m.workspaceToolbar.git.refreshRepository(row.root, &result.status)
				if m.tools.git.snapshot.root == row.root {
					m.tools.git.snapshot = result.status
				}
			}
			b.queue, b.push = b.queue[1:], nil
		}
	}
	if len(b.queue) > 0 && b.push == nil {
		plan := *b.queue[0].review.plan
		b.push = ui.NewEffect[gitResult, int](func(ctx context.Context) (gitResult, error) {
			return runReviewedGitPush(m.gitCommandContext(ctx), plan), nil
		})
		m.invalidator.Invalidate()
	}
	busy := len(b.queue) > 0
	checks := 0
	for _, row := range b.rows {
		if row.checked {
			checks++
		}
	}
	if ui.ModalWith(c, &b.open, uiText("批量审阅推送"), ui.ModalSpec{Width: min(1280, c.Bounds().Width-28), Height: min(800, c.Bounds().Height-28), NoClose: busy}, func() {
		if b.read != nil {
			ui.Text(c, uiText("正在读取远程分支和待推送提交…")).Muted()
			return
		}
		if b.problem != "" {
			ui.Wrap(c, b.problem).Color(m.theme.Danger)
			return
		}
		if len(b.rows) == 0 {
			return
		}
		ui.List(c.Part("projects"), &b.list, len(b.rows), func(r ui.ListRow) {
			row := b.rows[r.Index]
			plan := row.review.plan
			r.Element.Height(35).Children(func() {
				ui.Row(r.C).Fill().Items(ui.Center).Gap(6).Children(func() {
					ui.Checkbox(r.C.Part("include"), &row.checked, "").Label(uiText("推送") + " · " + row.root).Disabled(busy || row.done || row.problem != "" || plan == nil || len(plan.commits) == 0)
					label := m.gitRepositoryLabel(row.root) + " · " + row.branch
					if plan != nil {
						label += " → " + plan.report.summary()
						if len(plan.addresses) > 1 {
							label += " · " + fmt.Sprintf(uiText("全部 %d 个地址"), len(plan.addresses))
						}
					}
					if row.done {
						label += " · " + uiText("已推送")
					}
					if row.problem != "" && len(row.review.checks) > 0 {
						label += " · " + uiText("未完成")
					} else if row.problem != "" {
						label += " · " + row.problem
					}
					button := ui.Button(r.C.Part("repo"), label).Ghost().FillWidth().Height(30).Ellipsis().Tooltip(row.root + "\n" + row.problem)
					if r.Index == b.index {
						button.Secondary()
					}
					if button.Clicked() {
						b.index = r.Index
					}
				})
			})
		}).FillWidth().Height(float32(min(4, len(b.rows)) * 35)).Scrollbars().Label(uiText("Git 仓库"))
		row := b.rows[b.index]
		if len(row.review.checks) > 0 {
			if row.problem != "" {
				ui.Wrap(c, row.problem).FillWidth().Muted()
			}
			if key := m.gitPushResults(c.Part("outcomes").Key(row.root), &row.review, busy); key != "" {
				notice := row.review.notice
				notice.push.addressKey = key
				c.After(func() {
					m.gitActivity.pushBatch = nil
					m.followGitNotice(notice)
				})
			}
			return
		}
		if row.problem != "" {
			ui.Wrap(c, row.problem).Color(m.theme.Danger)
			if ui.Button(c.Part("retry"), uiText("单独审阅此仓库")).Outline().Disabled(busy || row.status.root == "" || len(row.status.remotes) == 0 || row.status.operation != "").Clicked() {
				c.After(func() {
					m.gitActivity.pushBatch = nil
					remote := row.status.mapping.remote
					if remote == "" {
						remote = row.status.remotes[0]
					}
					m.openGitStatusPush(row.status, remote)
				})
			}
		}
		if row.review.plan != nil {
			review := &row.review
			if len(review.plan.addresses) > 1 {
				ui.Scroll(c.Part("addresses")).MaxHeight(60).FillWidth().Scrollbars().Children(func() {
					for _, item := range review.plan.addresses {
						ui.Text(c, item.label).FillWidth().Ellipsis().Muted()
					}
				})
			}
			if review.diff.revision == "" && len(review.plan.commits) > 0 {
				review.diff.selectCommit(review.plan.commits[0])
			}
			part := c.Part("preview").Key(row.root)
			m.updateGitPushPage(part, review)
			m.updateGitReview(part.Part("diff"), &review.diff, m.invalidator.Invalidate)
			m.gitPushReviewBody(part, review, busy)
		}
	}, func() {
		if busy {
			ui.Text(c, uiText("正在推送")+" · "+m.gitRepositoryLabel(b.queue[0].root)).Muted()
		}
		freshLabel := uiText("重新预览推送")
		if slices.ContainsFunc(b.rows, func(row *gitPushRow) bool { return len(row.review.checks) > 0 }) {
			freshLabel = uiText("重新审阅最新提交")
		}
		if ui.Button(c.Part("refresh"), freshLabel).Ghost().Disabled(busy || b.read != nil).Clicked() {
			c.After(m.openGitPushBatch)
		}
		if ui.Button(c.Part("cancel"), uiText("关闭")).Ghost().Disabled(busy).Clicked() {
			c.After(func() { m.gitActivity.pushBatch = nil })
		}
		if checks > 0 && ui.Button(c.Part("confirm"), fmt.Sprintf(uiText("确认推送 %d 个仓库"), checks)).Disabled(busy || m.tools.git.request != nil).Clicked() {
			c.After(func() {
				for _, row := range b.rows {
					if row.checked {
						b.queue = append(b.queue, row)
					}
				}
			})
		}
	}) {
		m.gitActivity.pushBatch = nil
	}
}
