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
	"github.com/vivaui/viva/gfx"
)

func TestProjectCatalogReusesUnchangedJavaAndRefreshesSubtrees(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	a := filepath.Join(root, "A.java")
	b := filepath.Join(root, "B.java")
	for path, source := range map[string]string{a: "class A {}", b: "class B {}"} {
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	catalog := newProjectFileCatalog(root)
	first, err := catalog.current(ctx)
	if err != nil || len(first.paths) != 2 {
		t.Fatalf("initial list: %+v, %v", first, err)
	}
	build := func(previous *javaSourceIndex, files *projectFileSnapshot) *javaSourceIndex {
		t.Helper()
		index, _, err := refreshJavaSourceIndexFromFiles(ctx, root, previous, nil, nil, files)
		if err != nil {
			t.Fatal(err)
		}
		return index
	}
	oldIndex := build(nil, first)
	if again, err := catalog.current(ctx); again != first || err != nil || build(oldIndex, again) != oldIndex {
		t.Fatalf("unchanged catalog was replaced: %v", err)
	}
	info, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a, []byte("class C {}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(a, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	catalog.note(app.DirectoryChanges{Names: []string{"A.java"}})
	next, err := catalog.current(ctx)
	if err != nil {
		t.Fatal(err)
	}
	newIndex := build(oldIndex, next)
	keyB := newIndex.paths.key(b)
	if len(newIndex.types["C"]) != 1 || len(newIndex.types["A"]) != 0 || newIndex.files[keyB] != oldIndex.files[keyB] {
		t.Fatal("edit with unchanged size and timestamp did not update only its declarations")
	}

	incoming := filepath.Join(t.TempDir(), "incoming")
	if err := os.Mkdir(incoming, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(incoming, "note.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	subdir := filepath.Join(root, "subdir")
	if err := os.Rename(incoming, subdir); err != nil {
		t.Fatal(err)
	}
	catalog.note(app.DirectoryChanges{Names: []string{"subdir"}})
	withDir, err := catalog.current(ctx)
	if err != nil || !slices.Contains(withDir.paths, filepath.Join(subdir, "note.txt")) {
		t.Fatalf("directory arrival did not find its contents: %+v, %v", withDir, err)
	}
	if err := os.Rename(subdir, filepath.Join(root, "renamed")); err != nil {
		t.Fatal(err)
	}
	catalog.note(app.DirectoryChanges{Names: []string{"renamed", "subdir"}})
	renamed, err := catalog.current(ctx)
	if err != nil || slices.Contains(renamed.paths, filepath.Join(subdir, "note.txt")) ||
		!slices.Contains(renamed.paths, filepath.Join(root, "renamed", "note.txt")) {
		t.Fatalf("renamed directory left stale files: %+v, %v", renamed, err)
	}
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	catalog.note(app.DirectoryChanges{Resync: true})
	resynced, err := catalog.current(ctx)
	if err != nil || slices.Contains(resynced.paths, b) {
		t.Fatalf("resync did not remove missing file: %+v, %v", resynced, err)
	}
}

func TestProjectCatalogSharesWindowsChangesWithPaletteAndJava(t *testing.T) {
	root, _ := javaSourceFixture(t)
	m := newIDEEditorApp()
	m.addProjects(root)
	s := openTestSession(t, m)
	m.watchFiles = true
	defer m.closeProjectWatches()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Frame())
	catalog := m.watchedProjectCatalog(root)
	if catalog == nil {
		t.Fatal("project has no live watcher")
	}
	m.openNavigationPalette(false)
	check(s.Frame())
	check(s.WaitFor(func(app.Snapshot) bool { return m.palette.scan == nil }, 5*time.Second))
	added := filepath.Join(root, "Added.java")
	check(os.WriteFile(added, []byte("class Added {}"), 0600))
	if err := s.WaitFor(func(app.Snapshot) bool {
		return slices.ContainsFunc(m.palette.items, func(item navigationItem) bool { return item.path == added })
	}, 5*time.Second); err != nil {
		snapshot, scanErr := catalog.current(t.Context())
		t.Fatalf("project palette did not add %q: %v (root=%q git=%q project version=%d items=%+v catalog=%+v scan error=%v)",
			added, err, root, nearestGitWorktree(root), catalog.version.Load(), m.palette.items, snapshot, scanErr)
	}
	m.palette = nil
	m.requestJavaSource("routes")
	check(s.Frame())
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.ide.java.index != nil && len(m.ide.java.index.types["Added"]) == 1
	}, 5*time.Second))
	if m.ide.java.index.catalogSnapshot != catalog.snapshot {
		t.Fatal("Java did not reuse the file snapshot already loaded by Ctrl+P")
	}

	renamed := filepath.Join(root, "Renamed.java")
	check(os.Rename(added, renamed))
	m.openNavigationPalette(false)
	check(s.Frame())
	check(s.WaitFor(func(app.Snapshot) bool {
		return slices.ContainsFunc(m.palette.items, func(item navigationItem) bool { return item.path == renamed }) &&
			!slices.ContainsFunc(m.palette.items, func(item navigationItem) bool { return item.path == added })
	}, 5*time.Second))
	m.palette = nil
	m.requestJavaSource("routes")
	check(s.Frame())
	check(s.WaitFor(func(app.Snapshot) bool { return m.ide.java.request == nil }, 5*time.Second))
	if m.ide.java.index.files[m.ide.java.index.paths.key(renamed)] == nil || m.ide.java.index.files[m.ide.java.index.paths.key(added)] != nil {
		t.Fatal("Java reused a stale path after the rename")
	}
}

func TestJavaNavigationIgnoresCleanBufferBudget(t *testing.T) {
	root, sources := javaSourceFixture(t)
	m := newIDEEditorApp()
	m.addProjects(root)
	from := filepath.Join(root, "web", "Controller.java")
	m.load(from)
	tab := m.active
	large := strings.Repeat(" ", 3500<<10)
	for _, name := range []string{"One.java", "Two.java", "Three.java", "Four.java", "Five.java"} {
		m.addTab(document{path: filepath.Join(root, name), saved: large, eol: "LF"}, name)
	}
	m.activate(tab)
	source := sources["web/Controller.java"]
	tab.source.text.MoveTo(tab.source.text.RuneIndex(strings.Index(source, "service.fetch")+len("service.fe")), false)
	s := openTestSession(t, m)
	m.ideJavaKey(gfx.KeyEvent{Key: gfx.KeyF12})
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		return m.active.doc.path == filepath.Join(root, "impl", "ServiceImpl.java")
	}, 5*time.Second); err != nil {
		t.Fatal(err, m.ide.java.status)
	}
}

func TestJavaReferencesKeepOverloadsSeparateAcrossOverrides(t *testing.T) {
	root := t.TempDir()
	const base = "package demo; class Base<T> { void take(T value) {} void take(int value) {} }"
	const source = "package demo;\nclass Child extends Base<String> {\n void take(String value) {}\n void take(int value) {}\n void calls(Base<String> base, Child child) {\n base.take(\"base\");\n child.take(\"child\");\n base.take(42);\n child.take(42);\n child.take(unknown());\n }\n}\n"
	index := javaFixtureIndex(root, map[string]string{"Base.java": base, "Child.java": source})
	path := filepath.Join(root, "Child.java")
	files := map[string]string{index.paths.key(path): source, index.paths.key(filepath.Join(root, "Base.java")): base}
	for _, test := range []struct {
		query string
		lines []int
	}{{"take(String", []int{6, 7}}, {"take(int", []int{8, 9}}} {
		found, err := index.navigate(context.Background(), path, source, strings.Index(source, test.query)+2, "references", files)
		if err != nil {
			t.Fatal(err)
		}
		var lines []int
		for _, location := range found {
			if lspURIPath(location.URI) != path {
				t.Fatalf("unexpected reference path: %s", location.URI)
			}
			lines = append(lines, location.Range.Start.Line+1)
		}
		slices.Sort(lines)
		if !slices.Equal(lines, test.lines) {
			t.Fatalf("%s references = %v, expected %v", test.query, lines, test.lines)
		}
	}
}
