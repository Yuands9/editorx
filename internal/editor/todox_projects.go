package editor

import (
	"context"
	"fmt"
	"strings"
	"time"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/ui"
)

func (m *editorApp) todoXCalendar(c ui.C, p *todoXPanel, tasks []todo.Task, blocked bool) {
	counts := make(map[string]int)
	for _, task := range tasks {
		if !task.Archived && task.Due != "" {
			counts[task.Due]++
		}
	}
	todoXMonthGrid(c.Part("month-grid"), p.date, p.calendarDay, counts, blocked, func(month time.Time) {
		p.date, p.calendarDay, p.list = month, "", ui.ListState{}
	}, func(date string) {
		p.calendarDay, p.list = date, ui.ListState{}
	})
	ui.Row(c.Part("calendar-actions")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		if ui.Button(c.Part("today"), uiText("回到今天")).Ghost().Small().Disabled(blocked).Clicked() {
			now := time.Now()
			p.date, p.calendarDay, p.list = now, now.Format(todo.DateLayout), ui.ListState{}
		}
		if p.calendarDay != "" {
			ui.Text(c.Part("selected"), p.calendarDay).Muted().FontSize(12)
		}
	})
}

func todoXMonthGrid(c ui.C, month time.Time, selected string, counts map[string]int, blocked bool, changeMonth func(time.Time), pickDay func(string)) {
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, month.Location())
	offset := (int(first.Weekday()) + 6) % 7
	ui.Row(c.Part("month")).FillWidth().Gap(3).Items(ui.Center).Children(func() {
		for step := -1; step <= 1; step++ {
			if step == 0 {
				ui.Row(c.Part("caption")).Grow(1).Center().Children(func() {
					ui.Text(c, first.Format(uiText("2006 年 01 月"))).Bold().FontSize(13)
				})
				continue
			}
			icon, label := chevronLeftIcon, "上个月"
			if step > 0 {
				icon, label = chevronRightIcon, "下个月"
			}
			if ui.Button(c.KeyInt(step), uiText(label)).Icon(icon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
				c.After(func() { changeMonth(first.AddDate(0, step, 0)) })
			}
		}
	})
	days := first.AddDate(0, 1, -1).Day()
	today := time.Now().Format(todo.DateLayout)
	ui.Column(c.Part("grid")).FillWidth().Gap(2).Children(func() {
		ui.Row(c.Part("weekday")).FillWidth().Gap(2).Children(func() {
			for index, label := range []string{"一", "二", "三", "四", "五", "六", "日"} {
				ui.Row(c.KeyInt(index)).Grow(1).Basis(0).Center().Children(func() {
					ui.Text(c, uiText(label)).FontSize(11).Muted()
				})
			}
		})
		for row := range (offset + days + 6) / 7 {
			ui.Row(c.KeyInt(row)).FillWidth().Gap(2).Children(func() {
				for column := range 7 {
					day := row*7 + column - offset + 1
					if day < 1 || day > days {
						ui.Slot(c.KeyInt(column)).Grow(1).Basis(0)
						continue
					}
					date := first.AddDate(0, 0, day-1).Format(todo.DateLayout)
					label := fmt.Sprint(day)
					if counts[date] > 0 {
						label += " ·"
					}
					button := ui.Button(c.KeyInt(column), label).Grow(1).Basis(0).MinWidth(0).PadX(0).
						Height(27).FontSize(12).Ghost().Disabled(blocked)
					if date == selected {
						button.Secondary()
					} else if date == today {
						button.Outline()
					}
					if button.Clicked() {
						c.After(func() { pickDay(date) })
					}
				}
			})
		}
	})
}

type todoXProjectForm struct {
	id                  int64
	name, notes, phases ui.Field
	phase               *todoXPhaseForm
	events              []todo.ProjectEvent
	moreEvents          bool
}

type todoXPhaseForm struct {
	value                                    todo.ProjectPhase
	name, waiting, start, end, deadline, log ui.Field
}

func (m *editorApp) todoXProjects(c ui.C, p *todoXPanel, data *todoXSnapshot, blocked bool) {
	if ui.Button(c.Part("create"), uiText("新建项目")).Icon(plusIcon).Ghost().Height(30).Disabled(blocked).Clicked() {
		p.project = &todoXProjectForm{}
	}
	if len(data.projects) == 0 {
		ui.Text(c, uiText("暂无项目")).Muted().FontSize(12).PadY(8)
		return
	}
	ui.List(c.Part("list"), &p.list, len(data.projects), func(row ui.ListRow) {
		source := data.projects[row.Index]
		label := source.Name
		if phase := source.CurrentPhase(); phase.ID != 0 {
			label += " · " + phase.Name
		}
		if ui.Button(row.C.KeyInt(int(source.ID)), label).FillWidth().Justify(ui.Start).Ellipsis().Ghost().
			Height(32).Disabled(blocked).Clicked() {
			row.C.After(func() {
				f := &todoXProjectForm{id: source.ID}
				f.name.SetText(source.Name)
				f.notes.SetText(source.Notes)
				p.project = f
				m.todoXLoadProjectEvents(f, 0)
			})
		}
	}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
}

func (m *editorApp) todoXProjectDetails(c ui.C, p *todoXPanel, data *todoXSnapshot, blocked bool) {
	f := p.project
	var project todo.Project
	for _, candidate := range data.projects {
		if candidate.ID == f.id {
			project = candidate
			break
		}
	}
	if f.phase != nil {
		m.todoXPhaseDetails(c, p, f, blocked)
		return
	}
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		if ui.Button(c, uiText("返回项目")).Icon(chevronLeftIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
			p.project = nil
		}
		ui.Text(c, uiText("项目详情")).Bold().Grow(1)
		if ui.Button(c, uiText("保存项目")).Height(30).Disabled(blocked || strings.TrimSpace(f.name.Text()) == "").Clicked() {
			c.After(func() {
				project.Name, project.Notes = strings.TrimSpace(f.name.Text()), f.notes.Text()
				var names []string
				for _, name := range strings.Split(f.phases.Text(), "\n") {
					if name = strings.TrimSpace(name); name != "" {
						names = append(names, name)
					}
				}
				if len(names) == 0 && project.ID == 0 {
					names = []string{uiText("进行中")}
				}
				var id int64
				m.submitTodoX(func(_ context.Context, store *todo.Store) (err error) {
					id, err = store.SaveProject(project, names, time.Now())
					return err
				}, func(err error) {
					if err == nil {
						if project.ID == 0 {
							m.desktop.reactTodoX(tododesktop.BallStarted)
						}
						f.id = id
						f.phases.SetText("")
						m.todoXLoadProjectEvents(f, 0)
					}
				})
			})
		}
	})
	ui.Scroll(c.Part("form")).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() {
		ui.Column(c).FillWidth().PadRight(5).Gap(8).Children(func() {
			ui.TextField(c.Part("name"), &f.name, uiText("项目名称"), uiText("项目名称")).FillWidth().Height(32).Disabled(blocked)
			ui.TextArea(c.Part("notes"), &f.notes, uiText("项目备注"), uiText("项目备注")).FillWidth().Height(56).Disabled(blocked)
			ui.Text(c, uiText("项目阶段")).Bold().FontSize(12)
			for _, phase := range project.Phases {
				label := phase.Name
				if phase.CompletedAt != 0 {
					label = "✓ " + label
				}
				if status := phase.ScheduleStatus(time.Now()); status != "" {
					label += " · " + status
				}
				if ui.Button(c.Key(fmt.Sprintf("phase-%d", phase.ID)), label).Ghost().Justify(ui.Start).FillWidth().Ellipsis().Height(30).Disabled(blocked).Clicked() {
					form := &todoXPhaseForm{value: phase}
					form.name.SetText(phase.Name)
					form.waiting.SetText(phase.WaitingFor)
					form.start.SetText(phase.PlanStart)
					form.end.SetText(phase.PlanEnd)
					form.deadline.SetText(phase.Deadline)
					f.phase = form
				}
			}
			if project.ID == 0 {
				ui.TextArea(c.Part("phases"), &f.phases, uiText("添加阶段"), uiText("添加阶段，每行一个")).FillWidth().Height(56).Disabled(blocked)
				return
			}
			ui.Text(c, uiText("项目任务")).Bold().FontSize(12)
			for _, task := range data.tasks {
				if task.ProjectID != project.ID || task.Archived {
					continue
				}
				label := task.Title
				if task.State == todo.Done {
					label = "✓ " + label
				}
				if ui.Button(c.Key(fmt.Sprintf("task-%d", task.ID)), label).Ghost().FillWidth().Justify(ui.Start).Ellipsis().
					Height(28).Disabled(blocked).Clicked() {
					c.After(func() { m.todoXOpenTask(p, task.ID, todoXTaskContentTab) })
				}
			}
			if ui.Button(c.Part("new-task"), uiText("新建项目任务")).Icon(plusIcon).Ghost().Height(28).Disabled(blocked).Clicked() {
				p.detail = p.newTaskForm()
				p.detail.task.ProjectID = project.ID
			}
			m.todoXProjectEvents(c.Part("events"), f, blocked)
		})
	})
}

func (m *editorApp) todoXPhaseDetails(c ui.C, p *todoXPanel, f *todoXProjectForm, blocked bool) {
	phase := f.phase
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		if ui.Button(c, uiText("返回项目详情")).Icon(chevronLeftIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
			f.phase = nil
		}
		ui.Text(c, uiText("阶段详情")).Bold().Grow(1)
		if ui.Button(c, uiText("保存阶段")).Height(30).Disabled(blocked || strings.TrimSpace(phase.name.Text()) == "").Clicked() {
			c.After(func() {
				value := phase.value
				value.Name, value.WaitingFor = phase.name.Text(), phase.waiting.Text()
				value.PlanStart, value.PlanEnd, value.Deadline = phase.start.Text(), phase.end.Text(), phase.deadline.Text()
				reason := phase.log.Text()
				m.submitTodoX(func(_ context.Context, store *todo.Store) error {
					return store.SaveProjectPhase(value, reason, time.Now())
				}, func(err error) {
					if err == nil {
						f.phase = nil
						m.todoXLoadProjectEvents(f, 0)
					}
				})
			})
		}
	})
	ui.Scroll(c.Part("phase")).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Gap(7).PadRight(5).Children(func() {
			for _, field := range []struct {
				id, title, hint string
				value           *ui.Field
			}{
				{"name", "阶段名称", "阶段名称", &phase.name}, {"waiting", "等待事项", "等待事项", &phase.waiting},
				{"start", "计划开始", "计划开始 · YYYY-MM-DD", &phase.start}, {"end", "计划完成", "计划完成 · YYYY-MM-DD", &phase.end},
				{"deadline", "截止日期", "截止日期 · YYYY-MM-DD", &phase.deadline}, {"log", "调整说明", "调整说明", &phase.log},
			} {
				ui.TextField(c.Part(field.id), field.value, uiText(field.title), uiText(field.hint)).FillWidth().Height(30).Disabled(blocked)
			}
			if ui.Button(c.Part("follow-up"), uiText("添加跟进任务")).Ghost().Disabled(blocked).Clicked() {
				form := &todoXTaskForm{task: todo.Task{ProjectID: f.id, ProjectPhaseID: phase.value.ID, ProjectFollowUp: true}}
				form.title.SetText(uiText("跟进：") + phase.value.Name)
				p.detail = form
			}
			label := "完成阶段"
			if phase.value.CompletedAt != 0 {
				label = "重新打开阶段"
			}
			if ui.Button(c.Part("state"), uiText(label)).Outline().Disabled(blocked).Clicked() {
				c.After(func() {
					value, notes := phase.value, phase.log.Text()
					m.submitTodoX(func(_ context.Context, store *todo.Store) error {
						if value.CompletedAt == 0 {
							return store.CompleteProjectPhase(f.id, value.ID, notes, time.Now())
						}
						return store.ReopenProjectPhase(f.id, value.ID, time.Now())
					}, func(err error) {
						if err == nil {
							f.phase = nil
							m.todoXLoadProjectEvents(f, 0)
						}
					})
				})
			}
		})
	})
}

func (m *editorApp) todoXLoadProjectEvents(f *todoXProjectForm, before int64) {
	id := f.id
	var events []todo.ProjectEvent
	var more bool
	m.submitTodoX(func(_ context.Context, store *todo.Store) (err error) {
		events, more, err = store.ProjectEvents(id, before)
		return err
	}, func(err error) {
		if err == nil {
			if before == 0 {
				f.events = events
			} else {
				f.events = append(f.events, events...)
			}
			f.moreEvents = more
		}
	})
}

func (m *editorApp) todoXProjectEvents(c ui.C, f *todoXProjectForm, blocked bool) {
	if len(f.events) == 0 {
		return
	}
	ui.Text(c, uiText("项目记录")).Bold().FontSize(12)
	for _, event := range f.events {
		ui.Column(c.Key(fmt.Sprintf("event-%d", event.ID))).FillWidth().Gap(1).Children(func() {
			ui.Wrap(c, event.Title).FillWidth().FontSize(12)
			ui.Wrap(c, strings.TrimSpace(time.Unix(event.At, 0).Format(todo.TimestampLayout)+"  "+event.Notes)).FillWidth().Muted().FontSize(11)
		})
	}
	if f.moreEvents && ui.Button(c, uiText("加载更多")).Ghost().Height(30).Disabled(blocked).Clicked() {
		last := f.events[len(f.events)-1].ID
		c.After(func() { m.todoXLoadProjectEvents(f, last) })
	}
}
