package editor

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
)

func TestMarkdownLongMiddleTyping(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows native input snapshot")
	}
	dir := t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	store, err := openSessionStore(dir)
	check(err)
	m := newEditorApp()
	store.attach(m)
	pad := strings.Repeat("这是一个段落。\n\n", 3000)
	before := "# 开始\n\n" + pad + "# 中间\n\n甲"
	after := "乙\n\n" + pad
	original := before + after
	path := filepath.Join(dir, "长文.md")
	check(os.WriteFile(path, []byte(original), 0600))
	doc, err := readDocument(path)
	check(err)
	tab := m.addTab(doc, "长文.md")
	s := openTestSession(t, m)
	tab.jumpHeading(tab.headings[1])
	for range 6 {
		check(s.Frame())
	}
	markdownLiveClick(t, s, tab, len(before))
	live := &tab.markdownInput.live
	for _, key := range []string{"文", "A", "2"} {
		check(s.Type(key))
		check(s.Driver().Advance(4 * time.Millisecond))
	}
	state := live.nativeState()
	want := before + "文A2" + after
	if !live.batch || state.Insertion.Text == "" || state.Insertion.Join(state.Value) != want || !tab.modified() ||
		tab.source.text.ByteOffset(state.Selection.End) != len(before+"文A2") {
		t.Fatalf("native text or caret was stale, batch=%v, pending=%q", live.batch, state.Insertion.Text)
	}
	check(store.save())
	again, err := openSessionStore(dir)
	check(err)
	if again.windows[0].active.source.text.CommittedString() != want {
		t.Fatal("session omitted typing before the preview frame")
	}
	check(s.Driver().Advance(80 * time.Millisecond))
	if tab.markdown.Source != want || live.batch {
		t.Fatal("preview did not catch up after save")
	}
	live.undo(true)
	check(s.Frame())
	if tab.source.text.CommittedString() != original || tab.modified() {
		t.Fatal("undo did not restore the original paragraph")
	}
	for _, key := range []string{"文", "本", "字"} {
		check(s.Type(key))
		check(s.Driver().Advance(4 * time.Millisecond))
	}
	check(s.Compose("ni"))
	if tab.source.text.CommittedString() != before+"文本字"+after {
		t.Fatal("composition changed the committed snapshot")
	}
	check(s.Type("你"))
	check(s.Driver().Advance(80 * time.Millisecond))
	if tab.markdown.Source != before+"文本字你"+after || state.Insertion.Join(state.Value) != want {
		t.Fatal("IME commit lost a key or modified an earlier snapshot")
	}
}

func TestMarkdownLongResultPages(t *testing.T) {
	m := newEditorApp()
	src := strings.Repeat("命中\n\n", 10005)
	tab := m.addTab(document{saved: src, eol: "LF"}, "results.md")
	s := openTestSession(t, m)
	openSearchForTest(t, s, "命中")
	p := &tab.search.markdown
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	p.current = 9999
	check(s.Driver().Key(gfx.KeyF3, 0))
	if p.base+p.current != 10000 || p.matches[p.current].Start != 10000*len("命中\n") {
		t.Fatal("wrapped at the highlight limit")
	}
	tab.stepMarkdownPreviewSearch(-1)
	if p.current != 9999 || p.base != 0 {
		t.Fatal("previous page")
	}
	p.current = 0
	tab.stepMarkdownPreviewSearch(-1)
	if p.base+p.current != 10004 {
		t.Fatal("expected last match")
	}
	tab.search.wrap = false
	tab.stepMarkdownPreviewSearch(1)
	if p.base+p.current != 10004 {
		t.Fatal("ignored wrap setting")
	}
	check(s.ClickLabel("button:查找与替换"))
	check(s.Type("修改"))
	check(s.ClickLabel("button:替换"))
	if got := tab.source.text.String(); !strings.HasSuffix(got, "修改\n\n") || strings.Count(got, "命中") != 10004 {
		t.Fatal("replaced the wrong item")
	}
}

func TestMarkdownLongLimitSelection(t *testing.T) {
	prefix := strings.Repeat("段落\n\n", 120025)
	first := "唯**一**命中"
	src := prefix + first + "\n\n唯一命中"
	m := newEditorApp()
	tab := m.addTab(document{saved: src, eol: "LF"}, "limits.md")
	s := openTestSession(t, m)
	openSearchForTest(t, s, "唯一命中")
	for range 8 {
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	tab.search.replacing = true
	tab.search.replaceField.SetText("误改")
	m.replaceMarkdownPreview(tab, false)
	if tab.modified() || tab.previewBlocked != len(prefix) {
		t.Fatal("hidden replacement")
	}
	if err := s.ClickLabel("button:定位源码"); err != nil {
		t.Fatal(err)
	}
	sel := tab.source.text.Selection()
	if tab.search.open || tab.markdownMode != "编辑" || tab.source.text.ByteOffset(sel.Start) != len(prefix) || tab.source.text.ByteOffset(sel.End) != len(prefix)+len(first) {
		t.Fatal("lost formatted match on source jump")
	}
}

func TestMarkdownLongSearchReplaceAndUndo(t *testing.T) {
	prefix := "**定位词**\n\n" + strings.Repeat("一段中文\n\n", 20008)
	source := prefix + "[定位词](https://example.org/定位词)"
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "long.md")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	openSearchForTest(t, s, "定位词")
	if found := tab.search.markdown.matches; len(found) != 2 {
		t.Fatalf("visible text matches: %v", found)
	}
	check(s.ClickLabel("button:查找与替换"))
	check(s.Type("新名称"))
	check(s.ClickLabel("button:全部替换"))
	if got := tab.source.text.CommittedString(); got != strings.Replace(source, "定位词", "新名称", 2) {
		t.Fatal("partial replacement or link target changed")
	}
	if !tab.source.text.Undo() || tab.source.text.CommittedString() != source {
		t.Fatal("replace all must undo in one step")
	}
	check(s.Frame())
	check(s.Driver().Key(gfx.KeyF3, 0))
	for range 5 {
		check(s.Frame())
	}
	if tab.markdown.Offset <= 0 || tab.search.markdown.current != 1 {
		t.Fatal("next match did not reveal the tail")
	}
}

func TestMarkdownLongPositionAfterReclaimAndRestart(t *testing.T) {
	dir := t.TempDir()
	prefix := "# 第一节\n\n" + strings.Repeat("段落\n\n", 41010)
	source := prefix + "# 目标\n\n" + strings.Repeat("下面的段落\n\n", 60)
	path := filepath.Join(dir, "reading.md")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(os.WriteFile(path, []byte(source), 0600))
	store, err := openSessionStore(dir)
	check(err)
	m := newEditorApp()
	store.attach(m)
	doc, err := readDocument(path)
	check(err)
	tab := m.addTab(doc, "reading.md")
	s := openTestSession(t, m)
	tab.jumpHeading(tab.headings[1])
	for range 6 {
		check(s.Frame())
	}
	checkPosition := func(current *editorTab) {
		t.Helper()
		at, ok := current.markdown.View.SourceAtY(current.markdown.Source, current.markdown.Offset)
		if !ok || at != len(prefix) {
			t.Fatalf("reading at %d, want %d", at, len(prefix))
		}
	}
	checkPosition(tab)
	check(store.save())
	for range 3 {
		m.addTab(document{saved: "新内容", eol: "LF"}, "other.md")
		check(s.Frame())
	}
	if tab.markdown.Height() != 0 {
		t.Fatal("inactive layout was not reclaimed")
	}
	m.activate(tab)
	for range 6 {
		check(s.Frame())
	}
	checkPosition(tab)
	restored, err := openSessionStore(dir)
	check(err)
	window := restored.windows[0]
	again := openTestSession(t, window)
	check(again.Resize(1100, 700))
	for range 7 {
		check(again.Frame())
	}
	checkPosition(window.active)
}

func TestMarkdownSearchProjectionAndSplit(t *testing.T) {
	source := "# 标题\n\n分开这段**文字**。\n\n- [ ] 任务\n\n[链接](https://example.org)\n\n| 名称 | 数值 |\n|---|---|\n| 一 | 二 |\n\n" + strings.Repeat("示例文字\n\n", 8000)
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "split.md")
	s := openTestSession(t, m)
	at := strings.Index(source, "这段")
	markdownLiveClick(t, s, tab, at)
	if err := s.Driver().Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if tab.source.text.CommittedString() != source[:at]+"\n\n"+source[at:] {
		t.Fatal("paragraph did not split")
	}
	view := &tab.markdown.View
	index := components.MarkdownSearchView(tab.markdown.ParsedDocument(), tab.markdown.Style)
	plain := func(v *components.MarkdownView) string {
		return v.SelectedText(components.MarkdownSelection{Focus: v.TextLen()})
	}
	want := plain(index)
	if plain(view) != want || strings.Contains(want, "example.org") {
		t.Fatal("search projection differs from visible text")
	}
	task := view.Tasks()[0]
	tab.markdown.Relayout()
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if plain(view) != want || task != view.Tasks()[0] {
		t.Fatal("incremental split differs from complete layout")
	}
}
