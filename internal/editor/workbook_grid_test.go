package editor

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/xuri/excelize/v2"
)

func TestWorkbookGridEditsAndSavesOriginalWorkbook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "native.xlsx")
	if err := os.WriteFile(path, sampleWorkbook(t), 0600); err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	m.load(path)
	s := openTestSession(t, m)
	if err := s.WaitFor(func(app.Snapshot) bool { return m.active.office.grid != nil && m.active.office.grid.book != nil }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	tab := m.active
	grid := tab.office.grid
	if grid == nil || grid.book == nil {
		t.Fatal("native workbook grid did not load")
	}
	if err := tab.office.replaceWorkbookGrid(tableCell{1, 0}, [][]string{{"'0023", "=SUM(1,2)"}}); err != nil {
		t.Fatal(err)
	}
	if grid.cellValue(tableCell{1, 1}) != "=SUM(1,2)" || !tab.modified() {
		t.Fatal("formula edit was not retained")
	}
	tab.office.moveWorkbookGridHistory(false)
	if grid.cellValue(tableCell{1, 0}) != "12" || tab.modified() {
		t.Fatal("undo did not restore saved state")
	}
	tab.office.moveWorkbookGridHistory(true)
	state := tab.office.snapshotSession()
	if len(state.Snapshot) == 0 || !state.NativeTable {
		t.Fatal("native draft was not captured")
	}
	if err := saveOfficeFile(&tab.doc, tab.office, path, nil); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(saved))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	value, _ := book.GetCellValue("Sheet1", "A2")
	formula, _ := book.GetCellFormula("Sheet1", "B2")
	preserved, _ := book.GetCellValue("第二张表", "A1")
	style, _ := book.GetCellStyle("Sheet1", "A1")
	if value != "0023" || formula != "SUM(1,2)" || preserved != "保留内容" || style == 0 || tab.modified() {
		t.Fatalf("saved values = %q %q %q style %d", value, formula, preserved, style)
	}
}
