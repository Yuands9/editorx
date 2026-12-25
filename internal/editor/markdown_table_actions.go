package editor

import (
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/ui"
)

type markdownTableAction uint8

const (
	markdownTableRowAbove markdownTableAction = iota
	markdownTableRowBelow
	markdownTableColumnLeft
	markdownTableColumnRight
	markdownTableNumberRows
	markdownTableAddNumberColumn
	markdownTableClearCell
	markdownTableDeleteRow
	markdownTableDeleteColumn
	markdownTableDelete
)

const markdownTableMaxInsert = 100

var markdownTableInsertLabels = [...]string{
	"向上插入表格行", "向下插入表格行", "向左插入表格列", "向右插入表格列",
}

func changeMarkdownTable(source string, cell components.MarkdownTableCell, action markdownTableAction, amount int) (string, components.MarkdownTableCell, bool) {
	if action == markdownTableDelete {
		doc, block := markdownTableBlock(source, cell.SourceStart)
		if block == nil {
			return "", cell, false
		}
		start, end := markdownBlockRemoval(source, block, markdownBlockEditScope(doc, block.Start, len(source)))
		if !markdownLiveNeighborsSafe(doc, source, start, end, "") {
			return "", cell, false
		}
		return source[:start] + source[end:], components.MarkdownTableCell{SourceStart: start, Row: -1}, true
	}

	_, block := markdownTableBlock(source, cell.SourceStart)
	rows, width := markdownTableRows(source, block)
	original := cell
	row := cell.Row
	if row > 0 {
		row++
	}
	if row < 0 || row >= len(rows) || cell.Column < 0 || cell.Column >= width {
		return "", cell, false
	}
	if action <= markdownTableColumnRight && (amount < 1 || amount > markdownTableMaxInsert) ||
		action == markdownTableNumberRows && (amount < 2 || amount >= len(rows)) {
		return "", cell, false
	}
	start, end := rows[0].lineStart, rows[len(rows)-1].end
	next := source
	switch action {
	case markdownTableRowAbove, markdownTableRowBelow:
		if action == markdownTableRowAbove && row == 0 {
			return "", cell, false
		}
		index := row
		if row == 0 {
			index = 1 // Keep the delimiter immediately after the Markdown header.
		}
		line := rows[index]
		blank := source[line.lineStart:line.start] + "|" + strings.Repeat("   |", width)
		if action == markdownTableRowAbove {
			next = source[:line.lineStart] + strings.Repeat(blank+"\n", amount) + source[line.lineStart:]
		} else {
			next = source[:line.end] + strings.Repeat("\n"+blank, amount) + source[line.end:]
			cell.Row++
		}
		cell.Column = 0
	case markdownTableDeleteRow:
		if len(rows) <= 2 {
			return "", cell, false
		}
		if row == 0 {
			first := rows[2]
			header := markdownTableLine(first.values(source, width))
			next = source[:rows[0].start] + header + source[rows[0].end:first.lineStart-1] + source[first.end:]
		} else if row+1 < len(rows) {
			next = source[:rows[row].lineStart] + source[rows[row+1].lineStart:]
		} else {
			next = source[:rows[row].lineStart-1] + source[rows[row].end:]
		}
		cell.Row = min(cell.Row, len(rows)-3)
	case markdownTableColumnLeft, markdownTableColumnRight, markdownTableDeleteColumn, markdownTableClearCell, markdownTableNumberRows, markdownTableAddNumberColumn:
		if action == markdownTableDeleteColumn && width == 1 {
			return "", cell, false
		}
		var result strings.Builder
		result.WriteString(source[:start])
		for index, line := range rows {
			if index > 0 {
				result.WriteByte('\n')
			}
			result.WriteString(source[line.lineStart:line.start])
			values := line.values(source, width)
			switch action {
			case markdownTableColumnLeft, markdownTableColumnRight:
				column := cell.Column
				if action == markdownTableColumnRight {
					column++
				}
				inserted := make([]string, amount)
				if index == 1 {
					for i := range inserted {
						inserted[i] = "---"
					}
				}
				values = slices.Insert(values, column, inserted...)
			case markdownTableDeleteColumn:
				values = append(values[:cell.Column], values[cell.Column+1:]...)
			case markdownTableClearCell:
				if index != row {
					result.WriteString(source[line.start:line.end])
					continue
				}
				values[cell.Column] = ""
			case markdownTableNumberRows:
				if index < amount {
					result.WriteString(source[line.start:line.end])
					continue
				}
				values[cell.Column] = strconv.Itoa(index - amount + 1)
			case markdownTableAddNumberColumn:
				number := uiText("序号")
				if index == 1 {
					number = "---"
				}
				if index > 1 {
					number = strconv.Itoa(index - 1)
				}
				values = append([]string{number}, values...)
			}
			result.WriteString(markdownTableLine(values))
		}
		result.WriteString(source[end:])
		next = result.String()
		if action == markdownTableColumnRight {
			cell.Column++
		}
		if action == markdownTableDeleteColumn {
			cell.Column = min(cell.Column, width-2)
		}
		if action == markdownTableAddNumberColumn {
			cell.Column = 0
		}
		if action == markdownTableNumberRows {
			cell.Row = amount - 1
		}
	default:
		return "", cell, false
	}
	if block.TableLayout != nil {
		layout := markdownTableLayoutAfterStructure(block, original, action, amount)
		delta := len(next) - len(source)
		next = next[:end+delta] + markdownTableTrailer(source, block, layout) + next[block.End+delta:]
	}
	if _, _, _, ok := markdownTableCellRange(next, cell); !ok {
		cell.Column = 0 // A short Markdown row can have implied cells at its end.
		if _, _, _, ok := markdownTableCellRange(next, cell); !ok {
			return "", cell, false
		}
	}
	return next, cell, true
}

func (row markdownTableRow) values(source string, width int) []string {
	values := make([]string, width)
	for i, column := range row.columns {
		values[i] = source[row.start+column.Start : row.start+column.End]
	}
	return values
}

func markdownTableLine(values []string) string {
	var result strings.Builder
	result.WriteByte('|')
	for _, value := range values {
		if value == "" {
			value = " "
		}
		result.WriteString(" " + value + " |")
	}
	return result.String()
}

type markdownTablePrompt struct {
	tab    *editorTab
	source string
	cell   components.MarkdownTableCell
	action markdownTableAction
	field  ui.Field
	open   bool
}

func (m *editorApp) markdownTableMenu(c ui.C, menu *ui.MenuItems, tab *editorTab, cell components.MarkdownTableCell) {
	menu.WidthRange(184, 250)
	source := tab.source.text.CommittedString()
	rows, width := simpleMarkdownTable(source, cell.SourceStart)
	editable := len(rows) > 0 && !tab.source.text.CompositionActive()
	if menu.Item(uiText("编辑单元格…")).Disabled(!editable).Clicked() {
		c.After(func() { m.openMarkdownCell(tab, cell) })
	}
	menu.Separator()
	for action, label := range markdownTableInsertLabels {
		kind := markdownTableAction(action)
		if menu.Item(uiText(label)).Disabled(!editable || kind == markdownTableRowAbove && cell.Row == 0).Clicked() {
			c.After(func() { m.editMarkdownTableStructure(tab, cell, kind, 1) })
		}
	}
	prompt := func(action markdownTableAction, amount int) {
		p := &markdownTablePrompt{tab: tab, source: source, cell: cell, action: action, open: true}
		p.field.SetText(strconv.Itoa(amount))
		m.markdownTablePrompt = p
	}
	menu.Sub(uiText("批量插入"), func(submenu *ui.MenuItems) {
		for action, label := range markdownTableInsertLabels {
			kind := markdownTableAction(action)
			if submenu.Item(uiText(label) + "…").Disabled(kind == markdownTableRowAbove && cell.Row == 0).Clicked() {
				c.After(func() { prompt(kind, 1) })
			}
		}
	}).Disabled(!editable)
	menu.Separator()
	if menu.Item(uiText("当前列自动编号…")).Disabled(!editable || len(rows) <= 2).Clicked() {
		c.After(func() { prompt(markdownTableNumberRows, max(2, cell.Row+1)) })
	}
	if menu.Item(uiText("在最左侧插入序号列")).Disabled(!editable).Clicked() {
		c.After(func() { m.editMarkdownTableStructure(tab, cell, markdownTableAddNumberColumn, 1) })
	}
	if menu.Item(uiText("清空当前单元格")).Disabled(!editable).Clicked() {
		c.After(func() { m.editMarkdownTableStructure(tab, cell, markdownTableClearCell, 1) })
	}
	menu.Separator()
	if menu.Item(uiText("删除当前行")).Destructive().Disabled(!editable || len(rows) <= 2).Clicked() {
		c.After(func() { m.editMarkdownTableStructure(tab, cell, markdownTableDeleteRow, 1) })
	}
	if menu.Item(uiText("删除当前列")).Destructive().Disabled(!editable || width <= 1).Clicked() {
		c.After(func() { m.editMarkdownTableStructure(tab, cell, markdownTableDeleteColumn, 1) })
	}
	if menu.Item(uiText("删除表格")).Destructive().Clicked() {
		c.After(func() { m.editMarkdownTableStructure(tab, cell, markdownTableDelete, 1) })
	}
}

func (m *editorApp) markdownTableQuantityDialog(c ui.C) {
	p := m.markdownTablePrompt
	if p == nil {
		return
	}
	closeDialog := func() {
		m.markdownTablePrompt = nil
		p.tab.markdownInput.focus = m.active == p.tab
	}
	if m.active != p.tab || p.tab.source.text.CommittedString() != p.source {
		closeDialog()
		return
	}
	label, title := "插入数量", "批量插入"
	minimum, maximum := 1, markdownTableMaxInsert
	if p.action == markdownTableNumberRows {
		rows, _ := simpleMarkdownTable(p.source, p.cell.SourceStart)
		label, title = "起始行（第 1 行为表头）", "当前列自动编号"
		minimum, maximum = 2, len(rows)-1
	} else {
		title = markdownTableInsertLabels[p.action]
	}
	submitted := false
	amount, err := strconv.Atoi(strings.TrimSpace(p.field.Text()))
	valid := err == nil && amount >= minimum && amount <= maximum
	ui.ModalWith(c, &p.open, uiText(title), ui.ModalSpec{Width: 360}, func() {
		field := ui.TextField(c.Part("amount"), &p.field, uiText(label), "").FillWidth().AutoFocus()
		submitted = field.Submitted()
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			c.After(closeDialog)
		}
		if ui.Button(c.Part("apply"), uiText("应用")).Disabled(!valid).Clicked() || submitted && valid {
			c.After(func() {
				closeDialog()
				m.editMarkdownTableStructure(p.tab, p.cell, p.action, amount)
			})
		}
	})
	if !p.open {
		closeDialog()
	}
}
