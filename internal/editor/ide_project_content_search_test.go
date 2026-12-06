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
		if hit.path == draftFile && (hit.preview == nil || hit.preview.before != "first line" || hit.preview.after != "last line") {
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

	check(s.ClickLabel("button:范围"))
	expectPaths(projectFile, draftFile)
	search.scope = contentUnsavedFiles
	check(s.Frame())
	expectPaths(draftFile)

	check(s.ClickLabel("button:项目"))
	search.project = ""
	search.mask.SetText("*.go")
	check(s.Frame())
	expectPaths(deep)
	check(s.ClickLabel("textfield:项目查找内容"))
	check(s.Keys("Ctrl+Enter"))
	resultTab := m.ide.contentResults.active
	if search.open || resultTab == nil || !m.ideToolVisible(ideFind) ||
		len(resultTab.result.hits) != 1 || resultTab.result.hits[0].path != deep {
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

func TestIDEProjectContentResultTabs(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "first")
	other := filepath.Join(root, "second")
	for _, directory := range []string{project, other} {
		if err := os.Mkdir(directory, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	first := filepath.Join(project, "search.go")
	second := filepath.Join(other, "search.txt")
	write(first, "Needle1\n")
	write(second, "Second Third Fourth Needle4\n")
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(project, other)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	panel := &m.ide.contentResults
	publish := func(query, target string, regex, newTab bool) {
		t.Helper()
		check(s.Keys("Ctrl+H"))
		search := m.ide.contentSearch
		search.query.SetText(query)
		search.project, search.regexp, search.caseSensitive = target, regex, true
		search.mask.SetText("")
		if regex {
			search.mask.SetText("*.go")
		}
		check(s.WaitFor(func(app.Snapshot) bool { return search.canPublish() }, 5*time.Second))
		if search.newResultTab != newTab {
			check(s.ClickLabel("checkbox:在新标签中打开结果"))
		}
		check(s.ClickLabel("button:在查找面板中打开"))
	}

	publish(`Needle\d+`, project, true, false)
	pinned := panel.active
	check(s.ClickLabel("button:固定搜索结果"))
	publish("Second", other, false, false)
	secondTab := panel.active
	if len(panel.tabs) != 2 || !pinned.pinned || secondTab == pinned {
		t.Fatal("publishing a search replaced a pinned result")
	}
	publish("Third", other, false, true)
	thirdTab := panel.active
	if len(panel.tabs) != 3 || thirdTab == secondTab {
		t.Fatal("the new-tab option replaced the current tab")
	}
	publish("Fourth", other, false, false)
	if len(panel.tabs) != 3 || thirdTab != panel.active || thirdTab.key.query != "Fourth" || secondTab.key.query != "Second" {
		t.Fatal("the next search did not reuse only the selected unpinned tab")
	}
	if m.directorySearch != nil {
		t.Fatal("project results overwrote the directory replacement state")
	}

	write(first, "prefix\nNeedle2\nneedle3\n")
	write(filepath.Join(project, "excluded.txt"), "Needle3\n")
	check(s.ClickLabel(`button:Needle\d+`))
	if panel.active != pinned || pinned.result.hits[0].line != 1 {
		t.Fatal("activating a pinned result changed its snapshot")
	}
	check(s.ClickLabel("button:重新搜索"))
	check(s.WaitFor(func(app.Snapshot) bool { return pinned.run == nil }, 5*time.Second))
	if hits := pinned.result.hits; len(hits) != 1 || hits[0].path != first || hits[0].line != 2 || hits[0].excerpt != "Needle2" || !pinned.pinned {
		t.Fatalf("rerun lost scope, mask, regular expression or case sensitivity: %v, %s", hits, pinned.problem)
	}
	check(s.ClickLabel("button:取消固定搜索结果"))
	if pinned.pinned {
		t.Fatal("unpin did not take effect")
	}
	check(s.ClickLabel(`button:关闭搜索结果 Needle\d+`))
	if len(panel.tabs) != 2 || panel.active != secondTab {
		t.Fatal("closing a result did not select the nearest tab")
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
