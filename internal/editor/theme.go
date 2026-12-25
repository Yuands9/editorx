package editor

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var themeOptions = []struct{ id, label string }{
	{themeDark, "深色"},
	{themeLight, "浅色"},
	{themeSystem, "跟随系统"},
}

type workbenchThemePreset struct {
	id, label, legacyTone string
	dark, light           workbenchPaletteColors
}

type workbenchPaletteColors struct {
	background, card, raised, border uint32
	ink, mutedInk, accent, selection uint32
}

var workbenchThemePresets = [...]workbenchThemePreset{
	{
		id: "midnight-blue", label: "星夜蓝", legacyTone: themeDark,
		dark:  workbenchPaletteColors{background: 0x171e2b, card: 0x202a3a, raised: 0x2b3a53, border: 0x394a63, ink: 0xe1e9f5, mutedInk: 0xa4b5cf, accent: 0x92baff, selection: 0x35517b},
		light: workbenchPaletteColors{background: 0xf4f8fe, card: 0xe8f0fc, raised: 0xdbe8fc, border: 0xc3d3ea, ink: 0x233554, mutedInk: 0x4e6281, accent: 0x315b9d, selection: 0xc8dbf7},
	},
	{
		id: "pine-green", label: "松林绿", legacyTone: themeDark,
		dark:  workbenchPaletteColors{background: 0x171f1c, card: 0x222d27, raised: 0x2e3c33, border: 0x415648, ink: 0xe0eae3, mutedInk: 0xa9bdaf, accent: 0x97d9aa, selection: 0x355844},
		light: workbenchPaletteColors{background: 0xf3faf5, card: 0xe7f2ea, raised: 0xdaebdd, border: 0xb8d2bf, ink: 0x243b2d, mutedInk: 0x496452, accent: 0x276946, selection: 0xc8e8d0},
	},
	{
		id: "warm-paper", label: "暖砂白", legacyTone: themeLight,
		dark:  workbenchPaletteColors{background: 0x221d19, card: 0x2b241e, raised: 0x3a2e25, border: 0x544236, ink: 0xefe1d2, mutedInk: 0xc2a891, accent: 0xf0af88, selection: 0x594132},
		light: workbenchPaletteColors{background: 0xfcf8ef, card: 0xf6edde, raised: 0xeee2cf, border: 0xd7c8b2, ink: 0x382e26, mutedInk: 0x695b4f, accent: 0x8d492d, selection: 0xf0d6b1},
	},
	{
		id: "lavender-mist", label: "薄雾紫", legacyTone: themeLight,
		dark:  workbenchPaletteColors{background: 0x211b2a, card: 0x2b2335, raised: 0x392d47, border: 0x534162, ink: 0xf0e5fc, mutedInk: 0xbeadce, accent: 0xc4a8ef, selection: 0x4a3861},
		light: workbenchPaletteColors{background: 0xfbf8fe, card: 0xf2edf8, raised: 0xe9e0f3, border: 0xd2c5e2, ink: 0x32283e, mutedInk: 0x64576f, accent: 0x684398, selection: 0xe4d2f6},
	},
}

var workbenchPaletteIDs = func() []string {
	ids := make([]string, 1, 1+len(workbenchThemePresets))
	for _, preset := range workbenchThemePresets {
		ids = append(ids, preset.id)
	}
	return ids
}()

func findWorkbenchPalette(id string) *workbenchThemePreset {
	for i := range workbenchThemePresets {
		if workbenchThemePresets[i].id == id {
			return &workbenchThemePresets[i]
		}
	}
	return nil
}

func workbenchPaletteLabel(id string) string {
	if preset := findWorkbenchPalette(id); preset != nil {
		return uiText(preset.label)
	}
	return uiText("默认主题")
}

func applyWorkbenchPalette(theme gfx.Theme, id string, light bool) gfx.Theme {
	preset := findWorkbenchPalette(id)
	if preset == nil {
		return theme
	}
	colors := preset.dark
	if light {
		colors = preset.light
	}
	rgb := func(hex uint32) gfx.Color {
		return gfx.RGB(uint8(hex>>16), uint8(hex>>8), uint8(hex))
	}
	theme.Background, theme.Card, theme.CardElevated = rgb(colors.background), rgb(colors.card), rgb(colors.raised)
	theme.Foreground, theme.MutedForeground = rgb(colors.ink), rgb(colors.mutedInk)
	theme.CardForeground, theme.PopoverForeground = theme.Foreground, theme.Foreground
	theme.Border, theme.Ring, theme.Selection = rgb(colors.border), rgb(colors.accent), rgb(colors.selection)
	theme.Popover = theme.Card.Mix(theme.Background, .55).WithAlpha(.97)
	theme.Muted = theme.Card.Mix(theme.CardElevated, .25)
	theme.Hover = theme.Card.Mix(theme.CardElevated, .78)
	theme.Input = theme.Background.WithAlpha(0)
	theme.Accent, theme.AccentForeground = theme.Hover, theme.Foreground
	theme.Secondary, theme.SecondaryForeground = theme.CardElevated, theme.Foreground
	theme.SelectionForeground = theme.Foreground
	theme.Primary, theme.PrimaryForeground = theme.Ring, theme.Background
	return theme
}

var editorControlStyles = ui.Styles{
	Button: func(theme gfx.Theme, variant components.ButtonVariant, state gfx.State) components.ButtonLook {
		look := components.ButtonRecipe(theme, variant, state)
		look.Shadow = gfx.ShadowNone
		if variant == components.ButtonLink {
			look.Foreground, look.Underlined = theme.Ring, true
			if state.Disabled {
				look.Foreground.Alpha *= .5
			}
		}
		return look
	},
	TextEntry: func(theme gfx.Theme, state gfx.State) components.TextEntryLook {
		fill := theme.Muted
		if state.Focused && !state.Disabled {
			fill = theme.Hover
		}
		return components.TextEntryLook{Fill: fill, Radius: theme.Metrics.RadiusControl}
	},
	Select: dropdownRecipe,
	Checkbox: func(theme gfx.Theme, state gfx.State) components.CheckboxLook {
		theme.Input = theme.MutedForeground
		theme.Input.Alpha = .7
		return components.CheckboxRecipe(theme, state)
	},
	Switch: func(theme gfx.Theme, state gfx.State, progress float32) components.SwitchLook {
		theme.Input = theme.MutedForeground
		theme.Primary = theme.Ring
		return components.SwitchRecipe(theme, state, progress)
	},
}

func dropdownRecipe(theme gfx.Theme, state gfx.State, placeholder bool) components.SelectLook {
	fill := theme.Muted.Mix(theme.CardElevated, .35)
	border := theme.Border.Mix(theme.MutedForeground, .24)
	foreground, chevron := theme.Foreground, theme.Foreground
	if placeholder {
		foreground = theme.MutedForeground
	}
	if state.Disabled {
		fill, border = theme.Muted, theme.Border
		foreground, chevron = theme.MutedForeground, theme.MutedForeground.WithAlpha(.6)
	} else {
		if state.Hovered || state.Open {
			fill = theme.Hover
			border = theme.Border.Mix(theme.MutedForeground, .5)
		}
		if state.Focused || state.FocusVisible || state.Open {
			border = theme.Ring
		}
		if state.Invalid {
			border = theme.Danger
		}
	}
	return components.SelectLook{
		Surface:    components.TextEntryLook{Fill: fill, Border: border, BorderWidth: 1, Radius: theme.Metrics.RadiusControl},
		Foreground: foreground, Chevron: chevron,
	}
}

func (m *editorApp) dropdownFrame(box ui.Box, open, disabled bool) ui.Box {
	look := dropdownRecipe(m.theme, gfx.State{Open: open, Disabled: disabled}, false).Surface
	hover := dropdownRecipe(m.theme, gfx.State{Hovered: true, Open: open, Disabled: disabled}, false).Surface
	return box.Background(look.Fill).Border(look.BorderWidth, look.Border).
		Hover(ui.Look{}.Background(hover.Fill).Border(hover.Border)).Focus(ui.Look{}.Border(m.theme.Ring))
}

func dropdownIcon(open bool) gfx.Icon {
	if open {
		return chevronUpIcon
	}
	return chevronDownIcon
}

func dropdownButtonRecipe(open bool) func(gfx.Theme, components.ButtonVariant, gfx.State) components.ButtonLook {
	return func(theme gfx.Theme, _ components.ButtonVariant, state gfx.State) components.ButtonLook {
		state.Open = open
		look := dropdownRecipe(theme, state, false)
		return components.ButtonLook{
			Background: look.Surface.Fill, Border: look.Surface.Border, Radius: look.Surface.Radius,
			Foreground: look.Foreground, Filled: true, Bordered: true,
		}
	}
}

func settingsBackButton(c ui.C, blocked bool) ui.Box {
	return ui.Button(c, uiText("返回上一页")).Icon(settingsBackIcon).Ghost().Height(32).PadX(7).Gap(4).FontSize(12).Shrink(0).Disabled(blocked)
}

func settingsAction(c ui.C, label string) ui.Box {
	return ui.Button(c, label).Secondary().Height(34).PadX(12).Shrink(0)
}

func settingsExternalLink(c ui.C, label string) ui.Box {
	return ui.Button(c, label).Icon(externalLinkIcon).Link().Height(32).Shrink(0)
}

func (m *editorApp) themeButton(c ui.C, blocked bool) {
	if ui.Button(c, m.menuText("切换颜色主题")).Icon(themeIcon).IconOnly().Ghost().Size(32, 34).
		Tooltip(m.menuText("切换主题 · 深色 / 浅色")).TooltipOn(ui.TooltipLeft).Disabled(blocked).Clicked() {
		c.After(m.cycleTheme)
	}
}

func editorTheme() gfx.Theme {
	theme := gfx.DarkTheme()
	theme.Background = gfx.RGB(24, 24, 24)
	theme.Foreground = gfx.RGB(224, 224, 224)
	theme.Card = gfx.RGB(30, 30, 30)
	theme.CardForeground = theme.Foreground
	theme.CardElevated = gfx.RGB(46, 46, 46)
	theme.Popover = gfx.RGBA(38, 38, 38, 0.97)
	theme.PopoverForeground = theme.Foreground
	theme.Muted = gfx.RGB(33, 33, 33)
	theme.MutedForeground = gfx.RGB(165, 165, 165)
	theme.Border = gfx.RGB(52, 52, 52)
	theme.Hover = gfx.RGB(48, 48, 48)
	theme.Input = theme.Background.WithAlpha(0)
	theme.Primary = gfx.RGB(234, 234, 234)
	theme.PrimaryForeground = theme.Card
	theme.Secondary = gfx.RGB(55, 55, 55)
	theme.SecondaryForeground = gfx.RGB(242, 242, 242)
	theme.Selection = gfx.RGB(50, 72, 105)
	theme.SelectionForeground = gfx.RGB(244, 248, 255)
	theme.Accent = theme.Hover
	theme.AccentForeground = theme.Foreground
	theme.Ring = gfx.RGB(151, 182, 230)
	theme.Metrics = theme.Metrics.WithDensity(gfx.DensityCompact)
	theme.Metrics.FontSizeM = 14
	theme.Metrics.FontSizeS = 12
	theme.Metrics.FontSizeL = 23
	theme.Metrics.RadiusControl = 9
	theme.Metrics.RadiusSurface = 16
	// 编辑器控件直接响应状态变化，不等待颜色过渡。
	theme.Transition = gfx.Motion{}
	return theme
}

func lightEditorTheme() gfx.Theme {
	theme := gfx.LightTheme()
	theme.Background = gfx.RGB(252, 252, 252)
	theme.Foreground = gfx.RGB(44, 44, 44)
	theme.Card = gfx.RGB(245, 245, 245)
	theme.CardForeground = theme.Foreground
	theme.CardElevated = gfx.RGB(235, 235, 235)
	theme.Popover = gfx.RGBA(255, 255, 255, 0.97)
	theme.PopoverForeground = theme.Foreground
	theme.Muted = gfx.RGB(241, 241, 241)
	theme.MutedForeground = gfx.RGB(105, 105, 105)
	theme.Border = gfx.RGB(223, 223, 223)
	theme.Hover = gfx.RGB(235, 235, 235)
	theme.Input = theme.Background.WithAlpha(0)
	theme.Primary = gfx.RGB(44, 100, 178)
	theme.PrimaryForeground = gfx.RGB(255, 255, 255)
	theme.Secondary = gfx.RGB(222, 232, 246)
	theme.SecondaryForeground = gfx.RGB(31, 72, 127)
	theme.Selection = gfx.RGB(193, 216, 249)
	theme.SelectionForeground = theme.Foreground
	theme.Accent = theme.Hover
	theme.AccentForeground = theme.Foreground
	theme.Ring = gfx.RGB(45, 99, 172)
	theme.Success = gfx.RGB(30, 112, 68)
	theme.Danger = gfx.RGB(178, 46, 56)
	theme.Metrics = editorTheme().Metrics
	theme.Transition = gfx.Motion{}
	return theme
}

func themeAppearance(theme string) app.Appearance {
	if theme != themeDark && theme != themeLight {
		return app.AppearanceUnknown
	}
	if editorThemeIsLight(theme) {
		return app.AppearanceLight
	}
	return app.AppearanceDark
}

func editorThemeIsLight(theme string) bool {
	if theme == themeSystem {
		return app.SystemAppearance() == app.AppearanceLight
	}
	return theme == themeLight
}

func (m *editorApp) applyThemePreference(theme string) {
	m.setLightMode(editorThemeIsLight(theme))
}

func (d *editorDesktop) refreshSystemTheme() {
	for _, window := range d.store.windows {
		if !window.windowClosed && d.preferences.forMode(window.ide != nil).Theme == themeSystem {
			window.applyThemePreference(themeSystem)
			window.invalidator.Invalidate()
		}
	}
	if d.tray != nil {
		_ = d.syncTray()
	}
	d.refreshTodoXBallTheme()
}

func (m *editorApp) setLightMode(light bool) {
	m.plugins.appearance.baseLight = light
	if !m.plugins.appearance.loaded && m.dataDirectory != "" {
		m.refreshPluginAppearance()
		return
	}
	m.applyPluginWorkbenchTheme(light)
}

func (m *editorApp) setWorkbenchTheme(theme gfx.Theme, light bool) {
	if m.theme == theme && m.light == light {
		return
	}
	variantChanged := m.light != light
	m.light = light
	m.theme = theme
	if variantChanged && m.nativeWindow != nil {
		_ = m.nativeWindow.SetIcon(themedApplicationIcon(light))
	}
	if state := m.historyCompare; state != nil {
		if variantChanged && state.window != nil {
			_ = state.window.SetIcon(themedApplicationIcon(light))
		}
		state.invalidator.Invalidate()
	}
	if state := m.gitLogWindow; state != nil {
		if variantChanged {
			_ = state.window.SetIcon(themedApplicationIcon(light))
		}
		state.invalidator.Invalidate()
	}
	if !variantChanged {
		return
	}
	for _, tab := range m.tabs {
		tab.source.light, tab.result.light, tab.comparison.light = light, light, light
		tab.office.setLightMode(light)
		if tab.preview != nil && tab.preview.view != nil {
			tab.preview.view.Eval(previewThemeJS(light))
		}
	}
	for _, shell := range m.tools.terminals {
		if shell.view != nil {
			shell.view.Eval(previewThemeJS(light))
		}
	}
}

func (m *editorApp) pinButtonRecipe(theme gfx.Theme, variant components.ButtonVariant, state gfx.State) components.ButtonLook {
	if variant == components.ButtonSecondary {
		theme.Secondary = gfx.RGB(30, 58, 95)
		theme.SecondaryForeground = gfx.RGB(104, 169, 255)
		if m.light {
			theme.Secondary = gfx.RGB(222, 232, 246)
			theme.SecondaryForeground = gfx.RGB(35, 99, 196)
		}
	} else {
		theme.Foreground = theme.MutedForeground
	}
	return components.ButtonRecipe(theme, variant, state)
}

func groupedTabButtonRecipe(theme gfx.Theme, variant components.ButtonVariant, state gfx.State) components.ButtonLook {
	if variant == components.ButtonSecondary {
		theme.Foreground = theme.Ring
	} else if !state.Hovered && !state.FocusVisible {
		theme.Foreground = theme.MutedForeground
	}
	look := components.ButtonRecipe(theme, components.ButtonGhost, state)
	look.Filled = false
	return look
}

func (m *editorApp) diskWarningColors() (ink, surface gfx.Color) {
	if m.light {
		return gfx.RGB(129, 65, 0), gfx.RGB(255, 244, 216)
	}
	return gfx.RGB(255, 205, 112), gfx.RGB(51, 40, 24)
}
