package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestCoreColumnPointerAndClipboard(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "abcde\n12345\nABCDE", eol: "LF"}, "columns.txt")
	s := openTestSession(t, m)
	p := tab.source
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	point := func(caret int) gfx.Point {
		p.text.MoveTo(caret, false)
		check(s.Frame())
		rect, ok := p.view.Code.CaretBounds()
		if !ok {
			t.Fatal("caret geometry unavailable")
		}
		return gfx.Point{X: rect.X, Y: rect.Y + rect.Height/2}
	}
	from, to := point(1), point(16)
	p.text.MoveTo(0, false)
	check(s.Frame())
	check(s.KeyDown("alt"))
	check(s.Driver().Press(from.X, from.Y, gfx.PointerButtonPrimary))
	check(s.Driver().Move(to.X, to.Y))
	check(s.Driver().Release(to.X, to.Y, gfx.PointerButtonPrimary))
	check(s.KeyUp("alt"))
	if p.text.SelectionCount() != 3 {
		t.Fatal("Alt drag failed", p.text.Selections())
	}
	_, err := s.Driver().ShortcutChord(testPrimary, 'c')
	check(err)
	if got := s.Driver().Clipboard(); got != "bcd\n234\nBCD" {
		t.Fatalf("clipboard=%q", got)
	}
	if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
		check(s.Screenshot(filepath.Join(dir, "column-selection.png")))
	}
	check(s.Type("X"))
	if p.text.String() != "aXe\n1X5\nAXE" {
		t.Fatal(p.text.String())
	}
	_, err = s.Driver().ShortcutChord(testPrimary, 'z')
	check(err)
	if p.text.String() != "abcde\n12345\nABCDE" {
		t.Fatal("column undo failed")
	}
	check(s.KeyDown("alt"))
	check(s.KeyDown("shift"))
	check(s.Driver().Press(to.X, to.Y, gfx.PointerButtonPrimary))
	check(s.Driver().Move(from.X, from.Y))
	if p.text.SelectionCount() != 3 {
		t.Fatal("reverse Alt+Shift drag did not select a rectangle")
	}
	check(s.Driver().Move(to.X, to.Y))
	if p.text.SelectionCount() != 1 || p.text.Selection().Start != p.text.Selection().End {
		t.Fatal("returning the drag to its anchor did not collapse the rectangle")
	}
	check(s.Driver().Move(from.X, from.Y))
	check(s.Driver().Release(from.X, from.Y, gfx.PointerButtonPrimary))
	check(s.KeyUp("shift"))
	check(s.KeyUp("alt"))
	if p.text.SelectionCount() != 3 || p.copySelections() != "bcd\n234\nBCD" {
		t.Fatal("Alt+Shift drag did not preserve the selected columns")
	}
	p.text.MoveTo(1, false)
	check(s.Frame())
	check(s.Driver().Key(gfx.KeyDown, testPrimary|gfx.ModifierAlt))
	check(s.Driver().Key(gfx.KeyDown, testPrimary|gfx.ModifierAlt))
	if p.text.SelectionCount() != 3 {
		t.Fatal("keyboard carets failed", p.text.Selections())
	}
	check(s.Driver().Key(gfx.KeyEscape, 0))
	if p.text.SelectionCount() != 1 {
		t.Fatal("Escape did not clear secondary carets")
	}
}

func TestCoreColumnPointerClick(t *testing.T) {
	const row = "1234567890abcdef"
	const selected = "123456789"
	const stride = len(row) + 1
	source := strings.Repeat(row+"\n", 10) + "unselected"
	for _, test := range []struct {
		name string
		open func() *editorApp
	}{
		{"EditorX", newEditorApp},
		{"EditorX IDE", newIDEEditorApp},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := test.open()
			tab := m.addTab(document{saved: source, eol: "LF"}, "columns.txt")
			s := openTestSession(t, m)
			pane := tab.source
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			point := func(caret int) gfx.Point {
				t.Helper()
				pane.text.MoveTo(caret, false)
				check(s.Frame())
				rect, ok := pane.view.Code.CaretBounds()
				if !ok {
					t.Fatal("caret geometry unavailable")
				}
				return gfx.Point{X: rect.X, Y: rect.Y + rect.Height/2}
			}
			first, tenth := point(0), point(9*stride+9)
			selectBlock := func(from, to gfx.Point) {
				t.Helper()
				check(s.Click(from.X, from.Y))
				check(s.KeyDown("shift"))
				check(s.KeyDown("alt"))
				check(s.Click(to.X, to.Y))
				check(s.KeyUp("alt"))
				check(s.KeyUp("shift"))

				ranges := pane.text.Selections()
				if len(ranges) != 10 {
					t.Fatalf("selected %d rows, wanted 10: %+v", len(ranges), ranges)
				}
				for i, got := range ranges {
					want := text.Range{Start: i * stride, End: i*stride + 9}
					if got != want {
						t.Errorf("row %d: selected %+v, wanted %+v", i+1, got, want)
					}
				}
				_, err := s.Driver().ShortcutChord(testPrimary, 'c')
				check(err)
				if got, want := s.Driver().Clipboard(), strings.Repeat(selected+"\n", 9)+selected; got != want {
					t.Errorf("copied %q, wanted %q", got, want)
				}
			}
			selectBlock(first, tenth)
			selectBlock(tenth, first)
		})
	}
}

func TestCoreFormatDraftSurvivesRestoreAndClose(t *testing.T) {
	store, err := openSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(path, []byte("sample\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	store.attach(m)
	m.load(path)
	tab := m.active
	m.convertTextEOL(tab, "LF")
	m.convertTextEncoding(tab, utf8Encoding, true)
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	restored, err := openSessionStore(store.directory)
	if err != nil {
		t.Fatal(err)
	}
	tab = restored.windows[0].active
	if !tab.modified() || tab.doc.eol != "LF" || !tab.doc.bom {
		t.Fatal("format draft lost")
	}
	m.removeTab(m.active)
	m.reopenClosedTab()
	if !m.active.modified() || m.active.doc.eol != "LF" || !m.active.doc.bom {
		t.Fatal("closed format draft lost")
	}
}

func TestCoreSaveAllWaitsForBackgroundWrites(t *testing.T) {
	m := newEditorApp()
	dir := t.TempDir()
	for _, name := range []string{"one.txt", "two.txt"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("initial"), 0600); err != nil {
			t.Fatal(err)
		}
		m.load(path)
		m.active.source.replace(strings.Repeat(name, backgroundTextBytes/4))
	}
	s := openTestSession(t, m)
	m.saveAllTabs()
	if !m.savingAll {
		t.Fatal("save-all finished before background write")
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return !m.savingAll }, 8*time.Second); err != nil {
		t.Fatal(err)
	}
	for _, tab := range m.tabs {
		data, err := os.ReadFile(tab.doc.path)
		if err != nil || string(data) != tab.source.text.String() || tab.modified() {
			t.Fatal("save-all did not persist", err)
		}
	}
}

func TestCoreSelectionAll(t *testing.T) {
	p := newEditorPane("foo foo foo", false)
	p.selectNextOccurrence(true)
	if p.text.SelectionCount() != 3 {
		t.Fatal(p.text.Selections())
	}
	p.text.Insert("词")
	if p.text.String() != "词 词 词" {
		t.Fatal(p.text.String())
	}
	p.text.Undo()
	p.text.SetSelection(text.Range{Start: 0, End: 11})
	p.splitSelectionLines()
	if p.text.SelectionCount() != 1 {
		t.Fatal("single line unexpectedly split")
	}
}
