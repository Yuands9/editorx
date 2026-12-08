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

func TestGitStashDropChecksSelectedRecord(t *testing.T) {
	root, git := gitReviewFixture(t)
	write := func(value string) { writeGitWorkflowFile(t, root, "note.txt", value+"\n") }
	write("base")
	git("add", ".")
	git("commit", "-m", "base")
	write("older")
	git("stash", "push", "-m", "older stash")
	write("newer")
	git("stash", "push", "-m", "newer stash")
	newer := strings.TrimSpace(git("rev-parse", "stash@{0}"))
	if result := runProjectGit(t.Context(), root, gitStashDrop, "stash@{1}\x00"+newer, nil, nil); result.fail == "" {
		t.Fatal("the Git action dropped a different stash than the one selected")
	}
	m := newIDEEditorApp()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	g := &m.tools.git
	wait := func(ready func() bool) {
		t.Helper()
		if err := s.WaitFor(func(app.Snapshot) bool { return ready() }, 15*time.Second); err != nil {
			t.Fatalf("%v; issue %q", err, g.issue)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := s.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	wait(func() bool { return g.request == nil && g.snapshot.hasCommit })
	click("button:贮藏")
	wait(func() bool { return g.request == nil && len(g.stashes) == 6 })
	click("button:删除贮藏… · stash@{0}")
	click("button:取消")
	if strings.TrimSpace(git("rev-parse", "stash@{0}")) != newer {
		t.Fatal("cancelling removed the selected stash")
	}
	click("button:删除贮藏… · stash@{0}")
	click("button:删除贮藏")
	wait(func() bool { return g.request == nil && g.stashDiscard == nil && len(g.stashes) == 3 })
	if list := git("stash", "list"); !strings.Contains(list, "older stash") || strings.Contains(list, "newer stash") {
		t.Fatalf("incorrect stash list after deletion: %q", list)
	}
}

func TestGitRemoteAddressesThroughSidebar(t *testing.T) {
	root, git := gitReviewFixture(t)
	git("commit", "--allow-empty", "-m", "base")
	original, next, push, second := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	git("remote", "add", "origin", original)
	m := newIDEEditorApp()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	g := &m.tools.git
	wait := func(ready func() bool) {
		t.Helper()
		if err := s.WaitFor(func(app.Snapshot) bool { return ready() }, 15*time.Second); err != nil {
			t.Fatalf("%v; issue %q; dialog %+v", err, g.issue, g.remotesDialog)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := s.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	frame := func() {
		t.Helper()
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	wait(func() bool { return g.request == nil && g.snapshot.hasCommit })
	click("button:更多 Git 操作")
	click("menuitem:管理 Git 远程仓库")
	wait(func() bool { return g.remotesDialog != nil && g.remotesDialog.fetch.Text() == original })
	d := g.remotesDialog
	d.fetch.SetText(next)
	frame()
	click("button:保存获取地址")
	wait(func() bool { return g.request == nil && d.read == nil && slices.Equal(d.details.fetch, []string{next}) })
	d.push.SetText(push)
	frame()
	click("button:保存推送地址")
	wait(func() bool { return g.request == nil && d.read == nil && slices.Equal(d.details.push, []string{push}) })
	if result := runProjectGit(t.Context(), root, gitEditRemote, "origin", []string{"url", original, second}, nil); result.fail == "" {
		t.Fatal("editing from an outdated remote dialog overwrote the newer URL")
	}
	if strings.TrimSpace(git("config", "--get", "remote.origin.url")) != next ||
		strings.TrimSpace(git("config", "--get", "remote.origin.pushurl")) != push {
		t.Fatal("the editor mixed up the fetch and push URLs")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		if err := s.Screenshot(filepath.Join(output, "git-remotes.png")); err != nil {
			t.Fatal(err)
		}
	}
	click("button:添加远程…")
	d.newName.SetText("backup")
	d.fetch.SetText(second)
	frame()
	click("button:添加远程")
	wait(func() bool { return g.request == nil && d.read == nil && d.name == "backup" && !d.adding })
	if strings.TrimSpace(git("config", "--get", "remote.backup.url")) != second {
		t.Fatal("the named remote was not added")
	}
}

func TestGitInteractiveRebaseReordersAndSquashes(t *testing.T) {
	root, git := gitReviewFixture(t)
	git("commit", "--allow-empty", "-m", "base")
	base := strings.TrimSpace(git("rev-parse", "HEAD"))
	for _, label := range []string{"alpha", "beta", "gamma"} {
		writeGitWorkflowFile(t, root, label+".txt", label+"\n")
		git("add", label+".txt")
		git("commit", "-m", label)
	}
	first := strings.TrimSpace(git("rev-parse", "HEAD~2"))
	last := strings.TrimSpace(git("rev-parse", "HEAD"))
	m := newIDEEditorApp()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	g := &m.tools.git
	wait := func(ready func() bool) {
		t.Helper()
		if err := s.WaitFor(func(app.Snapshot) bool { return ready() }, 18*time.Second); err != nil {
			t.Fatalf("%v; issue %q, edit %+v, operation %s", err, g.issue, g.interactive, g.snapshot.operation)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := s.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	wait(func() bool { return g.request == nil && g.snapshot.hasCommit })
	click("button:提交记录")
	wait(func() bool { return m.tools.gitLogDock != nil && len(m.tools.gitLogDock.commits) == 4 })
	if err := s.RightClickLabel("button:查看提交 " + first); err != nil {
		t.Fatal(err)
	}
	click("menuitem:从此提交开始交互式变基…")
	wait(func() bool { return g.interactive != nil && len(g.interactive.steps) == 3 })
	click("button:下移提交 · alpha")
	if err := s.ClickLabel("checkbox:合并到上一条 · gamma"); err != nil {
		t.Fatalf("%v; checkboxes %v", err, s.Tree("role=checkbox"))
	}
	editor := g.interactive
	if editor.steps[0].subject != "beta" || editor.steps[1].subject != "alpha" || !editor.steps[2].squash {
		t.Fatalf("unexpected interactive plan: %+v", editor.steps)
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		if err := s.Screenshot(filepath.Join(output, "git-interactive-rebase.png")); err != nil {
			t.Fatal(err)
		}
	}
	click("button:开始变基")
	wait(func() bool { return g.request == nil && (g.interactive == nil || g.interactive.problem != "") })
	if g.interactive != nil {
		t.Fatal(g.interactive.problem)
	}
	if strings.TrimSpace(git("rev-list", "--count", base+"..HEAD")) != "2" || !strings.Contains(git("show", "-s", "--format=%B", "HEAD"), "gamma") ||
		strings.TrimSpace(git("show", "-s", "--format=%s", "HEAD^")) != "beta" ||
		strings.TrimSpace(git("rev-parse", "HEAD")) == last || git("diff", last, "HEAD", "--") != "" {
		t.Fatalf("unexpected rebase history %q; tree diff %q", git("log", "-3", "--format=%B"), git("diff", last, "HEAD", "--"))
	}
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	publishedStart := strings.TrimSpace(git("rev-parse", "HEAD^"))
	head := strings.TrimSpace(git("rev-parse", "HEAD"))
	stale := runProjectGit(t.Context(), root, gitInteractiveRebase, publishedStart,
		[]string{"main", head, "pick " + head, "pick " + publishedStart}, nil)
	if stale.fail == "" || strings.TrimSpace(git("rev-parse", "HEAD")) != head {
		t.Fatal("the action rewrote published history")
	}
}

func TestGitInteractiveRebaseShowsConflictsAndCanAbort(t *testing.T) {
	root, git := gitReviewFixture(t)
	write := func(value string) { writeGitWorkflowFile(t, root, "note.txt", value+"\n") }
	write("base")
	git("add", ".")
	git("commit", "-m", "base")
	write("first")
	git("commit", "-am", "first")
	first := strings.TrimSpace(git("rev-parse", "HEAD"))
	write("second")
	git("commit", "-am", "second")
	original := strings.TrimSpace(git("rev-parse", "HEAD"))
	m := newIDEEditorApp()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	g := &m.tools.git
	wait := func(ready func() bool) {
		t.Helper()
		if err := s.WaitFor(func(app.Snapshot) bool { return ready() }, 18*time.Second); err != nil {
			t.Fatalf("%v; issue %q, operation %s", err, g.issue, g.snapshot.operation)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := s.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	wait(func() bool { return g.request == nil && g.snapshot.hasCommit })
	m.openGitInteractiveRebase(root, first)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	wait(func() bool { return g.interactive != nil && len(g.interactive.steps) == 2 })
	click("button:下移提交 · first")
	click("button:开始变基")
	wait(func() bool {
		return g.request == nil && g.interactive == nil && g.conflicts.open && g.snapshot.operation == "rebase"
	})
	click("button:中止 Git 操作")
	click("button:中止 Git 操作")
	wait(func() bool { return g.request == nil && !g.conflicts.open && g.snapshot.operation == "" })
	if strings.TrimSpace(git("rev-parse", "HEAD")) != original || git("status", "--porcelain") != "" {
		t.Fatal("aborting interactive rebase did not restore the original branch and worktree")
	}
}
