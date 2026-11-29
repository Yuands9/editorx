package editor

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestIDEJavaSymbolAndStructureUI(t *testing.T) {
	root, files := javaSourceFixture(t)
	m := newIDEEditorApp()
	m.addProjects(root)
	m.load(filepath.Join(root, "web", "Controller.java"))
	s := openTestSession(t, m)
	if handled, err := s.Driver().ShortcutChord(gfx.ModifierControl|gfx.ModifierAlt, 'n'); err != nil || !handled {
		t.Fatalf("symbol shortcut: %t %v", handled, err)
	}
	if m.palette == nil || m.palette.java == nil {
		t.Fatal("Java symbol palette did not open")
	}
	m.palette.query.SetText("ServiceImpl#fetch")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		return m.palette != nil && len(m.palette.matches) == 2
	}, 5*time.Second); err != nil {
		t.Fatal(err, m.palette.java.problem)
	}
	if err := s.ClickLabel("fetch(String)"); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "impl", "ServiceImpl.java")
	if m.active == nil || m.active.doc.path != target {
		t.Fatal("clicking a method did not open the implementation module")
	}
	source := files["impl/ServiceImpl.java"]
	pos := m.active.source.text.ByteOffset(m.active.source.text.Caret())
	if pos != strings.Index(source, "fetch(String input)") {
		t.Fatalf("method caret = %d", pos)
	}
	if err := s.ClickLabel("button:文件结构"); err != nil {
		t.Fatal(err)
	}
	state := &m.ide.java.structure
	if err := s.WaitFor(func(app.Snapshot) bool { return len(state.rows) >= 3 }, 5*time.Second); err != nil {
		t.Fatal(err)
	}

	draft := strings.TrimSpace(source)
	draft = strings.TrimSuffix(draft, "}") + "\n  private int counter;\n  void draftTask() {}\n  class Inner { void helper() {} }\n}\n"
	m.active.source.replace(draft)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	has := func(label string) bool {
		return slices.ContainsFunc(state.rows, func(row javaStructureRow) bool { return row.label == label })
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return has("counter: int") && has("draftTask()") && has("helper()") }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:draftTask()"); err != nil {
		t.Fatal(err)
	}
	if at := m.active.source.text.ByteOffset(m.active.source.text.Caret()); at != strings.Index(draft, "draftTask") {
		t.Fatalf("outline caret = %d", at)
	}
	if m.ide.java.server != nil || m.ide.java.cancel != nil {
		t.Fatal("structure or symbol search started a JVM")
	}
}
