package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/ui"
)

const workbookMaxRows = 1048576
const workbookMaxColumns = 16384

type workbookGrid struct {
	book                  *officeWorkbook
	loading               *ui.EffectState[*officeWorkbook, int]
	sheetID, issue        string
	undo, redo            []workbookGridEdit
	revision, next, saved int
	snapshotRevision      int
}

type workbookGridCell struct {
	position      tableCell
	before, after *officeCell
}

type workbookGridEdit struct {
	sheetID       string
	cells         []workbookGridCell
	before, after int
}

func (office *officeDocument) startWorkbookGrid() {
	state := &workbookGrid{}
	if office.state.Dirty {
		state.saved = -1
	}
	office.grid = state
	original, snapshot := office.workbook, office.state.Snapshot
	state.loading = ui.NewEffect[*officeWorkbook, int](func(ctx context.Context) (*officeWorkbook, error) {
		if len(snapshot) > 0 {
			book := &officeWorkbook{}
			if err := json.Unmarshal(snapshot, book); err != nil {
				return nil, err
			}
			return book, ctx.Err()
		}
		if original == nil {
			return nil, errors.New(uiText("无法读取 XLSX 工作簿"))
		}
		source, err := original()
		if err != nil {
			return nil, err
		}
		book := *source
		book.Sheets = maps.Clone(source.Sheets)
		for id, sheet := range source.Sheets {
			copy := *sheet
			copy.Cells = maps.Clone(sheet.Cells)
			book.Sheets[id] = &copy
		}
		return &book, ctx.Err()
	})
}

func (grid *workbookGrid) cellValue(position tableCell) string {
	cells := grid.book.Sheets[grid.sheetID].Cells[position.row]
	cell := cells[position.column]
	if cell == nil {
		return ""
	}
	if cell.Formula != "" {
		return cell.Formula
	}
	if value, ok := cell.Value.(bool); ok {
		return strings.ToUpper(strconv.FormatBool(value))
	}
	if cell.Value == nil {
		return ""
	}
	return fmt.Sprint(cell.Value)
}

func workbookCellValue(prior *officeCell, value string) *officeCell {
	cell := &officeCell{}
	if prior != nil {
		*cell = *prior
	}
	cell.Value, cell.Type, cell.Formula, cell.Rich = nil, 0, "", nil
	switch {
	case strings.HasPrefix(value, "=") && len(value) > 1:
		cell.Formula = value
	case strings.HasPrefix(value, "'"):
		cell.Value, cell.Type = value[1:], 1
	case value == "":
	case strings.EqualFold(value, "true") || strings.EqualFold(value, "false"):
		cell.Value, cell.Type = strings.EqualFold(value, "true"), 3
	default:
		number, err := strconv.ParseFloat(value, 64)
		if err == nil && !math.IsNaN(number) && !math.IsInf(number, 0) && (prior != nil && prior.Type == 2 || !strings.HasPrefix(value, "0") || value == "0" || strings.HasPrefix(value, "0.")) {
			cell.Value, cell.Type = number, 2
		} else {
			cell.Value, cell.Type = value, 1
		}
	}
	return cell
}

func (office *officeDocument) replaceWorkbookGrid(first tableCell, values [][]string) error {
	grid := office.grid
	sheet := grid.book.Sheets[grid.sheetID]
	if first.row+len(values) > workbookMaxRows {
		return errors.New(uiText("粘贴超出工作表行数限制"))
	}
	edit := workbookGridEdit{sheetID: grid.sheetID, before: grid.revision, after: grid.next + 1}
	for row, contents := range values {
		if first.column+len(contents) > workbookMaxColumns {
			return errors.New(uiText("粘贴超出工作表列数限制"))
		}
		for column, value := range contents {
			position := tableCell{first.row + row, first.column + column}
			if grid.cellValue(position) != value {
				prior := sheet.Cells[position.row][position.column]
				edit.cells = append(edit.cells, workbookGridCell{position: position, before: prior, after: workbookCellValue(prior, value)})
			}
		}
	}
	if len(edit.cells) == 0 {
		return nil
	}
	grid.next++
	if len(grid.undo) >= 100 {
		grid.undo = slices.Delete(grid.undo, 0, 1)
	}
	grid.undo = append(grid.undo, edit)
	grid.redo = nil
	office.applyWorkbookGrid(edit, true)
	return nil
}

func (office *officeDocument) applyWorkbookGrid(edit workbookGridEdit, forward bool) {
	grid := office.grid
	sheet := grid.book.Sheets[edit.sheetID]
	lastRow := -1
	for _, change := range edit.cells {
		row, column := change.position.row, change.position.column
		if row != lastRow {
			if current := sheet.Cells[row]; current != nil {
				sheet.Cells[row] = maps.Clone(current)
			} else {
				sheet.Cells[row] = make(map[int]*officeCell)
			}
			lastRow = row
		}
		cell := change.before
		if forward {
			cell = change.after
		}
		if cell == nil {
			delete(sheet.Cells[row], column)
		} else {
			sheet.Cells[row][column] = cell
		}
		sheet.RowCount = max(sheet.RowCount, min(workbookMaxRows, row+2))
		sheet.ColumnCount = max(sheet.ColumnCount, min(workbookMaxColumns, column+2))
	}
	grid.revision = edit.before
	if forward {
		grid.revision = edit.after
	}
	office.state.Dirty = grid.revision != grid.saved
	office.revision++
}

func (office *officeDocument) moveWorkbookGridHistory(redo bool) {
	grid := office.grid
	from, to := &grid.undo, &grid.redo
	if redo {
		from, to = to, from
	}
	if len(*from) == 0 {
		return
	}
	edit := (*from)[len(*from)-1]
	*from = slices.Delete(*from, len(*from)-1, len(*from))
	*to = append(*to, edit)
	office.applyWorkbookGrid(edit, redo)
}

func (office *officeDocument) syncWorkbookGrid() error {
	if office.grid == nil || office.grid.book == nil || office.grid.snapshotRevision == office.grid.revision {
		return nil
	}
	snapshot, err := json.Marshal(office.grid.book)
	if err == nil {
		office.state.Snapshot = snapshot
		office.grid.snapshotRevision = office.grid.revision
	}
	return err
}

func (m *editorApp) workbookGridView(c ui.C, t *editorTab, blocked bool) {
	office, grid := t.office, t.office.grid
	if t.table == nil || t.table.owner != office {
		t.table = &spreadsheetViewState{owner: office, focusCell: true}
	}
	s := t.table
	if grid.loading != nil {
		ui.Effect(c.Part("load"), grid.loading, 0)
		if book, err, ready := grid.loading.Take(); ready {
			grid.loading = nil
			if err != nil {
				grid.issue = err.Error()
			} else {
				grid.book = book
			}
		}
	}
	var sheets []string
	if grid.book != nil {
		for _, id := range grid.book.Order {
			if sheet := grid.book.Sheets[id]; sheet != nil && sheet.Hidden == 0 {
				sheets = append(sheets, id)
			}
		}
	}
	var sheet *officeSheet
	if len(sheets) > 0 {
		if !slices.Contains(sheets, grid.sheetID) {
			grid.sheetID = sheets[0]
		}
		sheet = grid.book.Sheets[grid.sheetID]
	}
	paste := func() { m.pasteTableCells(t, office.replaceWorkbookGrid) }
	undo := func() { office.moveWorkbookGridHistory(false) }
	redo := func() { office.moveWorkbookGridHistory(true) }
	ui.Row(c.Part("tools")).FillWidth().Height(39).PadX(9).Gap(6).Items(ui.Center).Children(func() {
		if ui.Button(c.Part("advanced"), uiText("完整编辑")).Secondary().Height(29).Disabled(blocked || !m.webReady).Clicked() {
			c.After(func() {
				if !m.commitTableCell(t) {
					return
				}
				if err := office.syncWorkbookGrid(); err != nil {
					m.fail(err)
					return
				}
				office.grid, t.table = nil, nil
				m.openOffice(t)
			})
		}
		if sheet != nil {
			picked := grid.sheetID
			ui.Select(c.Part("worksheets"), &picked, sheets, func(id string) string { return grid.book.Sheets[id].Name }).
				Label(uiText("工作表")).Width(136).Height(29).Disabled(blocked || s.editing)
			if grid.sheetID != picked {
				grid.sheetID = picked
				s.active, s.anchor = tableCell{}, tableCell{}
				s.list = ui.ListState{}
				s.focusCell = true
			}
			m.spreadsheetActions(c.Part("actions"), t, grid.cellValue, blocked, paste, undo, redo)
		}
	})
	if sheet == nil {
		message := uiText("正在读取工作表…")
		if grid.issue != "" {
			message = grid.issue
		} else if grid.loading == nil {
			message = uiText("没有可显示的工作表")
		}
		ui.Wrap(c, message).FillWidth().Pad(14).Muted()
		return
	}
	m.spreadsheetGrid(c, t, max(sheet.RowCount, 1), max(sheet.ColumnCount, 1), grid.cellValue, blocked, paste, undo, redo)
}
