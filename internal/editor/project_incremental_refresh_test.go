package editor

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestIDEProjectContentUpdatesWatchedResults(t *testing.T) {
	root := t.TempDir()
	build := filepath.Join(root, "target")
	if err := os.Mkdir(build, 0700); err != nil {
		t.Fatal(err)
	}
	first, second := filepath.Join(root, "same-size.txt"), filepath.Join(root, "stable.txt")
	added := filepath.Join(build, "generated.txt")
	renamed := filepath.Join(build, "renamed.txt")
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(first, "Before")
	write(second, "Target")
	info, err := os.Stat(first)
	if err != nil {
		t.Fatal(err)
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	s := openTestSession(t, m)
	m.watchFiles = true
	defer func() {
		if m.ide != nil && m.ide.contentSearch != nil {
			m.ide.contentSearch.cache.close()
		}
	}()
	for _, action := range []func() error{func() error { return s.Keys("Ctrl+H") }, func() error { return s.Type("Target") }} {
		if err := action(); err != nil {
			t.Fatal(err)
		}
	}
	search := m.ide.contentSearch
	expect := func(paths ...string) {
		t.Helper()
		if err := s.WaitFor(func(app.Snapshot) bool {
			if search.loading || search.result.query == nil || len(search.result.hits) != len(paths) {
				return false
			}
			for _, path := range paths {
				if !slices.ContainsFunc(search.result.hits, func(hit directorySearchHit) bool { return hit.path == path }) {
					return false
				}
			}
			return true
		}, 8*time.Second); err != nil {
			t.Fatalf("want project matches %v: %v; got %v", paths, err, search.result.hits)
		}
	}
	expect(second)
	source := search.cache.sources[root]
	if source == nil || !source.ready.Load() {
		t.Fatal("project search did not retain its watched scan")
	}
	source.cache.mu.Lock()
	stableRevision := source.values[second].revision
	source.cache.mu.Unlock()

	write(first, "Target")
	if err := os.Chtimes(first, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	expect(first, second)
	write(added, "Target")
	expect(first, second, added)
	if err := os.Rename(added, renamed); err != nil {
		t.Fatal(err)
	}
	expect(first, second, renamed)
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	expect(second, renamed)

	source.cache.mu.Lock()
	updated := source.values[second].revision
	_, removed := source.values[first]
	source.cache.mu.Unlock()
	if stableRevision == 0 || updated != stableRevision || removed {
		t.Fatalf("cache did not preserve unchanged content or evict removed content: %d, %d, removed retained: %v", stableRevision, updated, removed)
	}
	if err := s.Keys("Escape"); err != nil {
		t.Fatal(err)
	}
	write(first, "Target")
	if err := s.Keys("Ctrl+H"); err != nil {
		t.Fatal(err)
	}
	expect(first, second, renamed)
	if search.cache.sources[root] != source {
		t.Fatal("reopening Ctrl+H did not reuse the project watcher")
	}
}

func TestGitWorkspaceRefreshKeepsUnchangedRepositories(t *testing.T) {
	a, b, c := "first", "second", "third"
	main := gitBranchRef{name: "main", ref: "refs/heads/main"}
	dev := gitBranchRef{name: "dev", ref: "refs/heads/dev"}
	state := &gitWorkspaceState{roots: []string{a, b}}
	state.updateCatalogRoots([]string{a, b})
	if targets := state.takeRefreshRoots(); !slices.Equal(targets, []string{a, b}) {
		t.Fatalf("first discovery targets: %v", targets)
	}
	state.pending = nil
	state.mergeRepositories([]gitWorkspaceRepository{
		{root: a, head: "main", branches: []gitBranchRef{main}},
		{root: b, head: "dev", branches: []gitBranchRef{main, dev}},
	})
	status := &gitStatus{root: a, branch: "dev"}
	state.refreshRepository(a, status)
	state.refreshRepository(a, nil)
	if targets := state.takeRefreshRoots(); !slices.Equal(targets, []string{a}) || state.pending[a] != status {
		t.Fatalf("refresh should coalesce by repository and keep its status: %v", targets)
	}
	state.pending = nil
	state.mergeRepositories([]gitWorkspaceRepository{{root: a, head: "dev", branches: []gitBranchRef{main, dev}}})
	if state.repository(b).head != "dev" || state.commonRefs[dev.ref] != 2 {
		t.Fatalf("partial update lost a repository or its common branches: %v", state)
	}
	state.roots = []string{a, c}
	state.updateCatalogRoots([]string{a, c})
	if targets := state.takeRefreshRoots(); !slices.Equal(targets, []string{c}) || state.repository(b).head != "" {
		t.Fatalf("new discovery should only query new roots and discard removed roots: %v", targets)
	}
}
