package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestSearchResultsKeepPreviousRunsAndClear(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "first hit\nsecond hit\nfirst again", eol: "LF"}, "sample.log")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	search := func(query string) {
		tab.openSearch()
		tab.search.field.SetText(query)
		m.findAll(tab, false)
		check(s.Frame())
	}
	search("first")
	original := &m.results.groups[0].lines[0]
	search("second")
	search("no match")
	r := &m.results
	if r.total != 0 || len(r.history) != 2 || len(r.rows) != 3 || r.history[0].query != "first" ||
		r.history[1].query != "second" || &r.history[0].groups[0].lines[0] != original {
		t.Fatal("previous runs must keep their original matches even when the latest run has none")
	}
	check(s.ClickLabel("结果搜索词 first"))
	check(s.DoubleClickLabel("结果 sample.log 行 1 列 1"))
	selection := tab.source.text.Selection()
	if tab.source.text.String()[selection.Start:selection.End] != "first" || r.query != "no match" {
		t.Fatal("an older match should navigate without replacing the current search run")
	}
	check(s.ClickLabel("button:收起搜索结果"))
	check(s.ClickLabel("button:展开搜索结果"))
	if len(r.history) != 2 || r.history[0].collapsed {
		t.Fatal("hiding the panel should preserve the open history group")
	}
	check(s.ClickLabel("button:清空搜索结果"))
	if r.hasRuns() || r.open || len(r.rows) != 0 || r.jump.pane != nil {
		t.Fatal("clear must release current and historical results")
	}
	for index := 0; index < searchHistoryRunLimit+3; index++ {
		search(fmt.Sprintf("query %d", index))
	}
	if len(r.history) != searchHistoryRunLimit || r.history[0].query != "query 2" {
		t.Fatal("the oldest runs must be evicted when the history reaches its limit")
	}
}

func TestSearchResultsLineGroupingAndScroll(t *testing.T) {
	m := newEditorApp()
	m.addTab(document{saved: strings.Repeat("<fee_type>USD</fee_type> "+strings.Repeat(" ", 180)+"\n", 48)}, "sample.log")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(1100, 750))
	openSearchForTest(t, s, "fee_type")
	check(s.ClickLabel("查找当前文档全部"))
	r := &m.results
	if r.total != 96 || len(r.rows) != 50 || len(r.groups[0].lines[0].marks) != 2 {
		t.Fatal("expected two highlights per source row and the original total")
	}
	if _, err := s.Locate("横向滚动搜索结果"); err != nil {
		t.Fatal("the result list needs a horizontal scrollbar for long lines", err)
	}
	if directory := os.Getenv("VIVA_PREVIEW_DIR"); directory != "" {
		check(s.Screenshot(filepath.Join(directory, "search-results-grouped.png")))
		m.setLightMode(true)
		check(s.Frame())
		check(s.Screenshot(filepath.Join(directory, "search-results-grouped-light.png")))
	}
	check(s.ClickLabel("结果搜索词 fee_type"))
	if !r.collapsed || len(r.rows) != 1 {
		t.Fatal("search heading did not hide its children")
	}
	check(s.ClickLabel("结果搜索词 fee_type"))
	check(s.ClickLabel("结果分组 sample.log"))
	if r.collapsed || !r.groups[0].collapsed || len(r.rows) != 2 {
		t.Fatal("file heading did not fold its rows")
	}
	check(s.ClickLabel("结果分组 sample.log"))
	check(s.DoubleClickLabel("结果 sample.log 行 1 列 2"))
	if got := m.active.source.text.Selection(); got.Start != 1 || got.End != len("<fee_type") {
		t.Fatalf("row double-click did not select the first hit: %+v", got)
	}
	check(s.ClickLabel("复制搜索结果"))
	if report := s.Driver().Clipboard(); strings.Count(report, "行 1:") != 1 || !strings.Contains(report, "<fee_type>USD</fee_type>") {
		t.Fatal("the clipboard should include one source line with both matches")
	}
}

func TestSearchResultsSelectionAndClipboard(t *testing.T) {
	m := newEditorApp()
	source := "\t甲 中文一\n乙 中文二\n" + strings.Repeat("中文填充\n", 45) + "最后一行 中文\n"
	tab := m.addTab(document{saved: source}, "select.log")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	shortcut := func(key rune) {
		t.Helper()
		handled, err := s.Driver().ShortcutChord(testPrimary, key)
		check(err)
		if !handled {
			t.Fatalf("Ctrl+%c was not handled", key)
		}
	}
	openSearchForTest(t, s, "中文")
	check(s.ClickLabel("查找当前文档全部"))
	tab.source.text.MoveTo(0, false)
	check(s.Frame())
	first, err := s.Locate("结果 select.log 行 1 列 4")
	check(err)
	second, err := s.Locate("结果 select.log 行 2 列 3")
	check(err)
	cell := m.results.cellWidth
	excerptX := first.Bounds.X + 40 + float32(m.results.lineDigits+4)*cell
	y1, y2 := first.Bounds.Y+first.Bounds.Height/2, second.Bounds.Y+second.Bounds.Height/2
	x1, x2 := excerptX+7*cell, excerptX+11*cell // after tab+'甲 ', then after '中文'
	drag := func(startX, startY, endX, endY float32) {
		t.Helper()
		check(s.Driver().Press(startX, startY, gfx.PointerButtonPrimary))
		check(s.Driver().Move(endX, endY))
		check(s.Driver().Release(endX, endY, gfx.PointerButtonPrimary))
	}
	drag(x1, y1, x2, y1)
	shortcut('c')
	if got := s.Driver().Clipboard(); got != "中文" {
		t.Fatalf("mouse selection copied %q, want 中文 (selection: %+v)", got, m.results.selection)
	}
	drag(excerptX+3*cell, y2, x1, y1)
	shortcut('c')
	if got := s.Driver().Clipboard(); got != "中文一\n行 2\t乙 " {
		t.Fatalf("reverse multiline selection copied %q (selection: %+v)", got, m.results.selection)
	}
	check(s.ClickLabel("结果 select.log 行 1 列 4"))
	if tab.source.text.Caret() != 0 || !m.results.list.HasFocus() {
		t.Fatal("a single click must leave focus on the results without moving the source caret")
	}
	shortcut('a')
	shortcut('c')
	if report := s.Driver().Clipboard(); !strings.Contains(report, "\t甲 中文一") || !strings.Contains(report, "最后一行 中文") {
		t.Fatalf("select all did not copy the full result report: %q", report)
	}
	check(s.DoubleClickLabel("结果 select.log 行 2 列 3"))
	if result := tab.source.text.Selection(); result.Start == result.End || tab.search.current != 1 {
		t.Fatalf("double-click did not reveal the second match: %+v", result)
	}
	shortcut('a')
	shortcut('c')
	if got := s.Driver().Clipboard(); got != source {
		t.Fatalf("after navigation Ctrl+A and Ctrl+C should act on the editor, got %q", got)
	}
}

func TestLargeEditGroupedSearchResultsReveal(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := os.Getenv("VIVA_SEARCH_RESULTS_LOG")
	expectedHits, expectedLines := 4, 2
	if path == "" {
		path = filepath.Join(t.TempDir(), "sample.out")
		line := "INFO " + strings.Repeat("日志", 50) + "\r\n"
		source := "start\r\n<fee_type>CNY</fee_type>\r\n" + strings.Repeat(line, 2400) + "<fee_type>USD</fee_type>\r\n"
		check(os.WriteFile(path, []byte(source), 0600))
	} else {
		expectedHits, expectedLines = 9410, 4705
	}
	page, err := readLargeTextPage(path, 0, -1, "", "")
	check(err)
	m := newEditorApp()
	tab := m.openLoadedFile(openedEditorFile{doc: document{path: path}, largeText: &page})
	defer tab.largeText.close()
	s := openTestSession(t, m)
	check(s.ClickLabel("button:打开完整编辑"))
	check(s.WaitFor(func(app.Snapshot) bool { return tab.largeText.editing != nil }, 5*time.Second))
	check(s.Keys(testPrimaryKeys("ctrl+end")))
	edit := tab.largeText.editing
	if edit.position.caret != edit.revision.size {
		t.Fatal("fixture caret should start at the end of the log")
	}
	check(s.ClickLabel("button:查找"))
	check(s.Type("fee_type"))
	check(s.ClickLabel("button:查找当前文档全部"))
	check(s.WaitFor(func(app.Snapshot) bool { return m.results.open }, 5*time.Second))
	g := &m.results.groups[0]
	if m.results.total != expectedHits || len(g.lines) != expectedLines {
		t.Fatalf("expected %d hits across %d source lines, got %d hits across %d lines", expectedHits, expectedLines, m.results.total, len(g.lines))
	}
	first := g.lines[0]
	if len(first.marks) != 2 {
		t.Fatal("both hits on the first result row should be marked")
	}
	check(s.DoubleClickLabel(fmt.Sprintf("结果 %s 行 %d 列 %d", tab.title(), first.number, first.column)))
	check(s.Frame())
	begin, end := edit.position.rangeOffsets()
	hit := g.stream.hits[0]
	if begin != int64(hit.span.Start) || end != int64(hit.span.End) {
		t.Fatal("document selection did not move to the first result")
	}
	top, bottom := tab.source.view.Code.VisibleLines()
	if number := first.number - edit.viewport.line - 1; number < top || number > bottom {
		t.Fatalf("selected result line %d is outside the visible editor rows %d–%d", first.number, edit.viewport.line+top+1, edit.viewport.line+bottom+1)
	}
	check(s.Keys(testPrimaryKeys("ctrl+end")))
	check(s.DoubleClickLabel(fmt.Sprintf("结果 %s 行 %d 列 %d", tab.title(), first.number, first.column)))
	if index, _ := edit.position.rangeOffsets(); index != int64(hit.span.Start) {
		t.Fatal("clicking the already selected result should reveal it again")
	}
	check(s.Driver().Key(gfx.KeyF3, 0))
	if tab.largeText.selectedResult != 1 || m.results.list.Selected() != 2 ||
		tab.source.view.Snapshot.CurrentMark == (text.Span{}) {
		t.Fatal("F3 must advance to the second hit without choosing a different row")
	}
	check(s.Driver().Click(edit.bounds.X+175, edit.bounds.Y+44))
	if m.results.list.Selected() >= 0 || tab.source.view.Snapshot.CurrentMark != (text.Span{}) ||
		edit.position.anchor != edit.position.caret || m.results.total != expectedHits {
		t.Fatal("a click outside the results must dismiss the active hit and retain the results")
	}
	height := edit.bounds.Height
	check(s.ClickLabel("button:收起搜索结果"))
	if !m.results.open || !m.results.panelCollapsed || edit.bounds.Height <= height {
		t.Fatal("collapsing should preserve the results and give the space back to the editor")
	}
	if _, err := s.Locate("搜索结果列表"); err == nil {
		t.Fatal("the collapsed results should not expose the list")
	}
	check(s.ClickLabel("button:展开搜索结果"))
	if m.results.panelCollapsed || m.results.total != expectedHits || edit.bounds.Height != height {
		t.Fatal("reopening should restore the same results and panel height")
	}
	check(s.DoubleClickLabel(fmt.Sprintf("结果 %s 行 %d 列 %d", tab.title(), first.number, first.column)))
	if start, end := edit.position.rangeOffsets(); start != int64(hit.span.Start) || end != int64(hit.span.End) {
		t.Fatal("the restored list should still navigate to its result")
	}
	if os.Getenv("VIVA_SEARCH_RESULTS_LOG") != "" {
		t.Logf("%d matches, %d displayed lines", m.results.total, len(g.lines))
	}
}
