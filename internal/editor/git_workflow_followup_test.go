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

func TestGitStashPreviewAndApply(t *testing.T) {
	root, git := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "tracked.txt", "before\n")
	git("add", ".")
	git("commit", "-m", "base")
	writeGitWorkflowFile(t, root, "tracked.txt", "tracked in stash\n")
	writeGitWorkflowFile(t, root, "new.txt", "untracked in stash\n")
	git("stash", "push", "-u", "-m", "preview both")
	oid := strings.TrimSpace(git("rev-parse", "stash@{0}"))
	if _, err := readGitStashReview(t.Context(), root, "stash@{0}", strings.Repeat("0", len(oid))); err == nil {
		t.Fatal("preview accepted a stale stash selection")
	}

	m := newIDEEditorApp()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	g := &m.tools.git
	wait := func(ready func() bool) {
		t.Helper()
		if err := s.WaitFor(func(app.Snapshot) bool { return ready() }, 15*time.Second); err != nil {
			t.Fatalf("%v; issue %q, review %+v", err, g.issue, g.review)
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
	wait(func() bool { return g.request == nil && len(g.stashes) == 3 })
	click("button:预览贮藏差异 · stash@{0}")
	wait(func() bool {
		return g.review != nil && g.review.data != nil && g.review.data.path == "tracked.txt"
	})
	if review := g.review; len(review.stash.files) != 2 ||
		review.data.comparison.old.saved != "before\n" || review.data.comparison.current.saved != "tracked in stash\n" {
		t.Fatalf("incorrect tracked preview %+v", review.stash.files)
	}
	click("button:查看贮藏文件 · new.txt · 未跟踪")
	wait(func() bool { return g.review.data != nil && g.review.data.path == "new.txt" })
	if data := g.review.data; data.comparison.old.saved != "" || data.comparison.current.saved != "untracked in stash\n" {
		t.Fatal("untracked file was not compared against an empty file")
	}
	if status := git("status", "--porcelain"); status != "" {
		t.Fatalf("preview changed the worktree: %q", status)
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		if err := s.Screenshot(filepath.Join(output, "git-stash-preview.png")); err != nil {
			t.Fatal(err)
		}
	}
	click("button:应用此贮藏")
	wait(func() bool { return g.request == nil && g.review == nil && len(g.snapshot.changes) == 2 })
	if strings.TrimSpace(git("rev-parse", "stash@{0}")) != oid {
		t.Fatal("applying the stash removed the entry")
	}
}

func TestGitRemoteRenameAndRemove(t *testing.T) {
	root, git := gitReviewFixture(t)
	git("commit", "--allow-empty", "-m", "base")
	address, backup := t.TempDir(), t.TempDir()
	git("remote", "add", "origin", address)
	git("remote", "add", "backup", backup)
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	git("branch", "--set-upstream-to=origin/main", "main")
	fingerprint := (gitRemoteDetails{fetch: []string{address + "-previous"}}).addressFingerprint()
	if result := runProjectGit(t.Context(), root, gitRemoveRemote, "origin", []string{fingerprint, ""}, nil); result.fail == "" {
		t.Fatal("removal accepted an outdated remote")
	}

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
	wait(func() bool { return g.request == nil && g.remote == "origin" })
	click("button:更多 Git 操作")
	click("menuitem:管理 Git 远程仓库")
	wait(func() bool { return g.remotesDialog != nil && g.remotesDialog.details.name == "origin" })
	d := g.remotesDialog
	click("button:重命名远端…")
	d.newName.SetText("backup")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	click("button:保存名称")
	wait(func() bool { return g.request == nil && d.problem != "" })
	d.newName.SetText("upstream")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	click("button:保存名称")
	wait(func() bool { return g.request == nil && d.read == nil && d.details.name == "upstream" })
	if g.remote != "upstream" || strings.TrimSpace(git("rev-parse", "--abbrev-ref", "@{upstream}")) != "upstream/main" {
		t.Fatal("renaming the remote lost the selected remote or upstream tracking")
	}
	click("button:移除远端…")
	click("button:取消")
	if !strings.Contains(git("remote"), "upstream") {
		t.Fatal("cancelling removed the selected remote")
	}
	click("button:移除远端…")
	click("button:移除远端")
	wait(func() bool { return g.request == nil && d.read == nil && d.details.name == "backup" })
	if d.managing != "" || g.remote != "backup" || !slices.Equal(strings.Fields(git("remote")), []string{"backup"}) ||
		git("for-each-ref", "--format=%(refname)", "refs/remotes/upstream") != "" ||
		strings.Contains(git("config", "--local", "--list"), "branch.main.remote=upstream") {
		t.Fatal("remote removal did not update the stored remote, tracking refs and selected remote")
	}
}

func TestGitInteractiveRebaseEditMessageAndDrop(t *testing.T) {
	root, git := gitReviewFixture(t)
	git("commit", "--allow-empty", "-m", "base")
	base := strings.TrimSpace(git("rev-parse", "HEAD"))
	for _, subject := range []string{"edit", "squash", "remove"} {
		writeGitWorkflowFile(t, root, subject+".txt", subject+"\n")
		git("add", ".")
		git("commit", "-m", subject, "-m", "body of "+subject)
	}
	first := strings.TrimSpace(git("rev-parse", "HEAD~2"))

	m := newIDEEditorApp()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	g := &m.tools.git
	wait := func(ready func() bool) {
		t.Helper()
		if err := s.WaitFor(func(app.Snapshot) bool { return ready() }, 18*time.Second); err != nil {
			t.Fatalf("%v; issue %q; plan %+v", err, g.issue, g.interactive)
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
	wait(func() bool { return g.interactive != nil && len(g.interactive.steps) == 3 })
	click("button:修改提交说明… · edit")
	d := g.interactive
	if d.message.Text() != "edit\n\nbody of edit" {
		t.Fatalf("the full original message was not loaded: %q", d.message.Text())
	}
	message := "A new subject\n\nQuote: ' and $(touch marker)\n" + "# " + string(rune(96)) + "touch marker" + string(rune(96))
	d.message.SetText(message)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	click("button:保存说明")
	click("checkbox:合并到上一条 · squash")
	click("button:丢弃此提交 · remove")
	click("button:保留此提交 · remove")
	if d.steps[2].drop {
		t.Fatal("the discard mark did not clear")
	}
	click("button:丢弃此提交 · remove")
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		if err := s.Screenshot(filepath.Join(output, "git-rebase-edit-drop.png")); err != nil {
			t.Fatal(err)
		}
	}
	click("button:开始变基")
	wait(func() bool { return g.request == nil && (g.interactive == nil || g.interactive.problem != "") })
	if g.interactive != nil {
		t.Fatal(g.interactive.problem)
	}
	if after := strings.TrimSpace(git("show", "-s", "--format=%B", "HEAD")); after != message+"\n\nsquash\n\nbody of squash" {
		t.Fatalf("unexpected amended message %q", after)
	}
	if count := strings.TrimSpace(git("rev-list", "--count", base+"..HEAD")); count != "1" {
		t.Fatalf("expected one commit, got %q", count)
	}
	if got := strings.Fields(git("ls-tree", "--name-only", "HEAD")); !slices.Equal(got, []string{"edit.txt", "squash.txt"}) {
		t.Fatalf("drop or squash produced the wrong tree: %v", got)
	}
	if _, err := os.Stat(filepath.Join(root, "marker")); !os.IsNotExist(err) {
		t.Fatalf("message changed the worktree: %v", err)
	}

	head := strings.TrimSpace(git("rev-parse", "HEAD"))
	result := runProjectGit(t.Context(), root, gitInteractiveRebase, head, []string{"main", head, "pick " + head + "\x00single revised message"}, nil)
	if result.fail != "" || strings.TrimSpace(git("show", "-s", "--format=%s", "HEAD")) != "single revised message" {
		t.Fatalf("rewording a single commit failed: %q", result.fail)
	}
}

func TestGitInteractiveRewordResumesAfterConflict(t *testing.T) {
	root, git := gitReviewFixture(t)
	write := func(value string) { writeGitWorkflowFile(t, root, "note.txt", value+"\n") }
	for _, subject := range []string{"base", "first", "second"} {
		write(subject)
		git("add", "note.txt")
		git("commit", "-m", subject)
	}
	first, second := strings.TrimSpace(git("rev-parse", "HEAD^")), strings.TrimSpace(git("rev-parse", "HEAD"))
	plan := []string{"main", second, "pick " + second + "\x00second revised", "pick " + first}
	result := runProjectGit(t.Context(), root, gitInteractiveRebase, first, plan, nil)
	if result.status.operation != "rebase" || !result.status.hasConflicts() {
		t.Fatalf("expected a rebase conflict, got %q: %q", result.status.operation, result.fail)
	}
	write("resolved second")
	git("add", "note.txt")
	result = runProjectGit(t.Context(), root, gitContinueBranch, "", nil, nil)
	if result.status.operation != "rebase" || !result.status.hasConflicts() {
		t.Fatalf("expected the second conflict, got %q: %q", result.status.operation, result.fail)
	}
	write("resolved first")
	git("add", "note.txt")
	result = runProjectGit(t.Context(), root, gitContinueBranch, "", nil, nil)
	if result.fail != "" || result.status.operation != "" || strings.TrimSpace(git("show", "-s", "--format=%s", "HEAD^")) != "second revised" {
		t.Fatalf("continuing rebase lost the edited message: %q", result.fail)
	}
}

func TestGitLogRefreshKeepsSelectedCommit(t *testing.T) {
	root, git := gitReviewFixture(t)
	git("commit", "--allow-empty", "-m", "older")
	older := strings.TrimSpace(git("rev-parse", "HEAD"))
	git("commit", "--allow-empty", "-m", "newer")
	m := newIDEEditorApp()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	wait := func(ready func() bool) {
		t.Helper()
		if err := s.WaitFor(func(app.Snapshot) bool { return ready() }, 15*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := s.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	wait(func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.hasCommit })
	click("button:提交记录")
	wait(func() bool { return m.tools.gitLogDock != nil && len(m.tools.gitLogDock.commits) == 2 })
	log := m.tools.gitLogDock
	click("button:查看提交 " + older)
	wait(func() bool { return log.revision == older && log.files == nil })
	click("button:刷新提交记录")
	wait(func() bool { return log.log == nil && log.files == nil })
	if log.revision != older {
		t.Fatalf("refresh selected %q; expected %q", log.revision, older)
	}
}
