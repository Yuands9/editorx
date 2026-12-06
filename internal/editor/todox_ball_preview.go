package editor

import (
	"fmt"
	"slices"
	"time"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	todoXPreviewTitle     = "EditorX · TodoX 待办预览"
	todoXPreviewRowHeight = 44
	todoXPreviewRadius    = 15
)

type todoXBallPreview struct {
	window        *app.Window
	anchor        tododesktop.Anchor
	theme         gfx.Theme
	light         bool
	paint         app.Invalidator
	lastInside    time.Time
	watch         *time.Timer
	list          ui.ListState
	tasks         []todo.Task
	mode          floatingBallHover
	paths         []recentPath
	snapshot      *todoXSnapshot
	width, height int
	scale         float32
	menu          *todoXPreviewMenu
}

func (d *editorDesktop) showFloatingBallPreview(anchor tododesktop.Anchor, mode floatingBallHover) {
	if d.exiting || mode == ballHoverNone {
		return
	}
	if preview := d.todoDesktop.preview; preview != nil {
		preview.lastInside = time.Now()
		return
	}
	preview := &todoXBallPreview{anchor: anchor, mode: mode, lastInside: time.Now()}
	d.todoDesktop.preview = preview
	d.refreshTodoXPreview()
	width, height := todoXPreviewSize(anchor, len(preview.tasks))
	if mode != ballHoverTodo {
		preview.paths = d.floatingBallPreviewPaths(mode)
		width, height = todoXPreviewSize(anchor, len(preview.paths))
		if mode == ballHoverDrop {
			width, height = 114, 30
		} else {
			height += 21
		}
	}
	bounds := todoXPreviewBounds(anchor, todoXPreviewScale(width, anchor.DPI), todoXPreviewScale(height, anchor.DPI), false)
	origin := gfx.Point{X: float32(bounds.Left), Y: float32(bounds.Top)}
	window, err := ui.OpenWindow(d.application, app.Config{
		Title: todoXPreviewTitle, Width: width, Height: height, Origin: &origin,
		WindowMode: app.WindowNotification, Invalidator: &preview.paint,
		OnResize: func(gfx.Size) { tododesktop.RoundCurrentThreadPreview(todoXPreviewTitle, todoXPreviewRadius) },
		OnClosed: func() { d.releaseTodoXPreview(preview) },
	}, ui.PageConfig{
		Theme: &preview.theme, Styles: &editorControlStyles,
		View: func(c ui.C) { d.todoXPreviewView(c, preview) },
	})
	if err != nil {
		d.releaseTodoXPreview(preview)
		d.todoDesktop.problem = err.Error()
		return
	}
	preview.window, preview.width, preview.height = window, width, height
	tododesktop.RoundCurrentThreadPreview(todoXPreviewTitle, todoXPreviewRadius)
	if ball := d.todoDesktop.ball; ball != nil {
		ball.TrackPreview(true)
	}
	d.watchTodoXPreview(preview)
}

func (d *editorDesktop) refreshTodoXPreview() {
	preview := d.todoDesktop.preview
	data := d.todoWorkbench.current
	if preview == nil {
		return
	}
	preview.theme = d.todoXPreviewTheme()
	preview.light, _ = d.todoXBallAppearance()
	if (preview.mode == "" || preview.mode == ballHoverTodo) && data != nil && data != preview.snapshot {
		preview.snapshot = data
		preview.tasks = todoXPreviewTasks(data, time.Now())
		width, height := todoXPreviewSize(preview.anchor, len(preview.tasks))
		if preview.window != nil && (preview.width != width || preview.height != height) {
			d.closeTodoXPreviewMenu(preview)
			preview.width, preview.height = width, height
			scale := max(1, preview.scale)
			bounds := todoXPreviewBounds(preview.anchor, int32(float32(width)*scale+.5), int32(float32(height)*scale+.5), false)
			tododesktop.ResizeCurrentThreadPreview(todoXPreviewTitle, bounds)
			tododesktop.RoundCurrentThreadPreview(todoXPreviewTitle, todoXPreviewRadius)
			preview.lastInside = time.Now()
		}
	}
	preview.paint.Invalidate()
	if menu := preview.menu; menu != nil {
		menu.paint.Invalidate()
	}
}

func (d *editorDesktop) todoXPreviewTheme() gfx.Theme {
	if window := d.todoXWindow(false); window != nil {
		return window.theme
	}
	light, _ := d.todoXBallAppearance()
	if light {
		return lightEditorTheme()
	}
	return editorTheme()
}

func (d *editorDesktop) watchTodoXPreview(preview *todoXBallPreview) {
	preview.watch = time.AfterFunc(80*time.Millisecond, func() {
		d.application.Post(func() {
			if d.todoDesktop.preview != preview {
				return
			}
			now := time.Now()
			ball := d.todoDesktop.ball
			if tododesktop.CursorInCurrentThreadWindow(todoXPreviewTitle) ||
				preview.menu != nil && tododesktop.CursorInCurrentThreadWindow(todoXPreviewMenuTitle) ||
				ball != nil && ball.ContainsCursor() {
				preview.lastInside = now
			} else if now.Sub(preview.lastInside) >= 650*time.Millisecond {
				d.closeTodoXPreview()
				return
			}
			d.watchTodoXPreview(preview)
		})
	})
}

func (d *editorDesktop) releaseTodoXPreview(preview *todoXBallPreview) {
	if d.todoDesktop.preview != preview {
		return
	}
	d.todoDesktop.preview = nil
	d.closeTodoXPreviewMenu(preview)
	if preview.watch != nil {
		preview.watch.Stop()
	}
	if ball := d.todoDesktop.ball; ball != nil {
		ball.TrackPreview(false)
	}
}

func (d *editorDesktop) closeTodoXPreview() {
	if preview := d.todoDesktop.preview; preview != nil {
		d.releaseTodoXPreview(preview)
		if preview.window != nil {
			preview.window.Hide()
			preview.window.Close()
		}
	}
}

func (d *editorDesktop) todoXPreviewView(c ui.C, preview *todoXBallPreview) {
	preview.scale = tododesktop.PreviewCoordinateScale(c.Canvas().PixelScale())
	if preview.mode != "" && preview.mode != ballHoverTodo {
		d.floatingBallPreviewView(c, preview)
		return
	}
	data := preview.snapshot
	blocked := d.exiting || d.todoWorkbench.pending != nil
	ui.Column(c).Fill().Pad(6).Radius(todoXPreviewRadius).Border(1, preview.theme.Border).Background(preview.theme.Card).Children(func() {
		if len(preview.tasks) == 0 {
			ui.Row(c.Part("empty")).FillWidth().Grow(1).Items(ui.Center).PadX(5).Gap(6).Children(func() {
				light, _ := d.todoXBallAppearance()
				ui.Image(c.Part("icon"), todoXLogo(light)).Size(16, 16)
				if !d.preferences.TodoXEnabled {
					ui.Text(c, uiText("TodoX 未启用")).Muted().FontSize(12).Grow(1)
					if ui.Button(c, uiText("启用 TodoX")).Ghost().Height(26).FontSize(11).Clicked() {
						c.After(func() {
							d.closeTodoXPreview()
							if window := d.todoXWindow(true); window != nil && !window.otherInteractionsBlocked() {
								window.promptTodoXEnable(true)
								window.invalidator.Invalidate()
							}
						})
					}
					return
				}
				if data == nil {
					if d.todoWorkbench.problem != nil {
						ui.Text(c, uiText("无法打开待办")).Muted().FontSize(12).Grow(1)
						if ui.Button(c, uiText("重试")).Ghost().Height(26).FontSize(11).Disabled(blocked).Clicked() {
							c.After(func() { d.submitTodoX(nil, nil) })
						}
					} else {
						ui.Text(c, uiText("正在打开待办…")).Muted().FontSize(12)
					}
					return
				}
				ui.Text(c, uiText("没有待办")).Muted().FontSize(12).Grow(1)
				if ui.Button(c, uiText("新建任务")).Icon(plusIcon).Ghost().Height(26).FontSize(11).Disabled(blocked).Clicked() {
					c.After(func() {
						d.closeTodoXPreview()
						d.presentTodoX(true, false)
					})
				}
			})
			return
		}
		ui.List(c.Part("tasks"), &preview.list, len(preview.tasks), func(row ui.ListRow) {
			task := preview.tasks[row.Index]
			row.Element.Height(todoXPreviewRowHeight).PadX(7).Items(ui.Center).Radius(7)
			if preview.menu != nil && preview.menu.taskID == task.ID {
				row.Element.Background(preview.theme.Card.Mix(preview.theme.Selection, .48))
			}
			d.todoXPreviewTaskCard(row.C.KeyInt(int(task.ID)), preview, task, data, row.Index == 0, blocked)
		}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
	})
}

func (d *editorDesktop) floatingBallPreviewPaths(mode floatingBallHover) []recentPath {
	var items []recentPath
	switch mode {
	case ballHoverRecent:
		items = d.floatingBallRecent()
	case ballHoverPinned:
		items = d.loadFloatingBallTools().data.Pinned
	case ballHoverContinue:
		if window := d.todoXWindow(false); window != nil {
			if tab := window.active; tab != nil && tab.doc.path != "" {
				items = append(items, recentPath{Path: tab.doc.path})
			}
			if path := window.activeTextProject(window.active); path != "" {
				items = append(items, recentPath{Path: path, Directory: true})
			}
		}
		if len(items) == 0 {
			items = d.floatingBallRecent()
			items = items[:min(len(items), 1)]
		}
	}
	items = filterFloatingBallPaths(items, "")
	return items[:min(len(items), 5)]
}

func (d *editorDesktop) floatingBallPreviewView(c ui.C, preview *todoXBallPreview) {
	title := floatingBallHoverLabel(preview.mode)
	panel := ui.Column(c).Fill().Pad(6).Radius(todoXPreviewRadius).Border(1, preview.theme.Border).Background(preview.theme.Card)
	panel.Children(func() {
		if preview.mode == ballHoverDrop {
			ui.Text(c.Part("drop"), title).Fill().TextCenter().FontSize(12).Bold()
			return
		}
		ui.Text(c.Part("title"), title).FontSize(12).Bold().PadX(5).Height(21)
		if len(preview.paths) == 0 {
			ui.Text(c.Part("empty"), uiText("没有匹配项")).FontSize(12).Muted().Pad(5)
			return
		}
		ui.List(c.Part("paths"), &preview.list, len(preview.paths), func(row ui.ListRow) {
			item := preview.paths[row.Index]
			row.Element.Height(todoXPreviewRowHeight)
			floatingBallPathButton(row.C.Key(item.Path), item, preview.theme, func() {
				d.closeTodoXPreview()
				d.activate([]string{item.Path})
			})
		}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
	})
}

func (d *editorDesktop) todoXPreviewTaskCard(c ui.C, preview *todoXBallPreview, task todo.Task, data *todoXSnapshot, first, blocked bool) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
		ui.Row(c.Part("title-line")).FillWidth().Height(23).Gap(4).Items(ui.Center).Children(func() {
			if task.Urgent {
				ui.Icon(c.Part("urgent"), todoXUrgentIcon).Size(11, 11).Shrink(0).Color(preview.theme.Danger)
			}
			title := ui.Text(c.Part("title"), task.Title).Basis(0).Grow(1).MinWidth(0).FontSize(13).Ellipsis().
				HitWith(ui.ID(c.Part("open")), task.Title, gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked}).
				ClippedTooltip(task.Title).Hover(ui.Look{}.Color(preview.theme.Ring))
			if title.Clicked() {
				c.After(func() { d.openTodoXPreviewTask(task.ID, todoXTaskContentTab) })
			}
			if task.StepCount > 0 && !task.ProjectFollowUp {
				ui.Text(c.Part("progress"), fmt.Sprintf("%d/%d", task.DoneStepCount, task.StepCount)).FontSize(10).Muted().Shrink(0)
			}
			action := nextTodoXTaskAction(task, data.stages)
			icon := todoXDoneIcon
			switch {
			case action.state == todo.Done:
			case task.State == todo.Pending:
				icon = runTaskIcon
			default:
				icon = chevronRightIcon
			}
			if action.label != "" && ui.Button(c.Part("advance"), uiText(action.label)).Icon(icon).IconOnly().
				Ghost().Size(24, 22).Shrink(0).Tooltip(uiText(action.label)).Disabled(blocked).Clicked() {
				c.After(func() {
					d.closeTodoXPreviewMenu(preview)
					action.apply(task, d, d.submitTodoX)
				})
			}
			more := ui.Button(c.Part("more"), uiText("更多任务操作")).Icon(projectActionsIcon).IconOnly().
				Ghost().Size(24, 22).Shrink(0).Tooltip(uiText("更多任务操作")).Disabled(blocked)
			if preview.menu != nil && preview.menu.taskID == task.ID {
				more.Secondary()
			}
			if more.Clicked() {
				c.After(func() { d.toggleTodoXPreviewMenu(preview, task.ID) })
			}
		})
		ui.Row(c.Part("metadata")).FillWidth().Height(16).Gap(5).Items(ui.Center).Children(func() {
			if len(task.Due) == len(todo.DateLayout) {
				ui.Icon(c, todoXCalendarIcon).Size(10, 10).Shrink(0).Color(preview.theme.MutedForeground)
				ui.Text(c, task.Due[5:]).Muted().FontSize(11).Shrink(0)
			}
			todoXTaskBadge(c.Part("badge"), task.State, preview.light)
			var detail string
			if task.ProjectFollowUp {
				detail = uiText("待跟进")
			} else if task.State == todo.Active {
				if index := slices.IndexFunc(data.stages, func(stage todo.Stage) bool { return stage.ID == task.StageID }); index >= 0 {
					detail = data.stages[index].Name
				}
			}
			if detail != "" {
				ui.Text(c.Part("state"), detail).Basis(0).Grow(1).MinWidth(0).FontSize(11).Muted().Ellipsis()
			}
			if first && data.settings.FocusEnd > time.Now().Unix() {
				ui.Text(c.Part("focus"), todoXFocusLabel(data.settings.FocusEnd, time.Now())).FontSize(10).Color(preview.theme.Ring).Shrink(0)
			}
		})
	})
}

func (d *editorDesktop) openTodoXPreviewTask(id int64, section todoXTaskSection) {
	d.closeTodoXPreview()
	d.presentTodoX(false, false)
	window := d.todoXWindow(false)
	if window == nil || window.todoPanel == nil || window.otherInteractionsBlocked() {
		return
	}
	panel := window.todoPanel
	if panel.detail != nil || panel.project != nil {
		return
	}
	if section == todoXTaskStepsTab {
		window.todoXOpenSteps(panel, id)
		return
	}
	window.todoXOpenTask(panel, id, section)
}

func todoXPreviewTasks(data *todoXSnapshot, now time.Time) []todo.Task {
	var tasks []todo.Task
	for _, task := range data.tasks {
		if !task.Archived && task.State != todo.Done && task.State != todo.Paused && (!task.ProjectFollowUp || task.IsToday(now)) {
			tasks = append(tasks, task)
		}
	}
	slices.SortFunc(tasks, func(a, b todo.Task) int { return compareTodoXTaskOrder(a, b, data.settings.SortByDue) })
	return tasks
}

func todoXPreviewSize(anchor tododesktop.Anchor, count int) (width, height int) {
	const maxRows = 5
	width = 286
	if count <= 1 {
		width = 236
	}
	rows := max(1, min(count, maxRows))
	dpi := anchor.DPI
	if dpi == 0 {
		dpi = 96
	}
	if workHeight := anchor.Work.Bottom - anchor.Work.Top; workHeight > 0 {
		rows = max(1, min(rows, (int(workHeight)*96/int(dpi)-12)/todoXPreviewRowHeight))
	}
	return width, todoXPreviewRowHeight*rows + 12
}

// todoXPreviewBounds places a card below its ball or a menu below its card.
func todoXPreviewBounds(anchor tododesktop.Anchor, width, height int32, menu bool) tododesktop.Rect {
	ball, work := anchor.Bounds, anchor.Work
	gap := todoXPreviewScale(6, anchor.DPI)
	if menu {
		gap = todoXPreviewScale(5, anchor.DPI)
	}
	hasWorkArea := work.Right > work.Left && work.Bottom > work.Top
	if hasWorkArea {
		width = min(width, max(1, work.Right-work.Left-2*gap))
		height = min(height, max(1, work.Bottom-work.Top-2*gap))
	}
	x := ball.Right - width
	if menu {
		x -= todoXPreviewScale(7, anchor.DPI)
	} else if !hasWorkArea || ball.Left+ball.Right < work.Left+work.Right {
		x = ball.Left
	}
	below := tododesktop.Point{X: x, Y: ball.Bottom + gap}
	if !hasWorkArea {
		return tododesktop.Rect{Left: x, Top: below.Y, Right: x + width, Bottom: below.Y + height}
	}
	above := tododesktop.Point{X: x, Y: ball.Top - gap - height}
	right := tododesktop.Point{X: ball.Right + gap, Y: ball.Top}
	left := tododesktop.Point{X: ball.Left - gap - width, Y: ball.Top}
	position := below
	switch {
	case below.Y+height <= work.Bottom-gap:
	case above.Y >= work.Top+gap:
		position = above
	case right.X+width <= work.Right-gap:
		position = right
	case left.X >= work.Left+gap:
		position = left
	}
	x = max(work.Left+gap, min(position.X, work.Right-gap-width))
	y := max(work.Top+gap, min(position.Y, work.Bottom-gap-height))
	return tododesktop.Rect{Left: x, Top: y, Right: x + width, Bottom: y + height}
}

func todoXPreviewScale(value int, dpi int32) int32 {
	if dpi == 0 {
		dpi = 96
	}
	return (int32(value)*dpi + 48) / 96
}
