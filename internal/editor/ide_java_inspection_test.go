package editor

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestIDEJavaInspectionsAllowCastsAndNestedPrivateCalls(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "Json.java")
	const source = `package sample;
class Json {
    static String cast(Object value) { return (String) value; }
    static boolean check(Object value) { return ((Flags) value).isEmpty(); }
    static boolean check(Flags value) { return (value.isEmpty()); }
    static boolean sibling(Flags value) { return Helpers.check(value); }
    static class Flags { private boolean isEmpty() { return false; } }
    static class Helpers {
        private static boolean check(Flags value) { return value.isEmpty(); }
    }
}
class Unrelated {
    boolean check(Json.Flags value) { return value.isEmpty(); }
}
`
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	index, err := buildJavaSourceIndex(ctx, root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	problems := index.unresolvedJavaMethods(ctx, path, source, nil)
	invalidCall := strings.LastIndex(source, "isEmpty()")
	if len(problems) != 1 || problems[0].method != "isEmpty" || problems[0].span.Start != invalidCall {
		t.Fatalf("only the unrelated class should report a problem: %+v", problems)
	}
}

func TestIDEJavaInspectsRenamedMethod(t *testing.T) {
	root := t.TempDir()
	paths := []string{filepath.Join(root, "Service.java"), filepath.Join(root, "Caller.java")}
	sources := []string{
		"class Service { String find() { return \"ok\"; } }\n",
		"class Caller { String run(Service service) { System.out.println(service.find()); return service.find(); } }\n",
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	var declarations *editorTab
	for i, path := range paths {
		if err := os.WriteFile(path, []byte(sources[i]), 0600); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			declarations = m.addTab(document{path: path, saved: sources[i], eol: "LF"}, filepath.Base(path))
		}
	}
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	inspection := &m.ide.java.inspection
	check(s.WaitFor(func(app.Snapshot) bool { return inspection.result.index != nil }, 6*time.Second))
	if len(inspection.result.problems) != 0 {
		t.Fatalf("unchanged source has errors: %+v", inspection.result.problems)
	}
	declarations.source.replace(strings.Replace(sources[0], "find()", "findRenamed()", 1))
	check(s.WaitFor(func(app.Snapshot) bool { return len(inspection.result.problems) == 2 }, 6*time.Second))
	if m.tabAtPath(paths[1]) != nil {
		t.Fatal("inspecting a project file should not open its tab")
	}
	for _, problem := range inspection.result.problems {
		if problem.method != "find" || lspURIPath(problem.location.URI) != paths[1] {
			t.Fatalf("inspection reported an unrelated error: %+v", problem)
		}
	}
	if inspection.result.problems[0].span == inspection.result.problems[1].span {
		t.Fatal("repeated method calls should report distinct source locations")
	}
	check(s.ClickLabel("button:2 个项目问题"))
	if !m.ideToolVisible(ideProblems) || !s.HasText("找不到方法 find") {
		t.Fatal("Problems did not display the broken reference")
	}
	check(s.ClickLabel("button:Caller.java:1 · 找不到方法 find"))
	if m.active == nil || m.active.doc.path != paths[1] {
		t.Fatal("a problem should open the file at the reported use")
	}
	declarations.source.replace(sources[0])
	check(s.WaitFor(func(app.Snapshot) bool {
		return inspection.result.index != nil && len(inspection.result.problems) == 0
	}, 6*time.Second))
	if m.ide.java.server != nil {
		t.Fatal("Java inspection started a language server")
	}
}

func TestIDEJavaProblemsWithoutOpenSource(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "Broken.java")
	if err := os.WriteFile(path, []byte("class Broken { void run() { missing(); } }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	session := openTestSession(t, m)
	if err := session.WaitFor(func(app.Snapshot) bool {
		return len(m.ide.java.inspection.result.problems) == 1
	}, 6*time.Second); err != nil {
		t.Fatal("the project should report errors before a source tab is opened", err)
	}
	if m.tabAtPath(path) != nil {
		t.Fatal("the scan opened a source file")
	}
	m.ide.java.indexIdleAt = time.Now().Add(-time.Second)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if m.ide.java.index != nil || m.ide.java.inspection.result.index != nil {
		t.Fatal("the idle index was retained")
	}
	if len(m.ide.java.inspection.result.problems) != 1 {
		t.Fatal("releasing the index discarded the visible diagnostic")
	}
}

func TestIDECompactSearchAndDiagnosticUnderline(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "Check.java")
	const source = "class Check { void check() { bogus\n String match = \"x\"; } }\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.load(path)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.WaitFor(func(app.Snapshot) bool { return len(m.ide.java.inspection.result.problems) != 0 }, 5*time.Second))
	if m.ide.java.inspection.result.problems[0].syntax != "无法解析此 Java 语句" {
		t.Fatalf("invalid statement was not reported: %+v", m.ide.java.inspection.result.problems)
	}
	layers := m.active.source.view.Snapshot.MarkLayers
	if len(layers) != 1 || !layers[0].Underline || layers[0].Color != m.diagnosticInk(false) {
		t.Fatalf("missing error underline: %+v", layers)
	}
	_, err := s.Locate("button:1 个错误")
	check(err)
	check(s.Keys(testPrimaryKeys("Ctrl+F")))
	if _, err := s.Locate("textfield:搜索内容"); err != nil {
		t.Fatal("Ctrl+F did not open Find", err)
	}
	check(s.Keys(testPrimaryKeys("Ctrl+R")))
	find, err := s.Locate("textfield:搜索内容")
	check(err)
	replace, err := s.Locate("textfield:替换为")
	check(err)
	if find.Bounds.Height > 32 || replace.Bounds.Height > 32 || replace.Bounds.Y-find.Bounds.Y > 35 || find.Bounds.Width > 730 {
		t.Fatalf("search controls remain oversized: %v %v", find.Bounds, replace.Bounds)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "ide-find-and-diagnostics.png")))
	}
	check(s.Keys("Escape"))
	check(s.Keys(testPrimaryKeys("Ctrl+Shift+H")))
	if m.directorySearch == nil || !m.directorySearch.open || !m.directorySearch.replaceMode {
		t.Fatal("Ctrl+Shift+H did not open Replace in Files")
	}
}

func TestIDEMyBatisMapperNavigation(t *testing.T) {
	for _, sample := range []string{"isolated"} {
		t.Run(sample, func(t *testing.T) {
			source := "package fixture; public interface UserMemberMapper { int cleanPhone(); }"
			xml := "<mapper namespace=\"fixture.UserMemberMapper\">\n <resultMap id=\"cleanPhone\"/>\n <update id=\"cleanPhone\">select 1</update>\n</mapper>"
			javaFile, xmlFile := "java/fixture/UserMemberMapper.java", "resources/UserMemberMapper.xml"
			root := t.TempDir()
			javaFile, xmlFile = filepath.Join(root, filepath.FromSlash(javaFile)), filepath.Join(root, filepath.FromSlash(xmlFile))
			generated := filepath.Join(root, "target", "classes", filepath.Base(xmlFile))
			for path, content := range map[string]string{javaFile: source, xmlFile: xml, generated: xml} {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			m := newIDEEditorApp()
			m.dataDirectory = t.TempDir()
			m.addProjects(root)
			tab := m.addTab(document{path: javaFile, saved: source, eol: "LF"}, filepath.Base(javaFile))
			s := openTestSession(t, m)
			caret := strings.Index(source, "cleanPhone") + 2
			tab.source.text.MoveTo(tab.source.text.RuneIndex(caret), false)
			if err := s.Keys(testPrimaryKeys("Ctrl+Alt+I")); err != nil {
				t.Fatal(err)
			}
			if err := s.WaitFor(func(app.Snapshot) bool { return m.active != nil && m.active.doc.path == xmlFile }, 6*time.Second); err != nil {
				t.Fatalf("Ctrl+Alt+I did not open MyBatis XML: %v (%s)", err, m.ide.java.status)
			}
			text := m.active.source.text
			line := lspPositionAt(text.CommittedString(), text.ByteOffset(text.Caret())).Line
			if !strings.Contains(strings.Split(text.CommittedString(), "\n")[line], `<update id="cleanPhone"`) {
				t.Fatal("Ctrl+Alt+I did not land on the mapped statement", line)
			}
			snapshot, err := newProjectFileCatalog(root).current(context.Background())
			if err != nil || slices.Contains(snapshot.paths, generated) {
				t.Fatal("generated mapper reached the project catalog", err)
			}
			lineOffset := strings.Index(text.CommittedString(), `<update id="cleanPhone"`)
			ctrlClickSourceText(t, s, m.active, lineOffset+len(`<update id="cl`))
			if m.active != tab || tab.source.text.ByteOffset(tab.source.text.Caret()) != caret {
				t.Fatal("method return did not restore caller and column")
			}
			mapperTab := m.tabAtPath(xmlFile)
			m.activate(mapperTab)
			mapperTab.source.text.MoveTo(mapperTab.source.text.RuneIndex(lineOffset+len(`<update id="cl`)), false)
			if err := s.Keys("F12"); err != nil {
				t.Fatal(err)
			}
			if err := s.WaitFor(func(app.Snapshot) bool { return m.active == tab }, 6*time.Second); err != nil {
				t.Fatalf("F12 did not open the Java Mapper method: %v (%s)", err, m.ide.java.status)
			}
			if position := tab.source.text.ByteOffset(tab.source.text.Caret()); position != strings.Index(source, "cleanPhone") {
				t.Fatalf("F12 did not land on the Java method name: %d", position)
			}
		})
	}
}

func TestIDEJavaProjectSwitchReusesCurrentIndex(t *testing.T) {
	javaRoot, webRoot := t.TempDir(), t.TempDir()
	javaPath, webPath := filepath.Join(javaRoot, "Main.java"), filepath.Join(webRoot, "页面.html")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(os.WriteFile(javaPath, []byte("class Main {}"), 0600))
	check(os.WriteFile(webPath, []byte("<title>HTML</title>"), 0600))
	m := newIDEEditorApp()
	m.dataDirectory, m.watchFiles = t.TempDir(), true
	defer m.closeProjectWatches()
	m.addProjects(javaRoot, webRoot)
	m.load(webPath)
	m.load(javaPath)
	m.focusToolbarProject(javaRoot)
	session := openTestSession(t, m)
	state := &m.ide.java
	check(session.WaitFor(func(app.Snapshot) bool {
		return state.warm == nil && state.index != nil && state.inspection.result.index != nil
	}, 6*time.Second))
	catalog := m.watchedProjectCatalog(javaRoot)
	if catalog == nil {
		t.Fatal("Java project has no filesystem watcher")
	}
	// A filesystem notification can arrive after the initial index was built.
	check(os.WriteFile(filepath.Join(javaRoot, "BeforeSwitch.java"), []byte("class BeforeSwitch {}"), 0600))
	check(session.WaitFor(func(app.Snapshot) bool {
		return state.inspection.job == nil && state.inspection.result.index != nil &&
			len(state.inspection.result.index.types["BeforeSwitch"]) == 1
	}, 6*time.Second))
	index, inspected := state.index, state.inspection.result.index

	for pass := range 2 {
		m.focusToolbarProject(webRoot)
		check(session.Frame())
		if m.active.doc.path != webPath {
			t.Fatal("switching to HTML lost the active document")
		}
		m.focusToolbarProject(javaRoot)
		check(session.Frame())
		if state.index != index || state.warm != nil || state.inspection.result.index != inspected || state.inspection.job != nil {
			t.Fatalf("unchanged Java project switch %d discarded the current index or inspection", pass+1)
		}
	}
	m.focusToolbarProject(webRoot)
	check(session.Frame())
	generation := catalog.version.Load()
	check(os.WriteFile(filepath.Join(javaRoot, "Added.java"), []byte("class Added {}"), 0600))
	check(session.WaitFor(func(app.Snapshot) bool { return catalog.version.Load() != generation }, 5*time.Second))
	m.focusToolbarProject(javaRoot)
	check(session.WaitFor(func(app.Snapshot) bool {
		return state.warm == nil && state.index != nil && len(state.index.types["Added"]) == 1 && state.inspection.result.index != nil
	}, 6*time.Second))
}
