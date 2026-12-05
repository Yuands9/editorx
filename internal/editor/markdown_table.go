package editor

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type markdownCellEdit struct {
	tab     *editorTab
	cell    components.MarkdownTableCell
	source  string
	columns int
	field   ui.Field
	open    bool
	problem string
}

type markdownTableRow struct {
	start, end int
	columns    []text.Range
}

type markdownTableAction uint8

const (
	markdownTableRowBelow markdownTableAction = iota
	markdownTableColumnRight
)

func simpleMarkdownTable(source string, offset int) ([]markdownTableRow, int) {
	var doc markdown.Document
	doc.Parse(source)
	for _, block := range doc.Blocks {
		if block.Start != offset || block.Kind != markdown.Table || block.Level != 0 {
			continue
		}
		var rows []markdownTableRow
		position := block.Start
		for line := range strings.SplitSeq(source[block.Start:block.End], "\n") {
			line = strings.TrimSuffix(line, "\r")
			quote := markdown.QuotePrefixUpTo(line, block.Quote)
			columns := markdownTableColumns(line[quote:])
			if len(columns) != block.Columns {
				return nil, 0
			}
			rows = append(rows, markdownTableRow{start: position + quote, end: position + len(line), columns: columns})
			position += len(line) + 1
		}
		return rows, block.Columns
	}
	return nil, 0
}

func markdownTableCellRange(source string, cell components.MarkdownTableCell) (start, end, width int, ok bool) {
	rows, width := simpleMarkdownTable(source, cell.SourceStart)
	row := cell.Row
	if row > 0 {
		row++
	}
	if row < 0 || row >= len(rows) || cell.Column < 0 || cell.Column >= width {
		return 0, 0, 0, false
	}
	selected := rows[row].columns[cell.Column]
	return rows[row].start + selected.Start, rows[row].start + selected.End, width, true
}

func changeMarkdownTable(source string, cell components.MarkdownTableCell, action markdownTableAction) (string, components.MarkdownTableCell, bool) {
	rows, width := simpleMarkdownTable(source, cell.SourceStart)
	row := cell.Row + 1
	if row < 1 || row >= len(rows) || cell.Column < 0 || cell.Column >= width {
		return "", cell, false
	}
	var next string
	if action == markdownTableRowBelow {
		at := rows[row].end
		lineStart := strings.LastIndexByte(source[:rows[row].start], '\n') + 1
		next = source[:at] + "\n" + source[lineStart:rows[row].start] + "|" + strings.Repeat("   |", width) + source[at:]
		cell.Row++
		cell.Column = 0
	} else {
		var result strings.Builder
		previous := 0
		for index, line := range rows {
			at := line.start + line.columns[cell.Column].End
			for at < line.end && (source[at] == ' ' || source[at] == '\t') {
				at++
			}
			separator := " |"
			if at < line.end && source[at] == '|' {
				at++
				separator = ""
			}
			value := " "
			if index == 1 {
				value = "---"
			}
			result.WriteString(source[previous:at])
			result.WriteString(separator + " " + value + " |")
			previous = at
		}
		result.WriteString(source[previous:])
		next = result.String()
		cell.Column++
	}
	if _, _, _, ok := markdownTableCellRange(next, cell); !ok {
		return "", cell, false
	}
	return next, cell, true
}

func markdownTableColumns(line string) []text.Range {
	const padding = " \t"
	trimmed := strings.TrimLeft(line, padding)
	columnStart := len(line) - len(trimmed)
	if strings.HasPrefix(trimmed, "|") {
		columnStart++
	}
	var columns []text.Range
	add := func(start, end int) {
		value := strings.TrimLeft(line[start:end], padding)
		start = end - len(value)
		columns = append(columns, text.Range{Start: start, End: start + len(strings.TrimRight(value, padding))})
	}
	for i := columnStart; i < len(line); i++ {
		switch line[i] {
		case '\\':
			i++
		case '|':
			add(columnStart, i)
			columnStart = i + 1
		}
	}
	if strings.TrimSpace(line[columnStart:]) != "" {
		add(columnStart, len(line))
	}
	return columns
}

func (m *editorApp) openMarkdownCell(tab *editorTab, cell components.MarkdownTableCell) {
	if m.active != tab || tab.source.readOnly || tab.protection != nil || m.interactionBlocked() {
		return
	}
	editor := tab.source.text
	source := editor.CommittedString()
	if editor.CompositionActive() || source != tab.markdown.Source {
		return
	}
	start, end, width, ok := markdownTableCellRange(source, cell)
	if !ok {
		m.fail(errors.New(uiText("这个表格结构需在 Markdown 源码中编辑")))
		return
	}
	edit := &markdownCellEdit{tab: tab, cell: cell, source: source, columns: width, open: true}
	edit.field.SetText(source[start:end])
	m.markdownCell = edit
}

func (edit *markdownCellEdit) updatedSource(value string) (string, error) {
	editor := edit.tab.source.text
	if edit.source != editor.CommittedString() || editor.CompositionActive() {
		return "", errors.New(uiText("Markdown 源码已变化，请重新打开单元格"))
	}
	start, end, _, ok := markdownTableCellRange(edit.source, edit.cell)
	if !ok || strings.ContainsAny(value, "\r\n") {
		return "", errors.New(uiText("单元格只能输入一行 Markdown"))
	}
	value = strings.TrimSpace(value)
	if value == edit.source[start:end] {
		return edit.source, nil
	}
	next := edit.source[:start] + value + edit.source[end:]
	newStart, newEnd, _, ok := markdownTableCellRange(next, edit.cell)
	if !ok || next[newStart:newEnd] != value {
		return "", errors.New(uiText("此内容会改变表格结构，请用反斜杠转义竖线，或切换到源码编辑"))
	}
	return next, nil
}

func (edit *markdownCellEdit) apply(value string) error {
	next, err := edit.updatedSource(value)
	if err != nil {
		return err
	}
	replaceMarkdownTableSource(edit.tab.source.text, edit.source, next)
	return nil
}

func replaceMarkdownTableSource(editor *text.Editor, source, next string) {
	if source == next {
		return
	}
	start, end, value := trimHistoryReplacement(source, 0, len(source), next)
	editor.BreakUndoGroup()
	editor.ReplaceRange(text.Range{Start: editor.RuneIndex(start), End: editor.RuneIndex(end)}, value)
	editor.BreakUndoGroup()
}

func (m *editorApp) markdownCellDialog(c ui.C) {
	edit := m.markdownCell
	if edit == nil {
		return
	}
	if edit.tab != m.active {
		m.markdownCell = nil
		return
	}
	submitted := false
	ui.ModalWith(c, &edit.open, uiText("编辑 Markdown 单元格"), ui.ModalSpec{Width: 440}, func() {
		field := ui.TextField(c, &edit.field, uiText("单元格内容"), "").FillWidth().AutoFocus()
		submitted = field.Submitted()
		field.OnKey(func(event gfx.KeyEvent) gfx.EventResult {
			editor := edit.field.GetEditor()
			if event.Release || event.Key != gfx.KeyTab || event.Modifiers&^gfx.ModifierShift != 0 ||
				editor == nil || editor.CompositionActive() {
				return gfx.EventResult{}
			}
			step := 1
			if event.Modifiers == gfx.ModifierShift {
				step = -1
			}
			m.submitMarkdownCell(edit, step)
			return gfx.EventResult{Handled: true, Repaint: true}
		})
		ui.Text(c, uiText("Tab / Shift+Tab 切换单元格")).Muted().FontSize(12)
		if edit.problem != "" {
			ui.Wrap(c, edit.problem).Color(m.theme.Danger).FontSize(12)
		}
	}, func() {
		if ui.Button(c, uiText("取消")).Ghost().Clicked() {
			edit.open = false
		}
		if ui.Button(c, uiText("应用")).Clicked() || submitted {
			c.After(func() { m.submitMarkdownCell(edit, 0) })
		}
	})
	if !edit.open {
		m.markdownCell = nil
	}
}

func (m *editorApp) submitMarkdownCell(edit *markdownCellEdit, step int) {
	editor := edit.field.GetEditor()
	if m.markdownCell != edit || editor == nil || editor.CompositionActive() {
		return
	}
	source, err := edit.updatedSource(editor.CommittedString())
	if err != nil {
		edit.problem = err.Error()
		m.invalidator.Invalidate()
		return
	}
	if step != 0 {
		index := edit.cell.Row*edit.columns + edit.cell.Column + step
		if index >= 0 {
			next := edit.cell
			next.Row, next.Column = index/edit.columns, index%edit.columns
			if step > 0 && next.Column == 0 {
				if _, _, _, ok := markdownTableCellRange(source, next); !ok {
					expanded, cell, ok := changeMarkdownTable(source, edit.cell, markdownTableRowBelow)
					if ok {
						source, next = expanded, cell
					}
				}
			}
			if start, end, _, ok := markdownTableCellRange(source, next); ok {
				m.commitMarkdownTableCell(edit, source)
				value := source[start:end]
				edit.cell, edit.source, edit.problem = next, source, ""
				edit.field.SetText(value)
				edit.field.Select(0, utf8.RuneCountInString(value))
				return
			}
		}
	}
	m.commitMarkdownTableCell(edit, source)
	m.markdownCell = nil
}

func (m *editorApp) commitMarkdownTableCell(edit *markdownCellEdit, source string) {
	replaceMarkdownTableSource(edit.tab.source.text, edit.source, source)
	m.status = uiText("Markdown 单元格已更新")
	m.invalidator.Invalidate()
}

func (m *editorApp) editMarkdownTableStructure(tab *editorTab, cell components.MarkdownTableCell, action markdownTableAction) {
	if tab != m.active || tab.source.readOnly || tab.source.text.CompositionActive() || m.interactionBlocked() {
		return
	}
	source := tab.source.text.CommittedString()
	if source != tab.markdown.Source {
		return
	}
	next, focus, ok := changeMarkdownTable(source, cell, action)
	if !ok {
		m.fail(errors.New(uiText("这个表格结构需在 Markdown 源码中编辑")))
		return
	}
	replaceMarkdownTableSource(tab.source.text, source, next)
	tab.markdown.Source = next
	if tab.markdownInput.live.enabled {
		if start, _, _, ok := markdownTableCellRange(next, focus); ok {
			tab.source.text.MoveTo(tab.source.text.RuneIndex(start), false)
			tab.markdownInput.focus = true
			tab.markdownInput.live.changed()
		}
	} else {
		m.openMarkdownCell(tab, focus)
	}
	m.invalidator.Invalidate()
}
