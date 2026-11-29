package editor

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const tableColumnWidth = float32(132)
const tableRowHeaderWidth = float32(56)
const tableClipboardLimit = 1 << 20

type spreadsheetViewState struct {
	owner         *officeDocument
	sourceMode    bool
	data          *delimitedTable
	loading       *ui.EffectState[*delimitedTable, int]
	loadSource    string
	loadSeparator rune
	active        tableCell
	anchor        tableCell
	list          ui.ListState
	field         ui.Field
	original      string
	editing       bool
	focusEdit     bool
	focusCell     bool
	viewportWidth float32
}

func (s *spreadsheetViewState) delimited(c ui.C, t *editorTab) *delimitedTable {
	separator := ','
	if t.format() == "TSV" {
		separator = '\t'
	}
	content := t.source.text.CommittedString()
	if s.data != nil && s.data.separator == separator && s.data.source == content {
		return s.data
	}
	if len(content) < backgroundTextBytes {
		s.data = readDelimitedTable(content, separator)
		s.loading, s.loadSource = nil, ""
		return s.data
	}
	if s.loading == nil || s.loadSource != content || s.loadSeparator != separator {
		s.data = nil
		s.loadSource, s.loadSeparator = content, separator
		s.loading = ui.NewEffect[*delimitedTable, int](func(ctx context.Context) (*delimitedTable, error) {
			return readDelimitedTableContext(ctx, content, separator), ctx.Err()
		})
	}
	ui.Effect(c, s.loading, 0)
	if data, err, done := s.loading.Take(); done {
		s.loading, s.loadSource = nil, ""
		if err == nil {
			s.data = data
		}
	}
	return s.data
}

func (s *spreadsheetViewState) startEdit(value string) {
	s.field.SetText(value)
	s.field.Select(0, s.field.GetEditor().RuneCount())
	s.original, s.editing, s.focusEdit = value, true, true
}

func (m *editorApp) commitTableCell(t *editorTab) bool {
	s := t.table
	if s == nil || !s.editing {
		return true
	}
	if s.field.GetEditor().CompositionActive() {
		m.fail(errors.New(uiText("请先完成中文选词，再保存文件")))
		return false
	}
	if value := s.field.Text(); value != s.original {
		values := [][]string{{value}}
		var err error
		if s.owner != nil && s.owner == t.office {
			err = s.owner.replaceWorkbookGrid(s.active, values)
		} else if s.data != nil {
			err = s.data.replace(t.source.text, s.active, values)
		} else {
			err = errors.New(uiText("表格内容已变化，请重试"))
		}
		if err != nil {
			m.fail(err)
			return false
		}
	}
	s.editing, s.focusEdit, s.focusCell = false, false, true
	return true
}

func (m *editorApp) delimitedTableView(c ui.C, t *editorTab, blocked bool) {
	if t.table == nil {
		t.table = &spreadsheetViewState{focusCell: true, sourceMode: len(t.source.text.CommittedString()) >= largeTextThreshold}
	}
	s := t.table
	showText := s.sourceMode || t.search.open
	var data *delimitedTable
	if !showText {
		data = s.delimited(c.Part("parse"), t)
	} else if s.loading != nil {
		s.loading, s.loadSource = nil, ""
	}
	paste := func() {
		m.pasteTableCells(t, func(first tableCell, values [][]string) error { return data.replace(t.source.text, first, values) })
	}
	undo := func() { t.source.text.Undo() }
	redo := func() { t.source.text.Redo() }
	ui.Row(c.Part("tools")).FillWidth().Height(39).PadX(9).Gap(6).Items(ui.Center).Children(func() {
		label := uiText("文本视图")
		icon := codeIcon
		if s.sourceMode {
			label, icon = uiText("表格视图"), tableViewIcon
		}
		if ui.Button(c.Part("toggle"), label).Icon(icon).Secondary().Height(29).Disabled(blocked).Clicked() {
			c.After(func() {
				if m.commitTableCell(t) {
					s.sourceMode = !s.sourceMode
					t.source.focus, s.focusCell = s.sourceMode, !s.sourceMode
				}
			})
		}
		if showText || data == nil || data.issue != nil {
			return
		}
		m.spreadsheetActions(c.Part("actions"), t, data.cell, blocked, paste, undo, redo)
	})
	if !showText && data == nil {
		ui.Text(c, uiText("正在读取表格…")).FillWidth().Pad(14).Muted()
		return
	}
	if !showText && data.issue != nil {
		ui.Wrap(c.Part("parse-error"), uiText("表格格式有误，可切换到文本视图修正。")+" "+data.issue.Error()).FillWidth().Pad(14).Color(m.theme.Danger)
	}
	if showText || data.issue != nil {
		m.sourceEditor(c.Part("raw"), t, blocked).FillWidth().Grow(1).MinHeight(0)
		return
	}
	rows, columns := len(data.rows)+1, max(data.columns+1, 1)
	m.spreadsheetGrid(c, t, rows, columns, data.cell, blocked, paste, undo, redo)
}

func (m *editorApp) spreadsheetActions(c ui.C, t *editorTab, value func(tableCell) string, blocked bool, paste, undo, redo func()) {
	s := t.table
	if ui.Button(c.Part("edit"), uiText("编辑单元格")).Secondary().Height(29).Disabled(blocked || s.editing).Clicked() {
		s.startEdit(value(s.active))
	}
	for _, action := range []struct {
		id, label string
		click     func()
	}{
		{"copy", "复制", func() { m.copyTableCells(s, value) }},
		{"paste", "粘贴", paste},
		{"undo", "撤销", func() { undo(); s.focusCell = true }},
		{"redo", "重做", func() { redo(); s.focusCell = true }},
	} {
		button := ui.Button(c.Part(action.id), uiText(action.label)).Secondary().Height(29).Disabled(blocked || s.editing)
		if action.id == "copy" {
			button.Icon(copyIcon)
		}
		if button.Clicked() {
			c.After(action.click)
		}
	}
	ui.Slot(c).Grow(1)
	if ui.Button(c.Part("save"), uiText("保存")).Icon(saveIcon).Height(29).Disabled(blocked).Clicked() {
		c.After(func() { m.saveTab(t, false) })
	}
}

func (m *editorApp) spreadsheetGrid(c ui.C, t *editorTab, rows, columns int, value func(tableCell) string, blocked bool, paste, undo, redo func()) {
	s := t.table
	s.active.row, s.active.column = min(s.active.row, rows-1), min(s.active.column, columns-1)
	s.anchor.row, s.anchor.column = min(s.anchor.row, rows-1), min(s.anchor.column, columns-1)
	if s.editing {
		ui.Row(c.Part("value")).FillWidth().PadX(8).PadY(4).Gap(7).Items(ui.Center).Children(func() {
			ui.Text(c, tableCellName(s.active)).FontSize(12).Muted()
			field := ui.TextArea(c.Part("cell"), &s.field, uiText("单元格内容"), "").Grow(1).MinWidth(0).Height(56)
			if !blocked {
				field.OnKey(func(event gfx.KeyEvent) gfx.EventResult {
					if event.Release || s.field.GetEditor().CompositionActive() {
						return gfx.EventResult{}
					}
					if event.Key == gfx.KeyEscape {
						s.editing, s.focusCell = false, true
						return gfx.EventResult{Handled: true, Repaint: true}
					}
					if event.Key == gfx.KeyEnter && event.Modifiers == 0 {
						m.commitTableCell(t)
						return gfx.EventResult{Handled: true, Repaint: true}
					}
					return gfx.EventResult{}
				})
			}
			if s.focusEdit && !blocked {
				s.focusEdit = false
				field.AutoFocus()
			}
			if ui.Button(c.Part("commit"), uiText("确认")).Height(29).Disabled(blocked).Clicked() {
				c.After(func() { m.commitTableCell(t) })
			}
			if ui.Button(c.Part("cancel"), uiText("取消")).Outline().Height(29).Disabled(blocked).Clicked() {
				s.editing, s.focusCell = false, true
			}
		})
	}
	s.list.RowWidth = tableRowHeaderWidth + float32(columns)*tableColumnWidth
	offset := s.list.ScrollX()
	width := s.viewportWidth
	if width <= 0 {
		width = c.Bounds().Width
	}
	width = max(width, tableColumnWidth)
	left := max(0, int((offset-tableRowHeaderWidth)/tableColumnWidth))
	right := min(columns, left+int(width/tableColumnWidth)+3)
	if !s.editing {
		ui.Row(c.Part("selection")).FillWidth().Height(30).PadX(11).Gap(10).Items(ui.Center).Children(func() {
			ui.Text(c, tableCellName(s.active)).FontSize(12).Bold().Shrink(0)
			ui.Text(c, tableDisplayValue(value(s.active))).FontSize(12).Muted().MinWidth(0).Ellipsis()
		})
	}
	list := ui.List(c.Part("grid"), &s.list, rows+1, func(row ui.ListRow) {
		index := row.Index - 1
		row.Element.Height(28).Gap(0).Children(func() {
			label := ""
			if index >= 0 {
				label = strconv.Itoa(index + 1)
			}
			m.gridHeading(row.C.Part("row-number"), label, tableRowHeaderWidth)
			if left > 0 {
				ui.Slot(row.C.Part("leading")).Width(float32(left) * tableColumnWidth).Shrink(0)
			}
			for col := left; col < right; col++ {
				cell := tableCell{row: index, column: col}
				context := row.C.KeyInt(col)
				if index < 0 {
					m.gridHeading(context, tableColumnName(col), tableColumnWidth)
					continue
				}
				selected := cell.row >= min(s.anchor.row, s.active.row) && cell.row <= max(s.anchor.row, s.active.row) &&
					cell.column >= min(s.anchor.column, s.active.column) && cell.column <= max(s.anchor.column, s.active.column)
				box := ui.Row(context).Width(tableColumnWidth).Height(28).Shrink(0).PadX(7).Items(ui.Center).
					Border(1, m.theme.Border).
					HitWith(ui.ID(context), tableCellName(cell), gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked}).
					Hover(ui.Look{}.Background(m.theme.Hover)).
					Focus(ui.Look{}.Border(m.theme.Ring))
				if selected {
					box.Background(m.theme.Selection)
				}
				if s.focusCell && cell == s.active && !s.editing && !blocked {
					s.focusCell = false
					box.AutoFocus()
				}
				box.Children(func() {
					ui.Text(context, tableDisplayValue(value(cell))).FontSize(13).MinWidth(0).Ellipsis()
				})
				if box.Clicked() && !blocked {
					extend, edit := box.ClickModifiers()&ui.Shift != 0, box.DoubleClicked()
					c.After(func() {
						if m.commitTableCell(t) {
							s.active = cell
							if !extend {
								s.anchor = cell
							}
							if edit {
								s.startEdit(value(cell))
							}
						}
					})
				}
			}
		})
	}).FillWidth().Grow(1).MinHeight(0).Scrollbars().Label(uiText("表格单元格"))
	list.DrawOver(func(d *ui.DrawContext) {
		if s.viewportWidth != d.Rect.Width {
			s.viewportWidth = d.Rect.Width
			d.Canvas.RequestFrame()
		}
	})
	if blocked || s.editing {
		return
	}
	for _, movement := range []struct {
		key      string
		row, col int
	}{{"left", 0, -1}, {"right", 0, 1}, {"up", -1, 0}, {"down", 1, 0}, {"tab", 0, 1}} {
		for _, modifiers := range []gfx.Modifiers{0, ui.Shift} {
			if !list.Shortcut(modifiers, movement.key) {
				continue
			}
			col := movement.col
			if movement.key == "tab" && modifiers == ui.Shift {
				col = -1
			}
			s.active = tableCell{row: max(0, min(rows-1, s.active.row+movement.row)), column: max(0, min(columns-1, s.active.column+col))}
			if modifiers == 0 || movement.key == "tab" {
				s.anchor = s.active
			}
			s.list.ScrollIntoView(s.active.row + 1)
			x := tableRowHeaderWidth + float32(s.active.column)*tableColumnWidth
			if x < offset {
				s.list.ScrollToX(x)
			} else if x+tableColumnWidth > offset+width {
				s.list.ScrollToX(x + tableColumnWidth - width)
			}
			s.focusCell = true
		}
	}
	if list.Shortcut(0, "f2") || list.Shortcut(0, "enter") {
		s.startEdit(value(s.active))
	}
	if list.Shortcut(ui.Primary, "c") {
		c.After(func() { m.copyTableCells(s, value) })
	}
	if list.Shortcut(ui.Primary, "v") {
		c.After(paste)
	}
	if list.Shortcut(ui.Primary, "z") {
		c.After(func() { undo(); s.focusCell = true })
	}
	if list.Shortcut(ui.Primary, "y") || list.Shortcut(ui.Primary|ui.Shift, "z") {
		c.After(func() { redo(); s.focusCell = true })
	}
}

func (m *editorApp) gridHeading(c ui.C, label string, width float32) {
	ui.Row(c).Width(width).Height(28).Shrink(0).Items(ui.Center).Justify(ui.Center).
		Background(m.theme.Card).Border(1, m.theme.Border).Children(func() {
		ui.Text(c, label).Muted().FontSize(12)
	})
}

func tableColumnName(column int) string {
	var letters [12]byte
	i := len(letters)
	for column++; column > 0; column = (column - 1) / 26 {
		i--
		letters[i] = byte('A' + (column-1)%26)
	}
	return string(letters[i:])
}

func tableCellName(cell tableCell) string {
	return tableColumnName(cell.column) + strconv.Itoa(cell.row+1)
}

func tableDisplayValue(value string) string {
	if end := strings.IndexByte(value, '\n'); end >= 0 {
		return value[:end] + " ↵"
	}
	return value
}

func (m *editorApp) copyTableCells(s *spreadsheetViewState, value func(tableCell) string) {
	first := tableCell{row: min(s.anchor.row, s.active.row), column: min(s.anchor.column, s.active.column)}
	last := tableCell{row: max(s.anchor.row, s.active.row), column: max(s.anchor.column, s.active.column)}
	if (last.row - first.row + 1) > tableClipboardLimit/(last.column-first.column+1) {
		m.fail(errors.New(uiText("所选单元格过多，请分批复制")))
		return
	}
	if first == last {
		cell := value(first)
		if strings.ContainsAny(cell, "\t\r\n") {
			cell = writeTableRecord([]string{cell}, '\t')
		}
		err := app.SetClipboardText(cell)
		if err != nil {
			m.fail(err)
		}
		s.focusCell = true
		return
	}
	var output strings.Builder
	row := make([]string, last.column-first.column+1)
	for index := first.row; index <= last.row; index++ {
		if index > first.row {
			output.WriteByte('\n')
		}
		for column := range row {
			row[column] = value(tableCell{row: index, column: first.column + column})
		}
		output.WriteString(writeTableRecord(row, '\t'))
	}
	if err := app.SetClipboardText(output.String()); err != nil {
		m.fail(err)
	}
	s.focusCell = true
}

func (m *editorApp) pasteTableCells(t *editorTab, apply func(tableCell, [][]string) error) {
	s := t.table
	value, err := app.ClipboardText()
	if err != nil {
		m.fail(err)
		return
	}
	if len(value) > 16<<20 {
		m.fail(errors.New(uiText("剪贴板表格过大，请分批粘贴")))
		return
	}
	values, err := tableClipboardRows(value)
	if err != nil {
		m.fail(err)
		return
	}
	first := tableCell{row: min(s.anchor.row, s.active.row), column: min(s.anchor.column, s.active.column)}
	last := first
	for _, row := range values {
		last.column = max(last.column, first.column+len(row)-1)
	}
	last.row = max(first.row, first.row+len(values)-1)
	if (last.row - first.row + 1) > tableClipboardLimit/(last.column-first.column+1) {
		m.fail(errors.New(uiText("剪贴板表格过大，请分批粘贴")))
		return
	}
	if err := apply(first, values); err != nil {
		m.fail(err)
		return
	}
	s.active, s.anchor, s.focusCell = first, last, true
}
