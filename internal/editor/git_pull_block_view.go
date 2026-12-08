package editor

import (
	"slices"

	"github.com/vivaui/viva/ui"
)

type gitPullBlockDialog struct {
	open, rebase              bool
	branch, upstream, details string
	paths                     []string
	list                      ui.ListState
}

func (m *editorApp) gitPullBlockDialog(c ui.C) {
	git := &m.tools.git
	dialog := &git.pullBlock
	if !dialog.open {
		return
	}
	busy := git.request != nil
	reviewBusy := git.review != nil && (!git.review.inline || git.review.apply != nil)
	action := gitPullWithStash
	description := uiText("拉取会覆盖以下本地文件。你可以查看差异，或先贮藏工作区改动后重新拉取。")
	if dialog.rebase {
		action = gitPullRebaseWithStash
		description = uiText("本地改动阻止了变基。可以查看差异，或贮藏后重试同一种拉取方式。")
	}
	ui.ModalWith(c, &dialog.open, uiText("本地改动阻止了拉取"), ui.ModalSpec{Width: 650, Description: description, NoClose: busy}, func() {
		ui.Text(c, m.gitRepositoryLabel(git.snapshot.root)).FillWidth().Bold().Ellipsis()
		paths := dialog.paths
		if len(paths) == 0 {
			ui.Wrap(c, dialog.details).FillWidth().MaxHeight(100).Clip().Color(m.theme.Danger)
		} else {
			ui.List(c.Part("paths"), &dialog.list, len(paths), func(row ui.ListRow) {
				path := paths[row.Index]
				row.Element.Height(34).Children(func() {
					ui.Row(row.C).FillWidth().Items(ui.Center).Gap(6).Children(func() {
						ui.Text(row.C.Part("path"), path).Grow(1).MinWidth(0).Ellipsis().
							Hit(ui.ID(row.C.Part("path-hit")), path).Tooltip(path)
						index := slices.IndexFunc(git.snapshot.changes, func(change gitChange) bool { return change.path == path })
						if ui.Button(row.C.Part("diff"), uiText("查看改动")+" · "+path).Ghost().Height(28).FontSize(12).
							Disabled(index < 0 || busy).Clicked() {
							change := git.snapshot.changes[index]
							c.After(func() { m.openGitWorkingReview(change) })
						}
					})
				})
			}).FillWidth().Height(float32(min(5, len(paths)) * 34)).Scrollbars().Label(uiText("受影响文件"))
		}
		hint := "会贮藏已保存的改动和未跟踪文件。合并结束后尝试恢复，备份留在 Git 贮藏中。"
		if dialog.rebase {
			hint = "变基结束后尝试恢复本地改动，备份留在 Git 贮藏中。"
		}
		ui.Wrap(c, uiText(hint)).FillWidth().Muted().FontSize(12)
		if git.requestAction == action && git.issue != "" {
			ui.Wrap(c, git.issue).FillWidth().MaxHeight(64).Clip().Color(m.theme.Danger)
		}
	}, func() {
		if ui.Button(c.Part("later"), uiText("稍后处理")).Ghost().Disabled(busy).Clicked() {
			c.After(func() { dialog.open = false })
		}
		if ui.Button(c.Part("retry"), uiText(string(action))).Disabled(busy || reviewBusy || git.snapshot.branch != dialog.branch || git.snapshot.tracking != dialog.upstream).Clicked() {
			c.After(func() {
				m.startGit(action, dialog.branch+"\x00"+dialog.upstream, nil)
				if git.request != nil {
					m.closeGitInlineDiff()
					dialog.open = false
				}
			})
		}
	})
}
