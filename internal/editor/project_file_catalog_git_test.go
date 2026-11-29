package editor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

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
	if index == nil || index.files[strings.ToLower(mainFile)] != nil || len(index.types["Other"]) != 1 {
		t.Fatal("Java did not see the checked-out branch")
	}
}
