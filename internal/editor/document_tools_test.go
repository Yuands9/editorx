package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

func TestDocumentToolNamingShortcut(t *testing.T) {
	for _, ide := range []bool{false, true} {
		m := newTestEditorWithDocument()
		if ide {
			m = newIDEEditorApp()
			m.addTab(document{}, "sample.java")
		}
		pane := m.active.source
		pane.replace("HTTPResponseCode 用户名称\nother_value")
		pane.text.SetSelections([]text.Range{{Start: 0, End: 16}, {Start: 22, End: 33}}, 0)
		s := openTestSession(t, m)
		want := []string{
			"HTTPRESPONSECODE 用户名称\nOTHER_VALUE",
			"httpresponsecode 用户名称\nother_value",
			"http_response_code 用户名称\nother_value",
			"httpResponseCode 用户名称\notherValue",
			"HttpResponseCode 用户名称\nOtherValue",
			"http-response-code 用户名称\nother-value",
			"HTTPRESPONSECODE 用户名称\nOTHER_VALUE",
		}
		for i, value := range want {
			handled, err := s.Driver().ShortcutChord(ui.Alt|ui.Shift, 'u')
			if err != nil || !handled || m.docTool != nil {
				t.Fatalf("IDE=%t, press=%d, handled=%t, dialog=%t: %v", ide, i+1, handled, m.docTool != nil, err)
			}
			if got := pane.text.CommittedString(); got != value {
				t.Fatalf("IDE=%t, press=%d: converted text %q, want %q", ide, i+1, got, value)
			}
		}
		pane.text.Undo()
		if got := pane.text.CommittedString(); got != want[5] {
			t.Fatalf("IDE=%t: undo text %q, want %q", ide, got, want[5])
		}
	}
}

func TestProjectRenameAndNamingShortcuts(t *testing.T) {
	for _, ide := range []bool{false, true} {
		root := t.TempDir()
		folder := filepath.Join(root, "ExampleFolder")
		file := filepath.Join(folder, "ReportData.TXT")
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("contents"), 0600); err != nil {
			t.Fatal(err)
		}
		m := newEditorApp()
		if ide {
			m = newIDEEditorApp()
		}
		m.sidebarPrefs.ProjectOpenAction = "single"
		m.addProjects(root)
		s := openTestSession(t, m)
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		check(s.ClickLabel("ExampleFolder"))
		waitProjectLoads(t, m, s)
		check(s.ClickLabel("ReportData.TXT"))
		for _, key := range []rune{'r', 'u', 'u', 'u'} {
			handled, err := s.Driver().ShortcutChord(ui.Alt|ui.Shift, key)
			check(err)
			if !handled {
				t.Fatalf("IDE=%t: shortcut %c did not handle the focused target", ide, key)
			}
		}
		if m.projectRename == nil || m.projectRename.name.Text() != "report_data.TXT" {
			t.Fatalf("IDE=%t: formatted file name must preserve the extension", ide)
		}
		check(s.Keys("enter"))
		waitProjectLoads(t, m, s)
		if _, err := os.Stat(filepath.Join(folder, "report_data.TXT")); err != nil {
			t.Fatal(err)
		}
		// The IDE breadcrumb can have the same label as the tree row.
		clicked := false
		for i, row := range m.workspace.rows {
			if row.node.path != folder {
				continue
			}
			for _, hit := range s.Driver().Snapshot().Hits {
				if hit.ID == m.workspace.state.RowID(i) && !hit.IsLabel {
					check(s.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2))
					clicked = true
					break
				}
			}
			break
		}
		if !clicked {
			t.Fatal("could not click the folder in the project tree")
		}
		handled, err := s.Driver().ShortcutChord(ui.Alt|ui.Shift, 'r')
		check(err)
		if !handled || m.projectRename == nil || m.projectRename.path != folder || !m.projectRename.directory {
			t.Fatalf("IDE=%t: folder rename did not open", ide)
		}
	}
}

func TestDocumentToolsKeyboardWorkflow(t *testing.T) {
	m := newTestEditorWithDocument()
	pane := m.active.source
	pane.replace("0.1 + 0.2")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pane.text.SetSelection(text.Range{End: pane.text.RuneCount()})
	check(s.Frame())
	handled, err := s.Driver().ShortcutChord(ui.Alt|ui.Shift, 'c')
	check(err)
	if !handled || m.docTool == nil || m.docTool.input.Text() != "0.1 + 0.2" {
		t.Fatal("calculator did not take the selection")
	}
	check(s.Keys("enter"))
	if got := pane.text.CommittedString(); got != "0.3" {
		t.Fatalf("calculator replaced the selection with %q", got)
	}
	pane.replace("1704067200000")
	pane.text.SetSelection(text.Range{End: pane.text.RuneCount()})
	check(s.Frame())
	handled, err = s.Driver().ShortcutChord(ui.Alt|ui.Shift, 't')
	check(err)
	if !handled || m.docTool == nil {
		t.Fatal("could not open date conversion with Alt+Shift+T")
	}
	check(s.Keys("down"))
	check(s.Keys("enter"))
	want := time.UnixMilli(1704067200000).In(time.Local).Format(time.DateTime)
	if got := pane.text.CommittedString(); got != want {
		t.Fatalf("converted timestamp = %q, want %q", got, want)
	}
	pane.replace("")
	check(s.Frame())
	before := time.Now().Truncate(time.Second)
	handled, err = s.Driver().ShortcutChord(ui.Alt|ui.Shift, 'd')
	check(err)
	if !handled {
		t.Fatal("could not insert current time with Alt+Shift+D")
	}
	value := pane.text.CommittedString()
	inserted, err := time.ParseInLocation(time.DateTime, value, time.Local)
	if err != nil || inserted.Before(before) || inserted.After(time.Now()) {
		t.Fatalf("current time = %q, expected local date and time between %s and now: %v", value, before, err)
	}
}

func TestDocumentToolArithmeticAndDateConversion(t *testing.T) {
	for expression, want := range map[string]string{
		"-(2+3) * 4/5": "-4", "0.1 + 0.2": "0.3",
		"2 + 3 * 4": "14", "24 / 3 / 2": "4", "12 - 5 - 2": "5", "1.2e-2 * 5": "0.06",
		"（6＋2）×3÷4": "6", "3 / 0": "", "fn(1)": "", "3 << 4": "",
		"(2 + 3": "", "2 /**/ + 3": "", "9e200": "", "0x10 + 1": "",
	} {
		if got := calculateDocumentExpression(expression); got != want {
			t.Errorf("%q = %q, want %q", expression, got, want)
		}
	}
	zone := time.FixedZone("UTC+8", 8*3600)
	for _, value := range []string{"1704067200", "1704067200000", "2024/01/01 08:00:00", "2024-01-01T08:00:00+08:00", "2024年1月1日 08:00:00"} {
		parsed, ok := parseDocumentDate(value, zone)
		if !ok || formatDocumentDate(parsed, "Unix 毫秒") != "1704067200000" {
			t.Errorf("%q converted to %v, valid=%t", value, parsed, ok)
		}
	}
	if _, ok := parseDocumentDate("2026-02-29", zone); ok {
		t.Fatal("invalid date was accepted")
	}
}

func TestIDEControlClickJavaFieldUsages(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "Base.java")
	const source = "package sample;\nclass Base {\n  protected int value;\n  int read() { return this.value; }\n  static final int SHARED = 2;\n  class Inner { int read() { return value + Base.this.value; } }\n}\n"
	files := map[string]string{
		"Base.java":   source,
		"Child.java":  "package sample;\nclass Child extends Base {\n  void write() { super.value = 3; }\n  int read(int value) { return value; }\n}\n",
		"Caller.java": "package sample;\nimport static sample.Base.SHARED;\nclass Caller {\n  int read(Base b) { return b.value + SHARED + Base.SHARED; }\n  int read(Other o) { return o.value; }\n}\n",
		"Other.java":  "package sample;\nclass Other { int value; int read() { return value; } }\n",
	}
	for name, value := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.load(base)
	session := openTestSession(t, m)
	ctrlClickSourceText(t, session, m.active, strings.Index(source, "value;")+2)
	if err := session.WaitFor(func(app.Snapshot) bool {
		return m.ideToolVisible(ideUsages) && len(m.ide.java.locations) > 0
	}, 6*time.Second); err != nil {
		t.Fatalf("field usages did not open: %s (%v)", m.ide.java.status, err)
	}
	want := map[string]map[int]int{"Base.java": {3: 1, 5: 2}, "Child.java": {2: 1}, "Caller.java": {3: 1}}
	for _, location := range m.ide.java.locations {
		file, line := filepath.Base(lspURIPath(location.URI)), location.Range.Start.Line
		if want[file][line] <= 0 {
			t.Errorf("unexpected use: %s line %d", file, line+1)
			continue
		}
		want[file][line]--
		if want[file][line] == 0 {
			delete(want[file], line)
		}
		if len(want[file]) == 0 {
			delete(want, file)
		}
	}
	if len(want) != 0 || len(m.tabs) != 1 {
		t.Fatalf("missing unopened use locations or search opened extra tabs: %v, %d tabs", want, len(m.tabs))
	}
	ctrlClickSourceText(t, session, m.active, strings.Index(source, "SHARED")+2)
	if err := session.WaitFor(func(app.Snapshot) bool { return len(m.ide.java.locations) == 2 }, 6*time.Second); err != nil {
		t.Fatalf("missing static field usages: %+v (%v)", m.ide.java.locations, err)
	}
	for _, location := range m.ide.java.locations {
		if filepath.Base(lspURIPath(location.URI)) != "Caller.java" || location.Range.Start.Line != 3 {
			t.Fatalf("unexpected static field usage: %+v", location)
		}
	}
	ctrlClickSourceText(t, session, m.active, strings.Index(source, "value;")+2)
	if err := session.WaitFor(func(app.Snapshot) bool { return len(m.ide.java.locations) == 5 }, 6*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("button:Child.java:3"); err != nil {
		t.Fatal(err)
	}
	if m.active.doc.path != filepath.Join(root, "Child.java") {
		t.Fatal("clicking a use did not open its source")
	}
}

func TestIDEControlClickJavaVariablesAndMethods(t *testing.T) {
	root := t.TempDir()
	definition := "class Base { int field; int compute() { return 1; } }"
	source := "class Example extends Base { int run(int count) { int local = count + this.field; return local + compute(); } }"
	path := filepath.Join(root, "Example.java")
	for name, contents := range map[string]string{"Base.java": definition, "Example.java": source} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.editorPrefs.OpenTabLimit = 1
	m.load(path)
	s := openTestSession(t, m)
	for _, probe := range []struct {
		useOffset   int
		declaration string
		wantOffset  int
	}{
		{strings.Index(source, "count +"), path, strings.Index(source, "count)")},
		{strings.Index(source, "local +"), path, strings.Index(source, "local =")},
		{strings.Index(source, "field;"), filepath.Join(root, "Base.java"), strings.Index(definition, "field;")},
		{strings.Index(source, "compute()"), filepath.Join(root, "Base.java"), strings.Index(definition, "compute()")},
	} {
		tab := m.tabAtPath(path)
		m.activate(tab)
		ctrlClickSourceText(t, s, tab, probe.useOffset+1)
		if err := s.WaitFor(func(app.Snapshot) bool {
			return strings.EqualFold(m.active.doc.path, probe.declaration) && m.active.source.text.ByteOffset(m.active.source.text.Caret()) == probe.wantOffset
		}, 3*time.Second); err != nil {
			t.Fatalf("Ctrl+click at %d wanted %s:%d, got %s:%d (%s): %v", probe.useOffset, filepath.Base(probe.declaration), probe.wantOffset, filepath.Base(m.active.doc.path), m.active.source.text.Caret(), m.ide.java.status, err)
		}
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if len(m.tabs) != 1 {
			t.Fatal("opening a definition did not respect the tab limit")
		}
		ctrlClickSourceText(t, s, m.active, probe.wantOffset+1)
		if m.active.doc.path != path || m.active.source.text.ByteOffset(m.active.source.text.Caret()) != probe.useOffset+1 {
			t.Fatalf("Ctrl+click on the declaration did not return to its use at %d, got %s:%d", probe.useOffset+1, m.active.doc.path, m.active.source.text.Caret())
		}
	}

	// Jump out of a mirrored right pane and return to the same pane after its view was replaced.
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	origin := m.active
	m.openEditorSplit(origin)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("右侧编辑区"); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	mirror := m.editorSplit.mirror
	if mirror == nil || m.editorSplit.left != origin || m.editorSplit.right != origin {
		t.Fatalf("expected mirrored split, got left=%s, right=%s", m.editorSplit.left.name, m.editorSplit.right.name)
	}
	call := strings.Index(source, "compute()") + 1
	if mirror.onControlClick == nil || !mirror.onControlClick(call, false) {
		t.Fatal("right pane did not accept the call")
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return m.active.doc.path == filepath.Join(root, "Base.java") }, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if m.editorSplit.left != origin || m.editorSplit.right != m.active {
		t.Fatalf("definition opened on the wrong side: left=%s, right=%s", m.editorSplit.left.name, m.editorSplit.right.name)
	}
	if !m.controlClickSource(m.active, strings.Index(definition, "compute()")+1, false) {
		t.Fatal("right pane did not accept the return")
	}
	pane := m.splitEditingPane()
	if m.active != origin || pane != m.editorSplit.mirror || pane == nil || !pane.focus ||
		pane.text != origin.source.text || pane.text.Caret() != call {
		t.Fatal("return did not focus the original right pane at the call")
	}
}
