package editor

import (
	"context"
	"path/filepath"
	"slices"
	"time"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type todoXPanel struct {
	split                  ui.SplitterState
	page, filter, source   string
	wide, filtersCollapsed bool
	search                 ui.Field
	categoryID             int64
	cardMenuID             int64
	cardMenu               bool
	stepDialog             *todoXStepDialog
	list                   ui.ListState
	date                   time.Time
	calendarDay            string
	detail                 *todoXTaskForm
	project                *todoXProjectForm
	preferences            *todoXPreferencesForm
	settingsSplit          ui.SplitterState
	toolsMenu              bool
	restore                string
	ai                     *ui.EffectState[todoXDraft, int]
	aiForm                 *todoXTaskForm
	aiProfileID            int
	floating               floatingBallPanel
	bounds                 gfx.Rect
}

func (m *editorApp) toggleTodoXPanel() {
	if m.todoPanel != nil {
		m.closeTodoXPanel()
		m.focusActiveSource()
		return
	}
	m.openTodoXPanel()
}

func (m *editorApp) closeTodoXPanel() {
	if m.todoPanel != nil {
		if m.desktop != nil && m.desktop.todoDesktop.ballTools.panel == m {
			m.desktop.todoDesktop.ballTools.panel = nil
		}
		m.todoPanel = nil
		if m.maximizedPanel == panelTodoX {
			m.maximizedPanel = panelNone
		}
	}
}

func (m *editorApp) openDockedTodoXSettings() {
	p := m.todoPanel
	if p == nil || p.preferences != nil {
		return
	}
	p.preferences = &todoXPreferencesForm{}
	p.cardMenu, p.toolsMenu = false, false
	p.settingsSplit = ui.SplitterState{Ratio: .64}
}

func (m *editorApp) closeDockedTodoXSettings() {
	p := m.todoPanel
	if p == nil || p.preferences == nil {
		return
	}
	p.preferences = nil
}

func (m *editorApp) openTodoXPanel() {
	if m.todoXEnabled && m.todoPanel != nil && m.todoPanel.floating.page != "" {
		m.selectFloatingBallPage(ballPageTodo)
		return
	}
	m.openTodoXPanelAt("")
}

func (m *editorApp) openTodoXPanelAt(page floatingBallPage) {
	if (!m.todoXEnabled && page == "") || m.todoPanel != nil {
		return
	}
	m.revealWorkbenchPanel(panelTodoX)
	m.leavePasswordVault()
	m.tools.gitOpen = false
	m.translation, m.templatePanel = nil, nil
	if m.ai.open {
		m.toggleAIPanel()
	}
	split := m.newAssetSplit()
	if m.ide != nil {
		split.Ratio = .66
	}
	m.todoPanel = &todoXPanel{split: split, page: "list", filter: "today", date: time.Now()}
	m.todoPanel.floating.page = page
	if !m.todoXEnabled || page != "" {
		return
	}
	service := m.todoWorkbench()
	if service.current == nil && service.pending == nil {
		m.submitTodoX(nil, nil)
	}
}

func (m *editorApp) todoXPanelView(c ui.C, blocked bool) {
	p := m.todoPanel
	panel := m.workspacePanel(c).Grow(1).MarginRight(workspaceInset).Pad(12).DrawOver(func(d *ui.DrawContext) {
		p.bounds = d.Rect
		if wide := d.Rect.Width >= 660; wide != p.wide {
			p.wide = wide
			d.Canvas.RequestFrame()
		}
	})
	if p.preferences != nil {
		panel.Children(func() {
			m.todoXPreferences(c.Part("preferences"), &p.preferences, true, m.maximizedPanel == panelTodoX && p.wide)
		})
		return
	}
	service := m.todoWorkbench()
	if m.desktop == nil || m.desktop.application == nil {
		service.poll()
	}
	panel.Gap(8).Children(func() {
		ui.Row(c.Part("header")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
			todoPage := p.floating.page == "" || p.floating.page == ballPageTodo
			title := applicationName
			if todoPage {
				ui.Image(c.Part("logo"), todoXLogo(m.light)).Size(20, 20)
				title = "TodoX"
			}
			ui.Text(c, title).Bold().FontSize(15).Grow(1)
			if todoPage && m.todoXEnabled && service.current != nil {
				if !p.wide && p.detail == nil && p.project == nil {
					m.todoXNewTaskButton(c.Part("new-task"), p, service.current, blocked || service.pending != nil)
				}
				m.todoXTools(c.Part("tools"), p, blocked || service.pending != nil)
			}
			if todoPage && m.todoXEnabled && ui.Button(c.Part("settings"), uiText(settingsTodoX)).Icon(settingsIcon).IconOnly().Ghost().Size(28, 28).
				Tooltip(uiText(settingsTodoX)).Disabled(blocked).Clicked() {
				c.After(m.openDockedTodoXSettings)
			}
			m.panelMaximizeButton(c.Part("maximize"), panelTodoX, blocked)
			if ui.Button(c.Part("close"), uiText("关闭待办")).Icon(closeIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
				c.After(m.toggleTodoXPanel)
			}
		})
		if p.floating.page != "" {
			m.floatingBallTabs(c.Part("ball-tabs"), p, blocked)
			if p.floating.page != ballPageTodo {
				m.floatingBallToolsView(c.Part("ball-page"), &p.floating)
				return
			}
			if !m.todoXEnabled {
				if ui.Button(c.Part("enable"), uiText("启用 TodoX")).Secondary().Disabled(blocked).Clicked() {
					c.After(func() { m.promptTodoXEnable(true) })
				}
				return
			}
		}
		if service.problem != nil {
			ui.Wrap(c.Part("error"), uiText(service.problem.Error())).FillWidth().Color(m.theme.Danger).FontSize(12)
		}
		busy := blocked || service.pending != nil
		if service.current == nil {
			if service.pending != nil {
				ui.Text(c, uiText("正在打开待办…")).Muted()
				return
			}
			ui.Row(c).Gap(6).Children(func() {
				if ui.Button(c.Part("retry"), uiText("重试")).Ghost().Disabled(busy).Clicked() {
					c.After(func() { m.submitTodoX(nil, nil) })
				}
			})
			return
		}
		data := service.current
		if data.settings.FocusEnd > time.Now().Unix() && ui.Button(c.Part("focus"), uiText("专注")+" · "+todoXFocusLabel(data.settings.FocusEnd, time.Now())).
			Ghost().FontSize(12).Height(27).Disabled(busy).Clicked() {
			c.After(m.toggleTodoXFocus)
		}
		m.todoXReminderView(c.Part("reminder"), p, busy)
		m.todoXRestoreView(c.Part("restore"), p, busy)
		m.todoXAIResult(c.Part("ai"), p)
		if p.detail != nil {
			m.todoXTaskDetails(c.Part("details"), p, data, busy)
			return
		}
		if p.project != nil {
			m.todoXProjectDetails(c.Part("project-details"), p, data, busy)
			return
		}
		m.todoXWorkspace(c.Part("workspace"), p, data, busy)
		m.todoXStepsDialog(c.Part("step-dialog"), p, busy)
	})
}

func (m *editorApp) todoXNewTaskButton(c ui.C, p *todoXPanel, data *todoXSnapshot, blocked bool) {
	button := ui.Button(c, uiText("新建任务")).Icon(plusIcon).Height(28).PadX(8).FontSize(12).Shrink(0).
		Disabled(blocked || p.ai != nil)
	if p.wide {
		button.Height(36).PadX(12).FontSize(13)
	}
	if button.Clicked() {
		c.After(func() {
			p.detail = p.newTaskForm()
			if category := data.category(p.categoryID); p.page == "list" && !category.Hidden {
				p.detail.task.CategoryID = category.ID
			}
		})
	}
}

type todoXTaskAction struct {
	label string
	state todo.State
	stage int64
	step  bool
}

func nextTodoXTaskAction(task todo.Task, stages []todo.Stage) todoXTaskAction {
	if task.Archived || task.State == todo.Done {
		return todoXTaskAction{}
	}
	if task.ProjectFollowUp {
		return todoXTaskAction{label: "完成跟进", state: todo.Done}
	}
	index := slices.IndexFunc(stages, func(stage todo.Stage) bool { return stage.ID == task.StageID })
	switch task.State {
	case todo.Pending:
		if len(stages) > 0 || task.StepCount > 0 {
			action := todoXTaskAction{label: "开始任务", state: todo.Active}
			if len(stages) > 0 {
				action.stage = stages[0].ID
			}
			return action
		}
	case todo.Paused:
		action := todoXTaskAction{label: "恢复进行", state: todo.Active}
		if len(stages) > 0 {
			action.stage = stages[max(0, index)].ID
		}
		return action
	case todo.Active:
		if task.DoneStepCount < task.StepCount {
			return todoXTaskAction{label: "下一步", step: true}
		}
		if index+1 < len(stages) {
			return todoXTaskAction{label: "下一阶段", state: todo.Active, stage: stages[index+1].ID}
		}
	}
	return todoXTaskAction{label: "完成任务", state: todo.Done}
}

func previousTodoXTaskAction(task todo.Task, stages []todo.Stage) todoXTaskAction {
	if task.Archived || (task.State != todo.Active && task.State != todo.Done) {
		return todoXTaskAction{}
	}
	action := todoXTaskAction{label: "退回一步", state: todo.Pending}
	index := slices.IndexFunc(stages, func(stage todo.Stage) bool { return stage.ID == task.StageID })
	if task.State == todo.Active {
		index--
	}
	if index >= 0 {
		action.state, action.stage = todo.Active, stages[index].ID
	}
	return action
}

func (action todoXTaskAction) run(id int64) func(context.Context, *todo.Store) error {
	return func(_ context.Context, store *todo.Store) error {
		if action.step {
			_, _, err := store.CompleteNextStep(id)
			return err
		}
		return store.SetState(id, action.state, action.stage, time.Now())
	}
}

func (p *todoXPanel) newTaskForm() *todoXTaskForm {
	form := &todoXTaskForm{focusTitle: true}
	if p.page == "list" && p.filter == "today" {
		form.defaultDue = time.Now().Format(todo.DateLayout)
	} else if p.page == "calendar" {
		form.defaultDue = p.calendarDay
	}
	form.due.SetText(form.defaultDue)
	return form
}

func (m *editorApp) todoXTaskFromFile(tab *editorTab) {
	if !m.todoXEnabled || tab == nil || tab.doc.path == "" || tab.protection != nil || tab.largeText != nil {
		return
	}
	line := lspPositionAt(tab.source.text.CommittedString(), tab.source.text.ByteOffset(tab.source.text.Caret())).Line + 1
	m.openTodoXPanel()
	p := m.todoPanel
	form := p.newTaskForm()
	form.link = todo.EditorLink{Path: tab.doc.path, Line: line}
	form.title.SetText(filepath.Base(tab.doc.path))
	p.detail = form
	p.project = nil
}
