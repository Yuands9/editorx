package editor

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestMarkdownRenderedHeadingAndParagraphEditUndo(t *testing.T) {
	const source = "## **原标题** ###\n\n第一行 [链接](https://example.com)\n第二行。\n\n> 保留引用\n"
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "排版编辑.md")
	tab.markdownMode = "预览"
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
	point := func(index int) (float32, float32) {
		anchor := tab.markdown.View.Anchors()[index]
		return tab.markdownInput.bounds.X + 12, tab.markdownInput.bounds.Y + (anchor.Top+anchor.Bottom)/2 - tab.markdown.Offset
	}
	x, y := point(0)
	check(s.RightClick(x, y))
	check(s.ClickLabel("menuitem:编辑标题"))
	if got := tab.markdownTextEdit.field.Text(); got != "**原标题**" {
		t.Fatalf("heading editor has %q", got)
	}
	if field, err := s.Locate("textfield:编辑 Markdown 标题"); err != nil || field.Bounds.Y < tab.markdownInput.bounds.Y || field.Bounds.X < tab.markdownInput.bounds.X {
		t.Fatalf("heading editor is not inside the preview: %+v, %v", field, err)
	}
	ctrl('a')
	check(s.Compose("xin"))
	check(s.Driver().Key(gfx.KeyEnter, 0))
	if tab.markdownTextEdit == nil || tab.source.text.CommittedString() != source {
		t.Fatal("Enter applied the heading while IME composition was active")
	}
	ctrl('a')
	check(s.Type("**新标题**"))
	check(s.Driver().Key(gfx.KeyEnter, 0))
	if got := tab.source.text.CommittedString(); tab.markdownTextEdit != nil ||
		got != strings.Replace(source, "**原标题**", "**新标题**", 1) {
		t.Fatalf("heading edit changed its markers or another block: %q", got)
	}
	ctrl('z')
	if got := tab.source.text.CommittedString(); got != source {
		t.Fatalf("preview undo did not restore the heading: %q", got)
	}

	check(s.ClickLabel("button:分屏"))
	x, y = point(1)
	check(s.RightClick(x, y))
	check(s.ClickLabel("menuitem:编辑段落"))
	if tab.markdownTextEdit == nil || tab.markdownTextEdit.heading {
		t.Fatal("click in rendered editing did not open the paragraph")
	}
	ctrl('a')
	check(s.Type("改好的 [链接](https://example.com)\n下一行"))
	check(s.Driver().Key(gfx.KeyEnter, gfx.ModifierControl))
	want := strings.Replace(source, "第一行 [链接](https://example.com)\n第二行。", "改好的 [链接](https://example.com)\n下一行", 1)
	if got := tab.source.text.CommittedString(); got != want || tab.markdownTextEdit != nil {
		var pending, problem string
		if edit := tab.markdownTextEdit; edit != nil {
			pending, problem = edit.field.Text(), edit.problem
		}
		t.Fatalf("paragraph source = %q, want %q, pending %q, problem %q", got, want, pending, problem)
	}
	ctrl('z')
	if got := tab.source.text.CommittedString(); got != source {
		t.Fatalf("preview undo did not restore the paragraph: %q", got)
	}
	x, y = point(1)
	check(s.RightClick(x, y))
	check(s.ClickLabel("menuitem:编辑段落"))
	check(s.Type("未提交"))
	check(s.Keys("escape"))
	if tab.markdownTextEdit != nil || tab.source.text.CommittedString() != source {
		t.Fatal("Escape did not cancel the in-place edit")
	}
}

func TestMarkdownRenderedEditKeepsChangedSourceAndRejectsBlockChanges(t *testing.T) {
	const source = "# 标题\n\n普通段落\n\n保留这一段\n"
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "排版校验.md")
	tab.markdownMode = "分屏"
	openTestSession(t, m)
	if !m.openMarkdownTextEdit(tab, 1) {
		t.Fatal("did not open the paragraph")
	}
	edit := tab.markdownTextEdit
	edit.field.SetText("## 变成标题")
	if err := m.commitMarkdownTextEdit(tab); err == nil || tab.source.text.CommittedString() != source {
		t.Fatal("a structural change applied to the paragraph")
	}
	edit.field.SetText("正常修改")
	tab.source.text.ReplaceRange(text.Range{Start: 0, End: 0}, "源码先更新\n\n")
	if err := m.commitMarkdownTextEdit(tab); err == nil || tab.source.text.CommittedString() != "源码先更新\n\n"+source || tab.markdownTextEdit != edit {
		t.Fatal("outdated rendered edit replaced the updated source")
	}
}

func TestMarkdownRenderedEditSavesWithOriginalBOMAndEOL(t *testing.T) {
	const original = "\ufeff  ## 标题 ###  \r\n\r\n正文\r\n"
	path := putBacklinkFixture(t, t.TempDir(), "locale.md", original)
	m := newEditorApp()
	m.load(path)
	tab := m.active
	tab.markdownMode = "预览"
	openTestSession(t, m)
	if !m.openMarkdownTextEdit(tab, 0) {
		t.Fatal("could not edit the loaded heading")
	}
	tab.markdownTextEdit.field.SetText("新标题")
	if !tab.modified() || !m.saveTextTab(tab, false) {
		t.Fatalf("save did not apply the pending rendered edit: %s", m.status)
	}
	want := []byte(strings.Replace(original, "标题", "新标题", 1))
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, want) || tab.modified() {
		t.Fatalf("saved document = %q, want %q, error = %v", data, want, err)
	}
}
