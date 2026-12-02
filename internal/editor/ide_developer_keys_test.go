package editor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
)

func TestIDEDeveloperShortcutsAndJavaRefactoring(t *testing.T) {
	root := t.TempDir()
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	parent := "class Parent { int calculate(int value) { return value; } }\n"
	service := `import java.util.Map;
import java.util.List;
class Service extends Parent {
    /** Calculates the answer. */
    @Override int calculate(int value) {
        audit(value);
        return increment(value);
    }
    private void audit(int i) { System.out.println(i); }
    private int increment(int value) { return value + 1; }
}
`
	caller := "import static java.lang.Math.abs;\nclass Caller { int run(Service s) { bogus(); s.calculate(); return s.calculat(abs(2)); } }\n"
	for name, source := range map[string]string{"Parent.java": parent, "Service.java": service, "Caller.java": caller} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"Parent.java", "Service.java", "Caller.java"} {
		m.load(filepath.Join(root, name))
	}
	state := &m.ide.java
	callerTab := m.active
	serviceTab := m.tabAtPath(filepath.Join(root, "Service.java"))
	parentTab := m.tabAtPath(filepath.Join(root, "Parent.java"))
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wait := func(ready func() bool) {
		t.Helper()
		check(s.WaitFor(func(app.Snapshot) bool { return ready() }, 7*time.Second))
	}
	move := func(tab *editorTab, needle string) {
		t.Helper()
		m.activate(tab)
		check(s.Frame())
		check(s.ClickLabel("textfield:代码编辑区"))
		editor := tab.source.text
		At := strings.Index(editor.CommittedString(), needle)
		if At < 0 {
			t.Fatalf("missing code %q", needle)
		}
		editor.MoveTo(editor.RuneIndex(At), false)
		tab.source.focus = true
		check(s.Frame())
	}
	wait(func() bool { return len(state.inspection.result.byFile[callerTab.doc.path]) == 3 })
	move(callerTab, "class Caller")
	check(s.Keys("F2"))
	if caret := callerTab.source.text.Caret(); caret != strings.Index(caller, "bogus") {
		t.Fatalf("F2 caret %d", caret)
	}
	check(s.Keys("Shift+F2"))
	if caret := callerTab.source.text.Caret(); caret != strings.Index(caller, "calculat(abs") {
		t.Fatalf("Shift+F2 caret %d", caret)
	}
	check(s.Keys("Alt+Enter"))
	if err := s.WaitFor(func(app.Snapshot) bool { return state.assistance != nil }, 2*time.Second); err != nil {
		t.Fatalf("Alt+Enter: %v; Java=%q, editor=%q, blocked=%t", err, state.status, m.status, m.interactionBlocked())
	}
	check(s.ClickLabel("button:calculate"))
	if !strings.Contains(callerTab.source.text.CommittedString(), "s.calculate(abs(2))") {
		t.Fatal("quick fix did not repair misspelling")
	}

	move(serviceTab, "calculate(int")
	check(s.Keys("Ctrl+Q"))
	wait(func() bool { return state.assistance != nil })
	if !strings.Contains(state.assistance.items[0].detail, "Calculates the answer.") {
		t.Fatal("Javadoc was missing")
	}
	check(s.Keys("Escape"))
	check(s.Keys(testPrimaryKeys("Ctrl+U")))
	wait(func() bool { return m.active == parentTab })
	move(serviceTab, "calculate(int")
	check(s.Keys(testPrimaryKeys("Ctrl+Alt+H")))
	wait(func() bool { return state.assistance != nil })
	if len(state.assistance.callers) != 1 || len(state.assistance.calls) != 2 {
		t.Fatalf("unexpected call hierarchy: %+v", state.assistance)
	}
	check(s.Keys("Escape"))
	move(serviceTab, "increment(value)")
	check(s.Keys(testPrimaryKeys("Ctrl+P")))
	if err := s.WaitFor(func(app.Snapshot) bool { return state.assistance != nil }, 2*time.Second); err != nil {
		t.Fatalf("Ctrl+P: %v; Java=%q, palette=%t, blocked=%t, focused=%t, caret=%d, expected=%d",
			err, state.status, m.palette != nil, m.interactionBlocked(), serviceTab.source.focused,
			serviceTab.source.text.Caret(), strings.Index(serviceTab.source.text.CommittedString(), "increment(value)"))
	}
	if len(state.assistance.items) == 0 || !strings.Contains(state.assistance.items[0].label, "int value") {
		t.Fatal("parameter names did not appear")
	}
	check(s.Keys("Escape"))
	check(s.Keys(testPrimaryKeys("Ctrl+Alt+O")))
	if strings.Contains(serviceTab.source.text.CommittedString(), "import java.util.") {
		t.Fatal("unused imports were retained")
	}

	edit := func(keys, name string) {
		t.Helper()
		check(s.Keys(testPrimaryKeys(keys)))
		if state.refactor == nil {
			t.Fatalf("no refactor dialog for %s", keys)
		}
		check(s.ClickLabel("textfield:新名称"))
		check(s.Type(name))
		check(s.ClickLabel("button:预览修改"))
		wait(func() bool {
			return state.refactor != nil && state.refactor.job == nil && state.refactor.preview == nil
		})
		if len(state.refactor.plan) == 0 {
			t.Fatal(state.refactor.problem)
		}
		if len(state.refactor.changes.blocks) == 0 || !strings.Contains(state.refactor.diff.Snapshot.Value, name) {
			t.Fatal("refactoring preview did not show the changed source")
		}
		check(s.ClickLabel("button:应用修改"))
		wait(func() bool { return state.refactor == nil })
	}
	move(serviceTab, "calculate(int")
	edit("Shift+F6", "compute")
	if !strings.Contains(parentTab.source.text.CommittedString(), "int compute(") ||
		!strings.Contains(callerTab.source.text.CommittedString(), "s.compute(abs(2))") {
		t.Fatal("rename did not update declaration, override and caller")
	}
	m.undoJavaRefactor()
	if !strings.Contains(parentTab.source.text.CommittedString(), "int calculate(") ||
		!strings.Contains(callerTab.source.text.CommittedString(), "s.calculate(abs(2))") {
		t.Fatal("undo did not restore all files in the refactoring")
	}
	move(serviceTab, "calculate(int")
	edit("Shift+F6", "compute")
	move(serviceTab, "increment(int")
	edit("Ctrl+F6", "offset")
	if !strings.Contains(serviceTab.source.text.CommittedString(), "increment(value, 0)") ||
		!strings.Contains(serviceTab.source.text.CommittedString(), "increment(int value, int offset)") {
		t.Fatal("signature change did not update declarations and calls")
	}
	move(serviceTab, "audit(value);")
	editor := serviceTab.source.text
	start := editor.Caret()
	editor.SetSelection(text.Range{Start: start, End: start + len("audit(value);")})
	check(s.Frame())
	edit("Ctrl+Alt+M", "logValue")
	value := editor.CommittedString()
	if !strings.Contains(value, "logValue(value);") || !strings.Contains(value, "void logValue(int value)") {
		t.Fatal("extract method did not preserve captured parameter", value)
	}
	if javac := os.Getenv("EDITORX_QA_JAVAC"); javac != "" {
		build := t.TempDir()
		var paths []string
		for _, tab := range []*editorTab{parentTab, serviceTab, callerTab} {
			path := filepath.Join(build, filepath.Base(tab.doc.path))
			value := tab.source.text.CommittedString()
			if tab == callerTab {
				value = strings.ReplaceAll(strings.ReplaceAll(value, "bogus(); ", ""), "s.calculate(); ", "")
			}
			check(os.WriteFile(path, []byte(value), 0600))
			paths = append(paths, path)
		}
		command := exec.Command(javac, append([]string{"-encoding", "UTF-8", "-d", build}, paths...)...)
		if out, err := command.CombinedOutput(); err != nil {
			t.Fatalf("javac after refactoring: %v\n%s", err, out)
		}
	}
	move(serviceTab, "class Service")
	editor.Insert("/*edited*/ ")
	check(s.Frame())
	expected := editor.Caret()
	move(callerTab, "class Caller")
	check(s.Keys("Ctrl+Shift+Backspace"))
	if m.active != serviceTab || editor.Caret() != expected {
		t.Fatal("did not return to the last edit")
	}

	for range 2 {
		check(s.KeyDown("shift"))
		check(s.KeyUp("shift"))
	}
	check(s.ClickLabel("textfield:全局搜索搜索"))
	check(s.Type("compute"))
	wait(func() bool {
		for _, item := range m.palette.matches {
			if item.javaMethod && strings.Contains(item.label, "compute") {
				return true
			}
		}
		return false
	})
}
