package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestIDEJavaImplementationFromController(t *testing.T) {
	settings := ideJavaSettings{}
	root, data := t.TempDir(), t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, source string) string {
		path := filepath.Join(root, name)
		check(os.MkdirAll(filepath.Dir(path), 0700))
		check(os.WriteFile(path, []byte(source), 0600))
		return path
	}
	write("pom.xml", `<project xmlns="http://maven.apache.org/POM/4.0.0"><modelVersion>4.0.0</modelVersion><groupId>demo</groupId><artifactId>example</artifactId><version>1</version><properties><maven.compiler.source>17</maven.compiler.source><maven.compiler.target>17</maven.compiler.target></properties></project>`)
	write("src/main/java/demo/Service.java", "package demo; public interface Service { String fetch(); }\n")
	implementation := "package demo; public class ServiceImpl implements Service {\n" +
		" public String fetch() { return normalize(); }\n" + strings.Repeat("\n", 10) +
		" private String normalize() {\n" + strings.Repeat("\n", 10) + " return \"ready\";\n }\n}\n"
	impl := write("src/main/java/demo/ServiceImpl.java", implementation)
	source := "package demo; public class Controller { String get(Service service) { return service.fetch(); } }\n"
	control := write("src/main/java/demo/Controller.java", source)
	check(settings.save(data))
	m := newIDEEditorApp()
	m.dataDirectory = data
	m.addProjects(root)
	m.load(control)
	s := openTestSession(t, m)
	defer m.ide.java.stop()
	pane := m.active.source
	pane.text.MoveTo(pane.text.RuneIndex(strings.Index(source, "fetch")+2), false)
	pane.focused = true
	start := time.Now()
	if handled, err := s.Driver().ShortcutChord(gfx.ModifierControl, 't'); err != nil || !handled {
		t.Fatalf("Ctrl+T was not handled: %v, %v", handled, err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return m.active.doc.path == impl }, 120*time.Second); err != nil {
		t.Fatalf("did not open the ServiceImpl from Controller: %v; status=%s", err, m.ide.java.status)
	}
	t.Logf("Ctrl+T opened ServiceImpl.java in %s", time.Since(start).Round(time.Millisecond))
	method := m.active
	call := strings.Index(implementation, "normalize") + 2
	ctrlClickSourceText(t, s, method, call)
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.navigation.points[m.navigation.index].method.name == "normalize"
	}, 5*time.Second))
	editor := method.source.text
	editor.MoveTo(editor.RuneIndex(strings.Index(implementation, " private String normalize()")), false)
	editor.Insert(" // Shift the declaration.\n")
	value := editor.CommittedString()
	editor.MoveTo(editor.RuneIndex(strings.Index(value, "return \"ready\"")), false)
	check(s.Frame())
	ctrlClickSourceText(t, s, method, strings.LastIndex(value, "normalize")+2)
	if m.active != method || method.source.text.ByteOffset(method.source.text.Caret()) != call {
		t.Fatal("clicking the nested method after moving the caret did not restore its call site")
	}
	ctrlClickSourceText(t, s, method, strings.Index(value, "fetch")+2)
	if m.active.doc.path != control || pane.text.ByteOffset(pane.text.Caret()) != strings.Index(source, "fetch")+2 {
		t.Fatal("Ctrl-clicking the destination method did not restore the original call site")
	}
}

func ctrlClickSourceText(t *testing.T, session *headless.Session, tab *editorTab, offset int) {
	t.Helper()
	editor := tab.source.text
	selection := editor.Selection()
	editor.MoveTo(editor.RuneIndex(offset), false)
	tab.source.view.Code.Reveal(offset)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	rect, ok := tab.source.view.Code.CaretBounds()
	editor.SetSelection(selection)
	if !ok {
		t.Fatalf("text at byte offset %d is outside the editor", offset)
	}
	if err := session.KeyDown("ctrl"); err != nil {
		t.Fatal(err)
	}
	err := session.Click(rect.X, rect.Y+rect.Height/2)
	release := session.KeyUp("ctrl")
	if err != nil {
		t.Fatal(err)
	}
	if release != nil {
		t.Fatal(release)
	}
}
