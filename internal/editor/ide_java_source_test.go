package editor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func javaSourceFixture(t *testing.T) (string, map[string]string) {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"api/Service.java":      "package api; public interface Service { String fetch(String input); String fetch(int input); }\n",
		"impl/ServiceImpl.java": "package impl; import api.Service; public class ServiceImpl implements Service { public String fetch(String input) { return input; } public String fetch(int input) { return \"n\"; } }\n",
		"other/Service.java":    "package other; public class Service { public String fetch(String input) { return input; } }\n",
		"web/Controller.java":   "package web;\nimport api.Service;\n@RequestMapping(\"/api\")\npublic class Controller {\n @Autowired private Service service;\n @GetMapping(path = {\"/users/{id}\",\"/people/{id}\"})\n public String get(String id) {\n  // fake.fetch(id) and @GetMapping(\"/bad\")\n  return service.fetch(id);\n }\n}\n",
	}
	for name, source := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root, files
}

func TestJavaIndexRespectsProjectVolumeCase(t *testing.T) {
	ctx, root, cache := context.Background(), t.TempDir(), t.TempDir()
	upper, lower := filepath.Join(root, "A.java"), filepath.Join(root, "a.java")
	write := func(path, source string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const source = "class Upper { void test() {} void call(){ test(); } }"
	write(upper, source)
	_, aliasErr := os.Stat(lower)
	sensitive := os.IsNotExist(aliasErr)
	if aliasErr != nil && !sensitive {
		t.Fatal(aliasErr)
	}
	want := 1
	if sensitive {
		want = 2
		write(lower, "class Lower {}")
	}
	catalog := newProjectFileCatalog(root)
	refresh := func(previous *javaSourceIndex, drafts map[string]string) *javaSourceIndex {
		t.Helper()
		index, saveErr, err := refreshIDEJavaProjectIndex(ctx, cache, root, previous, drafts, nil, catalog)
		if err != nil || saveErr != nil || len(index.files) != want {
			t.Fatalf("source files on volume (case sensitive=%t): want %d, index=%v, %v, %v", sensitive, want, index, err, saveErr)
		}
		return index
	}
	cold := refresh(nil, nil)
	disk := loadJavaDiskIndex(ctx, javaIndexCachePath(cache, root), root)
	if disk == nil || len(disk.files) != want || (cold.files[cold.paths.key(upper)] != cold.files[cold.paths.key(lower)]) != sensitive {
		t.Fatal("cached Java paths do not match the volume")
	}
	warm := refresh(disk, nil)
	m := newIDEEditorApp()
	m.load(lower)
	m.active.source.text.Insert("class LowerDraft {} ")
	if sensitive {
		m.load(upper)
		m.active.source.text.Insert("class UpperDraft {} ")
	}
	drafts, ok := m.javaDrafts(root)
	if !ok || len(drafts) != want {
		t.Fatalf("wrong open drafts: %v", drafts)
	}
	edited := refresh(warm, drafts)
	if len(edited.types["LowerDraft"]) != 1 || sensitive && len(edited.types["UpperDraft"]) != 1 {
		t.Fatal("an unsaved declaration was lost")
	}
	opened := upper
	if !sensitive {
		opened = lower
	}
	value := drafts[edited.paths.key(opened)]
	got, err := edited.navigate(ctx, opened, value, strings.LastIndex(value, "test()")+1, "definition", drafts)
	if err != nil || len(got) != 1 || lspURIPath(got[0].URI) != upper {
		t.Fatalf("navigation used the wrong source: %v, %v", got, err)
	}
	write(upper, "class Replaced {}")
	names := []string{"A.java"}
	if sensitive {
		if err := os.Remove(lower); err != nil {
			t.Fatal(err)
		}
		names = append(names, "a.java")
		want = 1
	}
	catalog.note(app.DirectoryChanges{Names: names})
	rebuilt := refresh(edited, nil)
	if len(rebuilt.types["Replaced"]) != 1 || len(rebuilt.types) != 1 {
		t.Fatalf("incremental refresh retained stale declarations: %v", rebuilt.types)
	}
}

func TestJavaSourceNavigationAndRoutes(t *testing.T) {
	root, files := javaSourceFixture(t)
	index, err := buildJavaSourceIndex(context.Background(), root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "web", "Controller.java")
	source := files["web/Controller.java"]
	at := strings.Index(source, "service.fetch") + len("service.fe")
	for _, action := range []string{"definition", "implementation"} {
		locations, err := index.navigate(context.Background(), path, source, at, action, nil)
		if err != nil || len(locations) != 1 {
			t.Fatalf("%s should select the String overload from the argument type: %+v %v; types=%+v", action, locations, err, index.types)
		}
		for _, location := range locations {
			if lspURIPath(location.URI) != filepath.Join(root, "impl", "ServiceImpl.java") {
				t.Fatalf("unrelated imported name chosen: %+v", location)
			}
		}
	}
	apiSource := files["api/Service.java"]
	references, err := index.navigate(context.Background(), filepath.Join(root, "api", "Service.java"), apiSource, strings.Index(apiSource, "fetch")+2, "references", nil)
	if err != nil || len(references) != 1 || lspURIPath(references[0].URI) != path {
		t.Fatalf("references included declarations, comments or unrelated types: %+v %v", references, err)
	}
	routes := index.sourceRoutes()
	if len(routes) != 2 {
		t.Fatalf("routes: %+v", routes)
	}
	for _, query := range []string{"/api/users", "GET https://localhost/api/users/123?x=1", "Controller.get"} {
		found := false
		for _, route := range routes {
			if javaRouteMatches(route, query) {
				found = true
			}
		}
		if !found {
			t.Fatalf("route lookup %q failed", query)
		}
	}
	for _, route := range routes {
		if javaRouteMatches(route, "POST /api/users/123") || strings.Contains(route.path, "bad") {
			t.Fatal("incorrect route match", route)
		}
	}
	items := index.completions(path, source, strings.Index(source, "service.fetch")+len("service.fe"))
	if len(items) != 1 || items[0].Label != "fetch" {
		t.Fatalf("native completion: %+v", items)
	}
	updated := strings.ReplaceAll(source, "service.fetch(id)", "service.fetch(id, id)")
	buffers := map[string]string{index.paths.key(path): updated}
	second, err := buildJavaSourceIndex(context.Background(), root, index, buffers)
	if err != nil {
		t.Fatal(err)
	}
	if second.files[index.paths.key(filepath.Join(root, "api", "Service.java"))] != index.files[index.paths.key(filepath.Join(root, "api", "Service.java"))] {
		t.Fatal("unchanged declarations were reparsed")
	}
	locations, err := second.navigate(context.Background(), path, updated, at, "implementation", buffers)
	if err != nil || len(locations) != 0 {
		t.Fatalf("wrong arity resolved: %v %v", locations, err)
	}
	if err := os.Remove(filepath.Join(root, "impl", "ServiceImpl.java")); err != nil {
		t.Fatal(err)
	}
	third, err := buildJavaSourceIndex(context.Background(), root, second, nil)
	if err != nil || len(third.files) != 3 {
		t.Fatal("deleted source remained indexed", err)
	}
}

func TestJavaSourceShortcutsDoNotStartJVM(t *testing.T) {
	root, files := javaSourceFixture(t)
	// A single implementation makes the navigation itself observable.
	path := filepath.Join(root, "api", "Service.java")
	if err := os.WriteFile(path, []byte("package api; public interface Service { String fetch(String input); }"), 0600); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(root, "impl", "ServiceImpl.java")
	if err := os.WriteFile(path, []byte("package impl; import api.Service; public class ServiceImpl implements Service { public String fetch(String input) { return input; } }"), 0600); err != nil {
		t.Fatal(err)
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	// Legacy installed paths must not re-enable a JVM.
	prefs := ideJavaSettings{LanguageServer: "C:/old/jdtls", LanguageJDK: "C:/old/jdk"}
	if err := prefs.save(m.dataDirectory); err != nil {
		t.Fatal(err)
	}
	m.addProjects(root)
	from := filepath.Join(root, "web", "Controller.java")
	m.load(from)
	s := openTestSession(t, m)
	source := files["web/Controller.java"]
	for _, action := range []string{"F12", "Ctrl+Alt+I"} {
		m.load(from)
		pane := m.active.source
		offset := strings.Index(source, "service.fetch") + len("service.fe")
		pane.text.MoveTo(pane.text.RuneIndex(offset), false)
		if action == "Ctrl+Alt+I" {
			pane.view.Code.Reveal(offset)
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			caret, visible := pane.view.Code.CaretBounds()
			if !visible {
				t.Fatal("Java source caret is outside the editor")
			}
			if err := s.Click(caret.X, caret.Y+caret.Height/2); err != nil {
				t.Fatal(err)
			}
			if handled, err := s.Driver().ShortcutChord(testPrimary|gfx.ModifierAlt, 'i'); err != nil || !handled {
				t.Fatalf("Ctrl+Alt+I handled=%v error=%v focused=%v blocked=%v", handled, err, pane.focused, m.interactionBlocked())
			}
		} else {
			m.ideJavaKey(gfx.KeyEvent{Key: gfx.KeyF12})
		}
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if err := s.WaitFor(func(app.Snapshot) bool { return m.active.doc.path == path }, 5*time.Second); err != nil {
			t.Fatal(action, err, m.ide.java.status)
		}
		if m.ide.java.server != nil || m.ide.java.cancel != nil {
			t.Fatal("native navigation started Java")
		}
	}
	m.requestJava("routes")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return m.ide.java.panel == "routes" }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	m.ide.java.routeQuery.SetText("GET /api/users/123")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	label := "button:GET /api/users/{id}  ·  web.Controller.get"
	if !s.HasText("Controller.get") || s.HasText("web.Controller.get") {
		t.Fatal("the endpoint list did not show the short owner on a separate line")
	}
	if err := s.ClickLabel("combobox:HTTP 方法"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("option:POST"); err != nil || !s.HasText("未找到匹配的接口") {
		t.Fatal("the HTTP method filter did not override displayed matches", err)
	}
	if err := s.ClickLabel("combobox:HTTP 方法"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("option:GET"); err != nil {
		t.Fatal(err)
	}
	if err := s.RightClickLabel(label); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Locate("menuitem:复制接口路径"); err != nil {
		t.Fatal(err)
	}
	if err := s.Keys("Escape"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel(label); err != nil || m.active.doc.path != from {
		t.Fatal("endpoint row did not open the source", err)
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		if err := s.Screenshot(filepath.Join(output, "native-routes.png")); err != nil {
			t.Fatal(err)
		}
	}
	m.requestJava("debug")
	if m.ide.java.request != nil || m.ide.java.server != nil || m.ide.java.cancel != nil {
		t.Fatal("debug fallback enabled JVM")
	}
}
