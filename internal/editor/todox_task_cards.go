package editor

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (m *editorApp) todoXTaskCard(c ui.C, p *todoXPanel, task todo.Task, data *todoXSnapshot, showDate, blocked bool) {
	stages := data.stages
	ui.Column(c).FillWidth().Pad(8).Gap(4).Radius(9).Border(1, m.theme.Border).
		Background(m.theme.Card).Children(func() {
		done := task.State == todo.Done
		ui.Row(c.Part("summary")).FillWidth().Gap(3).Items(ui.Center).Children(func() {
			label := uiText("切换完成状态") + " · " + task.Title
			if ui.Checkbox(c.Part("done"), &done, "").Label(label).Disabled(blocked || task.Archived).Changed() {
				state := todo.Pending
				if done {
					state = todo.Done
				}
				action := todoXTaskAction{state: state}
				c.After(func() { action.apply(task, m.desktop, m.submitTodoX) })
			}
			title := ui.Row(c.Part("title")).Grow(1).MinWidth(0).Height(27).Items(ui.Center).PadX(3).Radius(6).
				HitWith(ui.ID(c.Part("open")), task.Title, gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked}).
				Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring)).
				ClippedTooltip(task.Title)
			title.Children(func() {
				text := ui.Text(c, task.Title).Grow(1).MinWidth(0).Ellipsis().Bold().FontSize(13)
				if done {
					text.Muted()
				}
			})
			if title.Clicked() {
				c.After(func() { m.todoXOpenTask(p, task.ID, todoXTaskContentTab) })
			}
			action := nextTodoXTaskAction(task, stages)
			if action.label != "" && ui.Button(c.Part("advance"), uiText(action.label)).
				Ghost().PadX(5).Height(25).FontSize(11).Shrink(0).Disabled(blocked).Clicked() {
				c.After(func() { action.apply(task, m.desktop, m.submitTodoX) })
			}
			m.todoXTaskCardMenu(c.Part("more"), p, task, stages, blocked)
		})
		m.todoXTaskCardMetadata(c.Part("metadata"), p, task, stages, data.category(task.CategoryID), showDate, blocked)
	})
}

var todoXBadgeColors = [...]struct{ lightText, lightFill, darkText, darkFill uint32 }{
	todo.Pending: {0x475569, 0xE8EDF2, 0xD0D8E2, 0x323943},
	todo.Active:  {0x194F88, 0xDCECFB, 0xA9D1FF, 0x19354F},
	todo.Done:    {0x185C39, 0xDCF2E4, 0x9DE4B6, 0x203D30},
	todo.Paused:  {0x774607, 0xFBECCF, 0xF2CD89, 0x483921},
}

func todoXTaskBadge(c ui.C, state todo.State, light bool) {
	if state < 0 || int(state) >= len(todoXBadgeColors) {
		state = todo.Pending
	}
	colors := todoXBadgeColors[state]
	text, fill := colors.darkText, colors.darkFill
	if light {
		text, fill = colors.lightText, colors.lightFill
	}
	ui.Row(c).Shrink(0).Height(16).PadX(5).Center().Radius(8).Background(gfx.RGB24(fill)).Children(func() {
		ui.Text(c.Part("label"), uiText(todoXTaskStateLabel(todo.Task{State: state}))).FontSize(11).LineHeight(14).Color(gfx.RGB24(text))
	})
}

func (m *editorApp) todoXTaskCardMetadata(c ui.C, p *todoXPanel, task todo.Task, stages []todo.Stage, category todo.Category, showDate, blocked bool) {
	dated := showDate && len(task.Due) == len(todo.DateLayout)
	wideDate := dated && p.wide && p.page == "list"
	dateColor := m.theme.MutedForeground
	if dated && task.State != todo.Done && !task.Archived && task.Due < time.Now().Format(todo.DateLayout) {
		dateColor = m.theme.Danger
	}
	ui.Row(c).FillWidth().Gap(4).Items(ui.Center).Children(func() {
		todoXTaskBadge(c.Part("badge"), task.State, m.light)
		status := ""
		if task.Archived {
			status = uiText("已归档")
		}
		if !task.Archived && task.State == todo.Active {
			for _, stage := range stages {
				if stage.ID == task.StageID {
					status = uiText(stage.Name)
					break
				}
			}
		}
		if status != "" {
			ui.Text(c.Part("status"), status).MaxWidth(82).MinWidth(0).Ellipsis().Muted().FontSize(11)
		}
		if task.Urgent && !task.Archived && task.State != todo.Done {
			ui.Icon(c.Part("urgent"), todoXUrgentIcon).Size(13, 13).Color(m.theme.Ring)
		}
		if wideDate {
			ui.Row(c.Part("due")).Height(23).Shrink(0).Gap(4).PadX(5).Items(ui.Center).Radius(6).
				Background(m.theme.Muted).Children(func() {
				ui.Icon(c.Part("calendar"), todoXCalendarIcon).Size(13, 13).Color(dateColor)
				ui.Text(c.Part("date"), task.Due).FontSize(11).Color(dateColor)
			})
		}
		if task.StepCount > 0 {
			progress := fmt.Sprintf("%d/%d", task.DoneStepCount, task.StepCount)
			if ui.Button(c.Part("steps"), progress).Icon(todoXStepsIcon).Secondary().PadX(5).Height(23).
				FontSize(11).Shrink(0).Tooltip(uiText("查看步骤")).Disabled(blocked).Clicked() {
				c.After(func() { m.todoXOpenSteps(p, task.ID) })
			}
		}
		if task.AttachmentCount > 0 {
			if ui.Button(c.Part("attachments"), fmt.Sprint(task.AttachmentCount)).Icon(linkIcon).Secondary().PadX(5).Height(23).
				FontSize(11).Shrink(0).Tooltip(uiText("任务附件")).Disabled(blocked).Clicked() {
				c.After(func() { m.todoXOpenTask(p, task.ID, todoXTaskAttachmentsTab) })
			}
		}
		if category.ID != 0 {
			todoXCategoryDot(c.Part("category-dot"), category.Color)
			ui.Text(c.Part("category"), category.Name).MaxWidth(84).MinWidth(0).Ellipsis().Muted().FontSize(11)
		}
		ui.Text(c.Part("source"), task.Source).Grow(1).MinWidth(0).Ellipsis().Muted().FontSize(11)
		if dated && !wideDate {
			ui.Text(c.Part("date"), task.Due[5:]).Shrink(0).Color(dateColor).FontSize(11)
		}
	})
}

func (m *editorApp) todoXTaskCardMenu(c ui.C, p *todoXPanel, task todo.Task, stages []todo.Stage, blocked bool) {
	button := ui.Button(c.Part("trigger"), uiText("更多任务操作")).Icon(projectActionsIcon).IconOnly().
		Ghost().Size(24, 24).Shrink(0).Disabled(blocked)
	if button.Clicked() {
		p.cardMenu = p.cardMenuID != task.ID || !p.cardMenu
		p.cardMenuID = task.ID
	}
	if p.cardMenuID != task.ID {
		return
	}
	ui.Menu(c, button, &p.cardMenu, func(menu *ui.MenuItems) {
		if menu.Item(uiText("编辑任务")).Clicked() {
			c.After(func() { m.todoXOpenTask(p, task.ID, todoXTaskContentTab) })
		}
		if task.StepCount > 0 && menu.Item(uiText("查看步骤")).Icon(todoXStepsIcon).Clicked() {
			c.After(func() { m.todoXOpenSteps(p, task.ID) })
		}
		if !task.Archived && task.State != todo.Done {
			urgent := "加急"
			if task.Urgent {
				urgent = "取消加急"
			}
			if menu.Item(uiText(urgent)).Icon(todoXUrgentIcon).Clicked() {
				c.After(func() {
					m.submitTodoX(func(_ context.Context, store *todo.Store) error { return store.SetUrgent(task.ID, !task.Urgent) }, nil)
				})
			}
		}
		menu.Separator()
		if previous := previousTodoXTaskAction(task, stages); previous.label != "" && menu.Item(uiText(previous.label)).Clicked() {
			c.After(func() { previous.apply(task, m.desktop, m.submitTodoX) })
		}
		archive := "归档任务"
		if task.Archived {
			archive = "取消归档"
		}
		if menu.Item(uiText(archive)).Clicked() {
			c.After(func() {
				m.submitTodoX(func(_ context.Context, store *todo.Store) error { return store.Archive(task.ID, !task.Archived) }, nil)
			})
		}
	})
}

type todoXStepDialog struct {
	task    todo.Task
	open    bool
	problem string
}

func (m *editorApp) todoXOpenSteps(p *todoXPanel, id int64) {
	var task todo.Task
	m.submitTodoX(func(_ context.Context, store *todo.Store) (err error) {
		task, err = store.Task(id)
		return err
	}, func(err error) {
		if err == nil && m.todoPanel == p {
			p.stepDialog = &todoXStepDialog{task: task, open: true}
		}
	})
}

func (m *editorApp) todoXStepsDialog(c ui.C, p *todoXPanel, blocked bool) {
	dialog := p.stepDialog
	if dialog == nil {
		return
	}
	if ui.ModalWith(c, &dialog.open, uiText("任务步骤"), ui.ModalSpec{Width: 350}, func() {
		ui.Wrap(c.Part("task-title"), dialog.task.Title).FillWidth().Muted()
		if dialog.problem != "" {
			ui.Wrap(c.Part("problem"), uiText(dialog.problem)).FillWidth().Color(m.theme.Danger).FontSize(12)
		}
		height := float32(min(6, max(1, len(dialog.task.Steps)))) * 31
		ui.Scroll(c.Part("steps")).FillWidth().Height(height).Gap(3).Scrollbars().Children(func() {
			for _, step := range dialog.task.Steps {
				done := step.Done
				if ui.Checkbox(c.KeyInt(step.Position), &done, step.Title).FillWidth().Height(28).Ellipsis().
					Disabled(blocked || dialog.task.Archived).Changed() {
					c.After(func() { m.todoXToggleQuickStep(dialog, step, done) })
				}
			}
		})
	}, func() {
		if ui.Button(c.Part("edit"), uiText("编辑步骤")).Ghost().Small().Disabled(blocked).Clicked() {
			c.After(func() { m.todoXOpenTask(p, dialog.task.ID, todoXTaskStepsTab) })
			dialog.open = false
		}
		if ui.Button(c.Part("done"), uiText("完成")).Small().Clicked() {
			dialog.open = false
		}
	}) || !dialog.open {
		p.stepDialog = nil
	}
}

func (m *editorApp) todoXToggleQuickStep(dialog *todoXStepDialog, step todo.Step, done bool) {
	id := dialog.task.ID
	var updated todo.Task
	m.submitTodoX(func(_ context.Context, store *todo.Store) error {
		latest, err := store.Task(id)
		if err != nil {
			return err
		}
		if latest.Archived || !slices.Contains(latest.Steps, step) {
			updated = latest
			return errors.New("任务步骤已更新，请重试。")
		}
		if err := store.SetStepDone(id, step.Position, done); err != nil {
			return err
		}
		updated, err = store.Task(id)
		return err
	}, func(err error) {
		if updated.ID != 0 {
			dialog.task = updated
		}
		dialog.problem = ""
		if err != nil {
			dialog.problem = err.Error()
			return
		}
		m.desktop.syncTodoXStep(id, step.Position, done)
		if done {
			m.desktop.reactTodoX(tododesktop.BallStepCompleted)
		}
	})
}
