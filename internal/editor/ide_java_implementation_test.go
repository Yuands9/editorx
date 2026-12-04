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
	if handled, err := s.Driver().ShortcutChord(testPrimary|gfx.ModifierAlt, 'i'); err != nil || !handled {
		t.Fatalf("Ctrl+Alt+I was not handled: %v, %v", handled, err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return m.active.doc.path == impl }, 120*time.Second); err != nil {
		t.Fatalf("did not open the ServiceImpl from Controller: %v; status=%s", err, m.ide.java.status)
	}
	t.Logf("Ctrl+Alt+I opened ServiceImpl.java in %s", time.Since(start).Round(time.Millisecond))
	method := m.active
	call := strings.Index(implementation, "normalize") + 2
	ctrlClickSourceText(t, s, method, call)
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.navigation.points[m.navigation.index].symbol.name == "normalize"
	}, 5*time.Second))
	editor := method.source.text
	editor.MoveTo(0, false)
	const insert = "// 移动调用处和声明。\n"
	editor.Insert(insert)
	value := editor.CommittedString()
	editor.MoveTo(editor.RuneIndex(strings.Index(value, "return \"ready\"")), false)
	check(s.Frame())
	ctrlClickSourceText(t, s, method, strings.LastIndex(value, "normalize")+2)
	if m.active != method || method.source.text.ByteOffset(method.source.text.Caret()) != call+len(insert) {
		t.Fatal("clicking the nested method after moving the caret did not restore its call site")
	}
	ctrlClickSourceText(t, s, method, strings.Index(value, "fetch")+2)
	if m.active.doc.path != control || pane.text.ByteOffset(pane.text.Caret()) != strings.Index(source, "fetch")+2 {
		t.Fatal("Ctrl-clicking the destination method did not restore the original call site")
	}
}

func TestIDEJavaControlClickDirectService(t *testing.T) {
	root := t.TempDir()
	write := func(path, body string) string {
		t.Helper()
		path = filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("pom.xml", "<project><modules><module>service</module><module>web</module></modules></project>")
	write("service/pom.xml", "<project/>")
	write("web/pom.xml", "<project/>")
	write("service/src/main/java/api/Service.java", "package api; public interface Service { int fetch(int id); int fetch(); int idle(); }")
	impl := "package impl;\nimport api.Service;\npublic class ServiceImpl implements Service {\n" +
		strings.Repeat(" // 服务说明\n", 50) +
		" public int fetch(int id) { return id; }\n public int fetch() { return 0; }\n public int idle() { return 0; }\n}"
	method := write("service/src/main/java/impl/ServiceImpl.java", impl)
	const caller = "package web;\nimport api.Service;\nclass Controller {\n Service service;\n int one() { return service.fetch(1); }\n int two() { return service.fetch(); }\n int three() { return service.fetch(); }\n}"
	control := write("web/src/main/java/web/Controller.java", caller)
	write("web/src/main/java/web/Other.java", "package web; class Other { int idle() { return 1; } int run() { return idle(); } /* service.idle() */ }")
	for _, project := range []bool{true, false} {
		name := "loose file"
		if project {
			name = "open project"
		}
		t.Run(name, func(t *testing.T) {
			m := newIDEEditorApp()
			m.dataDirectory = t.TempDir()
			if project {
				m.addProjects(root)
			}
			m.load(method)
			service := m.active
			s := openTestSession(t, m)
			t.Cleanup(m.ide.java.stop)
			wait := func(done func() bool) {
				t.Helper()
				if err := s.WaitFor(func(app.Snapshot) bool { return done() }, 5*time.Second); err != nil {
					t.Fatalf("navigation timed out: %v, status=%q, active=%s, results=%v", err, m.ide.java.status, m.active.doc.path, m.ide.java.locations)
				}
			}
			ctrlClickSourceText(t, s, service, strings.Index(impl, "fetch(int")+2)
			wait(func() bool { return strings.EqualFold(m.active.doc.path, control) })
			use := strings.Index(caller, "fetch(1)")
			if m.active.source.text.Caret() != use {
				t.Fatalf("unique caller opened at %d, want %d", m.active.source.text.Caret(), use)
			}
			ctrlClickSourceText(t, s, m.active, use+2)
			wait(func() bool { return m.active == service })
			ctrlClickSourceText(t, s, service, strings.Index(impl, "fetch()")+2)
			wait(func() bool { return m.ide.java.panel == "callers" && len(m.ide.java.locations) == 2 })
			for i, location := range m.ide.java.locations {
				if !strings.EqualFold(lspURIPath(location.URI), control) || location.Range.Start.Line != i+5 {
					t.Fatalf("wrong overload or caller in results: %+v", location)
				}
			}
			label := control
			if project {
				label, _ = filepath.Rel(root, control)
			}
			if err := s.ClickLabel(label + ":7"); err != nil {
				t.Fatal("could not select a caller in the usages panel", err)
			}
			wait(func() bool { return strings.EqualFold(m.active.doc.path, control) })
			last := strings.LastIndex(caller, "fetch()")
			if m.active.source.text.Caret() != last {
				t.Fatal("the selected caller was not revealed")
			}
			ctrlClickSourceText(t, s, m.active, last+2)
			wait(func() bool { return m.active == service })
			ctrlClickSourceText(t, s, service, strings.Index(impl, "idle()")+2)
			wait(func() bool { return m.status == uiText("当前源码中未找到此方法的调用位置") })
			if len(m.ide.java.locations) != 0 || m.active != service {
				t.Fatal("no-match lookup retained stale callers or changed files")
			}
		})
	}
}

func ctrlClickSourceText(t *testing.T, session *headless.Session, tab *editorTab, offset int) {
	t.Helper()
	editor := tab.source.text
	selection := editor.Selection()
	view := &tab.source.view.Code
	if err := session.KeyDown(testPrimaryKeys("ctrl")); err != nil {
		t.Fatal(err)
	}
	editor.MoveTo(editor.RuneIndex(offset), false)
	view.Reveal(offset)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	rect, ok := view.CaretBounds()
	if !ok {
		t.Fatalf("text at byte offset %d is outside the editor", offset)
	}
	// A mouse click can target scrolled text while the caret is on another line.
	x, y := view.ScrollX(), view.ScrollY()
	editor.SetSelection(selection)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	view.SetScrollX(x)
	view.SetScrollY(y)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	err := session.Click(rect.X, rect.Y+rect.Height/2)
	release := session.KeyUp(testPrimaryKeys("ctrl"))
	if err != nil {
		t.Fatal(err)
	}
	if release != nil {
		t.Fatal(release)
	}
}
