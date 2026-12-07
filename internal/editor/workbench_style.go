package editor

import (
	"math"
	"runtime"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	frostedWorkbench  = "frosted"
	gridWorkbench     = "grid"
	floatingWorkbench = "floating"
	flushWorkbench    = "borderless"
	classicWorkbench  = "classic"
	usesMacGlass      = runtime.GOOS == "darwin"
)

var workbenchStyles = []string{"", frostedWorkbench, gridWorkbench, floatingWorkbench, flushWorkbench, classicWorkbench}

func workbenchStyleLabel(style string) string {
	switch style {
	case frostedWorkbench:
		return uiText("磨砂玻璃")
	case gridWorkbench:
		return uiText("高对比网格")
	case floatingWorkbench:
		return uiText("悬浮面板")
	case flushWorkbench:
		return uiText("极简无边框")
	case classicWorkbench:
		return uiText("经典方角")
	default:
		return uiText("默认布局")
	}
}

func normalizeWorkbenchStyle(style string) string {
	switch style {
	case frostedWorkbench, gridWorkbench, floatingWorkbench, flushWorkbench, classicWorkbench:
		return style
	default:
		return ""
	}
}

var workbenchAccents = [...]string{"#3578E5", "#228B72", "#8056CC", "#C16B28", "#D34B71"}

func workbenchAccentLabel(accent string) string {
	switch accent {
	case "#3578E5":
		return uiText("钴蓝")
	case "#228B72":
		return uiText("青绿")
	case "#8056CC":
		return uiText("鸢尾紫")
	case "#C16B28":
		return uiText("琥珀")
	case "#D34B71":
		return uiText("玫红")
	default:
		return accent
	}
}

func normalizeWorkbenchAccent(value string) string {
	value = strings.TrimPrefix(strings.TrimSpace(value), "#")
	if len(value) != 6 {
		return ""
	}
	for _, digit := range value {
		if !strings.ContainsRune("0123456789abcdefABCDEF", digit) {
			return ""
		}
	}
	return "#" + strings.ToUpper(value)
}

func workbenchAccentColor(accent string) gfx.Color {
	value, _ := strconv.ParseUint(strings.TrimPrefix(accent, "#"), 16, 24)
	return gfx.RGB(uint8(value>>16), uint8(value>>8), uint8(value))
}

func styledWorkbenchTheme(style, palette, accent string, light bool) gfx.Theme {
	theme := editorTheme()
	if light {
		theme = lightEditorTheme()
	}
	if style != "" {
		// Give each layout neutral surfaces when no palette is selected.
		paper, shell, raised := uint8(27), uint8(34), uint8(47)
		ink, muted, line := uint8(228), uint8(169), uint8(65)
		if light {
			paper, shell, raised = 253, 245, 232
			ink, muted, line = 32, 96, 211
		}
		switch style {
		case frostedWorkbench:
			theme.Metrics.RadiusControl, theme.Metrics.RadiusSurface = 10, 18
		case gridWorkbench:
			theme.Metrics.RadiusControl, theme.Metrics.RadiusSurface = 0, 0
			if light {
				paper, shell, raised, ink, line = 255, 248, 233, 16, 105
			} else {
				paper, shell, raised, ink, line = 17, 22, 36, 249, 135
			}
		case floatingWorkbench:
			theme.Metrics.RadiusControl, theme.Metrics.RadiusSurface = 12, 22
			if light {
				shell, raised, line = 233, 246, 222
			} else {
				shell, raised, line = 18, 41, 57
			}
		case flushWorkbench:
			theme.Metrics.RadiusControl, theme.Metrics.RadiusSurface = 4, 0
			shell = paper
		case classicWorkbench:
			theme.Metrics.RadiusControl, theme.Metrics.RadiusSurface = 0, 0
			if light {
				paper, shell, raised, line = 255, 230, 245, 145
			} else {
				paper, shell, raised, line = 29, 42, 55, 93
			}
		}
		gray := func(value uint8) gfx.Color { return gfx.RGB(value, value, value) }
		theme.Background, theme.Card, theme.CardElevated = gray(paper), gray(shell), gray(raised)
		theme.Foreground, theme.MutedForeground, theme.Border = gray(ink), gray(muted), gray(line)
		theme.CardForeground, theme.PopoverForeground = theme.Foreground, theme.Foreground
		theme.Popover = theme.CardElevated
		theme.Muted = theme.Background.Mix(theme.CardElevated, .55)
		theme.Hover = theme.Background.Mix(theme.Foreground, .10)
		theme.Input = theme.Background.WithAlpha(0)
		theme.Secondary, theme.SecondaryForeground = theme.CardElevated, theme.Foreground
		theme.Accent, theme.AccentForeground = theme.Hover, theme.Foreground
		theme.Ring = theme.Foreground
		theme.Primary, theme.PrimaryForeground = theme.Foreground, theme.Background
		theme.Selection = theme.Background.Mix(theme.Foreground, .23)
		theme.SelectionForeground = theme.Foreground
	}
	theme = applyWorkbenchPalette(theme, palette, light)
	if palette != "" {
		switch style {
		case flushWorkbench:
			theme.Card = theme.Background
		case gridWorkbench:
			theme.Border = theme.Background.Mix(theme.Foreground, .5)
		}
	}
	if accent != "" {
		color := workbenchAccentColor(accent)
		theme.Primary, theme.PrimaryForeground = color, contrastingWorkbenchInk(color)
		theme.Ring = color
		for range 12 {
			if workbenchContrast(theme.Ring, theme.Background) >= 4.5 && workbenchContrast(theme.Ring, theme.Card) >= 4.5 {
				break
			}
			theme.Ring = theme.Ring.Mix(theme.Foreground, .18)
		}
		theme.Selection = theme.Background.Mix(color, .28)
		theme.SelectionForeground = contrastingWorkbenchInk(theme.Selection)
	}
	return theme
}

func contrastingWorkbenchInk(color gfx.Color) gfx.Color {
	black, white := gfx.RGB(0, 0, 0), gfx.RGB(255, 255, 255)
	if workbenchContrast(color, black) >= workbenchContrast(color, white) {
		return black
	}
	return white
}

func workbenchContrast(a, b gfx.Color) float64 {
	linear := func(channel float32) float64 {
		if channel <= .04045 {
			return float64(channel) / 12.92
		}
		return math.Pow((float64(channel)+.055)/1.055, 2.4)
	}
	luminance := func(color gfx.Color) float64 {
		return .2126*linear(color.Red) + .7152*linear(color.Green) + .0722*linear(color.Blue)
	}
	first, second := luminance(a), luminance(b)
	return (max(first, second) + .05) / (min(first, second) + .05)
}

func (m *editorApp) workbenchBackdrop() app.BackdropStyle {
	if usesMacGlass && m.translucentWindowFrame {
		return app.BackdropStyle{Kind: app.BackdropMacTranslucent, Dark: !m.light}
	}
	if m.workbenchStyle == frostedWorkbench || m.translucentWindowFrame {
		return app.BackdropStyle{Kind: app.BackdropAcrylic, Dark: !m.light}
	}
	return app.BackdropStyle{}
}

func (m *editorApp) nativeGlassActive() bool {
	return m.workbenchStyle == frostedWorkbench && m.backdropActive
}

func (m *editorApp) workbenchWindowBorder() app.Color {
	if m.backdropActive && (m.workbenchStyle == frostedWorkbench || m.translucentWindowFrame) {
		return app.Color{}
	}
	color := m.theme.Card
	return app.Color{Red: float64(color.Red), Green: float64(color.Green), Blue: float64(color.Blue), Alpha: 1}
}

func (m *editorApp) workbenchShell() gfx.Color {
	if m.backdropActive && m.translucentWindowFrame {
		opacity := m.workbenchFrameOpacity()
		if usesMacGlass && !m.light {
			// Keep light labels readable over bright windows in dark mode.
			opacity = .4 + .6*opacity
		}
		return m.theme.Card.WithAlpha(opacity)
	}
	if m.nativeGlassActive() {
		if usesMacGlass {
			return m.theme.Card.WithAlpha(.12)
		}
		return m.theme.Card.WithAlpha(.38)
	}
	return m.theme.Card
}

func (m *editorApp) workbenchFrameOpacity() float32 {
	transparency := m.windowFrameTransparency
	if m.appSettings.open {
		transparency = m.appSettings.draft.WindowFrameTransparency
	}
	opacity := 1 - float32(transparency)/100
	if usesMacGlass {
		opacity *= opacity
	}
	return opacity
}

func (m *editorApp) macGlassStrength() float32 {
	if !usesMacGlass {
		return 0
	}
	if m.backdropActive && m.translucentWindowFrame {
		return 1 - m.workbenchFrameOpacity()
	}
	return 1 - m.workbenchShell().Alpha
}

func (m *editorApp) macGlassTintScale(strength float32) float32 {
	if !m.translucentWindowFrame {
		return 1
	}
	// A 50% slider value gives .75 strength after the shell opacity is squared.
	aboveMidpoint := max(0, (strength-.75)/.25)
	return 1 - .8*aboveMidpoint
}

func (m *editorApp) glassChromeSecondaryColor() gfx.Color {
	if !m.translucentWindowFrame {
		return m.theme.MutedForeground
	}
	return m.theme.MutedForeground.Mix(m.theme.Foreground, m.macGlassStrength())
}

func (m *editorApp) workbenchEdge() gfx.Color {
	if m.workbenchStyle == flushWorkbench {
		return gfx.Color{}
	}
	return m.theme.Border
}

func (m *editorApp) workbenchFrame(box ui.Box, radius float32) ui.Box {
	if m.workbenchStyle != flushWorkbench {
		box.Radius(radius).Border(1, m.theme.Border)
	}
	return box
}

func (m *editorApp) workbenchTabRadius() float32 {
	if m.workbenchStyle == "" {
		return tabStripRadius
	}
	return m.theme.Metrics.RadiusControl
}

func (m *editorApp) workbenchRule(c ui.C) {
	if m.workbenchStyle == gridWorkbench || m.workbenchStyle == classicWorkbench {
		ui.Slot(c).Height(1).FillWidth().Shrink(0).Background(m.theme.Border)
	}
}

func (m *editorApp) classicWorkbenchToolbar(c ui.C, tab *editorTab, blocked bool) {
	ui.Row(c).FillWidth().Height(31).Shrink(0).PadX(5).Gap(3).Items(ui.Center).
		Background(m.wallpaperSurface(m.theme.Card)).Children(func() {
		for _, action := range []struct {
			label    string
			icon     gfx.Icon
			run      func()
			disabled bool
		}{
			{"新建", plusIcon, m.newDocument, false},
			{"打开文件", fileIcon, m.open, false},
			{"保存", saveIcon, func() { m.saveTab(tab, false) }, tab == nil || tab.readOnlyPreview()},
			{"快速打开文件…", searchIcon, func() { m.openNavigationPalette(false) }, false},
		} {
			label := m.menuText(action.label)
			if ui.Button(c.Key(action.label), label).Icon(action.icon).IconOnly().Ghost().Size(27, 25).Radius(0).
				Tooltip(label).Disabled(blocked || action.disabled).Clicked() {
				c.After(action.run)
			}
		}
	})
	m.workbenchRule(c.Part("rule"))
}
