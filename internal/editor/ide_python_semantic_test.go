package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestIDEPythonNavigationFromSingleFile(t *testing.T) {
	data := os.Getenv("EDITORX_TEST_PYTHON_DATA")
	if data == "" {
		t.Skip("set EDITORX_TEST_PYTHON_DATA for real Pyright verification")
	}
	root := t.TempDir()
	const serviceSource = "def describe():\n    return 'ok'\n"
	const callerSource = "from library.service import describe\n\ndef handle():\n    return describe()\n"
	const entrySource = "from tasks.caller import handle\n\nhandle()\n"
	for name, value := range map[string]string{
		"pyproject.toml":      "[project]\nname = 'editorx-navigation'\nversion = '0.0.0'\n",
		"library/__init__.py": "", "library/service.py": serviceSource,
		"tasks/__init__.py": "", "tasks/caller.py": callerSource, "main.py": entrySource,
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.dataDirectory = data
	m.load(filepath.Join(root, "tasks", "caller.py"))
	s := openTestSession(t, m)
	defer m.ide.python.stopLanguage()
	click := func(from, path, source, token string) {
		t.Helper()
		ctrlClickSourceText(t, s, m.active, strings.LastIndex(from, token)+2)
		wantOffset := strings.LastIndex(source, token)
		expected := filepath.Join(root, path)
		err := s.WaitFor(func(app.Snapshot) bool {
			return m.ide.python.request == nil && editorPathsEqual(m.active.doc.path, expected) &&
				m.active.source.text.ByteOffset(m.active.source.text.Caret()) == wantOffset
		}, 85*time.Second)
		if err != nil {
			t.Fatalf("navigation to %s:%d: %v (active %s, Python status %q)",
				path, wantOffset, err, m.active.doc.path, m.ide.python.status)
		}
	}
	click(callerSource, "library/service.py", serviceSource, "describe(")
	click(serviceSource, "tasks/caller.py", callerSource, "describe(")
	click(callerSource, "main.py", entrySource, "handle(")
}

func TestIDEPythonVirtualEnvironmentLanguageAndDebug(t *testing.T) {
	root, data := os.Getenv("EDITORX_TEST_PYTHON_PROJECT"), os.Getenv("EDITORX_TEST_PYTHON_DATA")
	if root == "" || data == "" {
		t.Skip("set EDITORX_TEST_PYTHON_PROJECT and EDITORX_TEST_PYTHON_DATA for real Pyright and debugpy verification")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, contents string) string {
		t.Helper()
		path := filepath.Join(root, name)
		check(os.MkdirAll(filepath.Dir(path), 0700))
		check(os.WriteFile(path, []byte(contents), 0600))
		return path
	}
	write("pyproject.toml", "[project]\nname = 'editorx-test'\nversion = '0.0.0'\n")
	write(".venv/Lib/site-packages/editorx_qa_sdk/__init__.py", "def venv_only() -> str:\n    return 'virtual environment'\n")
	const serviceSource = "def describe(name: str) -> str:\n    count = 3\n    label = name.upper()\n    return label + str(count)\n\nclass Counter:\n    async def 计算(self):\n        return 1\n"
	service := write("service.py", serviceSource)
	controllerSource := "from service import describe\nfrom editorx_qa_sdk import venv_only\nresult = describe(venv_only())\nprint(result)\n"
	controller := write("controller.py", controllerSource)
	const anotherSource = "from service import Counter, describe\nprint(describe('another'))\nasync def run():\n    return await Counter().计算()\n"
	another := write("another.py", anotherSource)
	prefs, err := configuredPython(data, root)
	check(err)
	interpreter, _, err := prefs.interpreter(root)
	check(err)
	if !strings.Contains(strings.ToLower(interpreter), `\.venv\scripts\python.exe`) {
		t.Fatal("the selected interpreter is not the project's real venv")
	}
	m := newIDEEditorApp()
	m.dataDirectory = data
	m.addProjects(root)
	m.load(controller)
	s := openTestSession(t, m)
	defer m.ide.python.stopLanguage()
	defer m.ide.python.debug.stop()
	check(s.Resize(1080, 680))
	state := &m.ide.python
	if state.server != nil || state.cancel != nil || state.debug.state.session != nil {
		t.Fatal("opening the Python project or script started a tool")
	}
	if m.activeIDEProjectType()&ideProjectJava != 0 {
		t.Fatal("Python project exposes unrelated Java tools")
	}
	move := func(token string, within int) {
		t.Helper()
		p := m.active.source
		offset := strings.LastIndex(p.text.CommittedString(), token)
		if offset < 0 {
			t.Fatalf("could not find %q in %s", token, m.active.doc.path)
		}
		p.text.MoveTo(p.text.RuneIndex(offset+within), false)
		check(s.Frame())
	}
	wait := func(label string, predicate func() bool) {
		t.Helper()
		if err := s.WaitFor(func(app.Snapshot) bool { return predicate() }, 25*time.Second); err != nil {
			t.Fatalf("%s: %v; language=%q debug=%q output=%q", label, err, state.status, state.debug.state.status, state.debug.output.Text())
		}
	}
	move("describe(", 3)
	start := time.Now()
	check(s.Driver().Key(gfx.KeyF12, 0))
	wait("Python definition", func() bool { return strings.EqualFold(m.active.doc.path, service) })
	t.Logf("cold Python definition in %s", time.Since(start).Round(time.Millisecond))
	move("describe(", 3)
	check(s.Driver().Key(gfx.KeyF12, gfx.ModifierShift))
	wait("Python references", func() bool { return state.referencesOpen && len(state.locations) >= 2 })
	m.hideIDETools()
	m.load(controller)
	check(s.Frame())
	ctrlClickSourceText(t, s, m.active, strings.LastIndex(controllerSource, "describe(")+2)
	wait("Ctrl-click Python call", func() bool {
		return editorPathsEqual(m.active.doc.path, service) &&
			m.active.source.text.ByteOffset(m.active.source.text.Caret()) == strings.Index(serviceSource, "describe(")
	})
	ctrlClickSourceText(t, s, m.active, strings.Index(serviceSource, "describe(")+2)
	wait("Ctrl-click Python declaration", func() bool {
		return state.request == nil && m.ideToolVisible(ideUsages) && state.referencesOpen
	})
	found := false
	for _, location := range state.locations {
		path := lspURIPath(location.URI)
		if editorPathsEqual(path, service) {
			t.Fatalf("Python callers included the declaration: %+v", location)
		}
		if location.Range.Start.Line == 0 && (editorPathsEqual(path, controller) || editorPathsEqual(path, another)) {
			t.Fatalf("Python callers included an import: %+v", location)
		}
		if editorPathsEqual(path, another) && location.Range.Start.Line == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing Python call in the unopened file: %+v", state.locations)
	}
	check(s.Frame())
	check(s.ClickLabel("button:controller.py:3"))
	wait("open Python call site from results", func() bool {
		return editorPathsEqual(m.active.doc.path, controller) &&
			m.active.source.text.ByteOffset(m.active.source.text.Caret()) == strings.LastIndex(controllerSource, "describe(")
	})
	m.load(another)
	m.openEditorSplit(m.active)
	check(s.Frame())
	split := m.editorSplit
	click := split.left.source.onControlClick
	if click == nil || !click(strings.Index(anotherSource, "计算(")+len("计"), false) {
		t.Fatal("split pane did not accept the Python method call")
	}
	wait("Ctrl-click async Python method in split", func() bool {
		return split.left == m.active && editorPathsEqual(m.active.doc.path, service) &&
			m.active.source.text.ByteOffset(m.active.source.text.Caret()) == strings.Index(serviceSource, "计算(")
	})
	m.editorSplit = nil
	m.load(controller)
	check(s.Frame())
	ctrlClickSourceText(t, s, m.active, strings.Index(controllerSource, "service")+2)
	wait("Ctrl-click Python import", func() bool { return strings.EqualFold(m.active.doc.path, service) })
	m.load(controller)
	check(s.Frame())
	ctrlClickSourceText(t, s, m.active, strings.Index(controllerSource, "editorx_qa_sdk")+2)
	sdk := filepath.Join(root, ".venv", "Lib", "site-packages", "editorx_qa_sdk", "__init__.py")
	wait("Ctrl-click venv import", func() bool { return strings.EqualFold(m.active.doc.path, sdk) })
	m.load(controller)
	p := m.active.source
	p.text.MoveTo(p.text.RuneCount(), false)
	p.text.Insert("import editorx_qa_sdk\neditorx_qa_sdk.venv_")
	check(s.Frame())
	p.focused = true
	check(s.Driver().Key(gfx.KeySpace, gfx.ModifierControl))
	wait("venv completion", func() bool {
		if p.completion == nil {
			return false
		}
		for _, item := range p.completion.items {
			if item == "venv_only" {
				return true
			}
		}
		return false
	})
	accepted := false
	for index, item := range p.completion.items {
		if item == "venv_only" {
			accepted = p.acceptCompletion(p.completion, index)
			break
		}
	}
	if !accepted || !strings.HasSuffix(p.text.CommittedString(), "editorx_qa_sdk.venv_only") {
		t.Fatal("accepting the virtual environment completion did not update the text")
	}
	m.removeTab(m.active)
	m.load(service)
	move("return label", 0)
	check(s.Driver().Key(gfx.KeyF9, 0))
	if state.debug.launch != nil || state.debug.state.session != nil || len(state.debug.state.breakpoints[m.active.doc.path]) != 1 {
		t.Fatal("F9 did not set the breakpoint with the debugger dormant")
	}
	m.load(controller)
	check(s.Frame())
	check(s.Driver().Key(gfx.KeyF5, 0))
	wait("debugpy breakpoint and locals", func() bool {
		if !strings.EqualFold(m.active.doc.path, service) || state.debug.state.thread == 0 {
			return false
		}
		for _, value := range state.debug.state.variables {
			if value.Name == "count" && value.Value == "3" {
				return true
			}
		}
		return false
	})
	if out := os.Getenv("VIVA_PREVIEW_DIR"); out != "" {
		check(s.Screenshot(filepath.Join(out, "python-debug-venv.png")))
	}
	wait("debugpy session ready", func() bool { return state.debug.state.action == nil })
	check(s.Driver().Key(gfx.KeyF10, 0))
	wait("debugpy step", func() bool {
		d := &state.debug.state
		return d.action == nil && d.thread != 0 && len(d.frames) > 0 && strings.EqualFold(d.frames[0].Source.Path, controller)
	})
	check(s.Driver().Key(gfx.KeyF5, 0))
	wait("debugpy program output", func() bool {
		return state.debug.state.session == nil && strings.Contains(state.debug.output.Text(), "VIRTUAL ENVIRONMENT3")
	})
	server := state.server
	if server == nil {
		t.Fatal("Python language service was unavailable before the idle test")
	}
	references := len(state.locations)
	state.used = time.Now().Add(-pythonLanguageIdleTimeout)
	check(s.Frame())
	select {
	case <-server.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("idle Pyright process was not released")
	}
	if state.server != nil || len(state.locations) != references || references == 0 {
		t.Fatal("idle release did not preserve the references panel")
	}
	m.load(controller)
	move("describe(", 3)
	check(s.Driver().Key(gfx.KeyF12, 0))
	wait("Python definition after idle release", func() bool {
		return state.server != nil && state.server != server && strings.EqualFold(m.active.doc.path, service)
	})
	restarted := state.server
	for len(m.tabs) != 0 {
		m.removeTab(m.tabs[0])
	}
	check(s.Frame())
	select {
	case <-restarted.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("Pyright process remained after closing the last Python tab")
	}
	t.Log("venv completion, navigation, references, breakpoint and stepping passed; Pyright released on idle and on closing source tabs")
}
