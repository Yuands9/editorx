package editor

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestMarkdownRenderedListTaskAndQuoteEditUndo(t *testing.T) {
	const source = "7)  第一项\n    + 子项\n      第二行\n8)  下一项\n\n> > 引用一  \n> > 引用二\n\n- [ ] 未完成\n- [X] 已完成\n"
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "排版列表.md")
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
	point := func(index int) (float32, float32) {
		anchor := tab.markdown.View.Anchors()[index]
		return tab.markdownInput.bounds.X + 82, tab.markdownInput.bounds.Y + anchor.Top + 8 - tab.markdown.Offset
	}
	x, y := point(3)
	check(s.RightClick(x, y))
	check(s.ClickLabel("menuitem:编辑引用"))
	verify := func(initial, replacement, want string) {
		t.Helper()
		edit := tab.markdownTextEdit
		if edit == nil || edit.field.Text() != initial {
			if edit == nil {
				t.Fatal("rendered block editor did not open")
			}
			t.Fatalf("rendered block editor contains %q, want %q", edit.field.Text(), initial)
		}
		ctrl('a')
		check(s.Type(replacement))
		check(s.Driver().Key(gfx.KeyEnter, gfx.ModifierControl))
		if got := tab.source.text.CommittedString(); got != want || tab.markdownTextEdit != nil {
			t.Fatalf("edited source = %q, want %q, error = %q", got, want, edit.problem)
		}
		ctrl('z')
		if got := tab.source.text.CommittedString(); got != source {
			t.Fatalf("Ctrl+Z restored %q, want %q", got, source)
		}
	}
	verify("引用一\n引用二", "新引用\n换一行\n再一行",
		strings.Replace(source, "> > 引用一  \n> > 引用二", "> > 新引用  \n> > 换一行\n> > 再一行", 1))

	x, y = point(0)
	check(s.RightClick(x, y))
	check(s.ClickLabel("menuitem:编辑列表项"))
	verify("第一项", "新的第一项", strings.Replace(source, "第一项", "新的第一项", 1))
	x, y = point(1)
	check(s.RightClick(x, y))
	check(s.ClickLabel("menuitem:编辑列表项"))
	verify("子项\n第二行", "新子项\n新第二行\n第三行",
		strings.Replace(source, "+ 子项\n      第二行", "+ 新子项\n      新第二行\n      第三行", 1))
	x, y = point(5)
	check(s.RightClick(x, y))
	check(s.ClickLabel("menuitem:编辑任务项"))
	verify("已完成", "**完成**", strings.Replace(source, "[X] 已完成", "[X] **完成**", 1))
}

func TestMarkdownRenderedTaskToggleUndo(t *testing.T) {
	const source = "# 清单\n\n> 3) [ ] 未完成  \n> 4) [X] 已完成\n\n- [x] 第三项\n- [未知] 普通项\n"
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "任务清单.md")
	tab.markdownMode = "预览"
	s := openTestSession(t, m)
	if tasks := tab.markdown.View.Tasks(); len(tasks) != 3 {
		t.Fatalf("rendered %d task checkboxes, want 3", len(tasks))
	}
	for _, item := range []struct {
		label, want string
		checked     bool
	}{
		{"任务 · 未完成", strings.Replace(source, "[ ]", "[x]", 1), true},
		{"任务 · 已完成", strings.Replace(source, "[X]", "[ ]", 1), false},
		{"任务 · 第三项", strings.Replace(source, "x] 第三项", " ] 第三项", 1), false},
	} {
		if err := s.ClickLabel("checkbox:" + item.label); err != nil {
			t.Fatal(err)
		}
		if got := tab.source.text.CommittedString(); got != item.want || tab.markdownTextEdit != nil {
			t.Fatalf("task toggle = %q, want %q", got, item.want)
		}
		node, ok := s.AccessByRole(gfx.RoleCheckbox, item.label)
		if !ok || node.Checked != item.checked {
			t.Fatalf("unexpected task checkbox state: %+v", node)
		}
		if handled, err := s.Driver().ShortcutChord(gfx.ModifierControl, 'z'); err != nil || !handled {
			t.Fatalf("checkbox Ctrl+Z was not handled: %v", err)
		}
		if got := tab.source.text.CommittedString(); got != source {
			t.Fatalf("task toggle undo = %q, want %q", got, source)
		}
	}
}

func TestMarkdownRenderedTaskToggleKeepsPendingEdit(t *testing.T) {
	const source = "> - [X] 待改任务  \n>   续行\n"
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "任务草稿.md")
	tab.markdownMode = "分屏"
	openTestSession(t, m)
	if !m.openMarkdownTextEdit(tab, 0) {
		t.Fatal("did not open the task")
	}
	tab.markdownTextEdit.field.SetText("已改任务\n保留续行")
	m.toggleMarkdownTask(tab, tab.markdown.View.Tasks()[0])
	if err := m.commitMarkdownTextEdit(tab); err != nil {
		t.Fatal(err)
	}
	if got, want := tab.source.text.CommittedString(), "> - [ ] 已改任务  \n>   保留续行\n"; got != want {
		t.Fatalf("task draft reset the checkbox: got %q, want %q", got, want)
	}
	tab.source.text.Undo()
	if got, want := tab.source.text.CommittedString(), strings.Replace(source, "[X]", "[ ]", 1); got != want {
		t.Fatalf("first undo = %q, want %q", got, want)
	}
	tab.source.text.Undo()
	if got := tab.source.text.CommittedString(); got != source {
		t.Fatalf("second undo = %q, want %q", got, source)
	}
}

func TestMarkdownRenderedListRejectsChangingItemStructure(t *testing.T) {
	const source = "- [ ] 同一任务\n- 保留正文\n"
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "列表结构.md")
	tab.markdownMode = "预览"
	openTestSession(t, m)
	if !m.openMarkdownTextEdit(tab, 1) {
		t.Fatal("did not open the list item")
	}
	tab.markdownTextEdit.field.SetText("# 子标题")
	if err := m.commitMarkdownTextEdit(tab); err == nil || tab.source.text.CommittedString() != source {
		t.Fatal("the list item became a heading")
	}
}
