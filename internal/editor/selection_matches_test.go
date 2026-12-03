package editor

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestDoubleClickHighlightsMatchingWords(t *testing.T) {
	for _, mode := range []string{"editor", "ide"} {
		t.Run(mode, func(t *testing.T) {
			m := newEditorApp()
			if mode == "ide" {
				m = newIDEEditorApp()
			}
			m.setLightMode(false)
			value := "token TOKEN tokenized token\n中文 中文\n" + strings.Repeat("other words\n", 100) + "token\n"
			tab := m.addTab(document{saved: value, eol: "LF"}, "matches.txt")
			session := openTestSession(t, m)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(session.ClickLabel("textfield:代码编辑区"))
			countHighlights := func() int {
				count := 0
				for _, shape := range session.Snapshot().Primitives {
					if shape.Color == gfx.RGBA(73, 199, 168, .28) {
						count++
					}
				}
				return count
			}
			selectWord := func(caret int, expected string) {
				t.Helper()
				tab.source.text.MoveTo(caret, false)
				check(session.Frame())
				bounds, visible := tab.source.view.Code.CaretBounds()
				if !visible {
					t.Fatal("caret was not visible in the code editor")
				}
				check(session.DoubleClick(bounds.X+2, bounds.Y+bounds.Height/2))
				if got := tab.source.copySelections(); got != expected {
					t.Fatalf("double click selected %q, want %q", got, expected)
				}
				if count := countHighlights(); count != 1 {
					t.Fatalf("expected exactly one other match, got %d", count)
				}
			}
			selectWord(0, "token")
			selectWord(len("token TOKEN tokenized token\n"), "中文")
			tab.source.text.SetSelection(text.Range{Start: 1, End: 4})
			check(session.Frame())
			if count := countHighlights(); count != 2 {
				t.Fatalf("expected two literal matches for the partial selection, got %d", count)
			}
			selectWord(0, "token")
			tab.source.view.Code.SetScrollY(tab.source.view.Code.MaxScrollY())
			check(session.Frame())
			if count := countHighlights(); count != 1 {
				t.Fatalf("matching word at the bottom did not appear after scrolling, got %d", count)
			}
			tab.source.text.MoveTo(0, false)
			check(session.Frame())
			if countHighlights() != 0 {
				t.Fatal("the highlights remained after the selection was cleared")
			}
		})
	}
}
