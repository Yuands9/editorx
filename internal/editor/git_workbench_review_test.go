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

func TestIDEGitInlinePreviewFilterAndDockedLog(t *testing.T) {
	root, git := gitReviewFixture(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	base := "before-first\n" + strings.Repeat("context\n", 28) + "before-last\n"
	write := func(name, value string) { check(os.WriteFile(filepath.Join(root, name), []byte(value), 0600)) }
	write("review.txt", base)
	write("other.txt", "previous\n")
	git("add", ".")
	git("commit", "-m", "baseline")
	write("review.txt", strings.ReplaceAll(base, "before", "after"))
	write("other.txt", "updated\n")
	m := newIDEEditorApp()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	check(s.Resize(1280, 820))
	state := &m.tools.git
	wait := func(ready func() bool) {
		t.Helper()
		if err := s.WaitFor(func(app.Snapshot) bool { return ready() }, 12*time.Second); err != nil {
			t.Fatalf("%v; Git issue %q, controls %v", err, state.issue, s.Tree(""))
		}
	}
	click := func(label string) { t.Helper(); check(s.ClickLabel(label)); check(s.Frame()) }
	wait(func() bool { return state.request == nil && len(state.snapshot.changes) == 2 })
	click("checkbox:选择提交 · other.txt")
	click("button:筛选变更文件")
	check(s.Type("review.txt"))
	check(s.Frame())
	if _, err := s.Locate("checkbox:选择提交 · other.txt"); state.changeQuery != "review.txt" || err == nil {
		t.Fatalf("filter did not narrow the changes: query=%q", state.changeQuery)
	}
	click("button:全选变更")
	if !slices.Equal(state.selectedCommitPaths(), []string{"other.txt", "review.txt"}) || git("diff", "--cached", "--name-only") != "" {
		t.Fatal("filtered selection changed the index or cleared a hidden selection")
	}
	rowIndex := slices.IndexFunc(m.gitCommitRows(), func(row gitChangeRow) bool { return row.node.change.path == "review.txt" })
	if rowIndex < 0 {
		t.Fatal("the filtered file was not in the Git tree")
	}
	click("id:" + s.Snapshot().Tree.Text(state.tree.RowID(rowIndex)))
	wait(func() bool { return state.review != nil && state.review.data != nil })
	preview := state.review
	if !preview.inline || len(preview.data.hunks) != 2 || !s.HasText("将提交 2 个文件") {
		t.Fatal("the inline preview did not keep both chunks and the commit scope visible")
	}
	check(s.Driver().Key(gfx.KeyF7, 0))
	check(s.Frame())
	if preview.selected != 1 {
		t.Fatal("F7 did not navigate to the next diff block")
	}
	click("id:" + s.Snapshot().Tree.Text(state.tree.RowID(rowIndex)))
	if state.review != preview || preview.selected != 1 {
		t.Fatal("reselecting the same file reset the current difference")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-inline-preview.png")))
	}
	click("button:暂存此块")
	wait(func() bool { return preview.apply == nil && preview.read == nil && state.request == nil })
	if staged := git("diff", "--cached"); !strings.Contains(staged, "after-last") || strings.Contains(staged, "after-first") {
		t.Fatal("the preview did not stage exactly the selected chunk")
	}
	check(s.Driver().Key(gfx.KeyF4, 0))
	wait(func() bool {
		return state.review == nil && m.active != nil && filepath.Base(m.active.doc.path) == "review.txt"
	})
	if _, err := s.Locate("button:Close toast"); err == nil {
		click("button:Close toast")
	}
	click("button:提交记录")
	wait(func() bool {
		return m.ideToolVisible(ideGitLog) && m.tools.gitLogDock != nil && len(m.tools.gitLogDock.changes) == 2
	})
	history := m.tools.gitLogDock
	if _, err := s.Locate("checkbox:选择提交 · review.txt"); err != nil {
		t.Fatal("docking the log crowded the changes out of the sidebar", err)
	}
	if _, err := s.Locate("button:本地分支 · main"); err != nil {
		t.Fatal("the wide Git log has no branch panel", err)
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-log-dock-files.png")))
	}
	if _, err := s.Locate("button:查看提交文件 review.txt"); err != nil {
		firstFile, err := s.Locate("button:查看提交文件 other.txt")
		check(err)
		check(s.Scroll(gfx.ScrollEvent{X: firstFile.Bounds.X + 8, Y: firstFile.Bounds.Y + 8, DeltaY: 90, Precise: true}))
		check(s.Frame())
	}
	click("button:查看提交文件 review.txt")
	wait(func() bool { return state.review != nil && state.review.data != nil })
	if m.tools.gitLogDock != history || history.logDiff || !state.review.auditOnly || !m.ideToolVisible(ideGitLog) {
		t.Fatal("reviewing a historical file replaced the docked log")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-docked-log.png")))
	}
	commitPreview := state.review
	click("button:查看提交文件 review.txt")
	if state.review != commitPreview {
		t.Fatal("clicking the selected commit file reloaded its diff")
	}
	click("textfield:Git 文件差异")
	check(s.Driver().Key(gfx.KeyEscape, 0))
	wait(func() bool { return state.review == nil && m.ideToolVisible(ideGitLog) })
	click("button:收起底部工具窗口")
	click("button:提交记录")
	if m.tools.gitLogDock != history || history.revision == "" {
		t.Fatal("reopening the log discarded the selected commit")
	}
}

// Favorites persist across window sessions while the reference tree still finds
// branches under a collapsed prefix when the user types a search.
func TestGitBranchFavoritesAndCollapsedPrefix(t *testing.T) {
	repo := gitWorkspaceRepository{root: "repo", head: "main", branches: []gitBranchRef{
		{name: "main", ref: "refs/heads/main"},
		{name: "feature/first", ref: "refs/heads/feature/first"},
		{name: "feature/second", ref: "refs/heads/feature/second"},
		{name: "feature/third", ref: "refs/heads/feature/third"},
	}}
	m := newIDEEditorApp()
	s := &m.workspaceToolbar.git
	s.toggleFavorite(repo.root, repo.branches[3].ref)
	rows := s.branchRows(repo)
	if len(rows) != 5 || rows[1].branch != repo.branches[3] || rows[2].prefix != "feature" || rows[2].count != 2 {
		t.Fatalf("unexpected branch groups: %+v", rows)
	}
	s.closedPrefixes = map[string]bool{"repo\x00feature": true}
	if rows := s.branchRows(repo); len(rows) != 3 || rows[2].prefix != "feature" {
		t.Fatalf("collapsed prefix still contained children: %+v", rows)
	}
	s.queryText = "second"
	if rows := s.branchRows(repo); len(rows) != 1 || rows[0].branch != repo.branches[2] {
		t.Fatalf("search did not find the branch within a collapsed prefix: %+v", rows)
	}
	restored := newIDEEditorApp()
	restored.restoreSession(m.snapshotSession())
	if !restored.workspaceToolbar.git.favorite(repo.root, repo.branches[3].ref) {
		t.Fatal("the branch favorite was lost on session restore")
	}
}
