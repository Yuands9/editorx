package editor

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestMarkdownWikiCompletionFiltersAndInserts(t *testing.T) {
	workspace := t.TempDir()
	root := filepath.Join(workspace, "project")
	guide := putBacklinkFixture(t, root, "guide/入口.md", "# 入口\n")
	putBacklinkFixture(t, root, "reference/使用说明.md", "")
	putBacklinkFixture(t, root, "notes/使用说明.markdown", "")
	putBacklinkFixture(t, root, "guide/入门.md", "")
	putBacklinkFixture(t, root, "ignored.txt", "")
	putBacklinkFixture(t, filepath.Join(workspace, "outside"), "外部.md", "")
	m := newEditorApp()
	m.addProjects(root, filepath.Join(workspace, "outside"))
	m.load(guide)
	tab := m.active
	tab.markdownMode = "编辑"
	pane := tab.source
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	waitForFiles := func(query string, paths ...string) {
		t.Helper()
		err := s.WaitFor(func(app.Snapshot) bool {
			popup := pane.completion
			return popup != nil && popup.wiki != nil && popup.wiki.request == nil &&
				pane.text.CommittedString()[popup.start:popup.caret] == query && slices.Equal(popup.wiki.labels, paths)
		}, 4*time.Second)
		if err != nil {
			var labels []string
			if popup := pane.completion; popup != nil && popup.wiki != nil {
				labels = popup.wiki.labels
			}
			t.Fatalf("waiting for wiki files %v with query %q: got labels %v and source %q: %v",
				paths, query, labels, pane.text.CommittedString(), err)
		}
	}
	reset := func(value string, position int) {
		t.Helper()
		pane.replace(value)
		pane.text.MoveTo(position, false)
		check(s.Frame())
	}

	check(s.ClickLabel("代码编辑区"))
	reset("# 入口\n", 5)
	check(s.Type("["))
	if pane.completion != nil {
		t.Fatal("one bracket opened wiki completion")
	}
	check(s.Type("["))
	waitForFiles("", "guide/入口.md", "guide/入门.md", "notes/使用说明.markdown", "reference/使用说明.md")
	_, err := s.Locate("button:guide/入门.md")
	check(err)
	check(s.Type("说明"))
	waitForFiles("说明", "notes/使用说明.markdown", "reference/使用说明.md")
	check(s.Driver().Key(gfx.KeyDown, 0))
	check(s.Driver().Key(gfx.KeyDown, 0))
	check(s.Driver().Key(gfx.KeyEnter, 0))
	if got := pane.text.CommittedString(); got != "# 入口\n[[reference/使用说明.md]]" {
		t.Fatalf("wrong candidate inserted: %q", got)
	}
	if !pane.text.Undo() || pane.text.CommittedString() != "# 入口\n[[说明" {
		t.Fatal("one undo should restore the typed prefix")
	}

	reset("# 入口\n]] 同一行后文", 5)
	check(s.Type("[["))
	waitForFiles("", "guide/入口.md", "guide/入门.md", "notes/使用说明.markdown", "reference/使用说明.md")
	check(s.Compose("rumen"))
	if _, err := s.Locate("button:guide/入门.md"); err == nil {
		t.Fatal("wiki suggestions stayed visible during IME composition")
	}
	check(s.Type("入门"))
	waitForFiles("入门", "guide/入门.md")
	check(s.Driver().Key(gfx.KeyDown, 0))
	check(s.Driver().Key(gfx.KeyEnter, 0))
	if got := pane.text.CommittedString(); got != "# 入口\n[[入门]] 同一行后文" {
		t.Fatalf("completion changed existing closing brackets or nearby text: %q", got)
	}

	for _, value := range []string{"# 入口\n!", "# 入口\n\\", "# 入口\n`", "# 入口\n```md\n"} {
		reset(value, len([]rune(value)))
		check(s.Type("[["))
		if pane.completion != nil {
			t.Fatalf("wiki completion appeared in a literal context: %q", value)
		}
	}
	reset("# 入口\n", 5)
	check(s.Type("[[missing"))
	waitForFiles("missing")
	check(s.Driver().Key(gfx.KeyEscape, 0))
	check(s.Type("File"))
	if popup := pane.completion; popup != nil && popup.wiki != nil {
		t.Fatal("Escape did not dismiss wiki completion")
	}
	reset("# 入口\n", 5)
	check(s.Type("[[入门"))
	waitForFiles("入门", "guide/入门.md")
	check(s.Driver().Key(gfx.KeyEnter, 0))
	if got := pane.text.CommittedString(); !strings.HasSuffix(got, "[[入门\n") {
		t.Fatalf("unselected suggestion intercepted Enter: %q", got)
	}
}

func TestMarkdownWikiCompletionDisambiguatesRootFile(t *testing.T) {
	root := t.TempDir()
	guide := putBacklinkFixture(t, root, "guide/entry.md", "")
	putBacklinkFixture(t, root, "笔记.md", "")
	putBacklinkFixture(t, root, "guide/笔记.md", "")
	candidates, err := markdownWikiCandidates(t.Context(), markdownWikiProject{root: root, source: guide})
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range candidates {
		if candidate.label == "笔记.md" {
			if candidate.insertion != "../笔记.md]]" {
				t.Fatalf("root-file completion would open the local duplicate: %+v", candidate)
			}
			return
		}
	}
	t.Fatal("root file was missing from wiki candidates")
}
