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
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"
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

func clickMarkdownLinkWithControl(session *headless.Session, label string) error {
	if err := session.Driver().KeyDown(gfx.KeyControlLeft, ""); err != nil {
		return err
	}
	if err := session.ClickLabel("link:" + label); err != nil {
		_ = session.Driver().KeyUp(gfx.KeyControlLeft, "")
		return err
	}
	return session.Driver().KeyUp(gfx.KeyControlLeft, "")
}

func TestMarkdownDefaultsToEditablePreviewAndCanBeLocked(t *testing.T) {
	m := newEditorApp()
	path := putBacklinkFixture(t, t.TempDir(), "写作.md", "")
	m.load(path)
	tab := m.active
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if tab.markdownMode != "预览" || !tab.markdownInput.live.enabled {
		t.Fatal("Markdown should open in editable preview")
	}
	if _, err := s.Locate("textfield:代码编辑区"); err == nil {
		t.Fatal("the default preview exposed the source pane")
	}
	check(s.Type("排版写作"))
	check(s.ClickLabel("button:格式"))
	check(s.ClickLabel("menuitem:标题 2"))
	if got := tab.source.text.CommittedString(); got != "## 排版写作" {
		t.Fatalf("heading source = %q", got)
	}
	editor := tab.source.text
	editor.SetSelection(text.Range{Start: 3, End: editor.RuneCount()})
	if focused := s.Snapshot().Focused; focused != tab.markdownInput.id {
		t.Fatalf("heading menu did not restore preview focus: %v, want %v", focused, tab.markdownInput.id)
	}
	if handled, err := s.Driver().ShortcutChord(keymap.Primary, 'b'); err != nil || !handled {
		t.Fatalf("bold shortcut handled=%v, error=%v", handled, err)
	}
	if got := editor.CommittedString(); got != "## 排版写作" {
		t.Fatalf("bold heading source = %q", got)
	}
	if handled, err := s.Driver().ShortcutChord(keymap.Primary, 'i'); err != nil || !handled {
		t.Fatalf("italic shortcut handled=%v, error=%v", handled, err)
	}
	if got := editor.CommittedString(); got != "## *排版写作*" {
		t.Fatalf("italic heading source = %q", got)
	}
	check(s.Keys("Ctrl+Z"))
	if got := editor.CommittedString(); got != "## 排版写作" {
		t.Fatalf("undo source = %q", got)
	}
	check(s.ClickLabel("button:格式"))
	check(s.ClickLabel("menuitem:插入表格"))
	check(s.ClickLabel("button:2 行 × 2 列"))
	if !strings.Contains(editor.CommittedString(), "| 名称 | 状态 |\n| --- | --- |") {
		t.Fatalf("table source = %q", editor.CommittedString())
	}
	if handled, err := s.Driver().ShortcutChord(keymap.Primary, 'k'); err != nil || !handled {
		t.Fatalf("link shortcut handled=%v, error=%v", handled, err)
	}
	check(s.Type("https://example.com"))
	check(s.Driver().Key(gfx.KeyEnter, 0))
	if !strings.Contains(editor.CommittedString(), "[名称](<https://example.com>)") {
		t.Fatalf("link source = %q", editor.CommittedString())
	}
	if tab.markdown.Style.Reveal.End != 0 || tab.markdown.LinkCount() != 1 {
		t.Fatal("the inserted link did not remain rendered")
	}
	selected := editor.Selection()
	if text := editor.CommittedString()[editor.ByteOffset(selected.Start):editor.ByteOffset(selected.End)]; text != "名称" || !tab.markdown.LiveFocused {
		t.Fatalf("link insertion did not retain the original text selection: %q", text)
	}
	source := editor.CommittedString()
	if !m.saveTextTab(tab, false) {
		t.Fatal("the document could not be saved from editable preview")
	}
	saved, err := readDocument(path)
	check(err)
	if saved.saved != source {
		t.Fatalf("saved source = %q, want %q", saved.saved, source)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "markdown-editable.png")))
	}

	const beforeLock = "# 阅读\n\n- [ ] 待处理\n\n| 项 | 值 |\n| --- | --- |\n| 甲 | 乙 |"
	tab.source.replace(beforeLock)
	check(s.Frame())
	check(s.ClickLabel("button:更多"))
	check(s.ClickLabel("menuitem:关闭编辑"))
	if !tab.markdownInput.editingClosed || tab.markdownInput.live.enabled || !tab.source.readOnly || tab.markdownMode != "预览" {
		t.Fatal("closing editing did not enter read-only preview")
	}
	if tab.markdownInput.editCell != nil {
		t.Fatal("the read-only preview enabled table editing")
	}
	if _, err := s.Locate("checkbox:任务 · 待处理"); err == nil {
		t.Fatal("the read-only checklist still accepted clicks")
	}
	check(s.ClickLabel("Markdown 预览"))
	if err := s.Type("禁止插入"); err != nil && !strings.Contains(err.Error(), "no focused text field") {
		t.Fatal(err)
	}
	check(s.RightClickLabel("Markdown 预览"))
	if _, err := s.Locate("menuitem:编辑段落"); err == nil {
		t.Fatal("the read-only preview still offered paragraph editing")
	}
	check(s.Keys("Escape"))
	if got := editor.CommittedString(); got != beforeLock {
		t.Fatalf("the read-only preview changed source: %q", got)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "markdown-read-only.png")))
	}
	restored := newEditorApp()
	restored.restoreSession(m.snapshotSession())
	if restored.active == nil || !restored.active.markdownInput.editingClosed || !restored.active.source.readOnly {
		t.Fatal("the read-only choice was lost when reopening the session")
	}
	check(s.ClickLabel("button:更多"))
	if option, ok := s.AccessByRole(gfx.RoleMenuItem, "关闭编辑"); !ok || !option.Checked {
		t.Fatal("the editing lock was not checked in the More menu")
	}
	check(s.ClickLabel("menuitem:关闭编辑"))
	markdownLiveClick(t, s, tab, len("# 阅读\n\n- [ ] "))
	check(s.Type("可编辑"))
	if !strings.Contains(editor.CommittedString(), "- [ ] 可编辑待处理") {
		t.Fatalf("unlocked preview source = %q", editor.CommittedString())
	}
}

func TestMarkdownPreviewParagraphEnterAndBackspace(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "第一段", eol: "LF"}, "段落.md")
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	expect := func(want string) {
		t.Helper()
		if got := tab.source.text.CommittedString(); got != want {
			t.Fatalf("Markdown = %q, want %q", got, want)
		}
	}
	markdownLiveClick(t, session, tab, len("第一段"))
	check(session.Driver().Key(gfx.KeyEnter, 0))
	expect("第一段\n\n")
	firstBlank := tab.markdownInput.live.caret
	check(session.Driver().Key(gfx.KeyEnter, 0))
	expect("第一段\n\n\n")
	if !tab.markdownInput.live.caretVisible || tab.markdownInput.live.caret.Y <= firstBlank.Y {
		t.Fatal("a second Enter at the end must display the caret on a new line")
	}
	_, err := session.Driver().ShortcutChord(gfx.ModifierControl, 'z')
	check(err)
	expect("第一段\n\n")
	check(session.Type("第二段"))
	check(session.Driver().Key(gfx.KeyEnter, gfx.ModifierShift))
	check(session.Type("续行"))
	expect("第一段\n\n第二段\n续行")

	markdownLiveClick(t, session, tab, len("第一段\n\n"))
	check(session.Driver().Key(gfx.KeyBackspace, 0))
	expect("第一段第二段\n续行")
	_, err = session.Driver().ShortcutChord(gfx.ModifierControl, 'z')
	check(err)
	expect("第一段\n\n第二段\n续行")
}

func TestMarkdownPreviewExtendsBeforeEditingTail(t *testing.T) {
	const tail = "下一段\n\n末尾"
	prefix := strings.Repeat("段落\n\n", 20000)
	m := newEditorApp()
	tab := m.addTab(document{saved: prefix + tail, eol: "LF"}, "长文.md")
	tab.markdownMode = "预览"
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Frame())
	view := &tab.markdown.View
	if _, partial := view.Partial(); !partial || !s.HasText("部分预览") {
		t.Fatal("missing partial preview notice")
	}
	if _, ok := view.CaretAtSource(len(prefix) + len(tail)); ok {
		t.Fatal("unpainted content received a caret")
	}
	tab.markdown.Offset = tab.markdownInput.scrollGeometry.MaxOffsetY
	check(s.Frame())
	check(s.Frame())
	check(s.Frame())
	if _, partial := view.Partial(); partial {
		t.Fatal("scrolling did not load the rest of the document")
	}
	tab.markdown.Offset = tab.markdownInput.scrollGeometry.MaxOffsetY
	check(s.Frame())
	markdownLiveClick(t, s, tab, len(prefix)-len("段落\n\n"))
	check(s.Driver().Key(gfx.KeyDown, 0))
	if tab.source.text.ByteOffset(tab.source.text.Caret()) > len(prefix) {
		t.Fatal("down skipped the next paragraph")
	}
	markdownLiveClick(t, s, tab, len(prefix))
	check(s.Type("新"))
	if tab.source.text.CommittedString() != prefix+"新"+tail {
		t.Fatal("edited the wrong paragraph")
	}
}

func TestMarkdownPreviewGapPreservesMapping(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "首段\n\n正文\n\n- [ ] 任务\n\n[链接](https://example.com)", eol: "LF"}, "空行.md")
	tab.markdownMode = "预览"
	s := openTestSession(t, m)
	markdownLiveClick(t, s, tab, len("首段\n\n"))
	for range 3 {
		if err := s.Driver().Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
	}
	view := &tab.markdown.View
	top := view.Anchors()[1].Top
	task := view.Tasks()[0].Offset
	m.openTabPalette()
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if view.Anchors()[1].Top != top {
		t.Fatal("dialog collapsed blank rows")
	}
	if err := s.Keys("Escape"); err != nil {
		t.Fatal(err)
	}
	tab.markdown.Relayout()
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if after := view.Anchors()[1].Top; max(top-after, after-top) > .01 || task != view.Tasks()[0].Offset || task != strings.Index(tab.markdown.Source, "[ ]")+1 {
		t.Fatalf("wrong gap reflow, top %.2f/%.2f task %d/%d", top, view.Anchors()[1].Top, task, view.Tasks()[0].Offset)
	}
	markdownLiveClick(t, s, tab, len("首段\n\n\n\n\n"))
}

func TestMarkdownPreviewKeepsBlankRowsAfterTyping(t *testing.T) {
	for _, mode := range []string{"预览", "分屏"} {
		t.Run(mode, func(t *testing.T) {
			m := newEditorApp()
			tab := m.addTab(document{saved: "第一段", eol: "LF"}, "段落.md")
			tab.markdownMode = mode
			s := openTestSession(t, m)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			markdownLiveClick(t, s, tab, len("第一段"))
			for range 3 {
				check(s.Driver().Key(gfx.KeyEnter, 0))
			}
			blank := tab.markdownInput.live.caret
			check(s.Type("下一段"))
			const prefix = "第一段\n\n"
			if got := tab.source.text.CommittedString(); got != prefix+"\n\n下一段" {
				t.Fatalf("unexpected source %q", got)
			}
			if caret := tab.markdownInput.live.caret; caret.Y < blank.Y-1 {
				t.Fatalf("typing collapsed the previous blank rows: %v -> %v", blank, caret)
			}
			markdownLiveClick(t, s, tab, len(prefix)+2)
			check(s.Driver().Key(gfx.KeyBackspace, 0))
			if got := tab.source.text.CommittedString(); got != prefix+"\n下一段" {
				t.Fatalf("Backspace removed more than one row: %q", got)
			}
			markdownLiveClick(t, s, tab, len(prefix))
			check(s.Type("中间"))
			if got := tab.source.text.CommittedString(); got != prefix+"中间\n下一段" {
				t.Fatalf("blank row edit moved to another line: %q", got)
			}
			markdownLiveClick(t, s, tab, len(prefix))
			check(s.Driver().Key(gfx.KeyEnter, 0))
			markdownLiveClick(t, s, tab, 0)
			check(s.Driver().Key(gfx.KeyEnter, 0))
			markdownLiveClick(t, s, tab, 0)
			check(s.Type("开头"))
			if got := tab.source.text.CommittedString(); got != "开头\n"+prefix+"\n中间\n下一段" {
				t.Fatalf("Enter at a paragraph start inserted extra lines: %q", got)
			}
		})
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
	sameAnchor := func(local, full components.MarkdownAnchor) bool {
		// Reflow translates the cached blocks by the added line height.
		// A full layout adds that same height earlier in the float32 sum.
		if abs := max(local.Top-full.Top, full.Top-local.Top, local.Bottom-full.Bottom, full.Bottom-local.Bottom); abs > .01 {
			return false
		}
		local.Top, local.Bottom = full.Top, full.Bottom
		return local == full
	}
	if !slices.EqualFunc(anchors, tab.markdown.View.Anchors(), sameAnchor) || !slices.Equal(tasks, tab.markdown.View.Tasks()) {
		t.Fatalf("local layout changed source mappings or geometry\nlocal anchors: %+v\nfull anchors: %+v\nlocal tasks: %+v\nfull tasks: %+v",
			anchors, tab.markdown.View.Anchors(), tasks, tab.markdown.View.Tasks())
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

func TestMarkdownPreviewSelectionToolbarAndScrollbar(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "文字示例", eol: "LF"}, "排版.md")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	input := &tab.markdownInput
	hitFor := func(id gfx.ID) (gfx.Rect, bool) {
		for _, hit := range s.Snapshot().Hits {
			if hit.ID == id {
				return hit.Bounds, true
			}
		}
		return gfx.Rect{}, false
	}
	clickAction := func(action int) {
		t.Helper()
		rect, ok := hitFor(input.selectionActions[action])
		if !ok || rect.Height == 0 {
			t.Fatalf("selection action %d is missing", action)
		}
		check(s.Click(rect.X+rect.Width/2, rect.Y+rect.Height/2))
	}
	if _, ok := hitFor(input.scrollPart); ok {
		t.Fatal("short preview displays a scrollbar")
	}
	markdownLiveClick(t, s, tab, 0)
	check(s.Driver().Key(gfx.KeyRight, gfx.ModifierShift))
	check(s.Driver().Key(gfx.KeyRight, gfx.ModifierShift))
	clickAction(0)
	if got := tab.source.text.CommittedString(); got != "**文字**示例" {
		t.Fatalf("floating bold produced %q", got)
	}
	clickAction(1)
	if got := tab.source.text.CommittedString(); got != "***文字***示例" {
		t.Fatalf("floating italic produced %q", got)
	}
	markdownLiveClick(t, s, tab, len("***文字***"))
	check(s.Driver().Key(gfx.KeyRight, gfx.ModifierShift))
	check(s.Driver().Key(gfx.KeyRight, gfx.ModifierShift))
	clickAction(3)
	if got := tab.source.text.CommittedString(); got != "***文字***\x60示例\x60" {
		t.Fatalf("floating inline code produced %q", got)
	}
	clickAction(3)
	if got := tab.source.text.CommittedString(); got != "***文字***示例" {
		t.Fatalf("removing floating inline code produced %q", got)
	}
	clickAction(2)
	if m.markdownLinkEdit == nil || m.markdownLinkEdit.label.Text() != "示例" {
		t.Fatal("floating link did not use the preview selection")
	}
	check(s.Driver().Key(gfx.KeyEscape, 0))
	tab.source.text.ReplaceRange(text.Range{End: tab.source.text.RuneCount()}, strings.Repeat("正文\n\n", 130))
	tab.updateOutline()
	tab.setMarkdownEditingClosed(true)
	m.invalidator.Invalidate()
	check(s.Frame())
	if input.selectionToolbar.Width != 0 {
		t.Fatal("selection toolbar stayed open in read-only preview")
	}
	track, ok := hitFor(input.scrollPart)
	if !ok {
		t.Fatal("long read-only preview has no scrollbar")
	}
	thumb := input.scrollGeometry.VerticalThumb
	x, y := track.X+track.Width/2, thumb.Y+thumb.Height/2
	check(s.Driver().Press(x, y, gfx.PointerButtonPrimary))
	check(s.Driver().Move(x, track.Bottom()-3))
	check(s.Driver().Release(x, track.Bottom()-3, gfx.PointerButtonPrimary))
	if tab.markdown.Offset < input.scrollGeometry.MaxOffsetY*0.8 {
		t.Fatalf("scrollbar did not move the document: %v", tab.markdown.Offset)
	}
}
