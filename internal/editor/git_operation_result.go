package editor

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type gitNoticeAction uint8

const (
	gitNoticeNone gitNoticeAction = iota
	gitNoticeConflicts
	gitNoticePullBlock
	gitNoticeComparePush
	gitNoticePreviewPush
	gitNoticeBatch
	gitNoticeUpdate
	gitNoticeCommit
	gitNoticePushed
	gitNoticePush
	gitNoticeFixup
	gitNoticeBackup
)

func (action gitNoticeAction) label() string {
	switch action {
	case gitNoticeUpdate:
		return uiText("查看本次更新")
	case gitNoticePush:
		return uiText("预览推送至此提交")
	case gitNoticeFixup:
		return uiText("处理追加提交")
	case gitNoticeBackup:
		return uiText("查看备份分支")
	case gitNoticeCommit:
		return uiText("查看提交")
	case gitNoticePushed:
		return uiText("查看已推送提交")
	case gitNoticeConflicts:
		return uiText("查看冲突")
	case gitNoticePullBlock:
		return uiText("查看受影响文件")
	case gitNoticeComparePush:
		return uiText("比对远端")
	case gitNoticePreviewPush:
		return uiText("重新预览推送")
	case gitNoticeBatch:
		return uiText("处理仓库更新")
	}
	return ""
}

type gitOperationNotice struct {
	fixup                                *gitRepoPlan
	action, root, problem, details, note string
	title                                string
	backupRef                            string
	at                                   time.Time
	toast                                ui.ToastID
	next                                 gitNoticeAction
	push                                 gitPushDestination
	report                               *gitSyncReport
	updates                              *gitUpdateBatchReport
}

func (notice gitOperationNotice) actionLabel() string {
	if notice.next == gitNoticePreviewPush && notice.push.retry != nil {
		return uiText("预览原推送范围")
	}
	return notice.next.label()
}

type gitOperationHistory struct {
	open     bool
	items    []gitOperationNotice
	selected int
	list     ui.ListState
}

const gitOperationHistoryLimit = 40

func (m *editorApp) notifyGitResult(action, problem string) {
	m.addGitNotice(gitOperationNotice{action: action, problem: problem})
}

func (m *editorApp) addGitNotice(notice gitOperationNotice) ui.ToastID {
	var description string
	title, kind := uiText("Git · %s已完成"), ui.ToastSuccess
	description = notice.note
	if notice.problem != "" {
		title, kind = uiText("Git · %s失败"), ui.ToastError
		description = notice.problem
	}
	notice.title, notice.at = fmt.Sprintf(title, uiText(notice.action)), time.Now()
	// The active review already displays the failure and recovery actions.
	dialog := m.workspaceToolbar.git.confirm
	batchPush := notice.action == string(gitPushBranch) && m.gitActivity.pushBatch != nil
	if !batchPush && notice.next != gitNoticePullBlock && (notice.problem == "" || (dialog == nil || dialog.push == nil) && m.gitActivity.partial == nil) {
		notice.toast = m.gitToasts.ShowAction(notice.title, description, kind, notice.actionLabel())
	}
	m.gitActivity.receipt = nil
	if notice.next == gitNoticePush && notice.report != nil {
		m.gitToasts.Close(notice.toast)
		m.gitActivity.receipt = &notice
	}
	history := &m.gitOperations
	if len(history.items) == gitOperationHistoryLimit {
		copy(history.items, history.items[1:])
		history.items = history.items[:gitOperationHistoryLimit-1]
	}
	history.items = append(history.items, notice)
	history.selected = 0
	m.invalidator.Invalidate()
	return notice.toast
}

func (m *editorApp) canFollowGitNotice(notice gitOperationNotice) bool {
	git := &m.tools.git
	if git.request != nil || git.review != nil && (!git.review.inline || git.review.apply != nil) || notice.root == "" {
		return false
	}
	current := strings.EqualFold(git.snapshot.root, notice.root)
	switch notice.next {
	case gitNoticeFixup:
		return notice.fixup != nil && m.gitActivity.action == nil
	case gitNoticeBackup:
		return notice.backupRef != ""
	case gitNoticeUpdate, gitNoticePushed, gitNoticeCommit:
		return notice.report != nil && notice.report.head != ""
	case gitNoticeConflicts:
		return current && (git.snapshot.hasConflicts() || git.snapshot.operation != "")
	case gitNoticePullBlock:
		return current && git.pullBlock.paths != nil && git.snapshot.branch == git.pullBlock.branch && git.snapshot.tracking == git.pullBlock.upstream
	case gitNoticeBatch:
		return m.gitBatch != nil && m.gitBatch.project == m.currentToolbarProject() &&
			slices.ContainsFunc(m.gitBatch.outcomes, func(item gitBatchOutcome) bool { return editorPathsEqual(item.root, notice.root) })
	case gitNoticeComparePush, gitNoticePreviewPush, gitNoticePush:
		if dialog := m.workspaceToolbar.git.confirm; dialog != nil && dialog.push == nil {
			return false
		}
		return notice.push.ref != "" && notice.push.remote != "" && notice.push.target != ""
	}
	return false
}

func (m *editorApp) followGitNotice(notice gitOperationNotice) {
	if !m.canFollowGitNotice(notice) {
		return
	}
	m.gitActivity.receipt = nil
	m.gitToasts.Close(notice.toast)
	git := &m.tools.git
	m.closeGitInlineDiff()
	m.gitOperations.open = false
	switch notice.next {
	case gitNoticeFixup:
		m.gitActivity.action = &gitRepoDialog{open: true, plan: *notice.fixup}
	case gitNoticeBackup:
		m.openGitDockedLog(notice.root, notice.backupRef)
	case gitNoticeUpdate, gitNoticeCommit, gitNoticePushed:
		m.openGitReport(notice)
	case gitNoticeConflicts:
		m.showProjectGitPanel()
		git.conflicts.open = true
	case gitNoticePullBlock:
		git.pullBlock.open = true
	case gitNoticeBatch:
		m.openGitBatchOutcome(notice.root)
	case gitNoticeComparePush:
		m.workspaceToolbar.git.confirm = nil
		m.setGitDirectory(notice.root)
		m.startGit(gitComparePushTarget, notice.push.ref, []string{notice.push.remote, notice.push.target, notice.push.until, notice.push.addressKey})
	case gitNoticePreviewPush, gitNoticePush:
		target := strings.TrimPrefix(notice.push.target, "refs/heads/")
		options := gitPushOptions{until: notice.push.until, followTags: notice.push.followTags, addressKey: notice.push.addressKey, retry: notice.push.retry}
		if dialog := m.workspaceToolbar.git.confirm; dialog != nil && dialog.push != nil &&
			strings.EqualFold(dialog.repo.root, notice.root) && dialog.branch.ref == notice.push.ref {
			dialog.remote = notice.push.remote
			dialog.push.options = options
			dialog.push.target.SetText(target)
			git.issue = ""
			dialog.previewPush()
			return
		}
		repo := m.workspaceToolbar.git.repository(notice.root)
		branch := gitBranchRef{ref: notice.push.ref, name: strings.TrimPrefix(notice.push.ref, "refs/heads/"), mapping: notice.push.upstream}
		repo.root = notice.root
		if strings.EqualFold(git.snapshot.root, repo.root) && repo.head == "" {
			status := git.snapshot
			repo.head, repo.tracking, repo.operation, repo.remotes = status.branch, status.tracking, status.operation, status.remotes
			repo.sources = status.sources
		}
		if len(repo.remotes) == 0 {
			repo.remotes = []string{notice.push.remote}
		}
		m.openGitBranchAction(repo, branch, gitPushBranch)
		if dialog := m.workspaceToolbar.git.confirm; dialog != nil && dialog.push != nil {
			dialog.remote = notice.push.remote
			dialog.push.options = options
			dialog.push.target.SetText(target)
			dialog.previewPush()
		}
	}
	m.invalidator.Invalidate()
}

func (m *editorApp) gitCommitReceipt(c ui.C) {
	n := m.gitActivity.receipt
	if n == nil {
		return
	}
	left := 8*time.Second - time.Since(n.at)
	if left <= 0 {
		m.gitActivity.receipt = nil
		return
	}
	if m.otherInteractionsBlocked() {
		return
	}
	if c.Canvas() != nil {
		c.Canvas().RequestFrameIn(left)
	}
	b := c.Bounds()
	width := min(490, b.Width-28)
	b.X, b.Y, b.Width, b.Height = b.X+b.Width-width-14, b.Y+b.Height-136, width, 99
	ui.Overlay(c, ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: b}).Children(func() {
		ui.Column(c).Fill().Pad(9).Gap(5).Background(m.theme.Card).Border(1, m.workbenchEdge()).Radius(10).Children(func() {
			ui.Row(c).FillWidth().Items(ui.Center).Gap(5).Children(func() {
				ui.Text(c, n.title).Bold().FontSize(13).Color(m.theme.Success)
				ui.Text(c, n.report.summary()).Grow(1).MinWidth(0).Ellipsis().FontSize(12).Muted()
				if ui.Button(c.Part("dismiss"), uiText("关闭")).Ghost().Icon(closeIcon).IconOnly().Size(23, 23).Clicked() {
					m.gitActivity.receipt = nil
				}
			})
			target := n.push.remote + "/" + strings.TrimPrefix(n.push.target, "refs/heads/")
			ui.Text(c.Part("push-target"), uiText("推送目标")+" · "+target).Muted().FontSize(12).FillWidth().Ellipsis().
				Hit(ui.ID(c.Part("push-target-hint")), target).Tooltip(target)
			ui.Row(c).FillWidth().Items(ui.Center).Gap(4).Children(func() {
				if ui.Button(c.Part("show"), uiText("查看提交")).Ghost().Height(30).Clicked() {
					c.After(func() { m.gitActivity.receipt = nil; m.openGitReport(*n) })
				}
				ui.Slot(c).Grow(1)
				if ui.Button(c.Part("push"), n.next.label()).Height(30).Disabled(!m.canFollowGitNotice(*n)).Clicked() {
					c.After(func() { m.followGitNotice(*n) })
				}
			})
		})
	})
}

func (m *editorApp) gitOperationsDialog(c ui.C) {
	history := &m.gitOperations
	if !history.open {
		return
	}
	var selected gitOperationNotice
	if history.selected < len(history.items) {
		selected = history.items[len(history.items)-1-history.selected]
	}
	ui.ModalWith(c, &history.open, uiText("Git 操作记录"), ui.ModalSpec{Width: 750, Height: min(520, c.Bounds().Height-18)}, func() {
		if len(history.items) == 0 {
			ui.Text(c, uiText("暂无 Git 操作记录")).Muted()
			return
		}
		ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(12).Children(func() {
			ui.List(c.Part("operations"), &history.list, len(history.items), func(row ui.ListRow) {
				entry := history.items[len(history.items)-1-row.Index]
				row.Element.Height(38).Children(func() {
					button := ui.Button(row.C, entry.at.Format("15:04:05")+"  "+entry.title).Ghost().FillWidth().Height(34).Tooltip(entry.root)
					if row.Index == history.selected {
						button.Secondary()
					}
					if button.Clicked() {
						c.After(func() { history.selected = row.Index })
					}
				})
			}).Width(280).MinWidth(0).FillHeight().Scrollbars().Label(uiText("Git 操作记录"))
			ui.Scroll(c.Part("details")).Grow(1).MinWidth(0).FillHeight().Scrollbars().Children(func() {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Wrap(c, selected.title).FillWidth().Bold()
					if selected.root != "" {
						ui.Wrap(c, selected.root).FillWidth().Muted()
					}
					if selected.problem != "" {
						ui.Wrap(c, selected.problem).FillWidth().Color(m.theme.Danger)
					}
					if selected.note != "" {
						ui.Wrap(c, selected.note).FillWidth()
					}
					if selected.details != "" && selected.details != selected.problem {
						ui.Wrap(c, selected.details).FillWidth().Muted()
					}
				})
			})
		})
	}, func() {
		if ui.Button(c.Part("commands"), uiText("Git 控制台")).Ghost().Disabled(selected.root == "" && m.tools.git.snapshot.root == "").Clicked() {
			c.After(func() {
				history.open = false
				root := selected.root
				if root == "" {
					root = m.tools.git.snapshot.root
				}
				m.openGitDockedLog(root, "")
				m.gitActivity.page = "console"
			})
		}
		if selected.report != nil && selected.next == gitNoticePush && ui.Button(c.Part("show-commit"), uiText("查看提交")).Ghost().Clicked() {
			c.After(func() { history.open = false; m.openGitReport(selected) })
		}
		if selected.next != gitNoticeNone && ui.Button(c.Part("follow"), selected.actionLabel()).Secondary().
			Disabled(!m.canFollowGitNotice(selected)).Clicked() {
			c.After(func() { m.followGitNotice(selected) })
		}
		if ui.Button(c.Part("copy"), uiText("复制详情")).Outline().Disabled(selected.title == "").Clicked() {
			detail := selected.details
			if detail == "" {
				detail = selected.problem
			}
			_ = app.SetClipboardText(strings.TrimSpace(selected.title + "\n" + selected.root + "\n" + detail + "\n" + selected.note))
		}
		if ui.Button(c.Part("close"), uiText("关闭")).Ghost().Clicked() {
			c.After(func() { history.open = false })
		}
	})
}
