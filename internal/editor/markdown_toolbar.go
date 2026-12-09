package editor

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

type markdownToolbarMenu uint8

const (
	markdownToolbarStyles markdownToolbarMenu = iota
	markdownToolbarMore
	markdownToolbarSpacing
	markdownToolbarColor
	markdownToolbarAlignment
	markdownToolbarScript
	markdownToolbarMenuCount
)

const (
	markdownParagraphStyle = 0
	markdownBulletStyle    = 7
	markdownNumberedStyle  = 8
	markdownTaskStyle      = 9
	markdownQuoteStyle     = 10
	markdownCodeStyle      = 11
	markdownCalloutStyle   = 12
)

type markdownBlockStyle struct {
	label, prefix, suffix string
}

const (
	markdownDetailsPrefix = "<details>\n<summary>折叠内容</summary>\n\n"
	markdownDetailsSuffix = "\n\n</details>"
)

var markdownBlockStyles = []markdownBlockStyle{
	{label: "正文"},
	{label: "标题 1", prefix: "# "},
	{label: "标题 2", prefix: "## "},
	{label: "标题 3", prefix: "### "},
	{label: "标题 4", prefix: "#### "},
	{label: "标题 5", prefix: "##### "},
	{label: "标题 6", prefix: "###### "},
	{label: "无序列表", prefix: "- "},
	{label: "有序列表", prefix: "1. "},
	{label: "任务清单", prefix: "- [ ] "},
	{label: "引用", prefix: "> "},
	{label: "代码块", prefix: "~~~\n", suffix: "\n~~~"},
	{label: "高亮块", prefix: "> [!NOTE]\n> "},
	{label: "折叠块", prefix: markdownDetailsPrefix, suffix: markdownDetailsSuffix},
	{label: "分栏", prefix: markdownColumnsPrefix},
}

func markdownStyleAt(block *markdown.Block) int {
	if block == nil {
		return 0
	}
	switch block.Kind {
	case markdown.Heading:
		return block.Level
	case markdown.Item:
		switch {
		case block.Task != markdown.NotTask:
			return markdownTaskStyle
		case block.Number > 0:
			return markdownNumberedStyle
		default:
			return markdownBulletStyle
		}
	case markdown.Code:
		return 11
	case markdown.Details:
		return 13
	}
	if block.Alert != "" {
		return 12
	}
	if block.Quote > 0 {
		return markdownQuoteStyle
	}
	return markdownParagraphStyle
}

func markdownToggledStyle(current, target int) int {
	if current == target && target >= markdownBulletStyle && target <= markdownQuoteStyle {
		return markdownParagraphStyle
	}
	return target
}

func markdownFormatButton(c ui.C, label, symbol string, icon gfx.Icon, active, disabled bool) ui.Box {
	button := ui.Button(c, uiText(label)).Tooltip(uiText(label)).
		Height(28).Width(28).MinWidth(24).PadX(4).FontSize(13).Disabled(disabled).IconOnly()
	if active {
		button.Secondary()
	} else {
		button.Ghost()
	}
	if symbol == "" {
		return button.Icon(icon)
	}
	button.Icon(blankMenuIcon)
	if icon.ViewBox > 0 {
		// Icon-only buttons always hit-test as a square. The label and arrow
		// need the whole rectangular button, including its normal focus ring.
		button.Small().Width(78).ButtonRecipe(func(theme gfx.Theme, variant components.ButtonVariant, state gfx.State) components.ButtonLook {
			look := editorControlStyles.Button(theme, variant, state)
			look.Foreground.Alpha = 0
			return look
		})
	}
	return button.DrawOver(func(d *ui.DrawContext) {
		color := d.Theme.Foreground
		if disabled {
			color = d.Theme.MutedForeground
			color.Alpha *= .65
		}
		bounds := d.Rect
		if icon.ViewBox > 0 {
			bounds.Width -= 14
			d.Canvas.DrawIcon(icon, gfx.Rect{X: d.Rect.Right() - 16, Y: d.Rect.Y + (d.Rect.Height-10)/2, Width: 10, Height: 10}, color)
		}
		d.Canvas.LabelCenter(symbol, bounds, gfx.TextStyle{Size: 14, Color: color})
	})
}

func (m *editorApp) markdownFormatting(c ui.C, tab *editorTab, disabled bool) {
	input, editor := &tab.markdownInput, tab.source.text
	input.toolbarActions = input.toolbarActions[:0]
	live := &input.live
	doc := tab.markdown.ParsedDocument()
	at := editor.ByteOffset(editor.Caret())
	content := markdownContentDocument(doc, at)
	block := markdownLiveBlock(content, at)
	selection := editor.Selection()
	blocks := markdownSelectedBlocks(doc, editor.ByteOffset(selection.Start), editor.ByteOffset(selection.End))
	style := markdownSelectionStyle(blocks, markdownStyleAt(block))
	styleLabel := uiText("混合样式")
	if style >= 0 {
		styleLabel = uiText(markdownBlockStyles[style].label)
	}
	tableCell, inTable := components.MarkdownTableCell{}, false
	if len(blocks) < 2 && block != nil && block.Kind == markdown.Table {
		if _, index, ok := markdownLiveCell(content, block, at); ok {
			tableCell = components.MarkdownTableCell{SourceStart: block.Start, Row: index / block.Columns, Column: index % block.Columns}
			inTable = true
		}
	}
	align, alignable := markdown.AlignLeft, false
	if block != nil {
		align, alignable = block.Align, block.Quote == 0 && (block.Kind == markdown.Paragraph || block.Kind == markdown.Heading)
	}
	width := input.toolbarBounds.Width
	// Keep everyday controls in place as the editor or a split pane narrows.
	inlineCount := 0
	if width >= 250 {
		inlineCount = 2
	}
	if width >= 350 {
		inlineCount = 4
	}
	historyButtons, brushButtons := width >= 420, width >= 500
	colorButtons, listButtons, toolButtons := width >= 610, width >= 760, width >= 880
	taskButton, dividerButton := width >= 450, width >= 910
	scriptButton := width >= 326
	styleButton, linkButton := width >= 154, width >= 186
	editDisabled := disabled || editor.CompositionActive()
	heading := block != nil && block.Kind == markdown.Heading
	indent, outdent := live.canIndentBlock(block)
	button := func(label, symbol string, icon gfx.Icon, active, unavailable bool, change func()) {
		button := markdownFormatButton(c.Key(label), label, symbol, icon, active, unavailable)
		input.toolbarActions = append(input.toolbarActions, button.N().ID)
		if button.Clicked() {
			c.After(change)
		}
	}
	menuAnchor := func(id markdownToolbarMenu, label, symbol string, icon gfx.Icon, unavailable bool) (ui.Box, *bool) {
		open := &input.toolbarMenus[id]
		anchor := markdownFormatButton(c.KeyInt(int(id)), label, symbol, icon, *open, unavailable)
		input.toolbarActions = append(input.toolbarActions, anchor.N().ID)
		if anchor.Clicked() {
			wasOpen := *open
			clear(input.toolbarMenus[:])
			input.insertPicker.open = false
			*open = !wasOpen
		}
		if unavailable {
			*open = false
		}
		return anchor, open
	}
	menuButton := func(id markdownToolbarMenu, label, symbol string, icon gfx.Icon, unavailable bool, items func(*ui.MenuItems)) ui.Box {
		anchor, open := menuAnchor(id, label, symbol, icon, unavailable)
		ui.Menu(c, anchor, open, items)
		return anchor
	}
	toolbarPalette := func(id markdownToolbarMenu, anchor ui.Box, width float32, body func(ui.C, func())) {
		open := &input.toolbarMenus[id]
		panel := c.KeyInt(int(id)).Part("palette")
		if ui.PopoverWith(panel, anchor, ui.PopoverSpec{Width: width, Padding: 8, Align: ui.Start, Instant: true}, open, func() {
			body(panel, func() { *open = false })
		}) {
			input.focus = true
		}
	}
	colorPalette := func(panel ui.C, close func()) {
		markdownColorPalette(panel, live, close)
	}
	separator := func() {
		ui.Row(c).Width(1).Height(17).Background(m.theme.Border)
	}
	format := live.formatMarkdownSelection
	showTools := func(menu *ui.MenuItems) {
		menu.WidthRange(153, 225)
		for _, item := range []struct {
			label string
			icon  gfx.Icon
			act   func()
		}{
			{"查找", searchIcon, tab.openSearch},
			{"整篇翻译", translationIcon, func() { m.openDocumentTranslation(tab) }},
			{"目录导航", leftPanelIcon, m.toggleMarkdownOutline},
		} {
			if menu.Item(uiText(item.label)).Icon(item.icon).Clicked() {
				c.After(item.act)
			}
		}
	}
	inline := []struct{ label, symbol, open, close string }{
		{"加粗", "B", "**", "**"},
		{"斜体", "𝑰", "*", "*"},
		{"删除线", "S̶", "~~", "~~"},
		{"下划线", "U̲", "<u>", "</u>"},
	}
	ui.Row(c).Fill().Clip().Items(ui.Center).Gap(3).Children(func() {
		m.markdownInsertPickerButton(c, input, editDisabled)
		if historyButtons {
			button("撤销", "↶", gfx.Icon{}, false, editDisabled || !editor.CanUndo(), func() { live.undo(true) })
			button("重做", "↷", gfx.Icon{}, false, editDisabled || !editor.CanRedo(), func() { live.undo(false) })
		}
		if brushButtons {
			button("格式刷", "", markdownPaintRollerIcon, input.formatBrush != 0, editDisabled, live.pickMarkdownFormat)
			button("清除格式", "", markdownEraserIcon, false, editDisabled, live.clearInlineFormatting)
		}
		if historyButtons {
			separator()
		}
		if styleButton && inTable {
			menuButton(markdownToolbarStyles, "表格操作", uiText("表格"), chevronDownIcon, editDisabled, func(menu *ui.MenuItems) {
				m.markdownTableMenu(c, menu, tab, tableCell)
			})
		} else if styleButton {
			menuButton(markdownToolbarStyles, "格式", styleLabel, chevronDownIcon, editDisabled, func(menu *ui.MenuItems) {
				markdownHeadingMenu(c, menu, style, false, markdownBlockEditScope(doc, at, len(tab.markdown.Source)).side >= 0, format)
				menu.Separator()
				if menu.Item(uiText("插入表格")).Clicked() {
					c.After(live.insertTable)
				}
			})
		}
		for _, item := range inline[:inlineCount] {
			unavailable := editDisabled || heading && item.open == "**"
			button(item.label, item.symbol, gfx.Icon{}, !unavailable && live.inlineFormattingActive(item.open, item.close), unavailable,
				func() { live.formatInlinePair(item.open, item.close) })
		}
		if scriptButton {
			menuButton(markdownToolbarScript, "文字样式", "", markdownSuperscriptIcon, editDisabled, func(menu *ui.MenuItems) {
				markdownScriptMenu(c, menu, live, editDisabled)
			})
		}
		if linkButton {
			button("插入链接", "", linkIcon, false, editDisabled, live.openLinkForm)
		}
		if taskButton {
			button("任务清单", "", markdownTaskIcon, style == markdownTaskStyle, editDisabled, func() { format(markdownTaskStyle) })
		}
		if colorButtons {
			color, _ := menuAnchor(markdownToolbarColor, "文字颜色", "", markdownTextColorIcon, editDisabled)
			toolbarPalette(markdownToolbarColor, color, 239, colorPalette)
			button("文字高亮", "", markdownHighlighterIcon, live.inlineFormattingActive("==", "=="), editDisabled, func() { live.formatInline("==") })
			alignment, _ := menuAnchor(markdownToolbarAlignment, "段落对齐", "", markdownAlignments[align].icon, editDisabled || !alignable)
			toolbarPalette(markdownToolbarAlignment, alignment, 110, func(panel ui.C, close func()) {
				markdownAlignmentPalette(panel, live, align, close)
			})
		}
		if listButtons {
			separator()
			button("无序列表", "", markdownBulletsIcon, style == markdownBulletStyle, editDisabled, func() { format(markdownBulletStyle) })
			button("有序列表", "", markdownNumberedIcon, style == markdownNumberedStyle, editDisabled, func() { format(markdownNumberedStyle) })
			button("引用", "", markdownQuoteIcon, style == markdownQuoteStyle, editDisabled, func() { format(markdownQuoteStyle) })
			button("增加缩进", "⇥", gfx.Icon{}, false, editDisabled || !indent, func() { live.indentBlockAt(-1, 1) })
			button("减少缩进", "⇤", gfx.Icon{}, false, editDisabled || !outdent, func() { live.indentBlockAt(-1, -1) })
		}
		if dividerButton {
			button("分隔线", "", minusIcon, false, editDisabled, func() { live.insertMarkdownBlock(-1, "---") })
		}
		if toolButtons {
			separator()
			menuButton(markdownToolbarSpacing, "排版间距", "", wrapIcon, false, func(menu *ui.MenuItems) {
				markdownSpacingMenu(c, menu, tab)
			})
			button("查找", "", searchIcon, false, disabled, tab.openSearch)
			button("整篇翻译", "", translationIcon, false, disabled, func() { m.openDocumentTranslation(tab) })
			button("目录导航", "", leftPanelIcon, m.showOutline, disabled, m.toggleMarkdownOutline)
		}
		hasOverflow := !historyButtons || !brushButtons || !styleButton || inlineCount < len(inline) ||
			!scriptButton || !linkButton || !taskButton || !colorButtons || !listButtons || !dividerButton || !toolButtons
		if !hasOverflow {
			input.toolbarMenus[markdownToolbarMore] = false
			return
		}
		more := menuButton(markdownToolbarMore, "更多格式", "···", gfx.Icon{}, disabled, func(menu *ui.MenuItems) {
			if !historyButtons {
				if menu.Item(uiText("撤销")).Disabled(editDisabled || !editor.CanUndo()).Clicked() {
					c.After(func() { live.undo(true) })
				}
				if menu.Item(uiText("重做")).Disabled(editDisabled || !editor.CanRedo()).Clicked() {
					c.After(func() { live.undo(false) })
				}
			}
			if !brushButtons {
				if menu.Item(uiText("格式刷")).Icon(markdownPaintRollerIcon).Checked(input.formatBrush != 0).Disabled(editDisabled).Clicked() {
					c.After(live.pickMarkdownFormat)
				}
				if menu.Item(uiText("清除格式")).Icon(markdownEraserIcon).Disabled(editDisabled).Clicked() {
					c.After(live.clearInlineFormatting)
				}
				menu.Separator()
			}
			if !styleButton && inTable {
				menu.Sub(uiText("表格操作"), func(next *ui.MenuItems) {
					m.markdownTableMenu(c, next, tab, tableCell)
				}).Disabled(editDisabled)
			} else if !styleButton {
				menu.Sub(uiText("格式"), func(next *ui.MenuItems) {
					markdownHeadingMenu(c, next, style, editDisabled, markdownBlockEditScope(doc, at, len(tab.markdown.Source)).side >= 0, format)
				})
			}
			if !linkButton && menu.Item(uiText("插入链接")).Disabled(editDisabled).Clicked() {
				c.After(live.openLinkForm)
			}
			for _, item := range inline[inlineCount:] {
				unavailable := editDisabled || heading && item.open == "**"
				if menu.Item(uiText(item.label)).Checked(!unavailable && live.inlineFormattingActive(item.open, item.close)).Disabled(unavailable).Clicked() {
					c.After(func() { live.formatInlinePair(item.open, item.close) })
				}
			}
			if !scriptButton {
				menu.Sub(uiText("文字样式"), func(next *ui.MenuItems) { markdownScriptMenu(c, next, live, editDisabled) })
			}
			if !colorButtons {
				if menu.Item(uiText("文字高亮")).Icon(markdownHighlighterIcon).Checked(live.inlineFormattingActive("==", "==")).Disabled(editDisabled).Clicked() {
					c.After(func() { live.formatInline("==") })
				}
				if menu.Item(uiText("文字颜色")).Icon(markdownTextColorIcon).Disabled(editDisabled).Clicked() {
					c.After(func() {
						input.toolbarMenus[markdownToolbarColor] = true
					})
				}
				menu.Sub(uiText("段落对齐"), func(next *ui.MenuItems) { markdownAlignmentMenu(c, next, live, align, editDisabled || !alignable) })
			}
			if !taskButton && menu.Item(uiText("任务清单")).Checked(style == markdownTaskStyle).Disabled(editDisabled).Clicked() {
				c.After(func() { format(markdownTaskStyle) })
			}
			if !listButtons {
				menu.Sub(uiText("列表"), func(next *ui.MenuItems) {
					for index := markdownBulletStyle; index <= markdownNumberedStyle; index++ {
						if next.Item(uiText(markdownBlockStyles[index].label)).Checked(style == index).Disabled(editDisabled).Clicked() {
							c.After(func() { format(index) })
						}
					}
				})
				if menu.Item(uiText("引用")).Checked(style == markdownQuoteStyle).Disabled(editDisabled).Clicked() {
					c.After(func() { format(markdownQuoteStyle) })
				}
				menu.Sub(uiText("缩进"), func(next *ui.MenuItems) { markdownIndentMenu(c, next, live, -1, indent, outdent) })
			}
			if !dividerButton && menu.Item(uiText("分隔线")).Icon(minusIcon).Disabled(editDisabled).Clicked() {
				c.After(func() { live.insertMarkdownBlock(-1, "---") })
			}
			if !toolButtons {
				menu.Sub(uiText("排版间距"), func(next *ui.MenuItems) { markdownSpacingMenu(c, next, tab) })
				menu.Separator()
				showTools(menu)
			}
		})
		if !colorButtons && !editDisabled {
			toolbarPalette(markdownToolbarColor, more, 239, colorPalette)
		}
	})
}

func markdownHeadingMenu(c ui.C, menu *ui.MenuItems, current int, disabled, insideColumn bool, format func(int)) {
	more := uiText("列表与其他块")
	styleMarkdownHeadingMenu(menu, more)
	markdownHeadingRows(c, menu, current, disabled, format)
	menu.Separator()
	menu.Sub(more, func(submenu *ui.MenuItems) {
		markdownOtherBlockRows(c, submenu, current, disabled, insideColumn, format)
	})
}

func markdownInsertMenu(c ui.C, menu *ui.MenuItems, live *markdownLiveInput, after int) {
	menu.WidthRange(146, 220)
	for _, action := range markdownInsertActions() {
		item := menu.Item(uiText(action.label))
		if action.icon.ViewBox > 0 {
			item.Icon(action.icon)
		}
		if item.Clicked() {
			c.After(func() { action.apply(live, after) })
		}
	}
}

func markdownIndentMenu(c ui.C, menu *ui.MenuItems, live *markdownLiveInput, at int, indent, outdent bool) {
	if menu.Item(uiText("增加缩进")).Disabled(!indent).Clicked() {
		c.After(func() { live.indentBlockAt(at, 1) })
	}
	if menu.Item(uiText("减少缩进")).Disabled(!outdent).Clicked() {
		c.After(func() { live.indentBlockAt(at, -1) })
	}
}

func markdownSpacingMenu(c ui.C, menu *ui.MenuItems, tab *editorTab) {
	menu.Label(uiText("预览字号"))
	for _, size := range []float32{13, 15, 17, 19} {
		if menu.Item(fmt.Sprintf("%.0f px", size)).Checked(tab.markdown.Style.Size == size).Clicked() {
			tab.markdown.Style.Size = size
			tab.markdownInput.focus = true
		}
	}
	menu.Separator()
	menu.Label(uiText("预览行距"))
	for _, option := range []struct {
		label string
		ratio float32
	}{
		{"紧凑", 1.4},
		{"标准", 1.65},
		{"宽松", 1.9},
	} {
		if menu.Item(uiText(option.label)).Checked(tab.markdownInput.lineSpacing == option.ratio ||
			tab.markdownInput.lineSpacing == 0 && option.ratio == 1.65).Clicked() {
			tab.markdownInput.lineSpacing = option.ratio
			tab.markdownInput.focus = true
		}
	}
}

func (input *markdownPreviewInput) formattingMenuOpen() bool {
	if input.insertPicker.open {
		return true
	}
	for _, open := range input.toolbarMenus {
		if open {
			return true
		}
	}
	return false
}

func markdownBlockValue(body, prefix, suffix string) string {
	switch {
	case prefix == "~~~\n":
		// Choose a fence longer than any fence already present in the block.
		fence := "~~~"
		for _, line := range strings.Split(body, "\n") {
			line = strings.TrimLeft(line, " \t")
			length := len(line) - len(strings.TrimLeft(line, "~"))
			if length >= len(fence) {
				fence = strings.Repeat("~", length+1)
			}
		}
		return fence + "\n" + body + "\n" + fence
	case strings.HasPrefix(prefix, "> "):
		return prefix + strings.ReplaceAll(body, "\n", "\n> ") + suffix
	default:
		return prefix + body + suffix
	}
}
