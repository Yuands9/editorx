package editor

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
)

func TestMarkdownTableStructureFromMenus(t *testing.T) {
	const source = "前文\n\n| 事项 | 状态 |\n| :--- | ---: |\n| A\\|B | 待办 |\n| 复核 | 完成 |\n\n后文"
	m := newEditorApp()
	tab := m.addTab(document{saved: source}, "表格操作.md")
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	expect := func(contains string) {
		t.Helper()
		if got := tab.source.text.CommittedString(); !strings.Contains(got, contains) ||
			!strings.HasPrefix(got, "前文\n\n") || !strings.HasSuffix(got, "\n\n后文") {
			t.Fatalf("table = %q, want fragment %q with neighbors intact", got, contains)
		}
	}
	table := func() { t.Helper(); check(session.ClickLabel("button:表格操作")) }
	item := func(label string) { t.Helper(); check(session.ClickLabel("menuitem:" + label)) }
	markdownLiveClick(t, session, tab, strings.Index(source, "待办"))
	table()
	item("批量插入")
	item("向上插入表格行…")
	check(session.ClickLabel("textfield:插入数量"))
	_, err := session.Driver().ShortcutChord(gfx.ModifierControl, 'a')
	check(err)
	check(session.Type("2"))
	check(session.ClickLabel("button:应用"))
	expect("| :--- | ---: |\n|   |   |\n|   |   |\n| A\\|B | 待办 |")
	check(session.Keys("Ctrl+Z"))
	if got := tab.source.text.CommittedString(); got != source {
		t.Fatalf("one undo = %q, want %q", got, source)
	}

	markdownLiveClick(t, session, tab, strings.Index(source, "待办"))
	table()
	item("向左插入表格列")
	expect("| :--- | --- | ---: |\n| A\\|B |   | 待办 |")
	table()
	item("删除当前列")
	expect("| :--- | ---: |\n| A\\|B | 待办 |")
	current := tab.source.text.CommittedString()
	caret, ok := tab.markdown.View.CaretAtSource(strings.Index(current, "待办"))
	if !ok {
		t.Fatal("cannot locate the table cell")
	}
	check(session.RightClick(caret.X+2, caret.Y+caret.Height/2))
	item("清空当前单元格")
	expect("| A\\|B |   |")
	table()
	item("当前列自动编号…")
	check(session.ClickLabel("textfield:起始行（第 1 行为表头）"))
	_, err = session.Driver().ShortcutChord(gfx.ModifierControl, 'a')
	check(err)
	check(session.Type("3"))
	check(session.ClickLabel("button:应用"))
	expect("| A\\|B |   |\n| 复核 | 1 |")
	table()
	item("在最左侧插入序号列")
	expect("| 序号 | 事项 | 状态 |\n| --- | :--- | ---: |\n| 1 | A\\|B |   |\n| 2 | 复核 | 1 |")
	table()
	item("删除当前行")
	expect("| 序号 | 事项 | 状态 |\n| --- | :--- | ---: |\n| 1 | A\\|B |   |")
	table()
	item("删除表格")
	if got := tab.source.text.CommittedString(); got != "前文\n\n后文" {
		t.Fatalf("table deletion left %q", got)
	}
	if _, err := session.Driver().ShortcutChord(gfx.ModifierControl, 'z'); err != nil {
		t.Fatal(err)
	}
	expect("| 1 | A\\|B |   |")
}

func TestMarkdownTableActionsKeepQuotedAndShortRows(t *testing.T) {
	const source = "前文\n\n> | 一 | 二 | 三 |\n> | --- | :---: | ---: |\n> | A\\|B | 短行 |\n\n后文"
	start := strings.Index(source, "> | 一")
	cell := components.MarkdownTableCell{SourceStart: start, Row: 1, Column: 2}
	got, _, ok := changeMarkdownTable(source, cell, markdownTableClearCell, 1)
	if want := strings.Replace(source, "短行 |", "短行 |   |", 1); !ok || got != want {
		t.Fatalf("clearing an implied cell = %q, want %q", got, want)
	}
	cell.Row, cell.Column = 0, 0
	got, _, ok = changeMarkdownTable(source, cell, markdownTableDeleteRow, 1)
	const promoted = "前文\n\n> | A\\|B | 短行 |   |\n> | --- | :---: | ---: |\n\n后文"
	if !ok || got != promoted {
		t.Fatalf("promoting a quoted data row = %q, want %q", got, promoted)
	}
}
