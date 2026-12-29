package editor

import (
	"strings"

	"github.com/vivaui/viva/ui"
)

type gitPushPicker struct {
	open          bool
	dialog        *gitBranchActionDialog
	previous, log *gitReviewState
}

func (m *editorApp) openGitPushPicker(dialog *gitBranchActionDialog) {
	// Rebase changes object IDs even when the branch name has not changed.
	// Keep the dock's filters and size separate from the temporary choice.
	s := &gitReviewState{open: true, history: true, docked: true, root: dialog.repo.root}
	s.logQuery.reference = dialog.branch.ref
	s.loadLog(false)
	m.gitActivity.picker = &gitPushPicker{open: true, dialog: dialog, previous: m.tools.gitLogDock, log: s}
	m.tools.gitLogDock = s
	m.workspaceToolbar.git.confirm = nil
}

func (m *editorApp) gitPushPickerView(c ui.C) {
	p := m.gitActivity.picker
	if p == nil {
		return
	}
	d, s := p.dialog, p.log
	m.updateGitReview(c.Part("read"), s, m.invalidator.Invalidate)
	finish := func(id string) {
		m.gitActivity.picker = nil
		m.tools.gitLogDock = p.previous
		d.open = true
		m.workspaceToolbar.git.confirm = d
		if id != "" {
			d.push.options.until = id
			d.push.options.retry = nil
			d.push.options.force = false
			m.tools.git.issue = ""
			d.previewPush()
		}
	}
	spec := ui.ModalSpec{Width: min(960, c.Bounds().Width-24), Height: min(720, c.Bounds().Height-24)}
	if ui.ModalWith(c, &p.open, uiText("重新选择截止提交"), spec, func() {
		ui.Column(c).Fill().MinHeight(0).Gap(8).Children(func() {
			ui.Text(c, d.branch.name+"  →  "+d.remote+" / "+strings.TrimSpace(d.push.target.Text())).Bold().FillWidth().Ellipsis()
			ui.Text(c, uiText("选择新的截止提交后返回推送审阅。")).Muted()
			ui.Row(c.Part("search")).FillWidth().Gap(6).Children(func() {
				input := ui.TextField(c.Part("filter"), &s.logSearch, uiText("搜索提交记录"), uiText("说明、哈希、分支或标签")).Grow(1).MinWidth(0)
				if ui.Button(c.Part("search-button"), uiText("搜索提交")).Outline().Disabled(s.log != nil).Clicked() || input.Submitted() && s.log == nil {
					c.After(func() { s.loadLog(false) })
				}
			})
			if s.problem != "" {
				ui.Wrap(c, s.problem).FillWidth().Color(m.theme.Danger)
			} else if s.log != nil {
				ui.Text(c, uiText("正在读取 Git…")).Muted()
			} else if len(s.commits) == 0 {
				ui.Text(c, uiText("没有匹配的提交")).Muted()
			}
			ui.List(c.Part("commits"), &s.logList, len(s.commits), func(row ui.ListRow) {
				record := s.commits[row.Index]
				row.Element.Height(37).Children(func() {
					label := record.hash[:min(8, len(record.hash))] + "   " + record.subject + "   ·   " + record.author
					if ui.Button(row.C.Part("choose"), label).Ghost().Justify(ui.Start).FillWidth().Height(34).Ellipsis().Tooltip(label).Disabled(s.log != nil).Clicked() {
						c.After(func() { finish(record.hash) })
					}
				})
			}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
		})
	}, func() {
		if s.logHasMore && ui.Button(c.Part("more"), uiText("加载更多提交")).Ghost().Disabled(s.log != nil).Clicked() {
			c.After(func() { s.loadLog(true) })
		}
		if ui.Button(c.Part("back"), uiText("返回推送审阅")).Outline().Clicked() {
			c.After(func() { finish("") })
		}
	}) {
		c.After(func() { finish("") })
	}
}
