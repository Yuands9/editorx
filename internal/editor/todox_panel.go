package editor

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type todoXPanel struct {
	split              ui.SplitterState
	page               string
	entry, search      ui.Field
	focusEntry         bool
	list               ui.ListState
	date               time.Time
	calendarDay        string
	detail             *todoXTaskForm
	project            *todoXProjectForm
	preferences        *todoXPreferencesForm
	toolsMenu          bool
	restore            string
	aiProblem, aiInput string
	ai                 *ui.EffectState[todoXDraft, int]
	aiForm             *todoXTaskForm
}

func (m *editorApp) toggleTodoXPanel() {
	if m.todoPanel != nil {
		m.todoPanel = nil
		m.focusActiveSource()
		return
	}
	m.openTodoXPanel()
}

func (m *editorApp) openTodoXPanel() {
	if m.todoPanel != nil {
		return
	}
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
	m.todoPanel = &todoXPanel{split: split, page: "today", date: time.Now()}
	service := m.todoWorkbench()
	if service.current == nil && service.pending == nil {
		m.submitTodoX(nil, nil)
	}
}

func (m *editorApp) todoXPanelView(c ui.C, blocked bool) {
	p := m.todoPanel
	service := m.todoWorkbench()
	if m.desktop == nil || m.desktop.application == nil {
		service.poll()
	}
	m.workspacePanel(c).Grow(1).MarginRight(workspaceInset).Pad(12).Gap(8).Children(func() {
		ui.Row(c.Part("header")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Image(c.Part("logo"), todoXLogo(m.light)).Size(20, 20)
			ui.Text(c, "TodoX").Bold().FontSize(15).Grow(1)
			if service.current != nil {
				if p.detail == nil && p.project == nil && p.preferences == nil &&
					ui.Button(c.Part("new-task"), uiText("新建任务")).Icon(plusIcon).Height(28).
						PadX(8).FontSize(12).Disabled(blocked || service.pending != nil || p.ai != nil).Clicked() {
					c.After(func() { p.detail = p.newTaskForm() })
				}
				m.todoXTools(c.Part("tools"), p, blocked || service.pending != nil)
			}
			if ui.Button(c.Part("close"), uiText("关闭待办")).Icon(closeIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
				c.After(m.toggleTodoXPanel)
			}
		})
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
		if p.detail == nil && p.aiProblem != "" {
			ui.Wrap(c, p.aiProblem).FillWidth().Color(m.theme.Danger).FontSize(12)
		}
		if p.preferences != nil {
			m.todoXPreferences(c.Part("preferences"), p, busy)
			return
		}
		if p.detail != nil {
			m.todoXTaskDetails(c.Part("details"), p, data, busy)
			return
		}
		if p.project != nil {
			m.todoXProjectDetails(c.Part("project-details"), p, data, busy)
			return
		}
		ui.Row(c.Part("capture")).FillWidth().Gap(6).Children(func() {
			entry := ui.TextField(c.Part("entry"), &p.entry, uiText("快速添加待办"), uiText("添加待办，如“明天 9 点写周报”")).
				Grow(1).MinWidth(0).Height(32).Disabled(blocked)
			if p.focusEntry {
				entry.AutoFocus()
				p.focusEntry = false
			}
			if ui.Button(c.Part("add"), uiText("添加待办")).Icon(plusIcon).IconOnly().Size(32, 32).
				Disabled(busy || strings.TrimSpace(p.entry.Text()) == "").Clicked() || entry.Submitted() && !busy {
				c.After(func() { m.todoXQuickAdd(p) })
			}
		})
		ui.Flow(c.Part("pages")).FillWidth().Gap(3).LineGap(4).Children(func() {
			for _, page := range []struct{ id, name string }{{"today", "今天"}, {"open", "待办"}, {"done", "已完成"}, {"calendar", "日历"}, {"projects", "项目"}} {
				button := ui.Button(c.Key(page.id), uiText(page.name)).Ghost().Height(28).PadX(8).FontSize(12).Disabled(blocked)
				if p.page == page.id {
					button.Secondary()
				}
				if button.Clicked() {
					c.After(func() {
						p.page, p.calendarDay, p.list = page.id, "", ui.ListState{}
						p.search.SetText("")
					})
				}
			}
		})
		if p.page == "projects" {
			m.todoXProjects(c.Part("projects"), p, data, busy)
			return
		}
		if p.page == "calendar" {
			m.todoXCalendar(c.Part("calendar"), p, data, blocked)
			if p.calendarDay == "" {
				return
			}
		} else {
			ui.TextField(c.Part("search"), &p.search, uiText("搜索待办"), uiText("搜索待办")).FillWidth().Height(30).Disabled(blocked)
		}
		m.todoXTaskList(c.Part("tasks"), p, data, busy)
	})
}

func (m *editorApp) todoXQuickAdd(p *todoXPanel) {
	value := strings.TrimSpace(p.entry.Text())
	if value == "" {
		return
	}
	now := time.Now()
	task := todo.Task{Title: value, Source: "EditorX", Due: p.calendarDay}
	if p.page == "today" {
		task.Due = now.Format(todo.DateLayout)
	}
	if parsed, ok := todo.ParseQuickEntry(value, now); ok {
		task.Title, task.Due = parsed.Title, parsed.Due
		if !parsed.Reminder.IsZero() {
			task.ReminderAt = parsed.Reminder.Unix()
		}
	}
	m.submitTodoX(func(_ context.Context, repo *todo.Store) error {
		_, err := repo.Save(task, now)
		return err
	}, func(err error) {
		if err == nil && strings.TrimSpace(p.entry.Text()) == value {
			p.entry.SetText("")
			p.focusEntry = true
		}
	})
}

func visibleTodoXTasks(p *todoXPanel, data *todoXSnapshot, now time.Time) []todo.Task {
	query := strings.ToLower(strings.TrimSpace(p.search.Text()))
	var visible []todo.Task
	for _, task := range data.tasks {
		if task.Archived {
			continue
		}
		switch {
		case p.page == "calendar":
			if task.Due != p.calendarDay {
				continue
			}
		case query != "":
			if !strings.Contains(strings.ToLower(task.Title+"\n"+task.Notes+"\n"+task.Source), query) {
				continue
			}
		case p.page == "done":
			if task.State != todo.Done {
				continue
			}
		case p.page == "today":
			if task.State == todo.Done || !task.IsToday(now) {
				continue
			}
		case task.State == todo.Done:
			continue
		}
		visible = append(visible, task)
	}
	if data.settings.SortByDue || p.page == "today" {
		slices.SortStableFunc(visible, func(a, b todo.Task) int {
			if a.Due == "" && b.Due != "" {
				return 1
			}
			if b.Due == "" && a.Due != "" {
				return -1
			}
			return strings.Compare(a.Due, b.Due)
		})
	}
	return visible
}

func (m *editorApp) todoXTaskList(c ui.C, p *todoXPanel, data *todoXSnapshot, blocked bool) {
	tasks := visibleTodoXTasks(p, data, time.Now())
	if len(tasks) == 0 {
		ui.Text(c, uiText("没有匹配的待办")).Muted().FontSize(12).PadY(8)
		return
	}
	ui.List(c, &p.list, len(tasks), func(row ui.ListRow) {
		task := tasks[row.Index]
		place := row.C.Key(fmt.Sprint(task.ID))
		done := task.State == todo.Done
		ui.Row(place).FillWidth().PadX(4).Gap(6).Items(ui.Center).Children(func() {
			if ui.Checkbox(place.Part("done"), &done, "").Label(uiText("切换完成状态") + " · " + task.Title).Disabled(blocked).Changed() {
				next := todo.Pending
				if done {
					next = todo.Done
				}
				row.C.After(func() {
					m.submitTodoX(func(_ context.Context, db *todo.Store) error {
						return db.SetState(task.ID, next, 0, time.Now())
					}, nil)
				})
			}
			button := ui.Row(place.Part("open")).Grow(1).MinWidth(0).Height(32).PadX(4).Radius(6).Items(ui.Center).
				HitWith(ui.ID(place), task.Title, gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked}).
				Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover))
			button.Children(func() { ui.Text(place, task.Title).FontSize(13).Shrink(1).MinWidth(0).Ellipsis() })
			if button.Clicked() {
				row.C.After(func() { m.todoXOpenTask(p, task.ID) })
			}
			if task.StepCount > 0 && !task.ProjectFollowUp {
				m.todoXStepAction(place.Part("step"), task, data.stages, blocked)
			}
			if len(task.Due) == 10 && p.page != "calendar" {
				ui.Text(place.Part("due"), task.Due[5:]).Shrink(0).Muted().FontSize(11)
			}
		})
	}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
}

func (m *editorApp) todoXStepAction(c ui.C, task todo.Task, stages []todo.Stage, blocked bool) {
	ui.Text(c.Part("progress"), fmt.Sprintf("%d/%d", task.DoneStepCount, task.StepCount)).Shrink(0).Muted().FontSize(11)
	switch {
	case task.State == todo.Pending && len(stages) > 0:
		if ui.Button(c, uiText("开始任务")).Icon(chevronRightIcon).IconOnly().Ghost().Size(26, 26).Disabled(blocked).Clicked() {
			c.After(func() {
				m.submitTodoX(func(_ context.Context, store *todo.Store) error {
					return store.SetState(task.ID, todo.Active, stages[0].ID, time.Now())
				}, nil)
			})
		}
	case task.State == todo.Active && task.DoneStepCount < task.StepCount:
		if ui.Button(c, uiText("下一步")).Icon(chevronRightIcon).IconOnly().Ghost().Size(26, 26).Disabled(blocked).Clicked() {
			c.After(func() {
				m.submitTodoX(func(_ context.Context, store *todo.Store) error {
					_, _, err := store.CompleteNextStep(task.ID)
					return err
				}, nil)
			})
		}
	}
}

func (p *todoXPanel) newTaskForm() *todoXTaskForm {
	form := &todoXTaskForm{focusTitle: true}
	if p.page == "today" {
		form.defaultDue = time.Now().Format(todo.DateLayout)
	} else if p.page == "calendar" {
		form.defaultDue = p.calendarDay
	}
	form.due.SetText(form.defaultDue)
	return form
}

func (m *editorApp) todoXTaskFromFile(tab *editorTab) {
	if tab == nil || tab.doc.path == "" || tab.protection != nil || tab.largeText != nil {
		return
	}
	line := lspPositionAt(tab.source.text.CommittedString(), tab.source.text.ByteOffset(tab.source.text.Caret())).Line + 1
	m.openTodoXPanel()
	p := m.todoPanel
	form := p.newTaskForm()
	form.link = todo.EditorLink{Path: tab.doc.path, Line: line}
	form.title.SetText(filepath.Base(tab.doc.path))
	p.detail = form
	p.project, p.preferences = nil, nil
}
