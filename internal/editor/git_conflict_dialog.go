package editor

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/vivaui/viva/ui"
)

type gitConflictDialog struct {
	open, returnAfterEdit bool
	selected              string
	confirm               gitAction
	confirmTarget         string
	list                  ui.ListState
}

func (m *editorApp) updateGitConflictDialog(result gitResult, conflicted bool) {
	git := &m.tools.git
	dialog := &git.conflicts
	hasConflicts := git.snapshot.hasConflicts()
	if !hasConflicts && git.snapshot.operation == "" {
		dialog.open, dialog.confirm = false, ""
	}
	if conflicted {
		m.workspaceToolbar.git.open = false
		git.branches.switching = false
		m.showProjectGitPanel()
		dialog.open = true
	}
	resolvedInEditor := result.action == gitResolveConflict && result.fail == ""
	if git.conflict != nil && (resolvedInEditor || git.mergeEditor != nil) {
		path, _ := filepath.Rel(git.snapshot.root, git.conflict.doc.path)
		if !slices.ContainsFunc(git.snapshot.changes, func(change gitChange) bool {
			return change.conflicted() && filepath.FromSlash(change.path) == path
		}) {
			git.conflict, git.mergeEditor = nil, nil
		}
	}
	if resolvedInEditor && dialog.returnAfterEdit {
		dialog.open = hasConflicts || git.snapshot.operation != ""
		dialog.returnAfterEdit = false
	}
}

func (m *editorApp) gitConflictsButton(c ui.C, busy bool) {
	if ui.Button(c, uiText("冲突文件")).Secondary().Height(27).Disabled(busy).Clicked() {
		c.After(func() { m.tools.git.conflicts.open = true })
	}
}

func (m *editorApp) gitConflictsDialog(c ui.C) {
	git := &m.tools.git
	dialog := &git.conflicts
	if !dialog.open {
		return
	}
	var conflicts []gitChange
	for _, change := range git.snapshot.changes {
		if change.conflicted() {
			conflicts = append(conflicts, change)
		}
	}
	index := slices.IndexFunc(conflicts, func(change gitChange) bool { return change.path == dialog.selected })
	var selected gitChange
	if len(conflicts) != 0 {
		if index < 0 {
			index = min(max(dialog.list.Selected(), 0), len(conflicts)-1)
		}
		selected = conflicts[index]
	}
	busy := git.request != nil
	if dialog.confirm != "" {
		m.gitConflictConfirmation(c, dialog, busy)
		return
	}
	openFile := func(change gitChange) {
		dialog.open, dialog.returnAfterEdit, dialog.selected = false, true, change.path
		m.openGitConflict(change)
	}
	continueLabel := "继续合并"
	ours, theirs := "采用整个当前版本", "采用整个传入版本"
	switch git.snapshot.operation {
	case "rebase":
		continueLabel = "继续变基"
		ours, theirs = "采用变基目标", "采用正在重放的提交"
	case "cherry-pick":
		continueLabel = "继续拣选"
	case "revert":
		continueLabel = "继续撤销"
	}
	if selected.status == "DU" || selected.status == "DD" || selected.status == "UA" {
		ours = "采用当前侧并删除文件"
	}
	if selected.status == "UD" || selected.status == "DD" || selected.status == "AU" {
		theirs = "采用传入侧并删除文件"
	}
	ui.ModalWith(c, &dialog.open, uiText("Git 冲突文件"), ui.ModalSpec{Width: 660, NoClose: busy}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, m.gitRepositoryLabel(git.snapshot.root)).Bold().FillWidth().Ellipsis()
			if git.issue != "" && (git.requestAction == gitResolveConflict || git.requestAction == gitContinueBranch || git.requestAction == gitSkipBranch || git.requestAction == gitAbortBranch) {
				ui.Wrap(c.Part("problem"), git.issue).FillWidth().MaxHeight(62).Clip().Color(m.theme.Danger)
			}
			if len(conflicts) == 0 {
				ui.Text(c, uiText("冲突均已解决，可以继续 Git 操作。")).FillWidth()
				return
			}
			ui.Text(c, fmt.Sprintf(uiText("还有 %d 个冲突文件"), len(conflicts))).Muted()
			dialog.list.Label = func(i int) string { return conflicts[i].path }
			ui.List(c.Part("files"), &dialog.list, len(conflicts), func(row ui.ListRow) {
				change := conflicts[row.Index]
				row.Element.Height(32).Children(func() {
					button := ui.Button(row.C, change.path).Ghost().Height(30).Grow(1).MinWidth(0).
						Justify(ui.Start).Ellipsis().Tooltip(change.status + " · " + change.path).Disabled(busy)
					if selected.path == change.path {
						button.Secondary()
					}
					if button.DoubleClicked() && !busy && change.status != "DD" {
						c.After(func() { dialog.list.Select(row.Index); openFile(change) })
					} else if button.Clicked() {
						c.After(func() { dialog.list.Select(row.Index); dialog.selected = change.path })
					}
					ui.Text(row.C, uiText(gitConflictKind(change.status))).Muted().FontSize(11).PadX(5).Shrink(0)
				})
			}).FillWidth().Height(float32(min(len(conflicts), 6) * 32)).Scrollbars().Label(uiText("冲突文件"))
			if i, submitted := dialog.list.Submitted(); submitted && !busy && i >= 0 && i < len(conflicts) && conflicts[i].status != "DD" {
				c.After(func() { openFile(conflicts[i]) })
			}
			if i := dialog.list.Selected(); dialog.list.Changed() && !busy && i >= 0 && i < len(conflicts) && i != index {
				c.After(func() { dialog.selected = conflicts[i].path })
			}
			ui.Flow(c.Part("file-actions")).FillWidth().Gap(6).LineGap(6).Children(func() {
				if ui.Button(c.Part("edit"), uiText("打开文件解决")).Secondary().Disabled(busy || selected.status == "DD").Clicked() {
					c.After(func() { openFile(selected) })
				}
				for _, side := range []struct{ value, label string }{{"ours", ours}, {"theirs", theirs}} {
					if ui.Button(c.Key(side.value), uiText(side.label)).Outline().Disabled(busy).Clicked() {
						c.After(func() { m.startGit(gitResolveConflict, side.value, []string{selected.path}) })
					}
				}
			})
		})
	}, func() {
		if ui.Button(c.Part("later"), uiText("稍后处理")).Ghost().Disabled(busy).Clicked() {
			c.After(func() { dialog.open = false })
		}
		if git.snapshot.operation != "" {
			if ui.Button(c.Part("abort"), uiText(string(gitAbortBranch))).Ghost().Disabled(busy).Clicked() {
				c.After(func() {
					git.issue = ""
					dialog.confirm, dialog.confirmTarget = gitAbortBranch, git.snapshot.operation
				})
			}
			if len(conflicts) > 0 && git.snapshot.operationHead != "" &&
				ui.Button(c.Part("skip"), uiText(string(gitSkipBranch))).Ghost().Disabled(busy).Clicked() {
				c.After(func() {
					git.issue = ""
					dialog.confirm, dialog.confirmTarget = gitSkipBranch, git.snapshot.operationHead
				})
			}
			if ui.Button(c.Part("continue"), uiText(continueLabel)).Disabled(busy || len(conflicts) > 0).Clicked() {
				c.After(func() { m.startGit(gitContinueBranch, "", nil) })
			}
		}
	})
}

func gitConflictKind(status string) string {
	switch status {
	case "DD", "DU", "UD":
		return "删除冲突"
	case "AA", "AU", "UA":
		return "新增冲突"
	default:
		return "内容冲突"
	}
}

func (m *editorApp) gitConflictConfirmation(c ui.C, dialog *gitConflictDialog, busy bool) {
	git := &m.tools.git
	action, target := dialog.confirm, dialog.confirmTarget
	message := "中止将还原到操作开始前的状态。"
	if action == gitSkipBranch {
		message = "将丢弃当前提交在这次操作中的修改，并继续处理后续提交。"
	}
	dismissed := ui.ModalWith(c.Part("confirm-operation"), &dialog.open, uiText(string(action)), ui.ModalSpec{Width: 470, NoClose: busy}, func() {
		ui.Text(c, m.gitRepositoryLabel(git.snapshot.root)).Bold().FillWidth().Ellipsis()
		ui.Wrap(c, uiText(message)).FillWidth()
		if git.issue != "" {
			ui.Wrap(c, git.issue).FillWidth().Color(m.theme.Danger)
		}
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("返回冲突文件")).Ghost().Disabled(busy).Clicked() {
			c.After(func() { dialog.confirm = "" })
		}
		if ui.Button(c.Part("apply"), uiText(string(action))).Destructive().Disabled(busy).Clicked() {
			c.After(func() {
				m.startGit(action, target, nil)
				if git.request != nil {
					dialog.confirm = ""
				}
			})
		}
	})
	if dismissed || !dialog.open {
		dialog.open, dialog.confirm = true, ""
	}
}
