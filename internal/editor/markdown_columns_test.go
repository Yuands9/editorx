package editor

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

func TestMarkdownColumnsEditResizeAndReopen(t *testing.T) {
	m := newEditorApp()
	path := putBacklinkFixture(t, t.TempDir(), "分栏.md", "上方段落")
	m.load(path)
	tab := m.active
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	getGroup := func(t *testing.T, tab *editorTab) components.MarkdownColumns {
		t.Helper()
		groups := tab.markdown.View.ColumnGroups()
		if len(groups) != 1 {
			t.Fatalf("rendered column groups = %d, source = %q", len(groups), tab.source.text.CommittedString())
		}
		return groups[0]
	}
	check(session.Frame())
	check(session.ClickLabel("button:插入内容"))
	check(session.Type("分栏"))
	check(session.Driver().Key(gfx.KeyEnter, 0))
	group := getGroup(t, tab)
	if group.Percent != 50 || group.Contents[0].Start != group.Contents[0].End || group.Contents[1].Start != group.Contents[1].End {
		t.Fatalf("new group = %+v", group)
	}
	check(session.Type("第一栏"))
	check(session.Driver().Key(gfx.KeyEnter, 0))
	check(session.Type("左边的第二段"))
	group = getGroup(t, tab)
	markdownLiveClick(t, session, tab, group.Contents[1].Start)
	check(session.Type("第二栏"))
	check(session.Driver().Key(gfx.KeyEnter, 0))
	check(session.Type("右边的第二段"))
	group = getGroup(t, tab)
	left, right := group.Contents[0], group.Contents[1]
	document := tab.source.text.CommittedString()
	if document[left.Start:left.End] != "第一栏\n\n左边的第二段" || document[right.Start:right.End] != "第二栏\n\n右边的第二段" {
		t.Fatalf("edits escaped their own column: %q", document)
	}
	leftCaret, lok := tab.markdown.View.CaretAtSource(left.Start)
	rightCaret, rok := tab.markdown.View.CaretAtSource(right.Start)
	if !lok || !rok || rightCaret.X-leftCaret.X < 100 || leftCaret.Y != rightCaret.Y {
		t.Fatalf("columns do not start side-by-side: left=%+v right=%+v", leftCaret, rightCaret)
	}
	markdownLiveClick(t, session, tab, left.End)
	check(session.Driver().Key(gfx.KeyTab, 0))
	if caret := tab.source.text.ByteOffset(tab.source.text.Caret()); caret != right.Start {
		t.Fatalf("Tab landed at %d instead of the right column start %d", caret, right.Start)
	}
	hit, err := session.Locate("separator:调整分栏宽度")
	check(err)
	startX, y := hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2
	endX := startX + (group.Bounds.Width-group.Divider.Width)*.17
	check(session.Driver().Press(startX, y, gfx.PointerButtonPrimary))
	check(session.Driver().Move(endX, y))
	if tab.source.text.CommittedString() != document {
		t.Fatal("resize rewrote source before the divider was released")
	}
	check(session.Driver().Release(endX, y, gfx.PointerButtonPrimary))
	group = getGroup(t, tab)
	if group.Percent != 67 || group.Contents[0].Bounds.Width <= 1.8*group.Contents[1].Bounds.Width {
		t.Fatalf("dragged widths = %+v", group)
	}
	resized := strings.Replace(document, markdown.ColumnsOpen+"050", markdown.ColumnsOpen+"067", 1)
	if got := tab.source.text.CommittedString(); got != resized {
		t.Fatalf("divider edit changed column content: %q", got)
	}
	_, err = session.Driver().ShortcutChord(gfx.ModifierControl, 'z')
	check(err)
	if getGroup(t, tab).Percent != 50 || tab.source.text.CommittedString() != document {
		t.Fatal("undo did not restore the divider in one step")
	}
	_, err = session.Driver().ShortcutChord(gfx.ModifierControl, 'y')
	check(err)
	if getGroup(t, tab).Percent != 67 {
		t.Fatal("redo did not restore the resized divider")
	}
	if !m.saveTextTab(tab, false) {
		t.Fatal("saving the column group failed")
	}
	reopened := newEditorApp()
	reopened.load(filepath.Clean(path))
	reopenedSession := openTestSession(t, reopened)
	if got := reopened.active.source.text.CommittedString(); got != resized {
		t.Fatalf("reopened document = %q", got)
	}
	saved := getGroup(t, reopened.active)
	if saved.Percent != 67 || !reopenedSession.HasText("右边的第二段") || !reopenedSession.HasText("左边的第二段") {
		t.Fatalf("reopened layout lost both lanes or their widths: %+v", saved)
	}
	reopened.active.setMarkdownEditingClosed(true)
	check(reopenedSession.Frame())
	if _, err := reopenedSession.Locate("separator:调整分栏宽度"); err == nil {
		t.Fatal("read-only Markdown still exposes the editable divider")
	}
}

func TestMarkdownColumnBlockConversionPreservesSource(t *testing.T) {
	const before = "第一段 **加粗**\n延续行\n\n后续段"
	m := newEditorApp()
	tab := m.addTab(document{saved: before}, "转换.md")
	session := openTestSession(t, m)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	caret, ok := tab.markdown.View.CaretAtSource(0)
	if !ok {
		t.Fatal("cannot locate the paragraph")
	}
	if err := session.Driver().Move(caret.X+4, caret.Y+caret.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"button:块操作", "menuitem:转换为", "menuitem:分栏"} {
		if err := session.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	want := fmt.Sprintf("%s第一段 **加粗**\n延续行%s\n\n后续段", markdownColumnsPrefix, markdownColumnsSuffix)
	if got := tab.source.text.CommittedString(); got != want {
		t.Fatalf("conversion lost Markdown: %q", got)
	}
}
