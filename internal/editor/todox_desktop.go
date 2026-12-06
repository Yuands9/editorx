package editor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

type todoXDesktop struct {
	ball                    *tododesktop.Ball
	ballVisible             bool
	ballMenuOpen            bool
	preview                 *todoXBallPreview
	ballTools               floatingBallTools
	bindings                [2]string
	stop                    [2]func()
	problem                 string
	reminder                todo.Task
	retryTimer, retryBackup time.Time
}

func (d *editorDesktop) todoXWindow(present bool) *editorApp {
	target := d.lastActive
	if target != nil && !target.windowClosed && target.nativeWindow != nil {
		if present {
			target.nativeWindow.Show()
		}
		return target
	}
	for _, window := range d.store.windows {
		if !window.windowClosed && window.nativeWindow != nil {
			if present {
				window.nativeWindow.Show()
			}
			return window
		}
	}
	if window := d.ide; window != nil && !window.windowClosed && window.nativeWindow != nil {
		if present {
			window.nativeWindow.Show()
		}
		return window
	}
	if present {
		return d.presentFromTray()
	}
	return nil
}

func (d *editorDesktop) presentTodoX(capture, toggle bool) {
	if d.exiting || !d.preferences.TodoXEnabled {
		return
	}
	window := d.todoXWindow(true)
	if window == nil {
		return
	}
	if window.otherInteractionsBlocked() {
		return
	}
	if window.appSettings.open {
		window.closeSettings()
	}
	if toggle {
		window.toggleTodoXPanel()
	} else {
		window.openTodoXPanel()
	}
	if p := window.todoPanel; capture && p != nil && p.detail == nil && p.project == nil {
		p.detail = p.newTaskForm()
	}
	window.invalidator.Invalidate()
}

func (m *editorApp) setTodoXDesktopPreferences(background, ball bool) {
	d := m.desktop
	preferences := d.preferences
	preferences.TodoXBackground, preferences.TodoXFloatingBall = background, ball
	if preferences.FloatingBall.Visible != nil {
		preferences.FloatingBall.Visible = &ball
	}
	if !m.persistAllApplicationSettings(preferences) {
		d.todoDesktop.problem = m.appSettings.problem
	}
}

func (d *editorDesktop) todoXBallAppearance() (bool, tododesktop.BallAppearance) {
	ide := d.preferences.effectiveOpenMode() == ideOpenMode
	if window := d.lastActive; window != nil && !window.windowClosed {
		ide = window.ide != nil
	}
	light := editorThemeIsLight(d.preferences.forMode(ide).Theme)
	settings := d.preferences.FloatingBall.applyTo(d.todoWorkbench.current)
	material, eyes := settings.BallAppearanceKeys()
	return light, tododesktop.ParseBallAppearance(material, eyes)
}

func (d *editorDesktop) refreshTodoXBallTheme() {
	if ball := d.todoDesktop.ball; ball != nil {
		light, appearance := d.todoXBallAppearance()
		ball.SetAppearance(light, appearance)
		d.refreshTodoXPreview()
	}
}

func todoXBallDockOptions(settings todo.Settings) tododesktop.DockOptions {
	return tododesktop.DockOptions{Opacity: settings.BallOpacity, AutoHide: settings.BallAutoHide, DisableAnimation: !settings.BallAnimations}
}

func (d *editorDesktop) syncFloatingBall() {
	state := &d.todoDesktop
	data := d.todoWorkbench.current
	options := d.preferences.FloatingBall
	if d.exiting || !d.preferences.TodoXEnabled && !d.preferences.floatingBallEnabled() {
		d.closeTodoXBall()
		return
	}
	if !d.preferences.floatingBallEnabled() || data == nil && options.Visible == nil {
		d.closeTodoXPreview()
		d.closeFloatingBallPanel()
		if state.ballVisible {
			state.ball.Show(false)
			state.ballVisible = false
		}
		return
	}
	if d.application == nil {
		return
	}
	settings := options.applyTo(data)
	light, appearance := d.todoXBallAppearance()
	dock := todoXBallDockOptions(settings)
	if state.ball == nil {
		var placement tododesktop.Placement
		if options.Placement != nil {
			placement = *options.Placement
		} else if data != nil {
			placement = data.placement
		}
		ball, err := tododesktop.NewBall(true, light, appearance, placement, dock, func(action tododesktop.Action, anchor tododesktop.Anchor) {
			d.application.Post(func() { d.handleTodoXBall(action, anchor) })
		}, func(position tododesktop.Placement) {
			d.application.Post(func() {
				if d.exiting {
					return
				}
				preferences := d.preferences
				preferences.FloatingBall.Placement = &position
				if err := preferences.save(d.store.directory); err != nil {
					state.problem = err.Error()
					return
				}
				d.preferences = preferences
			})
		}, func(paths []string) {
			d.application.Post(func() {
				if !d.exiting && state.ballVisible {
					d.closeTodoXPreview()
					d.closeFloatingBallPanel()
					d.activate(paths)
				}
			})
		})
		if err != nil {
			state.problem = err.Error()
			return
		}
		state.ball, state.ballVisible = ball, true
	} else {
		state.ball.SetAppearance(light, appearance)
		state.ball.SetDockOptions(dock)
		if !state.ballVisible {
			state.ball.Show(true)
			state.ballVisible = true
		}
	}
	state.ball.Focus(settings.FocusEnd > time.Now().Unix())
}

func (d *editorDesktop) syncTodoXDesktop() {
	state := &d.todoDesktop
	data := d.todoWorkbench.current
	state.problem = ""
	enabled := d.preferences.TodoXEnabled && !d.exiting
	if !enabled {
		state.reminder = todo.Task{}
		state.retryTimer, state.retryBackup = time.Time{}, time.Time{}
		if d.todoWorkbench.pending != nil {
			// 已提交的操作完成后释放数据，跳过过期的界面和提醒回调。
			d.todoWorkbench.current, d.todoWorkbench.after = nil, nil
		} else {
			d.todoWorkbench.close()
		}
		d.closeTodoXPreview()
	}
	d.syncFloatingBall()
	var active [2]string
	if enabled && data != nil && d.preferences.TodoXBackground {
		active = [2]string{data.settings.Hotkey, data.settings.CaptureHotkey}
	}
	for index, binding := range active {
		if binding == state.bindings[index] {
			continue
		}
		if stop := state.stop[index]; stop != nil {
			stop()
			state.stop[index] = nil
		}
		state.bindings[index] = binding
		if binding == "" {
			continue
		}
		stop, err := registerTodoXShortcut(binding, func() {
			d.application.Post(func() {
				if window := d.lastActive; window != nil && !window.windowClosed {
					edit := window.shortcutEditing()
					if edit.recording() && (window.appSettings.open || edit.focused) {
						if action := edit.todoX; action != todoXShortcutNone {
							window.changeTodoXShortcut(action, binding)
							window.invalidator.Invalidate()
						}
						return
					}
				}
				d.presentTodoX(index == 1, false)
			})
		})
		if err != nil {
			state.problem = fmt.Sprintf("无法注册 TodoX 快捷键 %s", binding)
			continue
		}
		state.stop[index] = stop
	}
}

func (d *editorDesktop) closeTodoXBall() {
	d.closeTodoXPreview()
	d.closeFloatingBallPanel()
	if ball := d.todoDesktop.ball; ball != nil {
		d.todoDesktop.ball, d.todoDesktop.ballVisible = nil, false
		ball.Close()
	}
}

func registerTodoXShortcut(binding string, pressed func()) (func(), error) {
	chord, err := parseTodoXShortcut(binding)
	if err != nil {
		return nil, err
	}
	return app.RegisterGlobalShortcut(chord, pressed)
}

func parseTodoXShortcut(binding string) (app.GlobalShortcut, error) {
	parts := strings.Split(strings.ToUpper(binding), "+")
	chord := app.GlobalShortcut{Key: strings.TrimSpace(parts[len(parts)-1])}
	if chord.Key == "ESC" {
		chord.Key = "ESCAPE"
	}
	for _, modifier := range parts[:len(parts)-1] {
		switch strings.TrimSpace(modifier) {
		case "CTRL":
			chord.Modifiers |= gfx.ModifierControl
		case "CMD":
			if keymap.Primary != gfx.ModifierMeta {
				return app.GlobalShortcut{}, errors.New("TodoX 快捷键格式无效")
			}
			chord.Modifiers |= gfx.ModifierMeta
		case "ALT":
			chord.Modifiers |= gfx.ModifierAlt
		case "SHIFT":
			chord.Modifiers |= gfx.ModifierShift
		default:
			return app.GlobalShortcut{}, errors.New("TodoX 快捷键格式无效")
		}
	}
	if parsed, ok := keymap.Parse(chord.Modifiers, chord.Key); ok && reservedTodoXShortcut(parsed) {
		return app.GlobalShortcut{}, errors.New("此组合键保留给文本编辑")
	}
	return chord, nil
}

func (d *editorDesktop) handleTodoXBall(action tododesktop.Action, anchor tododesktop.Anchor) {
	if d.exiting || d.todoDesktop.ball == nil || !d.todoDesktop.ballVisible && action != tododesktop.ClockChanged {
		return
	}
	switch action {
	case tododesktop.PreviewBall:
		if !d.todoDesktop.ballMenuOpen && d.todoDesktop.ballTools.panel == nil {
			d.showFloatingBallPreview(anchor, d.preferences.FloatingBall.hoverMode())
		}
	case tododesktop.DragBall:
		d.closeTodoXPreview()
	case tododesktop.TogglePanel:
		d.closeTodoXPreview()
		d.toggleFloatingBallPanel()
	case tododesktop.OpenEditor:
		d.closeTodoXPreview()
		d.closeFloatingBallPanel()
		d.activate(nil)
	case tododesktop.FilesOverBall:
		d.closeTodoXPreview()
		d.showFloatingBallPreview(anchor, ballHoverDrop)
	case tododesktop.FilesLeaveBall:
		if preview := d.todoDesktop.preview; preview != nil && preview.mode == ballHoverDrop {
			d.closeTodoXPreview()
		}
	case tododesktop.NewTask:
		d.closeTodoXPreview()
		d.presentTodoX(true, false)
	case tododesktop.BallContextMenu:
		d.showTodoXBallContextMenu(anchor)
	case tododesktop.NewProject:
		d.closeTodoXPreview()
		d.presentTodoX(false, false)
		if window := d.todoXWindow(false); window != nil && !window.otherInteractionsBlocked() {
			window.openTodoXBallProject()
		}
	case tododesktop.OpenWorkbench:
		d.closeTodoXPreview()
		d.presentTodoX(false, false)
	case tododesktop.ToggleFocus:
		if window := d.todoXWindow(false); window != nil {
			window.toggleTodoXFocus()
		}
	case tododesktop.HideBall:
		if window := d.todoXWindow(false); window != nil {
			window.setTodoXDesktopPreferences(d.preferences.TodoXBackground, false)
		}
	case tododesktop.ClockChanged:
		d.tickTodoX(time.Now())
	}
}

func (d *editorDesktop) tickTodoX(now time.Time) {
	service := &d.todoWorkbench
	data := service.current
	if d.exiting || !d.preferences.TodoXEnabled || data == nil || service.pending != nil {
		return
	}
	window := d.todoXWindow(false)
	if window == nil {
		return
	}
	settings := data.settings
	if settings.FocusEnd != 0 {
		window.refreshTodoXWindows()
	}
	if now.Before(d.todoDesktop.retryTimer) {
		return
	}
	if settings.FocusEnd > 0 && settings.FocusEnd <= now.Unix() {
		settings.FocusEnd = 0
		window.submitTodoX(func(_ context.Context, store *todo.Store) error { return store.SaveSettings(settings) }, func(err error) {
			if err != nil {
				d.todoDesktop.retryTimer = now.Add(time.Minute)
				return
			}
			if d.todoDesktop.ball != nil {
				d.todoDesktop.ball.Focus(false)
			}
			if !todoXQuietTime(settings, now) {
				_ = app.SendNotification(app.Notification{Title: "TodoX", Body: uiText("专注时间已到")})
			}
		})
		return
	}
	if task := data.nextReminder; task.ID != 0 && task.ReminderAt <= now.Unix() && !todoXQuietTime(settings, now) {
		window.submitTodoX(func(_ context.Context, store *todo.Store) error { return store.MarkNotified(task.ID, task.ReminderAt) }, func(err error) {
			if err != nil {
				d.todoDesktop.retryTimer = now.Add(time.Minute)
				return
			}
			d.todoDesktop.reminder = task
			if d.todoDesktop.ball != nil {
				d.todoDesktop.ball.React(tododesktop.BallReminder)
			}
			if err := app.SendNotification(app.Notification{Title: uiText("TodoX 待办提醒"), Body: task.Title}); err != nil {
				_ = app.PlaySystemSound(app.SoundInformation)
			}
		})
		return
	}
	if !now.Before(d.todoDesktop.retryBackup) && todoXAutoBackupDue(settings, now) {
		window.submitTodoX(func(ctx context.Context, store *todo.Store) error {
			if err := store.AutomaticBackup(ctx, now, settings.BackupKeep); err != nil {
				return err
			}
			settings.LastBackup = now.Unix()
			return store.SaveSettings(settings)
		}, func(err error) {
			if err != nil {
				d.todoDesktop.retryBackup = now.Add(5 * time.Minute)
			}
		})
	}
}

func todoXQuietTime(settings todo.Settings, now time.Time) bool {
	start, end := settings.QuietStart, settings.QuietEnd
	if start == "" || end == "" || start == end {
		return false
	}
	current := now.Format("15:04")
	if start < end {
		return current >= start && current < end
	}
	return current >= start || current < end
}

func todoXAutoBackupDue(settings todo.Settings, now time.Time) bool {
	days := 0
	switch settings.AutoBackup {
	case "daily":
		days = 1
	case "weekly":
		days = 7
	default:
		return false
	}
	return settings.LastBackup == 0 || !now.Before(time.Unix(settings.LastBackup, 0).In(now.Location()).AddDate(0, 0, days))
}

func (d *editorDesktop) refreshTodoXReminder(data *todoXSnapshot) {
	displayed := &d.todoDesktop.reminder
	if displayed.ID != 0 && displayed.ID == data.checkedReminder.ID && displayed.ReminderAt == data.checkedReminder.ReminderAt {
		*displayed = data.displayedReminder
	}
}

func (m *editorApp) todoXReminderView(c ui.C, p *todoXPanel, blocked bool) {
	if m.desktop == nil {
		return
	}
	state := &m.desktop.todoDesktop
	task := state.reminder
	if state.problem != "" {
		ui.Wrap(c, uiText(state.problem)).FillWidth().Muted().FontSize(12)
	}
	if task.ID == 0 {
		return
	}
	ui.Row(c).FillWidth().Gap(4).Items(ui.Center).Children(func() {
		if ui.Button(c, task.Title).Ghost().Grow(1).MinWidth(0).Ellipsis().Disabled(blocked).Clicked() {
			c.After(func() { m.todoXOpenTask(p, task.ID, todoXTaskContentTab) })
		}
		if ui.Button(c, uiText("稍后提醒")).Ghost().FontSize(12).Disabled(blocked).Clicked() {
			minutes := max(10, min(180, m.todoWorkbench().current.settings.SnoozeMinutes))
			at := time.Now().Add(time.Duration(minutes) * time.Minute).Unix()
			c.After(func() {
				m.submitTodoX(func(_ context.Context, store *todo.Store) error {
					return store.SnoozeReminder(task.ID, task.ReminderAt, at)
				}, func(err error) {
					if err == nil {
						state.reminder = todo.Task{}
					}
				})
			})
		}
		if ui.Button(c, uiText("关闭提醒")).Icon(closeIcon).IconOnly().Ghost().Size(26, 26).Disabled(blocked).Clicked() {
			state.reminder = todo.Task{}
			m.refreshTodoXWindows()
		}
	})
}
