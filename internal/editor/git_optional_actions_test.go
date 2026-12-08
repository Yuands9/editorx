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

func TestGitRestoreOnlySelectedHunk(t *testing.T) {
	root, git := gitReviewFixture(t)
	const name = "chunks.txt"
	middle := strings.Repeat("context\n", 22)
	write := func(first, last string) { writeGitWorkflowFile(t, root, name, first+"\n"+middle+last+"\n") }
	write("original-first", "original-last")
	git("add", ".")
	git("commit", "-m", "base")
	write("staged-first", "staged-last")
	git("add", name)
	git("config", "diff.noprefix", "true")
	write("disk-first", "disk-last")
	m := newIDEEditorApp()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wait := func(ready func() bool) {
		t.Helper()
		check(s.WaitFor(func(app.Snapshot) bool { return ready() }, 15*time.Second))
	}
	g := &m.tools.git
	wait(func() bool { return g.request == nil && len(g.snapshot.changes) == 1 })
	row := slices.IndexFunc(m.gitCommitRows(), func(row gitChangeRow) bool {
		return row.node.change.path == name && row.node.action == gitStage
	})
	if row < 0 {
		t.Fatal("unstaged file was not in the Git view")
	}
	check(s.ClickLabel("id:" + s.Snapshot().Tree.Text(g.tree.RowID(row))))
	wait(func() bool { return g.review != nil && g.review.data != nil })
	check(s.Driver().Key(gfx.KeyF7, 0))
	check(s.Frame())
	check(s.ClickLabel("button:还原此块…"))
	if g.restore == nil || g.restore.hunk != 1 {
		t.Fatal("the confirmation did not select the second hunk")
	}
	check(s.ClickLabel("button:取消"))
	check(s.ClickLabel("button:还原此块…"))
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-restore-hunk.png")))
	}
	check(s.ClickLabel("button:还原此块"))
	wait(func() bool { return g.request == nil && (g.restore == nil || g.restore.problem != "") })
	if g.restore != nil {
		t.Fatal(g.restore.problem)
	}
	wait(func() bool { return g.review != nil && g.review.read == nil && g.review.data != nil })
	data, err := os.ReadFile(filepath.Join(root, name))
	check(err)
	if string(data) != "disk-first\n"+middle+"staged-last\n" || len(g.review.data.hunks) != 1 {
		t.Fatalf("restore changed more than the selected hunk: %q", data)
	}
	if staged := git("show", ":"+name); !strings.HasPrefix(staged, "staged-first") || !strings.Contains(staged, "staged-last") {
		t.Fatal("restoring the hunk also changed the index")
	}
}

func TestGitRebasePullKeepsStashThroughConflict(t *testing.T) {
	upstream, upstreamGit, root, run := gitPullRecoveryFixture(t)
	writeGitWorkflowFile(t, root, "merge.txt", "local revision\n")
	run(root, "commit", "-am", "local revision")
	local := run(root, "rev-parse", "HEAD")
	writeGitWorkflowFile(t, upstream, "merge.txt", "remote revision\n")
	upstreamGit("commit", "-am", "remote revision")
	remote := strings.TrimSpace(upstreamGit("rev-parse", "HEAD"))
	writeGitWorkflowFile(t, root, "index.txt", "staged change\n")
	run(root, "add", "index.txt")
	writeGitWorkflowFile(t, root, "draft.txt", "loose change\n")
	run(root, "config", "pull.ff", "only")
	m := newIDEEditorApp()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	g := &m.tools.git
	wait := func(ready func() bool) {
		t.Helper()
		if err := s.WaitFor(func(app.Snapshot) bool { return ready() }, 22*time.Second); err != nil {
			t.Fatalf("%v; action=%q issue=%q operation=%q", err, g.requestAction, g.issue, g.snapshot.operation)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := s.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	wait(func() bool { return g.request == nil && g.snapshot.tracking == "origin/main" })
	click("button:更多 Git 操作")
	click("menuitem:拉取并变基")
	wait(func() bool { return g.request == nil && g.pullBlock.open && g.pullBlock.rebase })
	if !slices.Equal(g.pullBlock.paths, []string{"index.txt"}) {
		t.Fatalf("rebase did not report the dirty tracked file: %v", g.pullBlock.paths)
	}
	click("button:贮藏后拉取并变基")
	wait(func() bool { return g.request == nil && g.conflicts.open && g.snapshot.operation == "rebase" })
	click("button:采用正在重放的提交")
	wait(func() bool { return g.request == nil && !g.snapshot.hasConflicts() && g.conflicts.open })
	click("button:继续变基")
	wait(func() bool { return g.request == nil && g.snapshot.operation == "" && !g.conflicts.open })
	if run(root, "rev-parse", "HEAD^") != remote || run(root, "rev-parse", "HEAD") == local ||
		run(root, "show", "HEAD:merge.txt") != "local revision" {
		t.Fatal("rebase did not replay the local change on top of the upstream commit")
	}
	if run(root, "show", ":index.txt") != "staged change" {
		t.Fatal("rebase did not restore the staged change")
	}
	if value, err := os.ReadFile(filepath.Join(root, "draft.txt")); err != nil || string(value) != "loose change\n" {
		t.Fatalf("rebase did not restore the untracked file: %q, %v", value, err)
	}
}

func TestGitTagManagementThroughSidebar(t *testing.T) {
	upstream, _, root, run := gitPullRecoveryFixture(t)
	base := run(root, "rev-parse", "HEAD")
	writeGitWorkflowFile(t, root, "new.txt", "new\n")
	run(root, "add", "new.txt")
	run(root, "commit", "-m", "local head")
	m := newIDEEditorApp()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	g := &m.tools.git
	wait := func(ready func() bool) {
		t.Helper()
		if err := s.WaitFor(func(app.Snapshot) bool { return ready() }, 15*time.Second); err != nil {
			t.Fatalf("%v; issue=%q", err, g.issue)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := s.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	wait(func() bool { return g.request == nil && g.snapshot.hasCommit })
	click("button:更多 Git 操作")
	click("menuitem:管理 Git 标签")
	wait(func() bool { return g.tags != nil && g.tags.read == nil })
	g.tags.name.SetText("review/v1")
	g.tags.target.SetText(base)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	click("button:创建标签")
	wait(func() bool { return g.request == nil && g.tags.read == nil && len(g.tags.catalog.tags) == 1 })
	if run(root, "rev-parse", "refs/tags/review/v1") != base {
		t.Fatal("the tag did not point to the chosen commit")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		if err := s.Screenshot(filepath.Join(output, "git-tag-management.png")); err != nil {
			t.Fatal(err)
		}
	}
	click("button:推送标签")
	wait(func() bool { return g.request == nil && g.tags.read == nil && g.requestAction == gitPushTag })
	if g.tags.problem != "" || run(upstream, "rev-parse", "refs/tags/review/v1") != base {
		t.Fatal("pushing the selected tag did not publish it to the test remote")
	}
	click("button:删除本地标签…")
	click("button:取消")
	if run(root, "rev-parse", "refs/tags/review/v1") != base {
		t.Fatal("cancelled deletion removed the tag")
	}
	click("button:删除本地标签…")
	click("button:删除本地标签")
	wait(func() bool { return g.request == nil && g.tags.read == nil && len(g.tags.catalog.tags) == 0 })
	if run(root, "tag", "--list") != "" || run(upstream, "rev-parse", "refs/tags/review/v1") != base {
		t.Fatal("local tag removal modified the remote tag")
	}
}
