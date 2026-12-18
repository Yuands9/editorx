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

func (m *editorApp) aiPickerPill(c ui.C, label, tooltip string, open, blocked bool) ui.Box {
	pill := ui.Row(c).Height(30).PadX(8).Gap(4).Items(ui.Center).Radius(8).
		HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked, Expandable: true, Expanded: open}).Tooltip(tooltip)
	return m.dropdownFrame(pill, open, blocked)
}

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

func (m *editorApp) aiApprovalPicker(c ui.C, blocked bool) {
	a := &m.ai
	if blocked {
		a.approvalMenu = false
	}
	label := uiText("协助应用")
	switch a.approval {
	case aiApprovalReview:
		label = uiText("逐项审阅")
	case aiApprovalReadOnly:
		label = uiText("仅可查看")
	}
	button := m.aiPickerPill(c, uiText("改动审批"), label, a.approvalMenu, blocked).PadX(5).Width(99).MinWidth(46).Shrink(1).Clip()
	button.Children(func() {
		ui.Icon(c, aiApprovalIcon).Size(14, 14).Shrink(0).Color(m.theme.MutedForeground)
		ui.Text(c, label).FontSize(12).Grow(1).MinWidth(0).Ellipsis()
		ui.Icon(c, dropdownIcon(a.approvalMenu)).Size(12, 12).Shrink(0).Color(m.theme.Foreground)
	})
	if button.Clicked() {
		a.approvalMenu = !a.approvalMenu
	}
	ui.PopoverWith(c, button, ui.PopoverSpec{
		Side: ui.PopoverTop, Align: ui.Start, Width: min(270, c.Bounds().Width-16),
		Offset: 6, Padding: 7, Radius: 10, Instant: true,
	}, &a.approvalMenu, func() {
		ui.Column(c).FillWidth().Gap(3).FocusGroup(ui.FocusVertical).Children(func() {
			for i, option := range [...]struct {
				mode              aiApprovalMode
				name, description string
			}{
				{aiApprovalReadOnly, "仅可查看", "允许查阅文件、分析问题和制定计划"},
				{aiApprovalReview, "逐项审阅", "生成文件改动，应用前逐块审阅"},
				{aiApprovalAssist, "协助应用", "可自动应用当前文件的小改动，其他改动进入审阅"},
			} {
				place := c.KeyInt(i)
				selected := option.mode == a.approval
				row := ui.Row(place).FillWidth().Pad(7).Gap(6).Radius(6).Items(ui.Center).
					HitWith(ui.ID(place), uiText(option.name), gfx.HitOptions{Role: gfx.RoleMenuItem, Checked: selected}).
					Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring))
				row.Children(func() {
					ui.Column(place).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(place, uiText(option.name)).FontSize(12)
						ui.Wrap(place, uiText(option.description)).FillWidth().FontSize(11).Muted()
					})
					if selected {
						ui.Icon(place, aiSelectedIcon).Size(13, 13).Shrink(0).Color(m.theme.Ring)
					}
				})
				if row.Clicked() {
					c.After(func() { a.approval, a.approvalMenu, a.focusPrompt = option.mode, false, true })
				}
			}
		})
	})
}

var aiApprovalIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(12, 3), gfx.LineTo(20, 6), gfx.LineTo(20, 11),
	gfx.QuadTo(20, 17, 12, 21), gfx.QuadTo(4, 17, 4, 11), gfx.LineTo(4, 6), gfx.ClosePath(),
	gfx.MoveTo(8.5, 11.5), gfx.LineTo(11, 14), gfx.LineTo(15.5, 9.5),
}}
