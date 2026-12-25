package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yuands9/editorx/internal/markdownoutput/exporthtml"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

func TestMarkdownTableHoverHandleSelectsWholeTable(t *testing.T) {
	const first = "| 第一张 | 状态 |\n| --- | --- |\n| 内容 | 完成 |"
	const second = "| 第二张 | 状态 |\n| --- | --- |\n| 内容 | 待办 |"
	source := "前文\n\n" + first + "\n\n" + second + "\n\n" + strings.Repeat("后续段落\n\n", 50)
	m := newEditorApp()
	tab := m.addTab(document{saved: source}, "选择表格.md")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	editor := tab.source.text
	start := strings.Index(source, second)
	table, ok := tab.markdown.View.TableBounds(start)
	if !ok {
		t.Fatal("second table was not drawn")
	}
	const handleLabel = "button:选中整张表格"
	check(s.Driver().Move(table.Right()+24, table.Y+table.Height/2))
	check(s.Frame())
	if _, err := s.Locate(handleLabel); err == nil {
		t.Fatal("the table handle appeared over the empty space beside the table")
	}
	check(s.Driver().Move(table.X+20, table.Bottom()-10))
	check(s.Frame())
	handle, err := s.Locate(handleLabel)
	check(err)
	if handle.Bounds.Right() > table.X || handle.Bounds.Y < table.Y-1 || handle.Bounds.Y > table.Y+14 {
		t.Fatalf("hover handle at %v is not at the table's top left %v", handle.Bounds, table)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "markdown-table-hover-handle.png")))
	}
	check(s.ClickLabel(handleLabel))
	check(s.Frame())
	selection := editor.Selection()
	from, end := editor.ByteOffset(selection.Start), editor.ByteOffset(selection.End)
	if editor.CommittedString() != source || from != start || end != start+len(second) ||
		!s.HasText("已选中整张表格") || tab.markdownInput.selectionToolbar.Width != 0 {
		t.Fatalf("click should select only the second table and show its tools, got selection %d:%d", from, end)
	}
	if after, _ := tab.markdown.View.TableBounds(start); after != table {
		t.Fatalf("showing the toolbar moved the table from %v to %v", table, after)
	}
	if toolbar := tab.markdownInput.tableToolbar; toolbar.Width == 0 || toolbar.Bottom() > table.Y || table.Y-toolbar.Bottom() > 10 {
		t.Fatalf("toolbar %v is not anchored directly above table %v", toolbar, table)
	}
	check(s.ClickLabel("button:自适应宽度"))
	block, _, whole := tab.markdownInput.currentMarkdownTableSelection()
	if !whole || block.Start != start || block.TableLayout == nil || !block.TableLayout.Fit || !s.HasText("已选中整张表格") {
		t.Fatal("applying a table layout must preserve the full selection")
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "markdown-table-whole-selection.png")))
	}
	beforeScroll := tab.markdownInput.tableToolbar
	tab.markdown.Offset += 40
	check(s.Frame())
	check(s.Frame())
	if after := tab.markdownInput.tableToolbar; after.Y != beforeScroll.Y-40 {
		t.Fatalf("table toolbar did not follow the document scroll: %v -> %v", beforeScroll, after)
	}
	cell, ok := tab.markdown.View.TableCellBounds(components.MarkdownTableCell{SourceStart: start, Row: 1})
	if !ok {
		t.Fatal("styled table cell was not drawn")
	}
	check(s.Click(cell.X+20, cell.Y+cell.Height/2))
	check(s.Frame())
	if _, selected, whole := tab.markdownInput.currentMarkdownTableSelection(); whole || selected.Row != 1 ||
		!s.HasText("第 2 行 · 第 1 列") {
		t.Fatal("clicking a cell did not return to cell editing")
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "markdown-table-floating-tools.png")))
	}
}

func TestMarkdownTableResizeAndStyle(t *testing.T) {
	const rawTable = "| 项目 | 状态 |\n| --- | --- |\n| 内容 | 待办 |"
	const source = rawTable + "\n\n后文"
	m := newEditorApp()
	tab := m.addTab(document{saved: source}, "表格布局.md")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	markdownLiveClick(t, s, tab, len("| 项"))
	editor := tab.source.text
	geometry := func(row, column int) gfx.Rect {
		t.Helper()
		bounds, ok := tab.markdown.View.TableCellBounds(components.MarkdownTableCell{Row: row, Column: column})
		if !ok {
			t.Fatal("table cell is missing")
		}
		return bounds
	}
	drag := func(x, y, dx, dy float32, expanded func() bool) {
		t.Helper()
		before := editor.CommittedString()
		check(s.Driver().Press(x, y, gfx.PointerButtonPrimary))
		check(s.Driver().Move(x+dx, y+dy))
		if editor.CommittedString() != before || !expanded() {
			t.Fatal("drag did not show a live layout preview with unchanged source")
		}
		check(s.Driver().Release(x+dx, y+dy, gfx.PointerButtonPrimary))
		if editor.CommittedString() == before {
			t.Fatal("drag did not save the layout")
		}
	}
	first := geometry(0, 0)
	drag(first.Right(), first.Y+first.Height/2, 56, 0, func() bool { return geometry(0, 0).Width >= first.Width+54 })
	wide := editor.CommittedString()
	body := geometry(1, 0)
	drag(body.X+body.Width/2, body.Bottom(), 0, 36, func() bool { return geometry(1, 0).Height >= body.Height+34 })
	resized := editor.CommittedString()
	check(s.Keys(testPrimaryKeys("Ctrl+Z")))
	if got := editor.CommittedString(); got != wide {
		t.Fatalf("resize undo = %q", got)
	}
	check(s.Keys(testPrimaryKeys("Ctrl+Y")))
	if got := editor.CommittedString(); got != resized {
		t.Fatalf("resize redo = %q", got)
	}
	_, parsed := markdownTableBlock(resized, 0)
	if parsed == nil || parsed.TableLayout == nil || parsed.TableContentEnd() != len(rawTable) ||
		parsed.TableLayout.Widths[0] < int(first.Width)+54 || parsed.TableLayout.Heights[1] < int(body.Height)+34 {
		t.Fatalf("saved Markdown did not retain the table dimensions: %q", resized)
	}
	check(s.Frame())
	check(s.ClickLabel("button:自适应宽度"))
	check(s.Frame())
	if last := geometry(0, 1); last.Right() < tab.markdownInput.bounds.Right()-2 {
		t.Fatalf("fit width ended at %v inside %v with source %q", last.Right(), tab.markdownInput.bounds, editor.CommittedString())
	}
	check(s.ClickLabel("button:表格样式"))
	check(s.ClickLabel("menuitem:标题列"))
	check(s.ClickLabel("button:表格样式"))
	check(s.ClickLabel("menuitem:标题行"))
	check(s.ClickLabel("button:表格样式"))
	check(s.ClickLabel("menuitem:配色方案"))
	check(s.ClickLabel("menuitem:蓝色"))
	styled := editor.CommittedString()
	_, parsed = markdownTableBlock(styled, 0)
	if layout := parsed.TableLayout; !layout.Fit || !layout.HeaderCol || !layout.PlainHeader || layout.Heights[1] == 0 || layout.Accent != 1 {
		t.Fatalf("table style controls did not preserve the saved layout: %q", styled)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "markdown-table-resize.png")))
	}
	check(s.ClickLabel("button:表格样式"))
	check(s.ClickLabel("menuitem:恢复默认宽高"))
	_, parsed = markdownTableBlock(editor.CommittedString(), 0)
	if layout := parsed.TableLayout; layout.Fit || len(layout.Heights) != 0 || len(layout.Widths) != 0 || !layout.HeaderCol || !layout.PlainHeader {
		t.Fatalf("size reset affected the table style: %q", editor.CommittedString())
	}
	check(s.ClickLabel("button:表后继续"))
	check(s.Type("新段落"))
	if text := editor.CommittedString(); !strings.HasSuffix(text, "-->\n\n新段落\n\n后文") {
		t.Fatalf("writing after the table separated it from its layout: %q", text)
	}
	tab = m.addTab(document{saved: resized}, "重新打开.md")
	check(s.Frame())
	if width, height := geometry(0, 0).Width, geometry(1, 0).Height; width < first.Width+54 || height < body.Height+34 {
		t.Fatalf("reopened table lost its dimensions: %v × %v", width, height)
	}
}

func TestMarkdownTableLayoutTracksStructuralEdits(t *testing.T) {
	layout := markdown.TableLayout{Widths: []int{180, 120}, Heights: map[int]int{1: 64}, Accent: 1}
	source := "| A | B |\n| --- | --- |\n| a | b |\n" + layout.Comment() + "\n\n后文"
	cell := components.MarkdownTableCell{Row: 1}
	var ok bool
	source, _, ok = changeMarkdownTable(source, cell, markdownTableRowAbove, 1)
	if !ok {
		t.Fatal("inserting a row failed for a styled table")
	}
	source, _, ok = changeMarkdownTable(source, cell, markdownTableColumnLeft, 1)
	if !ok {
		t.Fatal("inserting a column failed for a styled table")
	}
	_, block := markdownTableBlock(source, 0)
	if got := block.TableLayout; got.Heights[1] != 0 || got.Heights[2] != 64 || got.Widths[0] != 0 || got.Widths[1] != 180 || got.Accent != 1 {
		t.Fatalf("layout did not move with rows and columns: %+v", got)
	}
	html, err := exporthtml.RenderMarkdown([]byte(source), nil)
	if err != nil || !strings.Contains(string(html), "<td>b</td>") || !strings.Contains(string(html), "<p>后文</p>") || strings.Contains(string(html), "editorx:table") {
		t.Fatalf("table metadata leaked into standard Markdown export: %v", err)
	}
	plain, _, ok := changeMarkdownTable(source, cell, markdownTableDelete, 1)
	if !ok || plain != "后文" {
		t.Fatalf("deleting the table left its layout behind: %q", plain)
	}
}

func TestMarkdownTableGridQuickActionsAndPaste(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "前文\n\n后文"}, "写作.md")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	markdownLiveClick(t, s, tab, len("前文"))
	check(s.ClickLabel("button:插入表格"))
	gridCell, err := s.Locate("button:3 行 × 3 列")
	check(err)
	check(s.Driver().Move(gridCell.Bounds.X+5, gridCell.Bounds.Y+5))
	if !s.HasText("3 行 × 3 列（含表头）") {
		t.Fatal("the hovered table dimensions are not shown")
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "markdown-table-grid.png")))
	}
	check(s.ClickLabel("button:3 行 × 3 列"))
	check(s.Frame())
	editor := tab.source.text
	block, cell, _ := tab.markdownInput.currentMarkdownTableSelection()
	if block == nil || block.Columns != 3 || cell.Row != 0 || cell.Column != 0 || !s.HasText("第 1 行 · 第 1 列") {
		t.Fatal("new table did not select the first heading and show its editing tools")
	}
	if _, ok := tab.markdown.View.TableCellBounds(cell); !ok {
		t.Fatal("the selected cell has no preview geometry")
	}
	check(s.Type("项目"))
	check(s.ClickLabel("button:下方加行"))
	check(s.Frame())
	check(s.ClickLabel("button:右侧加列"))
	check(s.Frame())
	block, cell, _ = tab.markdownInput.currentMarkdownTableSelection()
	if block == nil || block.Columns != 4 || cell.Row != 1 || cell.Column != 1 {
		t.Fatal("row and column actions did not select the inserted cells")
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "markdown-table-editing.png")))
	}
	beforePaste := editor.CommittedString()
	s.Driver().SetClipboard("甲|乙\t完成\t三\t四\n下一行\t待办\t五\t六")
	handled, err := s.Driver().ShortcutChord(gfx.ModifierControl, 'v')
	check(err)
	if !handled {
		t.Fatal("the Markdown editor did not handle paste")
	}
	pasted := editor.CommittedString()
	if !strings.Contains(pasted, "|   | 甲\\|乙 | 完成 | 三 | 四 |\n|   | 下一行 | 待办 | 五 | 六 |") ||
		!strings.HasSuffix(pasted, "\n\n后文") {
		t.Fatalf("clipboard data did not fill a rectangle: %q", pasted)
	}
	check(s.Keys("Ctrl+Z"))
	if editor.CommittedString() != beforePaste {
		t.Fatal("paste did not undo as one step")
	}
	check(s.Keys(testPrimaryKeys("Ctrl+Enter")))
	check(s.Type("继续写"))
	if got := editor.CommittedString(); !strings.HasSuffix(got, "\n\n继续写\n\n后文") {
		t.Fatalf("text typed after table did not land in its own paragraph: %q", got)
	}
}

func TestMarkdownSmallTableCanGrowAndReturnToWriting(t *testing.T) {
	m := newEditorApp()
	m.showFiles, m.showOutline = false, false
	tab := m.addTab(document{saved: "开头"}, "单列表格.md")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(480, 560))
	markdownLiveClick(t, s, tab, 0)
	check(s.ClickLabel("button:插入表格"))
	check(s.ClickLabel("button:1 行 × 1 列"))
	check(s.Frame())
	if toolbar := tab.markdownInput.tableToolbar; toolbar.Width == 0 || toolbar.Width >= markdownTableToolbarWide {
		t.Fatalf("narrow preview did not use compact table controls: %v", toolbar)
	}
	block, _, _ := tab.markdownInput.currentMarkdownTableSelection()
	if block == nil || block.Columns != 1 {
		t.Fatal("the smallest grid choice did not insert an editable table")
	}
	tableStart := block.Start
	check(s.Type("项目"))
	check(s.ClickLabel("button:下方加行"))
	check(s.Type("第一项"))
	check(s.ClickLabel("button:表后继续"))
	check(s.Type("正文"))
	got := tab.source.text.CommittedString()
	from, through, _, ok := markdownTableCellRange(got, components.MarkdownTableCell{SourceStart: tableStart, Row: 1})
	if !ok || got[from:through] != "第一项" || !strings.HasSuffix(got, "\n\n正文") {
		t.Fatalf("the table and paragraph were not edited independently: %q", got)
	}
}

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
