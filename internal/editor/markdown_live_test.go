package editor

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func markdownLiveClick(t *testing.T, s *headless.Session, tab *editorTab, byteOffset int) {
	t.Helper()
	caret, ok := tab.markdown.View.CaretAtSource(byteOffset)
	if !ok {
		t.Fatalf("no preview caret at source byte %d", byteOffset)
	}
	if err := s.Click(caret.X+0.1, caret.Y+caret.Height/2); err != nil {
		t.Fatal(err)
	}
	if got := tab.source.text.ByteOffset(tab.source.text.Caret()); got != byteOffset || !tab.markdownInput.live.caretVisible ||
		tab.markdownTextEdit != nil {
		t.Fatalf("clicked source byte %d, caret at %d, visible %t, overlay %t",
			byteOffset, got, tab.markdownInput.live.caretVisible, tab.markdownTextEdit != nil)
	}
}

func TestMarkdownLivePreviewSharesSourceAndUndo(t *testing.T) {
	const source = "# 标题\n\n正文 abc\n\n> > 引用一  \n\n- [ ] 清单\n\n| A | B |\n| :--- | ---: |\n| 左格 | 右格 |\n\n````go linenos=1\ncode()\n````\n\n[链接](https://example.com \"title\")\n\n![替代](missing.png)\n"
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "原位编辑.md")
	tab.markdownMode = "分屏"
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctrl := func(key rune) {
		t.Helper()
		handled, err := s.Driver().ShortcutChord(gfx.ModifierControl, key)
		if err != nil || !handled {
			t.Fatalf("Ctrl+%c was not handled: %v", key, err)
		}
	}
	check(s.ClickLabel("button:排版编辑"))
	markdownLiveClick(t, s, tab, strings.Index(source, "abc")+1)
	check(s.Compose("ni"))
	if tab.source.text.CommittedString() != source || !tab.markdownInput.live.ownsComposition() || tab.modified() {
		t.Fatal("IME preedit changed committed source, dirty state, or input ownership")
	}
	code, ok := s.AccessByRole(gfx.RoleTextField, "代码编辑区")
	if !ok || code.Value != source || tab.source.view.Snapshot.Value != source ||
		tab.source.configHighlight.source != source || !strings.Contains(tab.markdown.Source, "anibc") {
		t.Fatalf("preedit must stay in preview: source pane %q, preview %q", code.Value, tab.markdown.Source)
	}
	check(s.Type("你"))
	if got, want := tab.source.text.CommittedString(), strings.Replace(source, "abc", "a你bc", 1); got != want {
		t.Fatalf("IME commit = %q, want %q", got, want)
	}
	if !tab.modified() || tab.source.view.Document != tab.source.text || tab.markdownInput.live.ownsComposition() {
		t.Fatal("IME commit did not restore the shared source view and dirty state")
	}
	ctrl('z')
	if got := tab.source.text.CommittedString(); got != source || tab.modified() {
		t.Fatalf("IME undo = %q, want %q", got, source)
	}
	for _, test := range []struct{ near, text, written string }{
		{"标题", "新", "新"},
		{"引用一", "新", "新"},
		{"清单", "新", "新"},
		{"左格", "|", "\\|"},
		{"code()", "  ", "  "},
		{"链接", "新", "新"},
		{"替代", "新", "新"},
	} {
		offset := strings.Index(source, test.near)
		markdownLiveClick(t, s, tab, offset)
		check(s.Type(test.text))
		if got, want := tab.source.text.CommittedString(), source[:offset]+test.written+source[offset:]; got != want {
			t.Fatalf("%s edit = %q, want %q", test.near, got, want)
		}
		ctrl('z')
		if got := tab.source.text.CommittedString(); got != source {
			t.Fatalf("%s undo = %q, want original", test.near, got)
		}
	}
	markdownLiveClick(t, s, tab, strings.Index(source, "链接"))
	if tab.markdown.Style.Reveal.End == 0 {
		t.Fatal("the link's source syntax stayed hidden on focus")
	}
	offset := strings.Index(source, "example.com")
	markdownLiveClick(t, s, tab, offset)
	check(s.Type("sub."))
	if got, want := tab.source.text.CommittedString(), strings.Replace(source, "example.com", "sub.example.com", 1); got != want {
		t.Fatalf("link address edit = %q, want %q", got, want)
	}
	ctrl('z')
	markdownLiveClick(t, s, tab, strings.Index(source, "替代"))
	offset = strings.Index(source, "missing.png")
	markdownLiveClick(t, s, tab, offset)
	check(s.Type("assets/"))
	if got, want := tab.source.text.CommittedString(), strings.Replace(source, "missing.png", "assets/missing.png", 1); got != want {
		t.Fatalf("image address edit = %q, want %q", got, want)
	}
}

func TestMarkdownLiveRevealsLoadedImageInPlace(t *testing.T) {
	root := t.TempDir()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 64, 32))); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "assets", "封 面.png"), data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	const source = `![封面](.\assets\封%20面.png)` + "\n"
	path := putBacklinkFixture(t, root, "image-edit.md", source)
	doc, err := readDocument(path)
	if err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	tab := m.addTab(doc, "image-edit.md")
	tab.markdownMode = "预览"
	s := openTestSession(t, m)
	if err := s.WaitFor(func(app.Snapshot) bool { return tab.markdownImages.entries["assets/封 面.png"].Width == 64 }, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:排版编辑"); err != nil {
		t.Fatal(err)
	}
	anchor := tab.markdown.View.Anchors()[0]
	if err := s.Click(tab.markdownInput.bounds.X+8, tab.markdownInput.bounds.Y+anchor.Top+8); err != nil {
		t.Fatal(err)
	}
	if !tab.markdown.Style.Reveal.Image || tab.markdown.Style.Reveal.Start != 0 ||
		tab.markdown.View.Anchors()[0].Bottom <= anchor.Bottom {
		t.Fatal("clicking the bitmap did not reveal its source alongside the image")
	}
	if err := s.Type("新"); err != nil {
		t.Fatal(err)
	}
	if got, want := tab.source.text.CommittedString(), strings.Replace(source, "![封面]", "![新封面]", 1); got != want {
		t.Fatalf("bitmap alt edit = %q, want %q", got, want)
	}
}

func TestMarkdownLiveEditsRemoteImageAfterComment(t *testing.T) {
	const comment = "<!-- 这是一张图片，ocr 内容为： -->\n"
	const original = "https://example.test/before.png"
	const updated = "https://example.test/after.png"
	const source = comment + "![](" + original + ")\n\n后续内容\n"
	const withAlt = comment + "![订单截图](" + original + ")\n\n后续内容\n"
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "网络图片.md")
	tab.markdownMode = "预览"
	tab.markdownImages = markdownImageCache{owner: m, entries: map[string]gfx.Bitmap{
		original: imageToVivaBitmap(image.NewRGBA(image.Rect(0, 0, 64, 32))),
		updated:  imageToVivaBitmap(image.NewRGBA(image.Rect(0, 0, 96, 72))),
	}}
	tab.markdown.Style.Image = tab.markdownImages.image
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	expect := func(want string) {
		t.Helper()
		if got := tab.source.text.CommittedString(); got != want || tab.markdown.Source != want {
			t.Fatalf("source = %q, preview source = %q, want %q", got, tab.markdown.Source, want)
		}
	}
	check(s.ClickLabel("button:排版编辑"))
	anchor := tab.markdown.View.Anchors()[0]
	check(s.Click(tab.markdownInput.bounds.X+8, tab.markdownInput.bounds.Y+anchor.Bottom-12))
	check(s.Type("订单截图"))
	expect(withAlt)

	target := strings.Index(withAlt, original)
	markdownLiveClick(t, s, tab, target)
	originalHeight := tab.markdown.View.Anchors()[0].Bottom
	check(s.Driver().Key(gfx.KeyEnd, gfx.ModifierShift))
	check(s.Driver().Key(gfx.KeyLeft, gfx.ModifierShift))
	editor := tab.source.text
	selected := editor.Selection()
	if got := withAlt[editor.ByteOffset(selected.Start):editor.ByteOffset(selected.End)]; got != original {
		t.Fatalf("selected image address = %q, want %q", got, original)
	}
	check(s.Type(updated))
	expect(strings.Replace(withAlt, original, updated, 1))
	if tab.markdown.View.Anchors()[0].Bottom <= originalHeight {
		t.Fatal("the updated bitmap did not replace the original image")
	}
	_, err := s.Driver().ShortcutChord(gfx.ModifierControl, 'z')
	check(err)
	expect(withAlt)
	if tab.markdown.View.Anchors()[0].Bottom != originalHeight {
		t.Fatal("Undo did not restore the original bitmap")
	}
	_, err = s.Driver().ShortcutChord(gfx.ModifierControl, 'z')
	check(err)
	expect(source)
}

func TestMarkdownLiveReflowMatchesFullLayout(t *testing.T) {
	const link = "https://example.com"
	const source = "正文内容\n\n> - [ ] 清单\n\n| 内容 | 状态 |\n| :--- | ---: |\n| 左格 | 右格 |\n\n~~~go\ncode()\n~~~\n\n[链接](" + link + ")\n"
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "排版重排.md")
	tab.markdownMode = "分屏"
	s := openTestSession(t, m)
	if err := s.ClickLabel("button:排版编辑"); err != nil {
		t.Fatal(err)
	}
	markdownLiveClick(t, s, tab, len("正文"))
	if err := s.Type(strings.Repeat("中", 35)); err != nil {
		t.Fatal(err)
	}
	anchors := slices.Clone(tab.markdown.View.Anchors())
	tasks := slices.Clone(tab.markdown.View.Tasks())
	tab.markdown.Relayout()
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(anchors, tab.markdown.View.Anchors()) || !slices.Equal(tasks, tab.markdown.View.Tasks()) {
		t.Fatal("local layout changed source mappings or geometry compared to a full layout")
	}
	offset := strings.Index(tab.source.text.CommittedString(), "链接")
	markdownLiveClick(t, s, tab, offset)
	caret, ok := tab.markdown.View.CaretAtSource(offset)
	if !ok {
		t.Fatal("missing revealed link caret")
	}
	if err := s.Driver().KeyDown(gfx.KeyControlLeft, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Click(caret.X+1, caret.Y+caret.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := s.Driver().KeyUp(gfx.KeyControlLeft, ""); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.Driver().LastOpenedURL(); !ok || got != link {
		t.Fatalf("Ctrl+click opened %q, want %q", got, link)
	}
}

func TestMarkdownLivePreviewContinuesAndExitsContainers(t *testing.T) {
	const source = "- 列表正文\n\n> > 引用正文\n\n保留段落\n"
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "续行.md")
	tab.markdownMode = "预览"
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	expect := func(want string) {
		t.Helper()
		if got := tab.source.text.CommittedString(); got != want {
			t.Fatalf("source = %q, want %q", got, want)
		}
	}
	check(s.ClickLabel("button:排版编辑"))

	for _, row := range []struct {
		prefix, body, outer string
	}{{"- ", "列表正文", ""}, {"> > ", "引用正文", "> "}} {
		start := strings.Index(source, row.body)
		end := start + len(row.body)
		markdownLiveClick(t, s, tab, end)
		check(s.Driver().Key(gfx.KeyEnter, 0))
		continued := source[:end] + "\n" + row.prefix + source[end:]
		expect(continued)
		caret, ok := tab.markdown.View.CaretAtSource(end + 1 + len(row.prefix))
		body, bodyOK := tab.markdown.View.CaretAtSource(start)
		if !ok || !bodyOK || caret.X != body.X || caret.Y < body.Bottom() {
			t.Fatalf("empty %q caret %+v does not align with body %+v", row.prefix, caret, body)
		}

		check(s.Driver().Key(gfx.KeyBackspace, 0))
		expect(source[:end] + "\n" + row.outer + source[end:])
		_, err := s.Driver().ShortcutChord(gfx.ModifierControl, 'z')
		check(err)
		expect(continued)
		_, err = s.Driver().ShortcutChord(gfx.ModifierControl, 'z')
		check(err)
		expect(source)
	}
}

func TestMarkdownLivePreviewTableNavigationAndContainers(t *testing.T) {
	const source = "> - [x] 任务\n\n| A | B |\n| :--- | ---: |\n| 左格 | 右格 |\n"
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "原位结构.md")
	tab.markdownMode = "预览"
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.ClickLabel("button:排版编辑"))
	markdownLiveClick(t, s, tab, strings.Index(source, "任务")+len("任务"))
	check(s.Driver().Key(gfx.KeyEnter, 0))
	check(s.Type("新任务"))
	want := strings.Replace(source, "任务", "任务\n> - [ ] 新任务", 1)
	if got := tab.source.text.CommittedString(); got != want {
		t.Fatalf("new task = %q, want %q", got, want)
	}
	markdownLiveClick(t, s, tab, strings.Index(want, "左格"))
	check(s.Driver().Key(gfx.KeyTab, 0))
	check(s.Type("右侧"))
	want = strings.Replace(want, "右格", "右侧", 1)
	if got := tab.source.text.CommittedString(); got != want {
		t.Fatalf("Tab did not replace the next cell: got %q, want %q", got, want)
	}
	check(s.Driver().Key(gfx.KeyTab, 0))
	check(s.Type("新增"))
	if got := tab.source.text.CommittedString(); !strings.Contains(got, "| 左格 | 右侧 |\n|   新增|   |") {
		t.Fatalf("last-cell Tab did not append a row: %q", got)
	}
}
