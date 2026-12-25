package editor

import (
	"slices"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

func markdownTableLayoutAfterStructure(block *markdown.Block, cell components.MarkdownTableCell, action markdownTableAction, amount int) markdown.TableLayout {
	layout := copyMarkdownTableLayout(block)
	row := cell.Row
	switch action {
	case markdownTableRowAbove, markdownTableRowBelow, markdownTableDeleteRow:
		delta := amount
		if action == markdownTableRowBelow {
			row++
		} else if action == markdownTableDeleteRow {
			delete(layout.Heights, row)
			delta = -1
		}
		heights := make(map[int]int, len(layout.Heights))
		for index, height := range layout.Heights {
			if index >= row {
				index += delta
			}
			heights[index] = height
		}
		layout.Heights = heights
	case markdownTableColumnLeft, markdownTableColumnRight, markdownTableAddNumberColumn:
		column := cell.Column
		if action == markdownTableColumnRight {
			column++
		} else if action == markdownTableAddNumberColumn {
			column, amount = 0, 1
		}
		if column < len(layout.Widths) {
			layout.Widths = slices.Insert(layout.Widths, column, make([]int, amount)...)
		}
	case markdownTableDeleteColumn:
		if cell.Column < len(layout.Widths) {
			layout.Widths = slices.Delete(layout.Widths, cell.Column, cell.Column+1)
		}
	}
	for len(layout.Widths) > 0 && layout.Widths[len(layout.Widths)-1] == 0 {
		layout.Widths = layout.Widths[:len(layout.Widths)-1]
	}
	return layout
}

func markdownTableLayoutControls(c ui.C, input *markdownPreviewInput, block *markdown.Block, busy, compact bool) {
	var layout markdown.TableLayout
	if block.TableLayout != nil {
		layout = *block.TableLayout
	}
	apply := func(next markdown.TableLayout) {
		start := block.Start
		c.After(func() { input.live.applyMarkdownTableLayout(start, next) })
	}
	fit := ui.Button(c.Part("fit"), uiText("自适应宽度")).Icon(expandIcon).Ghost().Height(28).FontSize(12).Disabled(busy).
		Tooltip(uiText("让表格填满编辑区宽度"))
	if compact {
		fit.IconOnly().Size(28, 28)
	}
	if layout.Fit {
		fit.Secondary()
	}
	input.toolbarActions = append(input.toolbarActions, fit.N().ID)
	if fit.Clicked() {
		next := layout
		next.Fit, next.Widths = !layout.Fit, nil
		apply(next)
	}
	style := ui.Button(c.Part("style"), uiText("表格样式")).Icon(tableViewIcon).Ghost().Height(28).FontSize(12).Disabled(busy).
		Tooltip(uiText("表格样式"))
	if compact {
		style.IconOnly().Size(28, 28)
	}
	input.toolbarActions = append(input.toolbarActions, style.N().ID)
	if style.Clicked() {
		input.tableStyleOpen = !input.tableStyleOpen
		input.tableMenuOpen = false
	}
	ui.Menu(c, style, &input.tableStyleOpen, func(menu *ui.MenuItems) {
		if menu.Item(uiText("标题行")).Checked(!layout.PlainHeader).Clicked() {
			next := layout
			next.PlainHeader = !layout.PlainHeader
			apply(next)
		}
		if menu.Item(uiText("标题列")).Checked(layout.HeaderCol).Clicked() {
			next := layout
			next.HeaderCol = !layout.HeaderCol
			apply(next)
		}
		menu.Sub(uiText("配色方案"), func(colors *ui.MenuItems) {
			for index, label := range [...]string{"默认配色", "蓝色", "绿色", "玫红色"} {
				if colors.Item(uiText(label)).Checked(layout.Accent == uint8(index)).Clicked() {
					next := layout
					next.Accent = uint8(index)
					apply(next)
				}
			}
		})
		menu.Separator()
		if menu.Item(uiText("恢复默认宽高")).Disabled(!layout.Fit && len(layout.Widths) == 0 && len(layout.Heights) == 0).Clicked() {
			next := layout
			next.Fit, next.Widths, next.Heights = false, nil, nil
			apply(next)
		}
	})
}
