package editor

import (
	"time"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
	"github.com/vivaui/viva/ui"
)

func (p *todoXPanel) ballFormOpen() bool {
	return p != nil && (p.detail != nil || p.project != nil || p.preferences != nil ||
		p.stepDialog != nil || p.ai != nil || p.restore != "")
}

func (m *editorApp) openTodoXBallProject() {
	p := m.todoPanel
	if p == nil || p.ballFormOpen() {
		return
	}
	p.page, p.list, p.toolsMenu, p.cardMenu = "projects", ui.ListState{}, false, false
	p.project = &todoXProjectForm{}
	m.invalidator.Invalidate()
}

func (d *editorDesktop) showTodoXBallContextMenu(anchor tododesktop.Anchor) {
	if d.todoDesktop.ballMenuOpen || d.todoWorkbench.current == nil {
		return
	}
	ball := d.todoDesktop.ball
	d.closeTodoXPreview()
	d.todoDesktop.ballMenuOpen = true
	ball.TrackPreview(true)
	window := d.todoXWindow(false)
	var panel *todoXPanel
	if window != nil {
		panel = window.todoPanel
	}
	chosen := tododesktop.PopupBallMenu(todoXBallMenuItems(panel, d.todoWorkbench.current.settings.FocusEnd > time.Now().Unix()))
	d.todoDesktop.ballMenuOpen = false
	if d.todoDesktop.ball == ball {
		ball.TrackPreview(false)
		if chosen != 0 {
			d.handleTodoXBall(chosen, anchor)
		}
	}
}

func todoXBallMenuItems(panel *todoXPanel, focused bool) []tododesktop.BallMenuItem {
	panelLabel, focusLabel := "打开快捷面板", "开始专注"
	if panel != nil {
		panelLabel = "收起快捷面板"
	}
	if focused {
		focusLabel = "结束专注"
	}
	editing := panel.ballFormOpen()
	return []tododesktop.BallMenuItem{
		{Action: tododesktop.TogglePanel, Title: uiText(panelLabel), Disabled: editing},
		{Action: tododesktop.NewTask, Title: uiText("新建任务"), Disabled: editing},
		{Action: tododesktop.NewProject, Title: uiText("新建项目…"), Disabled: editing},
		{Action: tododesktop.OpenWorkbench, Title: uiText("打开工作台")},
		{Action: tododesktop.ToggleFocus, Title: uiText(focusLabel)},
		{Action: tododesktop.HideBall, Title: uiText("隐藏浮球")},
	}
}
