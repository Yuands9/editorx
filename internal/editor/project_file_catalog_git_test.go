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

func TestIDEProjectTreeShowsPathsAndRepositoryBranches(t *testing.T) {
	project := filepath.Join(t.TempDir(), "market")
	root := filepath.Join(project, "backend")
	longName := strings.Repeat("directory", 9)
	longPath := filepath.Join(project, longName)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(os.MkdirAll(root, 0700))
	check(os.MkdirAll(longPath, 0700))
	git := func(path string, args ...string) {
		t.Helper()
		_, err := runGitCommand(t.Context(), toolName("git.exe"), path, args...)
		check(err)
	}
	git(root, "init", "--initial-branch=development")
	git(root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "initial")

	m := newIDEEditorApp()
	m.addProjects(project)
	s := openTestSession(t, m)
	check(s.WaitFor(func(snapshot app.Snapshot) bool {
		return slices.ContainsFunc(snapshot.Texts, func(text gfx.Text) bool { return text.Value == "development" && text.Style.Size == 11 })
	}, 12*time.Second))
	snapshot := s.Snapshot()
	if !slices.ContainsFunc(snapshot.Texts, func(text gfx.Text) bool {
		return strings.HasPrefix(text.Value, filepath.VolumeName(project)+string(os.PathSeparator)) && text.Style.Size == 11
	}) {
		t.Fatal("project root did not paint its absolute path")
	}
	if !slices.ContainsFunc(snapshot.Hits, func(hit gfx.Hit) bool { return hit.Hint == longName }) {
		t.Fatal("long directory is missing its name tooltip")
	}
	if slices.ContainsFunc(snapshot.Hits, func(hit gfx.Hit) bool {
		return hit.Hint == project || hit.Hint == longPath || hit.Hint == root || hit.Hint == "backend"
	}) {
		t.Fatal("the project tree displayed a path tooltip or repeated a complete label")
	}
}

func TestProjectCatalogShowsCheckedOutBranch(t *testing.T) {
	root, git := gitReviewFixture(t)
	mainFile := filepath.Join(root, "Main.java")
	branchFile := filepath.Join(root, "Other.java")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(os.WriteFile(mainFile, []byte("class Main {}"), 0600))
	git("add", "--", "Main.java")
	git("commit", "-m", "main")
	git("switch", "-c", "alternate")
	check(os.Remove(mainFile))
	check(os.WriteFile(branchFile, []byte("class Other {}"), 0600))
	git("add", "-A")
	git("commit", "-m", "alternate")
	git("switch", "main")

	m := newIDEEditorApp()
	m.addProjects(root)
	s := openTestSession(t, m)
	m.watchFiles = true
	defer m.closeProjectWatches()
	check(s.Frame())
	m.openNavigationPalette(false)
	check(s.Frame())
	hasPath := func(path string) bool {
		return slices.ContainsFunc(m.palette.items, func(item navigationItem) bool { return item.path == path })
	}
	check(s.WaitFor(func(app.Snapshot) bool { return hasPath(mainFile) }, 5*time.Second))
	git("switch", "alternate")
	check(s.WaitFor(func(app.Snapshot) bool {
		return hasPath(branchFile) && !hasPath(mainFile)
	}, 5*time.Second))
	m.palette = nil
	m.requestJavaSource("routes")
	check(s.Frame())
	check(s.WaitFor(func(app.Snapshot) bool { return m.ide.java.request == nil }, 5*time.Second))
	index := m.ide.java.index
	if index == nil || index.files[index.paths.key(mainFile)] != nil || len(index.types["Other"]) != 1 {
		t.Fatal("Java did not see the checked-out branch")
	}
}
