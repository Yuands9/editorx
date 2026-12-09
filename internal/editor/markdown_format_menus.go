package editor

import (
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

type markdownPaletteColor struct {
	label, hex string
}

var markdownTextPalette = [...][8]markdownPaletteColor{
	{
		{"白色", "FFFFFF"}, {"浅灰色", "CBD0D8"}, {"灰色", "87909D"}, {"深灰色", "49515C"},
		{"黑色", "16191E"}, {"米色", "EADCC5"}, {"棕色", "947251"}, {"粉色", "BF568F"},
	},
	{
		{"红色", "D65059"}, {"橙色", "B75720"}, {"黄色", "AD821F"}, {"绿色", "32835B"},
		{"青色", "2E939C"}, {"蓝色", "327DCC"}, {"靛青色", "5663BD"}, {"紫色", "9262BD"},
	},
	{
		{"浅红色", "EC9CA0"}, {"浅橙色", "E8AD78"}, {"浅黄色", "EDD28C"}, {"浅绿色", "95CCA4"},
		{"浅青色", "86C5C8"}, {"浅蓝色", "8CBCEA"}, {"浅靛青色", "A7AEEA"}, {"浅紫色", "C8A5DF"},
	},
	{
		{"深红色", "8F3041"}, {"深橙色", "87421D"}, {"深黄色", "6E561E"}, {"深绿色", "256141"},
		{"深青色", "27656C"}, {"深蓝色", "234F81"}, {"深靛青色", "3B417D"}, {"深紫色", "6A478A"},
	},
}

func (m *editorApp) rememberMarkdownColor(hex string) {
	colors := &m.markdownRecentColors
	index := slices.Index(colors[:], hex)
	if index < 0 {
		index = len(colors) - 1
	}
	copy(colors[1:index+1], colors[:index])
	colors[0] = hex
}

func markdownHexColor(hex string) (gfx.Color, bool) {
	if len(hex) != 6 {
		return gfx.Color{}, false
	}
	rgb, err := strconv.ParseUint(hex, 16, 24)
	if err != nil {
		return gfx.Color{}, false
	}
	return gfx.RGB(uint8(rgb>>16), uint8(rgb>>8), uint8(rgb)), true
}

func markdownColorPalette(c ui.C, live *markdownLiveInput, close func()) {
	input := &live.tab.markdownInput
	choose := func(hex string) {
		c.After(func() {
			input.customColorOpen = false
			close()
			live.colorSelection(hex)
		})
	}
	swatch := func(place ui.C, label, hex string) {
		color, _ := markdownHexColor(hex)
		active := live.inlineFormattingActive(markdown.TextColorOpen+hex+"\">", markdown.TextColorClose)
		if ui.ColorSwatch(place.Key(hex), color, active, label).
			Size(24, 24).Flush().Tooltip(label + " · #" + hex).Clicked() {
			choose(hex)
		}
	}
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		if ui.Button(c.Part("default"), uiText("默认颜色")).Ghost().Height(28).AutoFocus().Clicked() {
			choose("")
		}
		for _, row := range markdownTextPalette {
			ui.Row(c).FillWidth().Gap(3).Items(ui.Center).Children(func() {
				for _, color := range row {
					swatch(c.Part("preset"), uiText(color.label), color.hex)
				}
			})
		}
		if colors := live.app.markdownRecentColors; colors[0] != "" {
			ui.Text(c, uiText("最近使用的颜色")).Muted().FontSize(12).PadX(4).Height(20)
			ui.Row(c).FillWidth().Gap(3).Items(ui.Center).Children(func() {
				for _, hex := range colors {
					if hex != "" {
						swatch(c.Part("recent"), uiText("最近使用的颜色")+" #"+hex, hex)
					}
				}
			})
		}
		if ui.Button(c.Part("custom"), uiText("更多颜色")).Ghost().Height(28).Clicked() {
			input.customColorOpen = !input.customColorOpen
		}
		if !input.customColorOpen {
			return
		}
		hex := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(input.customColorHex.Text()), "#"))
		color, valid := markdownHexColor(hex)
		ui.Row(c).FillWidth().Gap(5).Items(ui.Center).Children(func() {
			ui.Row(c).Size(18, 18).Radius(4).Border(1, live.app.theme.Border).Background(color)
			field := ui.TextField(c.Part("hex"), &input.customColorHex, uiText("十六进制颜色"), "#RRGGBB").
				MinWidth(0).Grow(1).Height(28).AutoFocus()
			apply := ui.Button(c.Part("apply"), uiText("应用")).Secondary().Height(28).Disabled(!valid)
			if valid && (apply.Clicked() || field.Submitted()) {
				choose(hex)
			}
		})
	})
}

var markdownAlignments = [...]struct {
	label string
	align markdown.Align
	icon  gfx.Icon
}{
	{"左对齐", markdown.AlignLeft, markdownAlignmentIcon(-1)},
	{"居中对齐", markdown.AlignCenter, markdownAlignmentIcon(0)},
	{"右对齐", markdown.AlignRight, markdownAlignmentIcon(1)},
}

func markdownAlignmentMenu(c ui.C, menu *ui.MenuItems, live *markdownLiveInput, current markdown.Align, disabled bool) {
	for _, option := range markdownAlignments {
		if menu.Item(uiText(option.label)).Icon(option.icon).Checked(current == option.align).Disabled(disabled).Clicked() {
			c.After(func() { live.alignCurrentBlock(option.align) })
		}
	}
}

func markdownAlignmentPalette(c ui.C, live *markdownLiveInput, current markdown.Align, close func()) {
	ui.Row(c).FillWidth().Gap(4).Children(func() {
		for _, option := range markdownAlignments {
			button := markdownFormatButton(c.Key(option.label), option.label, "", option.icon, current == option.align, false)
			if current == option.align {
				button.AutoFocus()
			}
			if button.Clicked() {
				c.After(func() {
					close()
					live.alignCurrentBlock(option.align)
				})
			}
		}
	})
}

func markdownAlignmentIcon(direction int) gfx.Icon {
	commands := []gfx.PathCommand{
		gfx.MoveTo(4, 5), gfx.LineTo(20, 5), gfx.MoveTo(4, 14), gfx.LineTo(20, 14),
	}
	start := 8 + float32(direction)*4
	for _, y := range []float32{9.5, 18.5} {
		commands = append(commands, gfx.MoveTo(start, y), gfx.LineTo(start+8, y))
	}
	return gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Commands: commands}
}

func markdownScriptMenu(c ui.C, menu *ui.MenuItems, live *markdownLiveInput, disabled bool) {
	for _, item := range []struct {
		label, open, close string
		icon               gfx.Icon
	}{
		{"上标", "<sup>", "</sup>", markdownSuperscriptIcon},
		{"下标", "<sub>", "</sub>", markdownSubscriptIcon},
		{"行内代码", "\x60", "\x60", codeIcon},
	} {
		if menu.Item(uiText(item.label)).Icon(item.icon).Checked(live.inlineFormattingActive(item.open, item.close)).Disabled(disabled).Clicked() {
			c.After(func() { live.formatInlinePair(item.open, item.close) })
		}
	}
}

func markdownHeadingRows(c ui.C, menu *ui.MenuItems, current int, disabled bool, format func(int)) {
	for level, style := range markdownBlockStyles[:markdownBulletStyle] {
		if menu.Item(uiText(style.label)).Checked(level == current).
			Keys(ui.Ctrl|ui.Alt, strconv.Itoa(level)).Disabled(disabled).Clicked() {
			c.After(func() { format(level) })
		}
	}
}

// Use the normal menu for input and draw type previews in its existing rows.
func styleMarkdownHeadingMenu(menu *ui.MenuItems, extraSubmenu string) {
	menu.WidthRange(226, 264)
	menu.Unpainted().DrawPanel(func(canvas *gfx.Canvas, bounds gfx.Rect, theme gfx.Theme) {
		canvas.RoundedBorder(bounds, 10, 1, theme.Border, theme.Popover)
	}).DrawItem(func(row ui.MenuItemParts) {
		rect := row.Rect
		if row.Separator {
			row.Canvas.Fill(gfx.Rect{X: rect.X + 6, Y: rect.Y + rect.Height/2, Width: rect.Width - 12, Height: 1}, row.Theme.Border)
			return
		}
		if row.Active || row.Expanded {
			row.Canvas.Rounded(rect, 6, row.Theme.Hover)
		} else if row.Checked {
			tint := row.Theme.Primary
			tint.Alpha *= .12
			row.Canvas.Rounded(rect, 6, tint)
		}
		size, weight := float32(13), gfx.WeightMedium
		shortcut := row.Shortcut
		for level, previewSize := range [...]float32{13, 20, 18, 17, 16, 15, 14} {
			if uiText(markdownBlockStyles[level].label) == row.Label {
				size, weight = previewSize, gfx.WeightSemibold
				shortcut = (keymap.Chord{Modifiers: ui.Ctrl | ui.Alt, Char: byte('0' + level)}).Label()
				break
			}
		}
		if row.Checked {
			row.Canvas.DrawIcon(markdownCheckIcon, gfx.Rect{X: rect.X + 7, Y: rect.Y + (rect.Height-14)/2, Width: 14, Height: 14}, row.Theme.Primary)
		}
		reserved := float32(19)
		if shortcut != "" {
			style := gfx.TextStyle{Size: 11, Color: row.Theme.MutedForeground}
			reserved = row.Canvas.TextWidth(shortcut, style.Size) + 24
			chip := gfx.Rect{X: rect.Right() - reserved, Y: rect.Y + (rect.Height-17)/2, Width: reserved - 8, Height: 17}
			row.Canvas.RoundedBorder(chip, 4, 1, row.Theme.Border, row.Theme.Popover)
			row.Canvas.LabelCenter(shortcut, chip, style)
		} else if row.Label == extraSubmenu && extraSubmenu != "" {
			row.Canvas.DrawIcon(chevronRightIcon, gfx.Rect{X: rect.Right() - 20, Y: rect.Y + (rect.Height-12)/2, Width: 12, Height: 12}, row.Theme.MutedForeground)
		} else if row.Label == uiText("插入表格") {
			row.Canvas.DrawIcon(tableViewIcon, gfx.Rect{X: rect.X + 7, Y: rect.Y + (rect.Height-14)/2, Width: 14, Height: 14}, row.Theme.MutedForeground)
		}
		row.Canvas.Label(row.Label, gfx.Rect{X: rect.X + 29, Y: rect.Y, Width: rect.Width - 31 - reserved, Height: rect.Height},
			gfx.TextStyle{Size: size, Weight: weight, Color: row.Foreground})
	})
}

func markdownOtherBlockRows(c ui.C, menu *ui.MenuItems, current int, disabled, insideColumn bool, format func(int)) {
	for index := markdownBulletStyle; index < len(markdownBlockStyles); index++ {
		style := markdownBlockStyles[index]
		if index == markdownQuoteStyle || index == markdownCalloutStyle {
			menu.Separator()
		}
		item := menu.Item(uiText(style.label)).Checked(index == current).Disabled(disabled || insideColumn && style.prefix == markdownColumnsPrefix)
		switch index {
		case markdownBulletStyle:
			item.Icon(markdownBulletsIcon)
		case markdownNumberedStyle:
			item.Icon(markdownNumberedIcon)
		case markdownTaskStyle:
			item.Icon(markdownTaskIcon)
		case markdownQuoteStyle:
			item.Icon(markdownQuoteIcon)
		case markdownCodeStyle:
			item.Icon(codeIcon)
		}
		if item.Clicked() {
			c.After(func() { format(index) })
		}
	}
}
