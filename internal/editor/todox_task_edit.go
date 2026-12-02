package editor

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

type todoXTaskSection int

const (
	todoXTaskContentTab todoXTaskSection = iota
	todoXTaskScheduleTab
	todoXTaskStepsTab
	todoXTaskAttachmentsTab
	todoXTaskStatusTab
)

func todoXTaskTabLabel(label string, count int) string {
	if count == 0 {
		return uiText(label)
	}
	return uiText(label) + " " + strconv.Itoa(count)
}

func (m *editorApp) todoXEditTaskTabs(c ui.C, p *todoXPanel, f *todoXTaskForm, data *todoXSnapshot, blocked bool) {
	labels := [...]string{uiText("内容"), uiText("排期"), todoXTaskTabLabel("步骤", len(f.task.Steps)),
		todoXTaskTabLabel("附件", len(f.task.Attachments)), uiText("状态")}
	ui.Flow(c.Part("tabs")).FillWidth().Gap(4).LineGap(4).Children(func() {
		for index, label := range labels {
			section := todoXTaskSection(index)
			button := ui.Button(c.KeyInt(index), label).Ghost().Small().Height(25).PadX(8).Radius(gfx.RadiusFull).Disabled(blocked)
			if section == f.section {
				button.Secondary()
			}
			if button.Clicked() {
				c.After(func() { f.section = section })
			}
		}
	})
	titles := [...]string{"任务内容", "排期与提醒", "任务步骤", "任务附件"}
	section := c.KeyInt(int(f.section))
	ui.Scroll(section.Part("scroll")).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() {
		ui.Column(section).FillWidth().Pad(12).Gap(8).Radius(10).Border(1, m.theme.Border).Children(func() {
			if f.section == todoXTaskStatusTab {
				m.todoXEditTaskStatus(section, p, f, data, blocked)
				return
			}
			ui.Text(section.Part("title"), uiText(titles[f.section])).Bold().FontSize(15)
			switch f.section {
			case todoXTaskContentTab:
				m.todoXTaskContent(section, p, f, data, blocked)
			case todoXTaskScheduleTab:
				m.todoXTaskSchedule(section, f, blocked)
			case todoXTaskStepsTab:
				m.todoXEditTaskSteps(section, f, blocked)
			case todoXTaskAttachmentsTab:
				m.todoXAttachments(section, p, f, blocked)
			}
		})
	})
}

func (m *editorApp) todoXEditTaskContentActions(c ui.C, p *todoXPanel, f *todoXTaskForm, blocked bool) {
	ui.Flow(c).FillWidth().Gap(4).LineGap(4).Children(func() {
		if ui.Button(c.Part("paste"), uiText("粘贴文字或截图")+" · "+(keymap.Chord{Modifiers: keymap.Primary, Char: 'v'}).Label()).Ghost().Small().PadX(6).Disabled(blocked).Clicked() {
			c.After(func() {
				if m.todoXPaste(p, f, false) {
					if f.problem == "" {
						f.section = todoXTaskAttachmentsTab
					}
					return
				}
				text, err := app.ClipboardText()
				text = strings.TrimSpace(text)
				if err != nil || text == "" {
					f.problem = "剪贴板中没有可用的文字、截图或文件"
					return
				}
				f.problem = ""
				if notes := f.notes.Text(); notes != "" {
					text = notes + "\n\n" + text
				}
				f.notes.SetText(text)
			})
		}
		input := strings.TrimSpace(f.title.Text() + "\n" + f.notes.Text())
		if ui.Button(c.Part("organize"), uiText("AI 智能整理")).Icon(aiIcon).Secondary().Small().PadX(8).
			Disabled(blocked || p.ai != nil || input == "").Clicked() {
			c.After(func() { m.startTodoXOrganization(p, f, input, nil) })
		}
	})
}

func (m *editorApp) todoXEditTaskSteps(c ui.C, f *todoXTaskForm, blocked bool) {
	for index := range f.task.Steps {
		step := &f.task.Steps[index]
		row := c.KeyInt(index)
		ui.Row(row).FillWidth().Items(ui.Center).Gap(4).Children(func() {
			ui.Checkbox(row.Part("done"), &step.Done, uiText("完成步骤")).Small().Disabled(blocked)
			title := ui.TextField(row.Part("name"), &step.Title, uiText("步骤名称"), uiText("步骤内容")).
				Grow(1).MinWidth(0).Height(29).Disabled(blocked)
			if f.focusNewStep && index == len(f.task.Steps)-1 {
				title.AutoFocus()
				f.focusNewStep = false
			}
			if ui.Button(row.Part("remove"), uiText("移除")).Ghost().Small().PadX(6).Disabled(blocked).Clicked() {
				c.After(func() { f.task.Steps = slices.Delete(f.task.Steps, index, index+1) })
			}
		})
	}
	if ui.Button(c.Part("add-step"), uiText("添加步骤")).Ghost().Small().PadX(8).Disabled(blocked).Clicked() {
		c.After(func() {
			f.task.Steps = append(f.task.Steps, todo.Step{Position: -1})
			f.focusNewStep = true
		})
	}
}

func (m *editorApp) todoXEditTaskStatus(c ui.C, p *todoXPanel, f *todoXTaskForm, data *todoXSnapshot, blocked bool) {
	task := f.original
	status := todoXTaskStateLabel(task)
	archiveLabel := "归档任务"
	if task.Archived {
		archiveLabel = "取消归档"
	}
	ui.Text(c.Part("status-title"), uiText(status)).Bold().FontSize(15)
	ui.Flow(c.Part("status-actions")).FillWidth().Gap(6).LineGap(4).Children(func() {
		action := func(label string, run func(context.Context, *todo.Store) error) {
			if ui.Button(c.Key(label), uiText(label)).Ghost().Small().PadX(8).Disabled(blocked).Clicked() {
				c.After(func() { m.todoXChangeTaskStatus(p, f, run) })
			}
		}
		if !task.Archived && task.State != todo.Done {
			if !task.ProjectFollowUp && (task.State == todo.Pending || task.State == todo.Paused) {
				start := nextTodoXTaskAction(task, data.stages)
				if start.state != todo.Active {
					start = todoXTaskAction{label: "开始任务", state: todo.Active}
				}
				action(start.label, start.run(task.ID))
			}
			label := "完成任务"
			if task.ProjectFollowUp {
				label = "完成跟进"
			}
			action(label, todoXTaskAction{state: todo.Done}.run(task.ID))
		}
		if previous := previousTodoXTaskAction(task, data.stages); previous.label != "" {
			action(previous.label, previous.run(task.ID))
		}
		if !task.Archived && task.State != todo.Done {
			if task.State != todo.Paused {
				action("搁置任务", todoXTaskAction{state: todo.Paused}.run(task.ID))
			}
			if task.ReminderAt != 0 {
				action("稍后提醒", func(_ context.Context, store *todo.Store) error {
					minutes := max(10, min(180, data.settings.SnoozeMinutes))
					return store.SetReminder(task.ID, time.Now().Add(time.Duration(minutes)*time.Minute).Unix())
				})
			}
		}
		action(archiveLabel, func(_ context.Context, store *todo.Store) error { return store.Archive(task.ID, !task.Archived) })
		deleteLabel := uiText("删除任务…")
		remove := ui.Row(c.Part("delete")).Height(23).Center().PadX(8).Radius(6).
			HitWith(ui.ID(c.Part("delete-action")), deleteLabel, gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked}).
			Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring))
		remove.Children(func() { ui.Text(c, deleteLabel).FontSize(13).Color(m.theme.Danger) })
		if remove.Clicked() {
			c.After(func() { f.confirmDelete = true })
		}
	})
}

func (m *editorApp) todoXChangeTaskStatus(p *todoXPanel, f *todoXTaskForm, run func(context.Context, *todo.Store) error) {
	original := f.original
	var updated todo.Task
	m.submitTodoX(func(ctx context.Context, store *todo.Store) error {
		latest, err := store.Task(original.ID)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(latest, original) {
			return errors.New("任务已更新，请返回列表后重新编辑。")
		}
		if err := run(ctx, store); err != nil {
			return err
		}
		updated, err = store.Task(original.ID)
		return err
	}, func(err error) {
		if err != nil || p.detail != f {
			return
		}
		if updated.ReminderAt != original.ReminderAt {
			if !f.reminderEdited {
				value := ""
				if updated.ReminderAt != 0 {
					value = time.Unix(updated.ReminderAt, 0).Format(todo.TimestampLayout)
				}
				f.reminder.SetText(value)
			}
			if m.desktop != nil && m.desktop.todoDesktop.reminder.ID == original.ID {
				m.desktop.todoDesktop.reminder = todo.Task{}
			}
		}
		m.desktop.reactTodoX(todoXTaskSaveReaction(original, updated))
		f.task.State, f.task.StageID, f.task.Archived = updated.State, updated.StageID, updated.Archived
		f.original = updated
	})
}
