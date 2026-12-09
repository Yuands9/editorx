package editor

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestMarkdownInsertPickerSearchKeyboardAndDismiss(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "段落"}, "搜索插入.md")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	markdownLiveClick(t, s, tab, len("段落"))
	check(s.Driver().Key(gfx.KeyEnter, gfx.ModifierControl|gfx.ModifierAlt))
	if _, err := s.Locate("textfield:搜索插入内容"); err != nil {
		t.Fatal(err)
	}
	check(s.Type("不存在的内容"))
	if !s.HasText("找不到匹配的插入项") || tab.source.text.CommittedString() != "段落" {
		t.Fatal("empty search changed the document")
	}
	check(s.Driver().Key(gfx.KeyEscape, 0))
	if tab.markdownInput.insertPicker.open || s.Snapshot().Focused != tab.markdownInput.id {
		t.Fatal("dismissing the picker did not return to the Markdown caret")
	}
	check(s.ClickLabel("button:插入内容"))
	check(s.Type("list"))
	check(s.Driver().Key(gfx.KeyDown, 0))
	check(s.Driver().Key(gfx.KeyEnter, 0))
	if source := tab.source.text.CommittedString(); !strings.HasSuffix(source, "\n\n1. 条目") {
		t.Fatalf("selecting a filtered action inserted %q", source)
	}
	check(s.Type("新条目"))
	if source := tab.source.text.CommittedString(); !strings.HasSuffix(source, "\n\n1. 新条目") {
		t.Fatalf("typing after insertion did not replace the placeholder: %q", source)
	}
}

func TestMarkdownHeadingShortcutKeepsFocusAndUndo(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "主标题\n\n正文"}, "标题快捷键.md")
	s := openTestSession(t, m)
	markdownLiveClick(t, s, tab, len("主"))
	for _, step := range []struct {
		key  rune
		want string
	}{
		{'2', "## 主标题\n\n正文"},
		{'5', "##### 主标题\n\n正文"},
		{'0', "主标题\n\n正文"},
	} {
		handled, err := s.Driver().ShortcutChord(gfx.ModifierControl|gfx.ModifierAlt, step.key)
		if err != nil || !handled {
			t.Fatalf("heading shortcut %c: %v, handled=%t", step.key, err, handled)
		}
		if source := tab.source.text.CommittedString(); source != step.want || s.Snapshot().Focused != tab.markdownInput.id {
			t.Fatalf("heading shortcut %c left source %q or lost focus", step.key, source)
		}
	}
	if _, err := s.Driver().ShortcutChord(gfx.ModifierControl, 'z'); err != nil {
		t.Fatal(err)
	}
	if source := tab.source.text.CommittedString(); source != "##### 主标题\n\n正文" {
		t.Fatalf("undo heading conversion = %q", source)
	}
}
