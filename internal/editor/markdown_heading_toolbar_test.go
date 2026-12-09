package editor

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/markdown"
)

func TestMarkdownHeadingToolbarChangesHeadingLevels(t *testing.T) {
	const title = "主标题"
	m := newEditorApp()
	tab := m.addTab(document{saved: title + "\n========\n紧跟正文"}, "标题样式.md")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	markdownLiveClick(t, s, tab, len("主"))
	for _, step := range []struct {
		label, want string
		level       int
	}{
		{"标题 3", "### 主标题\n紧跟正文", 3},
		{"标题 6", "###### 主标题\n紧跟正文", 6},
		{"正文", "主标题\n\n紧跟正文", 0},
		{"标题 1", "# 主标题\n\n紧跟正文", 1},
	} {
		button, err := s.Locate("button:格式")
		check(err)
		if button.Bounds.Width < 70 {
			t.Fatalf("the heading's label and down arrow need one hit region: %v", button.Bounds)
		}
		check(s.Click(button.Bounds.Right()-8, button.Bounds.Y+button.Bounds.Height/2))
		shortcut := (keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt, Char: byte('0' + step.level)}).Label()
		if !strings.Contains(strings.Join(s.Texts(), "\n"), shortcut) {
			t.Fatalf("heading menu did not paint the shortcut %q", shortcut)
		}
		check(s.ClickLabel("menuitem:" + step.label))
		if got := tab.source.text.CommittedString(); got != step.want {
			t.Fatalf("selected %s: source %q, want %q", step.label, got, step.want)
		}
		if got := tab.markdown.ParsedDocument().Blocks[0].Level; got != step.level {
			t.Fatalf("selected %s: parsed level = %d", step.label, got)
		}
		wantCaret := strings.Index(step.want, title) + len("主")
		if got := tab.source.text.ByteOffset(tab.source.text.Caret()); got != wantCaret || !tab.markdownInput.live.caretVisible {
			t.Fatalf("selected %s lost the title cursor: %d, want %d", step.label, got, wantCaret)
		}
	}
}

func TestMarkdownWrappedHeadingKeepsMouseSelection(t *testing.T) {
	title := strings.Repeat("一段用于测试折行的标题", 5) + "保留选区"
	source := "> # " + title + "\n\n普通正文"
	m := newEditorApp()
	m.showFiles, m.showOutline = false, false
	tab := m.addTab(document{saved: source}, "折行标题.md")
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(session.Resize(680, 600))
	start := strings.Index(source, "保留选区")
	end := start + len("保留选区")
	first, ok := tab.markdown.View.CaretAtSource(len("> # "))
	if !ok {
		t.Fatal("heading start is not rendered")
	}
	left, leftOK := tab.markdown.View.CaretAtSource(start)
	right, rightOK := tab.markdown.View.CaretAtSource(end)
	if !leftOK || !rightOK || left.Y <= first.Y || right.Y != left.Y {
		t.Fatalf("test needs a selection on a wrapped line: %v, %v, %v", first, left, right)
	}
	check(session.Driver().Press(right.X-.1, right.Y+right.Height/2, gfx.PointerButtonPrimary))
	check(session.Driver().Move(left.X+.1, left.Y+left.Height/2))
	check(session.Driver().Release(left.X+.1, left.Y+left.Height/2, gfx.PointerButtonPrimary))
	assertSelection := func() {
		t.Helper()
		editor := tab.source.text
		selected := editor.Selection()
		got := editor.CommittedString()[editor.ByteOffset(selected.Start):editor.ByteOffset(selected.End)]
		if got != "保留选区" || editor.Caret() != selected.Start || !tab.markdown.LiveFocused {
			t.Fatalf("selection = %q, caret = %d, range = %+v, focused = %t", got, editor.Caret(), selected, tab.markdown.LiveFocused)
		}
	}
	assertSelection()
	for _, hit := range session.Snapshot().Hits {
		if hit.Label == "加粗" && !hit.Disabled {
			t.Fatal("bold is enabled on a heading")
		}
	}
	_, err := session.Driver().ShortcutChord(testPrimary, 'b')
	check(err)
	if tab.source.text.CommittedString() != source {
		t.Fatal("the bold shortcut changed a heading")
	}
	check(session.ClickLabel("button:格式"))
	check(session.ClickLabel("menuitem:标题 3"))
	if got := tab.source.text.CommittedString(); got != "> ### "+title+"\n\n普通正文" {
		t.Fatalf("changing a wrapped heading = %q", got)
	}
	assertSelection()
	check(session.ClickLabel("button:格式"))
	check(session.ClickLabel("menuitem:正文"))
	if got := tab.source.text.CommittedString(); got != "> "+title+"\n\n普通正文" {
		t.Fatalf("switching to paragraph = %q", got)
	}
	assertSelection()
}

func TestMarkdownScriptToolbarRendersTheSelectedText(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "H2O"}, "上下标.md")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	markdownLiveClick(t, s, tab, 1)
	check(s.Driver().Key(gfx.KeyRight, gfx.ModifierShift))
	check(s.ClickLabel("button:文字样式"))
	check(s.ClickLabel("menuitem:下标"))
	if got := tab.source.text.CommittedString(); got != "H<sub>2</sub>O" {
		t.Fatalf("subscript source = %q", got)
	}
	spans := tab.markdown.ParsedDocument().Spans(&tab.markdown.ParsedDocument().Blocks[0])
	if len(spans) != 3 || spans[1].Text != "2" || spans[1].Style&markdown.Subscript == 0 {
		t.Fatalf("subscript preview spans = %+v", spans)
	}
	check(s.ClickLabel("button:文字样式"))
	check(s.ClickLabel("menuitem:下标"))
	check(s.ClickLabel("button:文字样式"))
	check(s.ClickLabel("menuitem:上标"))
	if got := tab.source.text.CommittedString(); got != "H<sup>2</sup>O" {
		t.Fatalf("superscript source = %q", got)
	}
}
