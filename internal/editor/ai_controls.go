package editor

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var aiAskIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(6, 5.5), gfx.LineTo(18, 5.5), gfx.QuadTo(21, 5.5, 21, 8.5), gfx.LineTo(21, 14),
	gfx.QuadTo(21, 17, 18, 17), gfx.LineTo(10, 17), gfx.LineTo(5, 21), gfx.LineTo(5, 17),
	gfx.QuadTo(3, 16, 3, 14), gfx.LineTo(3, 8.5), gfx.QuadTo(3, 5.5, 6, 5.5),
	gfx.MoveTo(8, 10), gfx.LineTo(16, 10), gfx.MoveTo(8, 13), gfx.LineTo(13, 13),
}}

var aiSelectedIcon = gfx.Icon{ViewBox: 24, Stroke: 1.9, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(5, 12), gfx.LineTo(9.5, 16.5), gfx.LineTo(19, 7),
}}

func (m *editorApp) aiPickerPill(c ui.C, label, tooltip string, blocked bool) ui.Box {
	pill := ui.Row(c).Height(30).PadX(8).Gap(4).Items(ui.Center).Radius(8).
		Background(m.theme.Card)
	pill.HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked}).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Border(m.theme.Ring)).Tooltip(tooltip)
	return pill
}

func (m *editorApp) aiModePicker(c ui.C, blocked bool) {
	a := &m.ai
	if blocked {
		a.modeMenu = false
	}
	group := aiModeGroupLabel(a.mode)
	title := group + " · " + m.menuText(aiModeLabel(a.mode))
	icon := aiAskIcon
	modes := aiAskModes
	if aiAgentMode(a.mode) {
		icon, modes = aiIcon, aiAgentModes
	}
	button := ui.Row(c).Height(25).MaxWidth(148).MinWidth(0).PadX(7).Gap(4).Items(ui.Center).
		Radius(12).Border(1, m.theme.Border).Background(m.theme.Background)
	button.HitWith(ui.ID(c), m.menuText("选择 AI 模式"), gfx.HitOptions{
		Role: gfx.RoleButton, Value: title, Expandable: true, Expanded: a.modeMenu, Disabled: blocked,
	}).Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring)).Tooltip(title)
	button.Children(func() {
		ui.Icon(c, icon).Size(13, 13).Shrink(0).Color(m.theme.MutedForeground)
		ui.Text(c, title).FontSize(12).MinWidth(0).Ellipsis()
		ui.Icon(c, chevronDownIcon).Size(9, 9).Shrink(0).Color(m.theme.MutedForeground)
	})
	if button.Clicked() {
		a.modeMenu = !a.modeMenu
	}
	askID := ui.ID(c.Part("ask-tab"))
	agentID := ui.ID(c.Part("agent-tab"))
	initialFocus := askID
	if aiAgentMode(a.mode) {
		initialFocus = agentID
	}
	accent := m.projectFileTint(0xddeafa, 0x293d5d)
	ui.PopoverWith(c, button, ui.PopoverSpec{
		Side: ui.PopoverTop, Align: ui.Start, Width: min(240, c.Bounds().Width-16),
		Offset: 5, Padding: 7, Radius: 9, Instant: true,
		InitialFocusID: initialFocus,
	}, &a.modeMenu, func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Row(c.Part("groups")).FillWidth().Gap(4).FocusGroup(ui.FocusHorizontal).Children(func() {
				for _, first := range []int{aiAsk, aiAgentAuto} {
					name := aiModeGroupLabel(first)
					place := c.Key(name)
					selected := name == group
					tab := ui.Row(place).Grow(1).Basis(0).Height(27).Gap(6).Center().Radius(6)
					tabID := askID
					if first == aiAgentAuto {
						tabID = agentID
					}
					tab.HitWith(tabID, name, gfx.HitOptions{Role: gfx.RoleTab, Selected: selected}).
						Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring))
					color, mark := m.theme.MutedForeground, aiAskIcon
					if first == aiAgentAuto {
						mark = aiIcon
					}
					if selected {
						color = m.theme.Foreground
						tab.Background(accent)
					}
					tab.Children(func() {
						ui.Icon(place, mark).Size(14, 14).Color(color)
						label := ui.Text(place, name).FontSize(12).Color(color)
						if selected {
							label.Bold()
						}
					})
					if tab.Clicked() && !selected {
						c.After(func() { a.mode = first })
					}
				}
			})
			ui.Slot(c).FillWidth().Height(1).Background(m.theme.Border)
			ui.Column(c.Part("tasks")).FillWidth().Gap(2).FocusGroup(ui.FocusVertical).Children(func() {
				for _, mode := range modes {
					place := c.KeyInt(mode)
					label := m.menuText(aiModeLabel(mode))
					selected := a.mode == mode
					row := ui.Row(place).FillWidth().Height(29).PadX(8).Gap(9).Radius(5).Items(ui.Center)
					row.HitWith(ui.ID(place), label, gfx.HitOptions{Role: gfx.RoleMenuItem, Checked: selected}).
						Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring))
					if selected {
						row.Background(accent)
					}
					row.Children(func() {
						ui.Icon(place, aiModeIcon(mode)).Size(14, 14).Color(m.theme.MutedForeground)
						ui.Text(place, label).FontSize(12).Grow(1).Ellipsis()
						if selected {
							ui.Icon(place, aiSelectedIcon).Size(13, 13).Color(m.theme.Foreground)
						}
					})
					if row.Clicked() {
						c.After(func() { a.mode, a.modeMenu, a.focusPrompt = mode, false, true })
					}
				}
			})
		})
	})
}

func aiModeIcon(mode int) gfx.Icon {
	switch mode {
	case aiProject:
		return folderIcon
	case aiAgentAuto:
		return aiAutoIcon
	case aiExplain:
		return infoIcon
	case aiSummarize:
		return menuIcon
	case aiInspect:
		return searchIcon
	case aiEdit:
		return aiRenameIcon
	case aiDraft:
		return fileIcon
	default:
		return aiAskIcon
	}
}

var aiAutoIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(9, 5.5), gfx.QuadTo(9.8, 11.5, 15.5, 12.5), gfx.QuadTo(10, 13.5, 9, 20),
	gfx.QuadTo(8.1, 13.5, 2.5, 12.5), gfx.QuadTo(8, 11.5, 9, 5.5), gfx.ClosePath(),
	gfx.MoveTo(18, 2.5), gfx.LineTo(18, 8.5), gfx.MoveTo(15, 5.5), gfx.LineTo(21, 5.5),
}}

func (m *editorApp) aiSendRecipe(theme gfx.Theme, variant components.ButtonVariant, state gfx.State) components.ButtonLook {
	theme.Primary, theme.PrimaryForeground = gfx.RGB(134, 181, 255), gfx.RGB(19, 34, 60)
	if m.light {
		theme.Primary, theme.PrimaryForeground = gfx.RGB(48, 108, 210), gfx.RGB(255, 255, 255)
	}
	look := components.ButtonRecipe(theme, variant, state)
	if state.Disabled {
		look.Background, look.Foreground, look.Border = theme.Muted, theme.MutedForeground, theme.Border
		look.Bordered = true
	}
	return look
}
