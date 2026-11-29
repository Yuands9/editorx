package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestProjectTreeExpandStreamsAndStops(t *testing.T) {
	project := t.TempDir()
	const branches, levels = 20, 5
	lastFile := ""
	for branch := range branches {
		directory := filepath.Join(project, fmt.Sprintf("folder-%02d", branch))
		for range levels {
			if err := os.Mkdir(directory, 0700); err != nil {
				t.Fatal(err)
			}
			lastFile = filepath.Join(directory, "visible.txt")
			if err := os.WriteFile(lastFile, nil, 0600); err != nil {
				t.Fatal(err)
			}
			directory = filepath.Join(directory, "next")
		}
	}
	m := newEditorApp()
	m.addProjects(project)
	s := openTestSession(t, m)
	tree := m.workspace
	initial := len(tree.rows)
	total := 1 + 2*branches*levels
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(900, 560))
	check(s.ClickLabel("button:全部展开"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return tree.expansion != nil && len(tree.rows) > initial && len(tree.rows) < total
	}, 5*time.Second))
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "project-tree-streaming.png")))
	}
	check(s.ClickLabel("button:停止展开"))
	partial := len(tree.rows)
	if tree.expansion != nil || partial <= initial || partial >= total {
		t.Fatalf("stop should keep a partial tree: %d rows", partial)
	}
	check(s.Settle(80*time.Millisecond, time.Second))
	if len(tree.rows) != partial {
		t.Fatal("an outstanding batch changed the tree after stopping")
	}

	check(s.ClickLabel("button:全部展开"))
	waitProjectLoads(t, m, s)
	if len(tree.rows) != total || tree.findNode(lastFile) == nil {
		t.Fatalf("resuming expanded %d of %d rows", len(tree.rows), total)
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "project-sidebar.png")))
	}
	check(s.ClickLabel("button:全部收起"))
	if len(tree.rows) != 1 {
		t.Fatal("collapse all should leave only the root")
	}
}
