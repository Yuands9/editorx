package editor

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

func TestMarkdownColumnBlockDragAndUnwrap(t *testing.T) {
	const left, right = "旧左栏", "旧右栏"
	const fromLeft, fromRight = "移入左栏 **粗体**", "移入右栏 *斜体*"
	groupSource := func(left, right string) string {
		return markdownColumnsPrefix + left + "\n\n" + markdown.ColumnsMiddle + "\n\n" + right + "\n\n" + markdown.ColumnsClose
	}
	m := newEditorApp()
	tab := m.addTab(document{saved: fromLeft + "\n\n" + fromRight + "\n\n" + groupSource(left, right) + "\n\n末尾正文"}, "分栏块操作.md")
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
			t.Fatalf("Markdown = %q, want %q", got, want)
		}
	}
	group := func() components.MarkdownColumns {
		t.Helper()
		groups := tab.markdown.View.ColumnGroups()
		if len(groups) != 1 {
			t.Fatalf("column groups = %d", len(groups))
		}
		return groups[0]
	}
	hoverBlock := func(text string) {
		t.Helper()
		at := strings.Index(tab.source.text.CommittedString(), text)
		caret, ok := tab.markdown.View.CaretAtSource(at)
		if at < 0 || !ok {
			t.Fatalf("cannot locate %q", text)
		}
		check(s.Driver().Move(caret.X+5, caret.Y+caret.Height/2))
		check(s.Frame())
	}
	dragBlock := func(text string, side int, before bool) {
		t.Helper()
		hoverBlock(text)
		handle, err := s.Locate("button:块操作")
		check(err)
		x, y := handle.Bounds.X+handle.Bounds.Width/2, handle.Bounds.Y+handle.Bounds.Height/2
		if tab.markdownInput.blockControls.handleID != handle.ID {
			t.Fatalf("cannot drag handle %v", handle)
		}
		bounds := tab.markdownInput.bounds
		column := group().Contents[side].Bounds.Offset(bounds.X, bounds.Y-tab.markdown.Offset)
		targetY := column.Bottom() - 5
		if before {
			targetY = column.Y + 6
		}
		source := tab.source.text.CommittedString()
		check(s.Driver().Press(x, y, gfx.PointerButtonPrimary))
		check(s.Driver().Move(column.X+column.Width/2, targetY))
		if !tab.markdownInput.blockControls.drag.started || tab.source.text.CommittedString() != source {
			t.Fatal("drag should preview the drop without editing")
		}
		check(s.Driver().Release(column.X+column.Width/2, targetY, gfx.PointerButtonPrimary))
	}
	check(s.Frame())
	dragBlock(fromLeft, 0, false)
	expect(fromRight + "\n\n" + groupSource(left+"\n\n"+fromLeft, right) + "\n\n末尾正文")

	dragBlock(fromRight, 1, true)
	beforeCross := groupSource(left+"\n\n"+fromLeft, fromRight+"\n\n"+right) + "\n\n末尾正文"
	expect(beforeCross)

	dragBlock(fromLeft, 1, false)
	afterCross := groupSource(left, fromRight+"\n\n"+right+"\n\n"+fromLeft) + "\n\n末尾正文"
	expect(afterCross)
	_, err := s.Driver().ShortcutChord(gfx.ModifierControl, 'z')
	check(err)
	expect(beforeCross)
	_, err = s.Driver().ShortcutChord(gfx.ModifierControl, 'y')
	check(err)
	expect(afterCross)

	dragBlock(fromRight, 0, true)
	afterCross = groupSource(fromRight+"\n\n"+left, right+"\n\n"+fromLeft) + "\n\n末尾正文"
	expect(afterCross)

	hoverBlock(right)
	check(s.ClickLabel("button:分栏操作"))
	check(s.ClickLabel("menuitem:取消分栏"))
	plain := fromRight + "\n\n" + left + "\n\n" + right + "\n\n" + fromLeft + "\n\n末尾正文"
	expect(plain)
	if len(tab.markdown.View.ColumnGroups()) != 0 {
		t.Fatal("unwrapped content stayed in columns")
	}
	_, err = s.Driver().ShortcutChord(gfx.ModifierControl, 'z')
	check(err)
	expect(afterCross)
}

func TestMarkdownUnwrapColumnsWithOneEmptySide(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: markdownColumnsPrefix + markdownColumnsSuffix}, "空左栏.md")
	s := openTestSession(t, m)
	doc := tab.markdown.ParsedDocument()
	at := doc.Blocks[0].ColumnGroup.Contents[1].Start
	markdownLiveClick(t, s, tab, at)
	if err := s.Type("只在右栏"); err != nil {
		t.Fatal(err)
	}
	tab.markdownInput.live.unwrapMarkdownColumns(0)
	if got := tab.source.text.CommittedString(); got != "只在右栏" {
		t.Fatalf("unwrapped right column = %q", got)
	}
}
