package editor

import (
	_ "embed"
	"sync"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	todoXBuiltInLabel  = "TodoX（内置版）"
	todoxGitHubRelease = "https://github.com/Yuands9/todox/releases/latest"
	todoxCNBRelease    = "https://cnb.cool/yuands9/todox/-/releases"
)

//go:embed assets/todox-dark.png
var darkTodoXIconPNG []byte

//go:embed assets/todox-light.png
var lightTodoXIconPNG []byte

var darkTodoXLogo = sync.OnceValue(func() gfx.Bitmap { return applicationIconBitmap(loadApplicationIcon(darkTodoXIconPNG)) })
var lightTodoXLogo = sync.OnceValue(func() gfx.Bitmap { return applicationIconBitmap(loadApplicationIcon(lightTodoXIconPNG)) })

func todoXLogo(light bool) gfx.Bitmap {
	if light {
		return lightTodoXLogo()
	}
	return darkTodoXLogo()
}

func (m *editorApp) todoXSettings(c ui.C) {
	m.embeddedTodoXSettings(c.Part("embedded"))
	ui.Row(c.Part("standalone")).FillWidth().PadX(14).PadY(10).Gap(12).Items(ui.Center).
		Radius(12).Border(1, m.theme.Border).Background(m.theme.Background).Children(func() {
		ui.Image(c.Part("logo"), todoXLogo(m.light)).Size(38, 38).Shrink(0)
		ui.Column(c.Part("name")).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, uiText("TodoX（独立版）")).FontSize(14).Bold()
		})
		ui.Row(c.Part("actions")).Gap(6).Shrink(0).Items(ui.Center).Children(func() {
			if ui.Button(c.Part("open"), uiText("打开独立版")).Height(30).Disabled(m.todoX.request != nil).Clicked() {
				c.After(func() { m.openTodoX("") })
			}
			m.todoXDownloadButton(c.Part("download"), &m.todoX.settingsDownloadMenu)
		})
	})
}

func (m *editorApp) embeddedTodoXSettings(c ui.C) {
	draft := &m.appSettings.draft
	ui.Column(c).FillWidth().PadX(14).PadY(10).Gap(8).
		Radius(12).Border(1, m.theme.Border).Background(m.theme.Background).Children(func() {
		ui.Row(c.Part("overview")).FillWidth().Gap(12).Items(ui.Center).Children(func() {
			ui.Image(c.Part("logo"), todoXLogo(m.light)).Size(38, 38).Shrink(0)
			ui.Text(c, uiText(todoXBuiltInLabel)).FontSize(14).Bold().Grow(1).MinWidth(0)
			if draft.TodoXEnabled && ui.Button(c.Part("open"), uiText("打开待办")).Ghost().Height(30).Clicked() {
				c.After(func() {
					m.closeSettings()
					m.openTodoXPanel()
				})
			}
			control := ui.Switch(c.Part("enabled"), &draft.TodoXEnabled, "").Label(uiText("启用内置 TodoX")).Shrink(0)
			if control.Tooltip(uiText("启用内置 TodoX")).Changed() {
				c.After(m.saveApplicationSettings)
			}
		})
		if !draft.TodoXEnabled {
			return
		}
		ui.Slot(c.Part("divider")).FillWidth().Height(1).Background(m.theme.Border)
		ui.Row(c.Part("ball")).FillWidth().Items(ui.Center).Gap(12).Children(func() {
			ui.Text(c.Part("label"), uiText("桌面浮球")).Grow(1).MinWidth(0).FontSize(13)
			if ui.Button(c.Part("ball-settings"), uiText("浮球设置…")).Ghost().Height(30).Clicked() {
				c.After(m.showTodoXBallSettings)
			}
			if ui.Switch(c.Part("visible"), &draft.TodoXFloatingBall, "").Label(uiText("桌面浮球")).Shrink(0).Changed() {
				c.After(m.saveApplicationSettings)
			}
		})
		ui.Row(c.Part("shortcuts")).FillWidth().Items(ui.Center).Gap(12).Children(func() {
			ui.Text(c, uiText("全局待办快捷键")).Grow(1).MinWidth(0).FontSize(13)
			if ui.Button(c.Part("configure"), uiText("设置快捷键…")).Ghost().Height(30).Clicked() {
				c.After(m.showTodoXShortcutSettings)
			}
			if ui.Switch(c.Part("hotkeys"), &draft.TodoXBackground, "").Label(uiText("全局待办快捷键")).Shrink(0).Changed() {
				c.After(m.saveApplicationSettings)
			}
		})
	})
}

func (m *editorApp) showTodoXBallSettings() {
	m.openSettingsLink(settingsTodoXBall, "")
}

type todoXEnablePrompt struct {
	enabled, floatingBall, openPanel bool
	problem                          string
}

func (m *editorApp) todoXSidebarSwitch(c ui.C) {
	draft := &m.appSettings.draft
	visible := draft.Sidebar.ShowTodoX
	if !settingsSwitchRow(c, todoXBuiltInLabel, &visible) {
		return
	}
	if visible && !draft.TodoXEnabled {
		c.After(func() { m.promptTodoXEnable(false) })
		return
	}
	draft.Sidebar.ShowTodoX = visible
	c.After(m.saveApplicationSettings)
}

func (m *editorApp) promptTodoXEnable(openPanel bool) {
	preferences, err := m.applicationPreferences()
	if err != nil {
		m.fail(err)
		return
	}
	m.todoXEnablePrompt = &todoXEnablePrompt{enabled: true, floatingBall: preferences.TodoXFloatingBall, openPanel: openPanel}
	m.invalidator.Invalidate()
}

func (m *editorApp) todoXEnableDialog(c ui.C) {
	prompt := m.todoXEnablePrompt
	if prompt == nil {
		return
	}
	open := true
	ui.ModalWith(c, &open, uiText("启用内置 TodoX？"), ui.ModalSpec{Width: 400}, func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			settingsSwitchRow(c.Part("enabled"), "启用内置 TodoX", &prompt.enabled)
			settingsSwitchRow(c.Part("floating"), "桌面浮球", &prompt.floatingBall)
			if prompt.problem != "" {
				ui.Wrap(c, prompt.problem).FillWidth().FontSize(12).Color(m.theme.Danger)
			}
		})
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			open = false
		}
		if ui.Button(c.Part("enable"), uiText("启用")).Disabled(!prompt.enabled).Clicked() {
			c.After(func() {
				preferences, err := m.applicationPreferences()
				if err != nil {
					prompt.problem = err.Error()
					return
				}
				preferences.TodoXEnabled = true
				preferences.TodoXFloatingBall = prompt.floatingBall
				preferences.Sidebar.ShowTodoX = true
				if !m.persistApplicationSettings(preferences) {
					prompt.problem = m.appSettings.problem
					return
				}
				m.todoXEnablePrompt = nil
				if prompt.openPanel {
					if m.appSettings.open {
						m.closeSettings()
					}
					m.openTodoXPanel()
				}
			})
		}
	})
	if !open {
		m.todoXEnablePrompt = nil
	}
}

func (m *editorApp) todoXDownloadButton(c ui.C, open *bool) {
	button := ui.Button(c.Part("button"), uiText("下载")).Icon(chevronDownIcon).Ghost().Height(30).Disabled(m.todoXDownload.probe != nil)
	if button.Clicked() {
		*open = !*open
	}
	ui.Menu(c, button, open, func(menu *ui.MenuItems) {
		if menu.Item(uiText("GitHub 下载")).Clicked() {
			c.After(m.openTodoXGitHubDownload)
		}
		if menu.Item(uiText("CNB 镜像")).Clicked() {
			c.After(func() { m.openReleasePage(todoxCNBRelease) })
		}
	})
}
