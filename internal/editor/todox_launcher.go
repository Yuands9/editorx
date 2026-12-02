package editor

import (
	"context"
	"errors"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type todoXLauncher struct {
	open, settingsDownloadMenu, dialogDownloadMenu bool
	selected, problem                              string
	request                                        *ui.EffectState[bool, int]
}

func (m *editorApp) openTodoX(path string) {
	state := &m.todoX
	if state.request != nil {
		return
	}
	preferences, _ := m.allApplicationPreferences()
	state.problem = ""
	state.request = ui.NewEffect[bool, int](func(ctx context.Context) (bool, error) {
		if path != "" && !isTodoXExecutable(path) {
			return false, errors.New(uiText(todoXSelectionError))
		}
		return launchOrActivateTodoX(ctx, path, preferences.TodoXExecutable)
	})
	state.selected = path
	m.invalidator.Invalidate()
}

func (m *editorApp) todoXRailButton(c ui.C, blocked bool) {
	button := ui.Row(c).Size(32, 34).Center().Radius(10).
		HitWith(ui.ID(c), "TodoX", gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked || m.todoX.request != nil}).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover)).Tooltip("TodoX")
	if m.todoPanel != nil {
		button.Background(m.theme.Hover)
	}
	button.Children(func() { ui.Image(c.Part("logo"), todoXLogo(m.light)).Size(20, 20) })
	if button.Clicked() {
		c.After(func() {
			if !m.todoXEnabled {
				m.promptTodoXEnable(true)
				return
			}
			if m.appSettings.open {
				m.closeSettings()
			}
			m.toggleTodoXPanel()
		})
	}
}

func (m *editorApp) todoXLaunchDialog(c ui.C) {
	state := &m.todoX
	if state.request != nil {
		ui.Effect(c.Part("launch"), state.request, 0)
		if opened, err, ready := state.request.Take(); ready {
			state.request = nil
			state.open = !opened || err != nil
			if err != nil {
				state.problem = err.Error()
			} else if opened && state.selected != "" {
				preferences, readErr := m.allApplicationPreferences()
				if readErr == nil && preferences.TodoXExecutable != state.selected {
					preferences.TodoXExecutable = state.selected
					readErr = preferences.save(m.dataDirectory)
					if readErr == nil && m.desktop != nil {
						m.desktop.preferences = preferences
					}
				}
				if readErr != nil {
					m.status = uiText("无法记住 TodoX 的位置。")
				}
			}
			state.selected = ""
		}
	}
	if !state.open {
		return
	}
	ui.ModalWith(c, &state.open, uiText("TodoX（独立版）"), ui.ModalSpec{Width: 485}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Wrap(c, uiText(todoXSelectionHint)).FillWidth()
			if state.problem != "" {
				ui.Wrap(c, state.problem).FillWidth().Muted()
			}
		})
	}, func() {
		m.todoXDownloadButton(c.Part("download"), &state.dialogDownloadMenu)
		if ui.Button(c.Part("browse"), uiText("选择程序…")).Disabled(state.request != nil).Clicked() {
			c.After(func() {
				paths, err := app.OpenFiles(app.OpenFileOptions{Title: uiText("选择 TodoX 程序"),
					Filters: []app.FileFilter{{Name: "TodoX", Pattern: todoXSelectionFilter}}})
				if err != nil && !errors.Is(err, app.ErrCanceled) {
					state.problem = err.Error()
				}
				if err == nil && len(paths) > 0 {
					m.openTodoX(paths[0])
				}
			})
		}
	})
}
