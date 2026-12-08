package editor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitPushReview struct {
	target  ui.Field
	plan    *gitPushPlan
	read    *ui.EffectState[gitPushPlan, int]
	page    *ui.EffectState[gitPushPlan, int]
	problem string
	notice  gitOperationNotice
	list    ui.ListState
	diff    gitReviewState
}

func (m *editorApp) openGitStatusPush(status gitStatus, remote string) {
	if status.root == "" || status.branch == "" || strings.HasPrefix(status.branch, "HEAD ") {
		return
	}
	branch := gitBranchRef{name: status.branch, ref: "refs/heads/" + status.branch}
	if status.tracking != "" {
		branch.upstream = "refs/remotes/" + status.tracking
	}
	repo := gitWorkspaceRepository{root: status.root, head: status.branch, tracking: status.tracking,
		operation: status.operation, remotes: status.remotes}
	m.openGitBranchAction(repo, branch, gitPushBranch)
	if dialog := m.workspaceToolbar.git.confirm; dialog != nil && dialog.push != nil && dialog.remote != remote {
		dialog.remote = remote
		dialog.resetPushTarget()
	}
}

func (dialog *gitBranchActionDialog) resetPushTarget() {
	dialog.push.target.SetText(gitPushTarget(dialog.branch, dialog.remote))
	dialog.previewPush()
}

func (dialog *gitBranchActionDialog) previewPush() {
	review := dialog.push
	review.plan, review.read, review.page, review.problem = nil, nil, nil, ""
	review.notice = gitOperationNotice{}
	review.list = ui.ListState{}
	review.diff = gitReviewState{root: dialog.repo.root, auditOnly: true}
	root, ref, remote, target := dialog.repo.root, dialog.branch.ref, dialog.remote, review.target.Text()
	if remote != "" && strings.TrimSpace(target) != "" {
		review.read = ui.NewEffect[gitPushPlan, int](func(ctx context.Context) (gitPushPlan, error) {
			return readGitPushPlan(ctx, root, ref, remote, target)
		})
	}
}

func (m *editorApp) showGitPushReview(c ui.C, dialog *gitBranchActionDialog) {
	review := dialog.push
	git := &m.tools.git
	busy := dialog.working || git.request != nil
	if review.read != nil {
		ui.Effect(c.Part("preview"), review.read, 0)
		if plan, err, done := review.read.Take(); done {
			review.read = nil
			if err != nil {
				review.problem = uiText(err.Error())
				notice := gitOperationNotice{action: "预览推送", root: plan.root, problem: review.problem,
					push: gitPushDestination{ref: plan.ref, remote: plan.remote, target: plan.target}, next: gitNoticePreviewPush}
				if errors.Is(err, errGitPushBehind) {
					notice.next = gitNoticeComparePush
				}
				review.notice = notice
				m.addGitNotice(notice)
			} else {
				review.plan = &plan
				if len(plan.commits) > 0 {
					review.diff.selectCommit(plan.commits[0])
				}
			}
		}
	}
	if review.page != nil {
		ui.Effect(c.Part("more-commits"), review.page, 0)
		if page, err, done := review.page.Take(); done {
			review.page = nil
			if err != nil {
				review.problem = err.Error()
				m.notifyGitResult("读取待推送提交", review.problem)
			} else {
				review.plan.commits = append(review.plan.commits, page.commits...)
				review.plan.more = page.more
				review.problem = ""
			}
		}
	}
	m.updateGitReview(c.Part("commit-diff"), &review.diff, m.invalidator.Invalidate)
	closeReview := func() { m.workspaceToolbar.git.confirm = nil }
	spec := ui.ModalSpec{Width: min(1120, c.Bounds().Width-24), Height: min(780, c.Bounds().Height-24), NoClose: busy}
	if ui.ModalWith(c, &dialog.open, uiText("审阅推送")+" · "+m.gitRepositoryLabel(dialog.repo.root), spec, func() {
		ui.Column(c).Fill().MinHeight(0).Gap(8).Children(func() {
			scope := uiText("本地分支") + " · " + dialog.branch.name
			if target := strings.TrimSpace(review.target.Text()); dialog.remote != "" && target != "" {
				scope = dialog.branch.name + "  →  " + dialog.remote + " / " + target
			}
			ui.Text(c, scope).Bold().FillWidth().Ellipsis()
			ui.Row(c.Part("destination")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				if ui.Select(c.Part("remote"), &dialog.remote, dialog.repo.remotes, func(remote string) string { return remote }).
					Label(uiText("推送远程")).Width(136).Height(32).Disabled(busy).Changed() {
					git.issue = ""
					dialog.resetPushTarget()
				}
				target := ui.TextField(c.Part("target"), &review.target, uiText("目标分支"), uiText("目标分支")).
					Grow(1).MinWidth(0).Height(32).Disabled(busy)
				if ui.Button(c.Part("refresh"), uiText("预览推送")).Icon(refreshIcon).Outline().Height(32).
					Disabled(busy || dialog.remote == "" || strings.TrimSpace(review.target.Text()) == "").Clicked() || !busy && target.Submitted() {
					git.issue = ""
					dialog.previewPush()
				}
			})
			if git.issue != "" {
				ui.Wrap(c.Part("error"), git.issue).FillWidth().Color(m.theme.Danger)
			}
			if review.problem != "" {
				ui.Wrap(c.Part("problem"), review.problem).FillWidth().Color(m.theme.Danger)
				notice := review.notice
				if notice.next == gitNoticeComparePush &&
					ui.Button(c.Part("compare-remote"), notice.next.label()).Secondary().Height(28).Disabled(busy).Clicked() {
					c.After(func() { m.followGitNotice(notice) })
				}
			}
			switch {
			case review.read != nil:
				ui.Text(c, uiText("正在读取远程分支和待推送提交…")).Muted()
			case !dialog.pushPreviewCurrent():
				if review.problem == "" {
					ui.Text(c, uiText("请选择远程和目标分支，然后预览推送。")).Muted()
				}
			default:
				m.gitPushReviewBody(c.Part("changes"), review, busy)
			}
		})
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Disabled(busy).Clicked() {
			c.After(closeReview)
		}
		canPush := dialog.pushPreviewCurrent() && len(review.plan.commits) > 0 && git.issue == ""
		if ui.Button(c.Part("confirm-push"), uiText("确认推送")).Icon(exportIcon).Disabled(busy || !canPush).Clicked() {
			plan := *review.plan
			c.After(func() {
				dialog.working, git.requestAction = true, gitPushBranch
				git.request = ui.NewEffect[gitResult, int](func(ctx context.Context) (gitResult, error) {
					return runReviewedGitPush(ctx, plan), nil
				})
			})
		}
	}) {
		c.After(closeReview)
	}
}

func (dialog *gitBranchActionDialog) pushPreviewCurrent() bool {
	review := dialog.push
	return review.plan != nil && review.plan.remote == dialog.remote &&
		review.plan.target == "refs/heads/"+strings.TrimSpace(review.target.Text())
}

func (m *editorApp) gitPushReviewBody(c ui.C, review *gitPushReview, busy bool) {
	plan := review.plan
	if len(plan.commits) == 0 {
		ui.Text(c, uiText("目标分支已包含本地提交")).Muted()
		return
	}
	if plan.remoteHead == "" {
		ui.Text(c, uiText("远程目标分支尚不存在，将创建分支。")).Muted().FontSize(12)
	}
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(12).Children(func() {
		ui.Column(c.Part("commits")).Width(285).Shrink(0).FillHeight().MinHeight(0).Gap(5).
			Pad(8).Radius(9).Background(m.theme.Card).Children(func() {
			ui.Text(c, uiText("待推送提交")).Bold()
			ui.List(c.Part("list"), &review.list, len(plan.commits), func(row ui.ListRow) {
				commit := plan.commits[row.Index]
				row.Element.Height(44).Children(func() {
					short := commit.hash[:min(8, len(commit.hash))]
					button := ui.Button(row.C, short+"  "+commit.subject).Ghost().FillWidth().Height(39).Ellipsis().
						Tooltip(fmt.Sprintf("%s · %s · %s", short, commit.author, commit.subject))
					if review.diff.revision == commit.hash {
						button.Secondary()
					}
					if button.Clicked() {
						c.After(func() { review.diff.selectCommit(commit) })
					}
				})
			}).FillWidth().Grow(1).MinHeight(0).Scrollbars().Label(uiText("待推送提交"))
			if plan.more && ui.Button(c.Part("more"), uiText("加载更多")).Ghost().Disabled(busy || review.page != nil).Clicked() {
				copy := *plan
				review.page = ui.NewEffect[gitPushPlan, int](func(ctx context.Context) (gitPushPlan, error) {
					ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
					defer cancel()
					git, err := exec.LookPath(toolName("git.exe"))
					if err == nil {
						copy.commits, copy.more, err = readGitPushCommits(ctx, git, copy.root, copy, len(copy.commits))
					}
					return copy, err
				})
			}
		})
		ui.Column(c.Part("files")).Grow(1).MinWidth(0).FillHeight().MinHeight(0).Gap(5).Children(func() {
			ui.Text(c, uiText("提交文件")).Bold()
			m.gitAuditFiles(c, &review.diff, 95)
		})
	})
}

func (m *editorApp) gitAuditFiles(c ui.C, review *gitReviewState, listHeight float32) {
	if review.problem != "" {
		ui.Wrap(c, review.problem).FillWidth().Color(m.theme.Danger)
	}
	if review.files != nil || review.read != nil {
		ui.Text(c, uiText("正在读取 Git…")).Muted()
	}
	if len(review.changes) == 0 {
		if review.files == nil && review.problem == "" {
			ui.Text(c, uiText("此提交没有文件差异")).Muted()
		}
		return
	}
	ui.List(c.Part("file-list"), &review.fileList, len(review.changes), func(row ui.ListRow) {
		change := review.changes[row.Index]
		row.Element.Height(28).Children(func() {
			button := ui.Button(row.C, change.status+"  "+change.path).Ghost().FillWidth().Height(26).Tooltip(change.path)
			if review.change.path == change.path {
				button.Secondary()
			}
			if button.Clicked() {
				c.After(func() {
					review.change = change
					review.reload()
				})
			}
		})
	}).FillWidth().Height(min(listHeight, float32(len(review.changes))*28)).Scrollbars().Label(uiText("提交文件"))
	if review.data != nil {
		m.gitDiffBody(c.Part("diff"), review, false)
	}
}
