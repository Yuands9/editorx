package editor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/text"
)

func TestDelimitedTablePreservesSourceAndUndo(t *testing.T) {
	source := "标识,\"原样\"\r\n\r\n001,\"中\r\n文\"\r\n2,末尾"
	editor := text.NewEditor(source)
	table := readDelimitedTable(source, ',')
	if table.issue != nil || len(table.rows) != 3 || table.cell(tableCell{1, 1}) != "中\n文" {
		t.Fatalf("unexpected CSV parse: %v, %v", table.issue, table.rows)
	}
	err := table.replace(editor, tableCell{1, 0}, [][]string{{"009", "中\n文"}, {"2", "含,逗号"}, {"003", "新行"}})
	if err != nil {
		t.Fatal(err)
	}
	want := "标识,\"原样\"\r\n\r\n009,\"中\r\n文\"\r\n2,\"含,逗号\"\n003,新行\n"
	if got := editor.CommittedString(); got != want {
		t.Fatalf("edited file = %q, want %q", got, want)
	}
	if !editor.Undo() || editor.CommittedString() != source || !editor.Redo() || editor.CommittedString() != want {
		t.Fatal("the pasted values were not a single undo step")
	}
}

func TestDelimitedTableUIEditsAndSavesTSV(t *testing.T) {
	path := filepath.Join(t.TempDir(), "表格.tsv")
	if err := os.WriteFile(path, []byte("编号\t状态\r\n001\t旧\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	m.load(path)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.ClickLabel("button:B2"))
	check(s.ClickLabel("button:编辑单元格"))
	field := &m.active.table.field
	field.SetText("新")
	check(s.ClickLabel("button:确认"))
	if m.active.source.text.CommittedString() != "编号\t状态\n001\t新\n" {
		t.Fatal("cell edit not applied")
	}
	check(s.ClickLabel("button:撤销"))
	if m.active.source.text.CommittedString() != "编号\t状态\n001\t旧\n" {
		t.Fatal("cell edit not undone")
	}
	check(s.ClickLabel("button:重做"))
	check(s.ClickLabel("button:A2"))
	s.Driver().SetClipboard("0007\t\"第一行\n第二行\"")
	check(s.Keys(testPrimaryKeys("Ctrl+V")))
	if got := m.active.source.text.CommittedString(); got != "编号\t状态\n0007\t\"第一行\n第二行\"\n" {
		t.Fatalf("pasted %q", got)
	}
	check(s.ClickLabel("button:复制"))
	if got := s.Driver().Clipboard(); got != "0007\t\"第一行\n第二行\"" {
		t.Fatalf("copied %q", got)
	}
	check(s.Keys(testPrimaryKeys("Ctrl+Z")))
	if !m.saveTab(m.active, false) {
		t.Fatal("table save failed")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "编号\t状态\r\n001\t新\r\n" {
		t.Fatalf("saved %q: %v", data, err)
	}
}
