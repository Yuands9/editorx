package editor

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestIDEGlobalSearchReopenDropsRenamedCandidate(t *testing.T) {
	root, _ := gitReviewFixture(t)
	oldPath, newPath := filepath.Join(root, "OldName.txt"), filepath.Join(root, "NewName.txt")
	writeIDEFollowupFiles(t, map[string]string{oldPath: "sample"})
	m := newIDEEditorApp()
	m.watchFiles = true
	m.addProjects(root)
	s := openTestSession(t, m)
	m.openIDESearchEverywhere()
	hasPath := func(path string) bool {
		return slices.ContainsFunc(m.palette.items, func(item navigationItem) bool { return item.path == path })
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		return len(m.paletteProjects[root].items) != 0 && m.palette.scan == nil && hasPath(oldPath)
	}, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	m.palette = nil
	m.openIDESearchEverywhere()
	if m.palette.scan != nil || !hasPath(oldPath) {
		t.Fatal("the prepared snapshot was not reused")
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return hasPath(newPath) && !hasPath(oldPath) }, 5*time.Second); err != nil {
		t.Fatalf("rebuilding kept the original file as a fixed item: %v", err)
	}
}

func TestIDELargeSearchUsesLatestQueryAndBestFileRank(t *testing.T) {
	m := newEditorApp()
	s := openTestSession(t, m)
	root := t.TempDir()
	oldPath, newPath := filepath.Join(root, "Initial.txt"), filepath.Join(root, "Final.txt")
	var paths []string
	for i := range 65000 {
		paths = append(paths, filepath.Join(root, fmt.Sprintf("Feature%05d.txt", i)))
	}
	paths = append(paths, oldPath, newPath)
	items := preparePaletteItems(t.Context(), root, paths)
	m.palette = &navigationPalette{open: true, dirty: true, items: items, baseItems: len(items)}
	state := m.palette
	state.query.SetText("initial.txt")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	state.query.SetText("final.txt")
	m.chooseNavigationItem(0)
	if m.palette == nil {
		t.Fatal("a prior query could open a file")
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		return state.matchJob == nil && state.lastQuery == "final.txt" && len(state.matches) != 0 && state.matches[0].path == newPath
	}, 5*time.Second); err != nil {
		t.Fatal(err)
	}

	alias := navigationItem{label: "My tab", path: newPath, search: strings.ToLower("My tab " + newPath), tabID: 1}
	model := &navigationPalette{items: []navigationItem{alias, items[len(items)-1]}}
	model.query.SetText("final.txt")
	model.filter()
	if len(model.matches) != 1 || model.matches[0].label != "Final.txt" {
		t.Fatalf("the alias suppressed the stronger filename match: %+v", model.matches)
	}
}

func TestIDETestExplorerTracksTestFilesAndFiltersByPath(t *testing.T) {
	root := t.TempDir()
	before := filepath.Join(root, "src", "test", "java", "demo", "OldTest.java")
	after := filepath.Join(root, "src", "test", "java", "demo", "NewTest.java")
	writeIDEFollowupFiles(t, map[string]string{
		filepath.Join(root, "pom.xml"): "<project/>",
		before:                         "package demo; import org.junit.jupiter.api.Test; class OldTest { @Test void oldMethod() {} }",
	})
	m := newIDEEditorApp()
	m.watchFiles = true
	m.addProjects(root)
	s := openTestSession(t, m)
	m.showIDETool(ideTests)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	state := &m.ide.tests
	contains := func(method string) bool {
		return slices.ContainsFunc(state.visible, func(test ideExplorerTest) bool { return test.test.method == method })
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return contains("oldMethod") }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	writeIDEFollowupFiles(t, map[string]string{
		after: "package demo; import org.junit.jupiter.api.Test; class NewTest { @Test void newMethod() {} }",
	})
	if err := os.Remove(before); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return !contains("oldMethod") && contains("newMethod") }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	state.query.SetText("NEWTEST.JAVA newmethod")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if len(state.visible) != 1 || state.visible[0].test.method != "newMethod" {
		t.Fatalf("name and path should select exactly one case: %+v", state.visible)
	}
}

func TestIDEHTTPDoesNotPresentPreviousResponseAfterErrorOrCancel(t *testing.T) {
	started, release, cancelled := make(chan struct{}, 1), make(chan struct{}), make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wait" {
			started <- struct{}{}
			select {
			case <-r.Context().Done():
				cancelled <- struct{}{}
			case <-release:
			}
			return
		}
		_, _ = w.Write([]byte("first response"))
	}))
	defer server.Close()
	defer close(release)

	root := t.TempDir()
	path := filepath.Join(root, "status.http")
	source := "GET " + server.URL + "/ok\n### Invalid\nGET {{absent}}\n### Cancel\nGET " + server.URL + "/wait"
	writeIDEFollowupFiles(t, map[string]string{path: source})
	m := newIDEEditorApp()
	m.addProjects(root)
	m.load(path)
	s := openTestSession(t, m)
	tab := m.active
	d := &tab.httpRequest
	run := func(at string) {
		t.Helper()
		tab.source.text.MoveTo(tab.source.text.RuneIndex(strings.Index(source, at)), false)
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if err := s.ClickLabel("button:运行当前请求"); err != nil {
			t.Fatal(err)
		}
	}
	run("GET " + server.URL + "/ok")
	if err := s.WaitFor(func(app.Snapshot) bool { return d.response.status == "200 OK" }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	run("GET {{absent}}")
	if err := s.WaitFor(func(app.Snapshot) bool { return d.problem != "" }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if d.response.status != "" || d.output.Text() != "" {
		t.Fatal("a failed request kept the preceding success result")
	}
	run("GET " + server.URL + "/wait")
	if err := s.WaitFor(func(app.Snapshot) bool { return len(started) != 0 && d.job != nil }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:取消请求"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		return d.job == nil && d.cancelled && len(cancelled) == 1 && s.HasText("HTTP 请求已取消")
	}, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if d.response.status != "" || d.output.Text() != "" {
		t.Fatal("a cancelled request displayed stale response content")
	}
}
