package editor

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	uimarkdown "github.com/vivaui/viva/ui/markdown"
)

func TestFindDialogResultsAndNavigation(t *testing.T) {
	m := newTestEditorWithDocument()
	first := m.active
	first.source.replace("first 中文命中\n第二行 中文命中\n")
	second := m.addTab(document{saved: "# 中文命中\n\n这是内容", eol: "LF"}, "readme.md")
	m.activate(first)
	s := openTestSession(t, m)
	openSearchForTest(t, s, "中文命中")
	if _, err := s.Locate("查找当前文档全部"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("计数"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first.search.message, "2 个匹配") {
		t.Fatal("count failed")
	}
	header, err := s.Locate("拖动查找窗口")
	if err != nil {
		t.Fatal(err)
	}
	x, y := header.Bounds.X+20, header.Bounds.Y+10
	before := first.search.bounds
	if err := s.Driver().Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := s.Driver().Move(x-170, y+80); err != nil {
		t.Fatal(err)
	}
	if err := s.Driver().Release(x-170, y+80, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if first.search.bounds.X == before.X || first.search.bounds.Y == before.Y {
		t.Fatal("find dialog did not drag")
	}
	if err := s.ClickLabel("查找全部已打开文档"); err != nil {
		t.Fatal(err)
	}
	if !m.results.open || first.search.open || m.results.total != 3 || len(m.results.groups) != 2 {
		t.Fatalf("results failed: total=%d groups=%d", m.results.total, len(m.results.groups))
	}
	if err := s.DoubleClickLabel("结果 readme.md 行 1 列 3"); err != nil {
		t.Fatal(err)
	}
	if m.active != second {
		t.Fatal("result did not activate matching tab")
	}
	selected := second.source.text.Selection()
	if string([]rune(second.source.text.String())[selected.Start:selected.End]) != "中文命中" {
		t.Fatal("result selection incorrect")
	}
	if err := s.ClickLabel("复制搜索结果"); err != nil {
		t.Fatal(err)
	}
	if report := s.Driver().Clipboard(); !strings.Contains(report, "3 个匹配") || !strings.Contains(report, "readme.md") || !strings.Contains(report, "第二行 中文命中") {
		t.Fatal(report)
	}
	if err := s.ClickLabel("结果分组 readme.md"); err != nil {
		t.Fatal(err)
	}
	if !m.results.groups[1].collapsed {
		t.Fatal("result group did not collapse")
	}
	second.source.replace("# 中文命中\n\n新增 中文命中")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if m.results.total != 4 {
		t.Fatal("result counts did not refresh")
	}
	if err := s.ClickLabel("关闭搜索结果"); err != nil {
		t.Fatal(err)
	}
	if m.results.open {
		t.Fatal("result panel did not close")
	}
	// 关掉查找窗口后仍可用 F3。
	second.source.focus = true
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.Driver().Key(gfx.KeyF3, 0); err != nil {
		t.Fatal(err)
	}
	if second.search.current < 0 || second.search.open {
		t.Fatal("F3 requires dialog")
	}
}

func TestFindDialogIMEWrapAndNarrowWindow(t *testing.T) {
	m := newTestEditorWithDocument()
	tab := m.active
	tab.source.replace("中文 中文")
	s := openTestSession(t, m)
	openSearchForTest(t, s, "中文")
	if err := s.Resize(900, 560); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"搜索内容", "查找全部已打开文档", "关闭搜索"} {
		hit, err := s.Locate(name)
		if err != nil || hit.Bounds.X < 0 || hit.Bounds.X+hit.Bounds.Width > 900 || hit.Bounds.Y+hit.Bounds.Height > 560 {
			t.Fatalf("control clipped: %s %+v %v", name, hit, err)
		}
	}
	if err := s.ClickLabel("循环查找"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("上一个匹配"); err != nil {
		t.Fatal(err)
	}
	if tab.search.current != 0 || tab.search.message != "已到达文档边界" {
		t.Fatal("nonwrapping search wrapped")
	}
	if err := s.Driver().Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if tab.search.open {
		t.Fatal("Esc from dialog button failed")
	}
	if _, err := s.Driver().ShortcutChord(testPrimary, 'f'); err != nil {
		t.Fatal(err)
	}
	if err := s.Compose("nihao"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tab.search.query.Composition(); !ok {
		t.Fatal("dialog query IME unavailable")
	}
	if err := s.Type("你好"); err != nil {
		t.Fatal(err)
	}
	if tab.search.query.String() != "你好" || tab.source.text.String() != "中文 中文" {
		t.Fatal("IME changed source or query")
	}
	if err := s.ClickLabel("查找当前文档全部"); err != nil {
		t.Fatal(err)
	}
	if !m.results.open || m.results.total != 0 {
		t.Fatal("no-results panel missing")
	}
}

func TestSearchResultsVirtualizationAndClosedTabs(t *testing.T) {
	m := newTestEditorWithDocument()
	tab := m.active
	tab.source.replace(strings.Repeat("hit 中文\n", 12000))
	second := m.addTab(document{saved: "hit", eol: "LF"}, "second.txt")
	m.activate(tab)
	s := openTestSession(t, m)
	openSearchForTest(t, s, "hit")
	if err := s.ClickLabel("查找全部已打开文档"); err != nil {
		t.Fatal(err)
	}
	if m.results.total != 10000 || !m.results.truncated {
		t.Fatal("results not capped")
	}
	first, last := m.results.list.Visible()
	if m.results.files != 2 || len(m.results.groups[1].lines) != 1 {
		t.Fatal("first file hid a matching file beyond the display limit")
	}
	if last-first > 50 || len(m.results.rows) != 10003 {
		t.Fatal("result list not virtualized")
	}
	m.closeTab(second)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if len(m.results.groups) != 1 {
		t.Fatal("closed tab retained in results")
	}
	tab.source.replace("nothing")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.Driver().Advance(400 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if m.results.total != 0 || m.results.truncated {
		t.Fatal("stale result report")
	}
}

func TestJSONScrollSyncBothDirectionsAndToggle(t *testing.T) {
	m := newEditorApp()
	var source strings.Builder
	source.WriteString("{\n\"items\": [\n")
	for i := 0; i < 160; i++ {
		if i > 0 {
			source.WriteString(",\n")
		}
		fmt.Fprintf(&source, `{"id":%d,"name":"中文条目%d"}`, i, i)
	}
	source.WriteString("\n]}")
	tab := m.addTab(document{saved: source.String(), eol: "LF"}, "many.json")
	s := openTestSession(t, m)
	hit, err := s.Locate("代码编辑区")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Scroll(gfx.ScrollEvent{X: hit.Bounds.X + 80, Y: hit.Bounds.Y + 90, DeltaY: 460, Precise: true}); err != nil {
		t.Fatal(err)
	}
	left, right := &tab.source.view.Code, &tab.result.view.Code
	if left.ScrollY() == 0 || right.ScrollY() == 0 {
		t.Fatalf("wheel not synced left=%f right=%f", left.ScrollY(), right.ScrollY())
	}
	ratio := left.ScrollY() / left.MaxScrollY()
	if math.Abs(float64(right.ScrollY()/right.MaxScrollY()-ratio)) > 0.01 {
		t.Fatal("JSON ratios differ")
	}
	// 拖动真实滚动条也走同一联动，不只响应滚轮。
	var scrollbar gfx.Rect
	for _, h := range s.Driver().Snapshot().Hits {
		if h.ID == tab.source.view.Parts().At(0) {
			scrollbar = h.Bounds
			break
		}
	}
	if scrollbar.Height == 0 {
		t.Fatal("missing source scrollbar")
	}
	if err := s.Driver().Press(scrollbar.X+scrollbar.Width/2, scrollbar.Y+scrollbar.Height*0.35, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := s.Driver().Move(scrollbar.X+scrollbar.Width/2, scrollbar.Y+scrollbar.Height*0.55); err != nil {
		t.Fatal(err)
	}
	if err := s.Driver().Release(scrollbar.X+scrollbar.Width/2, scrollbar.Y+scrollbar.Height*0.55, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if math.Abs(float64(left.ScrollY()/left.MaxScrollY()-right.ScrollY()/right.MaxScrollY())) > 0.01 {
		t.Fatal("scrollbar drag not synced")
	}
	originalCaret := tab.source.text.Caret()
	right.SetScrollY(right.MaxScrollY() * 0.7)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if math.Abs(float64(left.ScrollY()/left.MaxScrollY()-0.7)) > 0.01 || originalCaret != tab.source.text.Caret() {
		t.Fatal("reverse sync moved caret or failed")
	}
	if err := s.ClickLabel("同步滚动"); err != nil {
		t.Fatal(err)
	}
	held := right.ScrollY()
	left.SetScrollY(left.MaxScrollY() * 0.1)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if right.ScrollY() != held {
		t.Fatal("disabled sync still scrolls")
	}
	if err := s.ClickLabel("同步滚动"); err != nil {
		t.Fatal(err)
	}
	left.SetScrollY(left.MaxScrollY())
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if math.Abs(float64(right.ScrollY()-right.MaxScrollY())) > 1 {
		t.Fatal("JSON bottoms not aligned")
	}
	// 编辑内容使结果重建时不能把左侧拉回顶部。
	tab.source.text.SetSelection(text.Range{Start: tab.source.text.RuneCount(), End: tab.source.text.RuneCount()})
	tab.source.text.Insert(" ")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if left.ScrollY() == 0 {
		t.Fatal("result refresh reset source scroll")
	}
	if err := s.ClickLabel("压缩"); err != nil {
		t.Fatal(err)
	}
	if right.MaxScrollY() == 0 || left.ScrollY() == 0 || strings.Contains(tab.result.text.String(), "\n") {
		t.Fatal("the single logical line should wrap without resetting source scroll")
	}
}

func TestMarkdownScrollSyncUsesSourceAnchors(t *testing.T) {
	m := newEditorApp()
	var source strings.Builder
	for i := 0; i < 75; i++ {
		fmt.Fprintf(&source, "## 标题 %d\n\n段落 **中文** 描述。\n\n- 条目 A\n- 条目 B\n\n", i)
	}
	tab := m.addTab(document{saved: source.String(), eol: "LF"}, "long.md")
	tab.markdownMode = "分屏"
	s := openTestSession(t, m)
	left := &tab.source.view.Code
	left.SetScrollY(left.MaxScrollY() * 0.4)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	offset, ok := left.OffsetAtY(left.ScrollY())
	expected, found := tab.markdown.View.YAtSource(source.String(), offset)
	if !ok || !found || math.Abs(float64(expected-tab.markdown.Offset)) > 2 {
		t.Fatalf("anchor mismatch %f %f", expected, tab.markdown.Offset)
	}
	tab.markdown.Offset = (tab.markdown.Height() - tab.previewHeight) * 0.7
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	offset, ok = tab.markdown.View.SourceAtY(source.String(), tab.markdown.Offset)
	expected, found = left.YAtOffset(offset)
	if !ok || !found || math.Abs(float64(expected-left.ScrollY())) > 2 {
		t.Fatal("reverse Markdown mapping failed")
	}
	tab.markdown.Offset = tab.markdown.Height() - tab.previewHeight
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if math.Abs(float64(left.ScrollY()-left.MaxScrollY())) > 1 {
		t.Fatal("Markdown bottoms not aligned")
	}
	before := tab.source.text.String()
	if err := s.Resize(900, 560); err != nil {
		t.Fatal(err)
	}
	if tab.source.text.String() != before {
		t.Fatal("sync modified document")
	}
}

func TestMarkdownPreviewWikiHeadingLinks(t *testing.T) {
	const title = "示例章节"
	const alias = "查看章节详情"
	source := "# 目录\n\n- [[#" + title + "]]\n- [[#" + title + "|" + alias + "]]\n- [[#未匹配标题]]\n\n" +
		"`[[#行内示例]]`\n\n\\[[#转义示例]]\n\n![[#嵌入示例]]\n\n```txt\n[[#代码示例]]\n```\n\n" +
		strings.Repeat("跳转前的目录正文。\n\n", 38) + "## " + title + "\n\n" + strings.Repeat("章节内容。\n\n", 32)
	for _, mode := range []string{"预览", "分屏"} {
		t.Run(mode, func(t *testing.T) {
			m := newEditorApp()
			m.showOutline = false
			tab := m.addTab(document{saved: source, eol: "LF"}, "anchors.md")
			tab.setMarkdownEditingClosed(true)
			tab.markdownMode = mode
			s := openTestSession(t, m)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(s.Resize(1100, 640))
			if count := tab.markdown.LinkCount(); count != 3 {
				t.Fatalf("rendered %d heading links, want 3", count)
			}
			clickLink := func(label string) {
				t.Helper()
				for _, hit := range s.Snapshot().Hits {
					if hit.Label == label && hit.Role == gfx.RoleLink {
						check(s.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2))
						return
					}
				}
				t.Fatalf("no visible heading link %q", label)
			}
			clickLink("未匹配标题")
			if !strings.Contains(m.status, "未匹配标题") || tab.markdown.Offset != 0 {
				t.Fatal("missing heading did not report the link target and keep position")
			}
			if mode == "预览" {
				clickLink(title)
			} else {
				clickLink(alias)
			}
			check(s.Frame())
			want := strings.Index(source, "## "+title)
			y, ok := tab.markdown.View.YAtSource(source, want)
			if actual := tab.source.text.ByteOffset(tab.source.text.Caret()); actual != want || !ok ||
				tab.markdown.Offset <= 0 || y < tab.markdown.Offset-2 || y > tab.markdown.Offset+tab.previewHeight || tab.modified() {
				t.Fatalf("heading jump failed: caret=%d, want=%d, preview=%f, heading=%f", actual, want, tab.markdown.Offset, y)
			}
		})
	}
}

func TestMarkdownOutlinePopupKeepsToolPanelOpen(t *testing.T) {
	m := newEditorApp()
	m.showFiles = false
	source := "# 首页\n\n" + strings.Repeat("用于滚动的段落。\n\n", 35) + "## 定位章节\n\n后续内容\n"
	tab := m.addTab(document{saved: source, eol: "LF"}, "outline.md")
	tab.markdownMode = "预览"
	m.ai.open = true
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(900, 560))
	if _, err := s.Locate("button:定位章节"); err == nil {
		t.Fatal("outline consumes inline width while the tool panel is open")
	}
	check(s.ClickLabel("button:文档大纲"))
	check(s.ClickLabel("button:定位章节"))
	if !m.ai.open || !m.showOutline || m.outlinePopup ||
		tab.source.text.ByteOffset(tab.source.text.Caret()) != strings.Index(source, "## 定位章节") {
		t.Fatal("floating outline did not jump or disturbed the persistent panels")
	}
	check(s.Keys(testPrimaryKeys("ctrl+alt+b")))
	_, err := s.Locate("button:定位章节")
	check(err)
	check(s.Keys("escape"))
	if m.outlinePopup {
		t.Fatal("Escape did not close the outline popover")
	}
	check(s.ClickLabel("button:收起 AI 助手"))
	_, err = s.Locate("button:定位章节")
	check(err)
}

func TestNarrowDocumentToolbarsKeepActionsReachable(t *testing.T) {
	m := newEditorApp()
	m.ai.open = true
	tab := m.addTab(document{saved: "{\"sample\":1}", eol: "LF"}, "narrow.json")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(900, 560))
	check(s.Frame())
	source, err := s.Locate("textfield:代码编辑区")
	check(err)
	result, err := s.Locate("textfield:JSON 处理结果")
	check(err)
	if result.Bounds.Y <= source.Bounds.Y || result.Bounds.X != source.Bounds.X {
		t.Fatal("the source and result are not stacked at the narrow width")
	}
	check(s.ClickLabel("button:2 空格"))
	if tab.jsonIndent != 2 {
		t.Fatal("indentation control was clipped by the tool panel")
	}
	before := tab.scroll.enabled
	check(s.ClickLabel("button:同步滚动"))
	if tab.scroll.enabled == before {
		t.Fatal("scroll sync was clipped by the tool panel")
	}
	check(s.Resize(1600, 800))
	check(s.Frame())
	source, err = s.Locate("textfield:代码编辑区")
	check(err)
	result, err = s.Locate("textfield:JSON 处理结果")
	check(err)
	if result.Bounds.X <= source.Bounds.X || result.Bounds.Y != source.Bounds.Y || tab.jsonIndent != 2 {
		t.Fatal("wide layout did not restore the side-by-side editors")
	}
	m.addTab(document{saved: "<main>Demo</main>", eol: "LF"}, "narrow.html")
	check(s.Resize(900, 560))
	check(s.Frame())
	_, err = s.Locate("button:刷新预览")
	check(err)
	_, err = s.Locate("button:保存并在浏览器打开")
	check(err)
}

func TestMarkdownPreviewSelectsAndCopiesRenderedText(t *testing.T) {
	const source = "# 示例\n\n正文 **粗体文字**\n\n下一段\n"
	for _, mode := range []string{"预览", "分屏"} {
		t.Run(mode, func(t *testing.T) {
			m := newEditorApp()
			m.showOutline = false
			tab := m.addTab(document{saved: source, eol: "LF"}, "select.md")
			tab.setMarkdownEditingClosed(true)
			tab.markdownMode = mode
			s := openTestSession(t, m)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			text := tab.markdown.View.SelectedText(uimarkdown.Selection{Focus: tab.markdown.TextLen()})
			start := strings.Index(text, "正文")
			end := strings.Index(text, "下一段") + len("下一段")
			if start < 0 || end < start {
				t.Fatal("could not find rendered text")
			}
			a, found := tab.markdown.CaretAt(start)
			b, endFound := tab.markdown.CaretAt(end)
			if !found || !endFound {
				t.Fatal("could not locate the drawn selection")
			}
			check(s.Press(a.X, a.Y+a.Height/2))
			check(s.Move(b.X, b.Y+b.Height/2))
			check(s.Release(b.X, b.Y+b.Height/2))
			if got := tab.markdown.SelectedText(); got != text[start:end] {
				t.Fatalf("mouse selected %q, expected %q", got, text[start:end])
			}
			handled, err := s.Driver().ShortcutChord(testPrimary, 'c')
			check(err)
			if !handled || s.Driver().Clipboard() != text[start:end] || tab.modified() {
				t.Fatalf("unexpected clipboard or document edit: %q", s.Driver().Clipboard())
			}
			check(s.RightClick(a.X+2, a.Y+a.Height/2))
			s.Driver().SetClipboard("")
			check(s.ClickLabel("menuitem:复制"))
			if s.Driver().Clipboard() != text[start:end] {
				t.Fatalf("context menu copied %q", s.Driver().Clipboard())
			}
			word, found := tab.markdown.CaretAt(strings.Index(text, "粗体文字") + len("粗体"))
			if !found {
				t.Fatal("could not locate formatted word")
			}
			check(s.DoubleClick(word.X, word.Y+word.Height/2))
			if tab.markdown.SelectedText() != "粗体文字" {
				t.Fatalf("double-click selected %q", tab.markdown.SelectedText())
			}
			handled, err = s.Driver().ShortcutChord(testPrimary, 'c')
			check(err)
			if !handled || s.Driver().Clipboard() != "粗体文字" || tab.modified() {
				t.Fatal("could not copy double-click selection")
			}
		})
	}
}

func TestWordOpensInBinaryPreview(t *testing.T) {
	path := filepath.Join(t.TempDir(), "文档.DOCX")
	if err := os.WriteFile(path, sampleDocx(t), 0600); err != nil {
		t.Fatal(err)
	}
	for _, ide := range []bool{false, true} {
		m := newEditorApp()
		if ide {
			m = newIDEEditorApp()
		}
		s := openTestSession(t, m)
		m.load(path)
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		tab := m.tabAtPath(path)
		if m.showError || tab == nil || tab.preview == nil || tab.preview.binary == nil || !tab.readOnlyPreview() {
			t.Fatalf("Word should open in a read-only binary tab: %t, %q", ide, m.errorText)
		}
	}
}

func TestJavaHeapDumpOpensInBinaryPreview(t *testing.T) {
	for _, sample := range []struct {
		name string
		size int64
		enc  textEncoding
	}{
		{name: "small.hprof"},
		{name: "large.HPROF", size: largeTextThreshold + 1, enc: utf8Encoding},
	} {
		t.Run(sample.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), sample.name)
			header := []byte("JAVA PROFILE 1.0.2\x00\x00\x00\x00\x08\x00\x00\x00\x00\x00\x00\x00\x00")
			if err := os.WriteFile(path, header, 0600); err != nil {
				t.Fatal(err)
			}
			if sample.size != 0 {
				if err := os.Truncate(path, sample.size); err != nil {
					t.Fatal(err)
				}
			}
			for _, m := range []*editorApp{newEditorApp(), newIDEEditorApp()} {
				s := openTestSession(t, m)
				m.loadWithEncoding(path, sample.enc)
				if err := s.WaitFor(func(app.Snapshot) bool { return m.showError || m.tabAtPath(path) != nil }, 3*time.Second); err != nil {
					t.Fatal(err)
				}
				if err := s.Frame(); err != nil {
					t.Fatal(err)
				}
				tab := m.tabAtPath(path)
				if m.showError || tab == nil || tab.preview == nil || tab.preview.binary == nil || tab.largeText != nil || !tab.readOnlyPreview() {
					t.Fatalf("expected a binary preview tab: %q", m.errorText)
				}
				preview := tab.preview.binary
				if tab.format() != heapDumpPreviewKind || preview.page.heapIDBytes != 8 || !s.HasText("JAVA PROFILE 1.0.2") ||
					!strings.Contains(preview.page.value, "4A 41 56 41") || len(preview.page.value) > binaryPageBytes*6 {
					t.Fatal("Java heap dump preview did not render the header and bounded byte view")
				}
				if sample.size > 0 {
					if err := s.ClickLabel("下一页"); err != nil {
						t.Fatal(err)
					}
					if err := s.WaitFor(func(app.Snapshot) bool { return preview.page.start == binaryPageBytes }, 3*time.Second); err != nil {
						t.Fatal(err)
					}
					if !strings.HasPrefix(preview.page.value, "0000000000001000") || !strings.Contains(preview.page.value, "00 00 00 00") {
						t.Fatal("the next page did not display the bytes at the new offset")
					}
				}
			}
		})
	}
}

func TestBinaryFallbackAndSessionPage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-known-extension")
	data := []byte(strings.Repeat("a", binaryPageBytes) + "\x00END")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	m.load(path)
	tab := m.tabAtPath(path)
	if tab == nil || tab.preview == nil || tab.preview.binary == nil || tab.format() != binaryPreviewKind || m.saveTab(tab, false) {
		t.Fatal("unsupported binary should open read-only")
	}
	preview := tab.preview.binary
	s := openTestSession(t, m)
	preview.offset.SetText("0x1001")
	if err := s.ClickLabel("跳转"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return preview.page.start == binaryPageBytes }, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if selection := preview.pane.text.Selection(); selection.End-selection.Start != 2 ||
		preview.page.value[selection.Start:selection.End] != "45" || !strings.Contains(preview.page.value, "|.END|") {
		t.Fatal("the byte jump did not select the target byte")
	}
	restored := newEditorApp()
	restored.restoreSession(m.snapshotSession())
	if restored.active.preview == nil || restored.active.preview.binary.page.start != binaryPageBytes {
		t.Fatal("session did not restore the binary page")
	}
}

func TestApplicationIcon(t *testing.T) {
	for _, light := range []bool{false, true} {
		icon := themedApplicationIcon(light)
		if icon.Size != 512 || len(icon.RGBA) != 512*512*4 {
			t.Fatalf("missing application icon for light=%t", light)
		}
		center, mark := (256*512+256)*4, (180*512+130)*4
		if icon.RGBA[3] != 0 || icon.RGBA[center+3] != 255 || icon.RGBA[mark+3] != 255 {
			t.Fatalf("icon transparency incorrect for light=%t", light)
		}
		if (icon.RGBA[center] > 200) != light || (icon.RGBA[mark] > 200) == light {
			t.Fatalf("tile and mark have the wrong colors for light=%t", light)
		}
	}
}
