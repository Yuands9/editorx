package editor

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestMouseSideButtonsNavigateEditorHistory(t *testing.T) {
	for _, mode := range []struct {
		name      string
		newWindow func() *editorApp
	}{{"EditorX", newEditorApp}, {"IDE", newIDEEditorApp}} {
		t.Run(mode.name, func(t *testing.T) {
			m := mode.newWindow()
			m.dataDirectory = t.TempDir()
			first := m.addTab(document{saved: "first file"}, "first.txt")
			first.source.text.MoveTo(4, false)
			s := openTestSession(t, m)
			second := m.addTab(document{saved: "second file"}, "second.txt")
			second.source.text.MoveTo(6, false)
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			press := func(button gfx.PointerButton) {
				t.Helper()
				if err := s.Driver().ClickButton(480, 240, button); err != nil {
					t.Fatal(err)
				}
			}
			press(gfx.PointerButtonBack)
			if m.active != first || first.source.text.Caret() != 4 {
				t.Fatalf("Back did not restore the previous tab and caret: active=%s caret=%d index=%d points=%+v", m.active.name, first.source.text.Caret(), m.navigation.index, m.navigation.points)
			}
			press(gfx.PointerButtonForward)
			if m.active != second || second.source.text.Caret() != 6 {
				t.Fatal("Forward did not restore the next tab and caret")
			}
			m.openApplicationSettings()
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			press(gfx.PointerButtonBack)
			if m.active != second || !m.appSettings.open {
				t.Fatal("Back affected document history while settings was open")
			}
		})
	}
}
