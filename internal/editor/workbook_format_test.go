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

func TestRenamedWorkbookOpensAndSavesAsXLSX(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "工作簿.CSV")
	data := sampleWorkbook(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(os.WriteFile(path, data, 0600))
	m := newEditorApp()
	m.load(path)
	tab := m.active
	if tab == nil || tab.doc.path != path || tab.office == nil || tab.office.state.Kind != "xlsx" {
		t.Fatalf("renamed workbook did not open: %q", m.errorText)
	}
	restored := newEditorApp()
	restored.restoreSession(m.snapshotSession())
	if restored.active == nil || restored.active.office == nil || restored.active.office.state.Kind != "xlsx" {
		t.Fatal("session restore lost the workbook format")
	}
	s := openTestSession(t, m)
	check(s.WaitFor(func(app.Snapshot) bool { return tab.office.grid != nil && tab.office.grid.book != nil }, 5*time.Second))
	if !s.HasText("内容为 XLSX 工作簿，保存时请选择 .xlsx 文件名。") {
		t.Fatal("workbook view did not clarify the mismatched extension")
	}
	check(tab.office.replaceWorkbookGrid(tableCell{1, 0}, [][]string{{"edited"}}))
	savedAs := filepath.Join(dir, "工作簿.xlsx")
	check(s.Driver().QueueSaveFile(savedAs, nil))
	m.saveTab(tab, false)
	if tab.doc.path != savedAs || tab.modified() {
		t.Fatalf("ordinary save did not choose an XLSX destination: %q", m.errorText)
	}
	original, err := os.ReadFile(path)
	check(err)
	if !bytes.Equal(original, data) {
		t.Fatal("saving altered the original file with a mismatched extension")
	}
	book, err := excelize.OpenFile(savedAs)
	check(err)
	defer book.Close()
	value, err := book.GetCellValue("Sheet1", "A2")
	check(err)
	if value != "edited" {
		t.Fatalf("workbook edit was not saved: %q", value)
	}
}

func TestWorkbookFormatKeepsOrdinaryDelimitedFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "text.csv")
	const original = "PK,column\nhello,world\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := readEditorFile(path, "")
	if err != nil || file.office != nil || file.doc.saved != original {
		t.Fatalf("ordinary CSV was misdetected: %v", err)
	}
	file, err = decodeLinkedFile("linked.tsv", sampleWorkbook(t))
	if err != nil || file.office == nil || file.office.state.Kind != "xlsx" {
		t.Fatalf("renamed linked workbook was not detected: %v", err)
	}
	if _, err := decodeLinkedFile("word.csv", sampleDocx(t)); err == nil {
		t.Fatal("a Word package was accepted for a CSV filename")
	}
}
