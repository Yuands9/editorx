package editor

import (
	"context"
	"slices"
	"time"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	todoXPreviewMenuTitle                         = "EditorX · TodoX 任务操作"
	todoXPreviewMenuWidth, todoXPreviewMenuHeight = 182, 181
	todoXPreviewMenuRadius                        = 14
)

type todoXPreviewMenu struct {
	taskID        int64
	confirmDelete bool
	window        *app.Window
	paint         app.Invalidator
}

func (d *editorDesktop) toggleTodoXPreviewMenu(preview *todoXBallPreview, taskID int64) {
	if d.todoDesktop.preview != preview {
		return
	}
	sameTask := preview.menu != nil && preview.menu.taskID == taskID
	d.closeTodoXPreviewMenu(preview)
	if sameTask {
		return
	}
	menu := &todoXPreviewMenu{taskID: taskID}
	preview.menu = menu
	preview.lastInside = time.Now()
	anchor := preview.anchor
	if windowBounds, found := tododesktop.CurrentThreadWindowBounds(todoXPreviewTitle); found {
		anchor.Bounds = windowBounds
	}
	scale := max(1, preview.scale)
	anchor.DPI = int32(scale * 96)
	bounds := todoXPreviewBounds(anchor, int32(todoXPreviewMenuWidth*scale+.5), int32(todoXPreviewMenuHeight*scale+.5), true)
	origin := gfx.Point{X: float32(bounds.Left), Y: float32(bounds.Top)}
	window, err := ui.OpenWindow(d.application, app.Config{
		Title: todoXPreviewMenuTitle, Width: todoXPreviewMenuWidth, Height: todoXPreviewMenuHeight, Origin: &origin,
		WindowMode: app.WindowNotification, Invalidator: &menu.paint,
		OnResize: func(gfx.Size) { tododesktop.RoundCurrentThreadPreview(todoXPreviewMenuTitle, todoXPreviewMenuRadius) },
		OnClosed: func() {
			if preview.menu == menu {
				preview.menu = nil
				preview.paint.Invalidate()
			}
		},
	}, ui.PageConfig{
		Theme: &preview.theme, Styles: &editorControlStyles,
		View: func(c ui.C) { d.todoXPreviewMenuView(c, preview, menu) },
	})
	if err != nil {
		d.todoDesktop.problem = err.Error()
		d.closeTodoXPreviewMenu(preview)
		return
	}
	menu.window = window
	tododesktop.RoundCurrentThreadPreview(todoXPreviewMenuTitle, todoXPreviewMenuRadius)
	preview.paint.Invalidate()
}

func (d *editorDesktop) closeTodoXPreviewMenu(preview *todoXBallPreview) {
	if menu := preview.menu; menu != nil {
		preview.menu = nil
		preview.lastInside = time.Now()
		menu.window.Hide()
		menu.window.Close()
		preview.paint.Invalidate()
	}
}

func (d *editorDesktop) todoXPreviewMenuView(c ui.C, preview *todoXBallPreview, menu *todoXPreviewMenu) {
	index := slices.IndexFunc(preview.tasks, func(task todo.Task) bool { return task.ID == menu.taskID })
	if index < 0 {
		c.After(func() { d.closeTodoXPreviewMenu(preview) })
		return
	}
	task := preview.tasks[index]
	busy := d.todoWorkbench.pending != nil || d.exiting
	ui.Column(c).Fill().Pad(7).Gap(2).Radius(todoXPreviewMenuRadius).
		Border(1, preview.theme.Border).Background(preview.theme.Card).Children(func() {
		if menu.confirmDelete {
			ui.Text(c, uiText("删除任务？")).Bold().Pad(4)
			ui.Text(c, task.Title).FillWidth().Ellipsis().FontSize(12).Pad(4)
			ui.Wrap(c, uiText("任务、步骤和附件将永久删除。")).FillWidth().Muted().FontSize(12).Pad(4)
			ui.Slot(c).Grow(1)
			ui.Row(c).FillWidth().Gap(4).Children(func() {
				if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Height(27).Grow(1).Clicked() {
					menu.confirmDelete = false
				}
				if ui.Button(c.Part("delete"), uiText("确认删除")).Destructive().Height(27).Disabled(busy).Clicked() {
					c.After(func() {
						d.closeTodoXPreviewMenu(preview)
						d.submitTodoX(func(_ context.Context, store *todo.Store) error { return store.Delete(task.ID) }, nil)
					})
				}
			})
			return
		}
		urgent, urgentColor := "加急", preview.theme.Foreground
		if task.Urgent {
			urgent, urgentColor = "取消加急", preview.theme.Danger
		}
		for _, item := range []struct {
			label   string
			icon    gfx.Icon
			color   gfx.Color
			enabled bool
			run     func()
		}{
			{"完成", todoXDoneIcon, preview.theme.Foreground, true, func() {
				d.closeTodoXPreviewMenu(preview)
				d.submitTodoX(todoXTaskAction{state: todo.Done}.run(task.ID), nil)
			}},
			{urgent, todoXUrgentIcon, urgentColor, true, func() {
				d.closeTodoXPreviewMenu(preview)
				d.submitTodoX(func(_ context.Context, store *todo.Store) error { return store.SetUrgent(task.ID, !task.Urgent) }, nil)
			}},
			{"查看步骤", todoXStepsIcon, preview.theme.Foreground, task.StepCount != 0, func() { d.openTodoXPreviewTask(task.ID, todoXTaskStepsTab) }},
			{"搁置", todoXPauseIcon, preview.theme.Foreground, true, func() {
				d.closeTodoXPreviewMenu(preview)
				d.submitTodoX(todoXTaskAction{state: todo.Paused}.run(task.ID), nil)
			}},
		} {
			if todoXPreviewMenuRow(c.Key(item.label), preview.theme, item.label, item.icon, item.color, busy || !item.enabled).Clicked() {
				c.After(item.run)
			}
		}
		ui.Row(c.Part("separator")).FillWidth().Height(1).MarginX(4).
			Background(preview.theme.Card.Mix(preview.theme.Border, .8))
		if todoXPreviewMenuRow(c.Part("remove"), preview.theme, "删除", aiDeleteIcon, preview.theme.Danger, busy).Clicked() {
			menu.confirmDelete = true
		}
	})
}

func todoXPreviewMenuRow(c ui.C, theme gfx.Theme, label string, icon gfx.Icon, color gfx.Color, disabled bool) ui.Box {
	label = uiText(label)
	row := ui.Row(c).FillWidth().Height(31).PadX(9).Gap(9).Radius(7).Items(ui.Center).
		HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: disabled})
	if disabled {
		color = theme.MutedForeground
	} else {
		row.Hover(ui.Look{}.Background(theme.Hover)).Focus(ui.Look{}.Background(theme.Hover))
	}
	return row.Children(func() {
		ui.Icon(c, icon).Size(15, 15).Shrink(0).Color(color)
		ui.Text(c, label).Grow(1).MinWidth(0).Ellipsis().FontSize(12).Color(color)
	})
}
