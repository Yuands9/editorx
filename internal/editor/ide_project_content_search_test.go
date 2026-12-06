package editor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestIDEProjectContentSearch(t *testing.T) {
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	module := filepath.Join(alpha, "apps", "billing")
	deep := filepath.Join(module, "src", "nested.go")
	local := filepath.Join(module, "local.txt")
	projectFile := filepath.Join(alpha, "root.txt")
	beta := filepath.Join(root, "beta")
	betaFile := filepath.Join(beta, "disk.txt")
	draftFile := filepath.Join(beta, "draft.md")
	files := map[string]string{
		filepath.Join(module, "go.mod"): "module example.com/billing\n\ngo 1.25.0\n",
		deep:                            "package fixture\n// Needle in module\n",
		local:                           "Needle at directory root\n",
		projectFile:                     "Needle outside module\n",
		betaFile:                        "Needle in unopened file\n",
		draftFile:                       "first line\nold content\nlast line\n",
	}
	for path, value := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(alpha, filepath.Dir(module), beta)
	m.addTab(document{path: projectFile, saved: files[projectFile], eol: "LF"}, "root.txt")
	draft := m.addTab(document{path: draftFile, saved: files[draftFile], eol: "LF"}, "draft.md")
	draft.source.replace("first line\nNeedle in draft\nlast line\n")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(900, 560))
	check(s.Keys("Ctrl+H"))
	search := m.ide.contentSearch
	if search == nil || !search.open || search.mode != contentInProject || search.project != "" || draft.search.replacing {
		t.Fatal("Ctrl+H did not open all-project content search")
	}
	expectPaths := func(paths ...string) {
		t.Helper()
		check(s.WaitFor(func(app.Snapshot) bool {
			if search.loading || len(search.result.hits) != len(paths) {
				return false
			}
			for _, path := range paths {
				if !slices.ContainsFunc(search.result.hits, func(hit directorySearchHit) bool { return hit.path == path }) {
					return false
				}
			}
			return true
		}, 5*time.Second))
	}
	check(s.Type("NoMatch"))
	_, err := s.Driver().ShortcutChord(gfx.ModifierControl, 'a')
	check(err)
	check(s.Type("Needle"))
	expectPaths(deep, local, projectFile, betaFile, draftFile)
	if search.result.matchedFiles != 5 {
		t.Fatalf("matched file count: %d", search.result.matchedFiles)
	}
	for _, hit := range search.result.hits {
		if hit.path == draftFile && (hit.preview == nil || !slices.Equal(hit.preview.before, []string{"first line"}) || !slices.Equal(hit.preview.after, []string{"last line"})) {
			t.Fatal("preview did not use the unsaved file content")
		}
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "ide-project-content-search.png")))
	}

	search.project = beta
	check(s.Frame())
	expectPaths(betaFile, draftFile)
	check(s.ClickLabel("button:模块"))
	check(s.WaitFor(func(app.Snapshot) bool { return search.module == module }, 5*time.Second))
	expectPaths(deep, local)

	check(s.ClickLabel("button:目录"))
	search.directory.SetText(module)
	check(s.Frame())
	expectPaths(deep, local)
	check(s.ClickLabel("checkbox:包含子目录"))
	expectPaths(local)
	if !slices.Equal(search.recentDirectories, []string{module}) {
		t.Fatalf("recent search directories: %v", search.recentDirectories)
	}
	search.directory.SetText(beta)
	check(s.Frame())
	expectPaths(betaFile, draftFile)
	check(s.ClickLabel("button:最近搜索目录"))
	check(s.ClickLabel("menuitem:" + filepath.Base(module)))
	expectPaths(local)

	check(s.ClickLabel("button:范围"))
	expectPaths(projectFile, draftFile)
	search.scope = contentUnsavedFiles
	check(s.Frame())
	expectPaths(draftFile)

	check(s.ClickLabel("button:项目"))
	search.project = ""
	check(s.ClickLabel("checkbox:文件掩码"))
	search.mask.SetText("*.go")
	check(s.Frame())
	expectPaths(deep)
	check(s.ClickLabel("textfield:项目查找内容"))
	check(s.Keys("Ctrl+Enter"))
	if search.open || m.directorySearch == nil || !m.directorySearch.panelOpen || m.directorySearch.projectContentScope == "" ||
		len(m.directorySearch.result.hits) != 1 || m.directorySearch.result.hits[0].path != deep {
		t.Fatal("Ctrl+Enter did not publish the current results to the Find tool window")
	}

	m.applyShortcutBindings(shortcutPreset(vsCodeShortcutPreset), vsCodeShortcutPreset)
	check(s.Frame())
	check(s.Keys("Ctrl+H"))
	if !search.open || search.project != "" {
		t.Fatal("Ctrl+H did not open all-project search under the VS Code preset")
	}
	expectPaths(deep)
	check(s.Keys("Enter"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.active != nil && m.active.doc.path == deep
	}, 5*time.Second))
	editor := m.active.source.text
	selected := editor.Selection()
	matched := editor.CommittedString()[editor.ByteOffset(selected.Start):editor.ByteOffset(selected.End)]
	if search.open || matched != "Needle" {
		t.Fatal("Enter did not open the matching text")
	}
	check(s.Keys(testPrimaryKeys("Ctrl+R")))
	if !m.active.search.replacing {
		t.Fatal("Ctrl+R did not retain local replacement under the VS Code preset")
	}
}

func TestIDEProjectContentOpensPagedResultFromWelcome(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "server.log")
	const padding = "log filler; no target on this line\n"
	const target = "log match uniquePagedNeedle"
	value := strings.Repeat(padding, plainTextThreshold/len(padding)+3) + target + "\n"
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Keys("Ctrl+H"))
	check(s.Type("uniquePagedNeedle"))
	search := m.ide.contentSearch
	check(s.WaitFor(func(app.Snapshot) bool {
		return search != nil && !search.loading && len(search.result.hits) == 1
	}, 8*time.Second))
	check(s.Keys("Enter"))
	check(s.WaitFor(func(app.Snapshot) bool {
		tab := m.active
		return tab != nil && tab.largeText != nil && tab.largeText.search == nil &&
			strings.Contains(tab.source.text.CommittedString(), target)
	}, 8*time.Second))
	editor := m.active.source.text
	span := editor.Selection()
	if got := editor.CommittedString()[editor.ByteOffset(span.Start):editor.ByteOffset(span.End)]; got != "uniquePagedNeedle" {
		t.Fatalf("selected %q in the paged search result", got)
	}
}

func TestIDEProjectContentIncludesOtherOpenIDEWindows(t *testing.T) {
	m, other, closed, textWindow := newIDEEditorApp(), newIDEEditorApp(), newIDEEditorApp(), newEditorApp()
	mainProject, otherProject := t.TempDir(), t.TempDir()
	m.addProjects(mainProject)
	other.addProjects(otherProject)
	closed.addProjects(t.TempDir())
	closed.windowClosed = true
	textWindow.addProjects(t.TempDir())
	m.desktop = &editorDesktop{store: &sessionStore{windows: []*editorApp{m, other, closed, textWindow}}}
	m.openProjectContentSearch(true)
	if !slices.Equal(m.ide.contentSearch.projects, []string{mainProject, otherProject}) {
		t.Fatalf("unexpected project scope: %v", m.ide.contentSearch.projects)
	}
}

func TestIDEProjectContentGroupedMatchesAndMasks(t *testing.T) {
	root := t.TempDir()
	production := filepath.Join(root, "service.go")
	testFile := filepath.Join(root, "service_test.go")
	files := map[string]string{
		production:                      "one\ntwo\nthree\n开头 needle + needle\nfive\nsix\nseven\nneedle again",
		testFile:                        "needle in a test",
		filepath.Join(root, "notes.md"): "needle in notes",
	}
	for path, value := range files {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.watchFiles, m.dataDirectory = true, t.TempDir()
	defer m.closeProjectWatches()
	m.addProjects(root)
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(session.Keys("Ctrl+H"))
	s := m.ide.contentSearch
	defer s.cache.close()
	field, err := session.Locate("textfield:项目查找内容")
	check(err)
	check(session.ClickLabel("checkbox:文件掩码"))
	s.mask.SetText("*.go, *.md; !*_test.go, !notes.*")
	check(session.ClickLabel("textfield:项目查找内容"))
	check(session.Type("needle"))
	wait := func(hits, rows int) {
		t.Helper()
		check(session.WaitFor(func(app.Snapshot) bool {
			return !s.loading && s.result.query != nil && len(s.result.hits) == hits && len(s.result.rows) == rows
		}, 5*time.Second))
	}
	wait(3, 2)
	line := s.result.hits[0].preview
	if !slices.Equal(s.result.rows, []int{0, 2}) || len(line.line.marks) != 2 || line != s.result.hits[1].preview ||
		!slices.Equal(line.before, []string{"one", "two", "three"}) || !slices.Equal(line.after, []string{"five", "six", "seven"}) {
		t.Fatalf("same-line matches and context: %+v, rows %v", line, s.result.rows)
	}
	after, err := session.Locate("textfield:项目查找内容")
	check(err)
	if field.Bounds != after.Bounds {
		t.Fatalf("results moved the query field from %v to %v", field.Bounds, after.Bounds)
	}
	check(session.ClickLabel("checkbox:文件掩码"))
	wait(5, 4)
	check(session.ClickLabel("button:范围"))
	s.scope = contentTestFiles
	check(session.Frame())
	wait(1, 1)
	if s.result.hits[0].path != testFile {
		t.Fatalf("test scope returned %s", s.result.hits[0].path)
	}
	s.scope = contentNonTestFiles
	check(session.Frame())
	wait(4, 3)
	check(session.ClickLabel("checkbox:文件掩码"))
	wait(3, 2)
	check(session.ClickLabel("textfield:项目查找内容"))
	check(session.Keys("Down"))
	if s.list.Selected() != 1 || !session.HasText("   8") {
		t.Fatal("the next result should preview the second matching line")
	}
	check(session.Keys("Enter"))
	check(session.WaitFor(func(app.Snapshot) bool { return m.active != nil && m.active.doc.path == production }, 5*time.Second))
	editor := m.active.source.text
	if start := editor.ByteOffset(editor.Selection().Start); start != strings.LastIndex(files[production], "needle") {
		t.Fatalf("Enter opened byte %d on the wrong line", start)
	}
	check(session.Keys("Ctrl+H"))
	if s.mode != contentInScope || s.scope != contentNonTestFiles || !s.maskEnabled {
		t.Fatal("reopening search lost the selected scope or mask")
	}
}
