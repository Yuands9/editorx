package editor

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestGitSkipConflictedCommitFromDialog(t *testing.T) {
	root, git := gitReviewFixture(t)
	write := func(name, contents string) { writeGitWorkflowFile(t, root, name, contents) }
	write("conflict.txt", "base\n")
	git("add", ".")
	git("commit", "-m", "base")
	git("switch", "-c", "incoming")
	write("conflict.txt", "incoming\n")
	git("commit", "-am", "conflicting commit")
	first := strings.TrimSpace(git("rev-parse", "HEAD"))
	write("kept.txt", "keep this commit\n")
	git("add", "kept.txt")
	git("commit", "-m", "independent successor")
	second := strings.TrimSpace(git("rev-parse", "HEAD"))
	git("switch", "main")
	write("conflict.txt", "local\n")
	git("commit", "-am", "local version")
	exe, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runGitCommand(t.Context(), exe, root, "cherry-pick", first, second); err == nil {
		t.Fatal("fixture did not stop at the first commit")
	}
	if result := runProjectGit(t.Context(), root, gitSkipBranch, second, nil, nil); result.fail == "" {
		t.Fatal("a stale skip skipped a different commit")
	}

	m := newIDEEditorApp()
	m.openProjectGit(root)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wait := func(fn func() bool) {
		t.Helper()
		check(s.WaitFor(func(app.Snapshot) bool { return fn() }, 12*time.Second))
	}
	gitUI := &m.tools.git
	wait(func() bool { return gitUI.request == nil && gitUI.snapshot.operationHead == first })
	check(s.ClickLabel("button:冲突文件"))
	check(s.ClickLabel("button:跳过当前提交"))
	check(s.Frame())
	if !s.HasText("将丢弃当前提交在这次操作中的修改，并继续处理后续提交。") {
		t.Fatal("skip did not display the confirmation")
	}
	check(s.ClickLabel("button:跳过当前提交"))
	wait(func() bool { return gitUI.request == nil && gitUI.snapshot.operation == "" && !gitUI.conflicts.open })
	if strings.TrimSpace(git("show", "HEAD:conflict.txt")) != "local" ||
		strings.TrimSpace(git("show", "HEAD:kept.txt")) != "keep this commit" {
		t.Fatal("skip did not keep the local resolution and apply the next commit")
	}
	head := git("rev-parse", "HEAD")
	if _, err := runGitCommand(t.Context(), exe, root, "cherry-pick", first); err == nil {
		t.Fatal("abort fixture did not conflict")
	}
	m.startGit(gitRefresh, "", nil)
	wait(func() bool { return gitUI.request == nil && gitUI.snapshot.operationHead == first })
	check(s.ClickLabel("button:冲突文件"))
	check(s.ClickLabel("button:中止 Git 操作"))
	check(s.ClickLabel("button:中止 Git 操作"))
	wait(func() bool { return gitUI.request == nil && gitUI.snapshot.operation == "" && !gitUI.conflicts.open })
	if git("rev-parse", "HEAD") != head || strings.TrimSpace(git("status", "--porcelain")) != "" {
		t.Fatal("aborting changed the starting commit or left pending changes")
	}
}

func TestGitRestoreWorktreeFromInlineReview(t *testing.T) {
	root, git := gitReviewFixture(t)
	const name = "mixed.txt"
	path := filepath.Join(root, name)
	write := func(contents string) { writeGitWorkflowFile(t, root, name, contents) }
	write("original\n")
	git("add", ".")
	git("commit", "-m", "base")
	write("staged\n")
	git("add", name)
	write("disk-only\n")
	writeGitWorkflowFile(t, root, "untracked.txt", "leave me\n")

	m := newIDEEditorApp()
	m.openProjectGit(root)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wait := func(fn func() bool) {
		t.Helper()
		if err := s.WaitFor(func(app.Snapshot) bool { return fn() }, 12*time.Second); err != nil {
			t.Fatalf("%v, issue %q, restore %#v", err, m.tools.git.issue, m.tools.git.restore)
		}
	}
	gitUI := &m.tools.git
	wait(func() bool { return gitUI.request == nil && len(gitUI.snapshot.changes) == 2 })
	openPreview := func() {
		i := slices.IndexFunc(m.gitCommitRows(), func(row gitChangeRow) bool {
			return row.node.action == gitStage && row.node.change.path == name
		})
		if i < 0 {
			t.Fatal("the unstaged file was not listed")
		}
		check(s.ClickLabel("id:" + s.Snapshot().Tree.Text(gitUI.tree.RowID(i))))
		wait(func() bool { return gitUI.review != nil && gitUI.review.data != nil })
	}
	openRestore := func() {
		t.Helper()
		check(s.ClickLabel("button:还原未暂存改动…"))
		wait(func() bool { return gitUI.restore != nil && gitUI.restore.fingerprint != "" })
	}
	readDisk := func() string {
		t.Helper()
		data, err := os.ReadFile(path)
		check(err)
		return strings.TrimSpace(string(data))
	}
	openPreview()
	openRestore()
	check(s.ClickLabel("button:取消"))
	if readDisk() != "disk-only" {
		t.Fatal("cancelling restored the file")
	}
	openRestore()
	write("external edit\n")
	check(s.ClickLabel("button:还原未暂存改动"))
	wait(func() bool { return gitUI.request == nil && gitUI.restore != nil && gitUI.restore.problem != "" })
	if readDisk() != "external edit" {
		t.Fatal("restore overwrote an edit made while the confirmation was open")
	}
	check(s.ClickLabel("button:取消"))
	wait(func() bool {
		preview := gitUI.review
		return preview != nil && preview.read == nil && preview.data != nil &&
			strings.TrimSpace(preview.data.comparison.current.saved) == "external edit"
	})
	if _, err := s.Locate("button:Close toast"); err == nil {
		check(s.ClickLabel("button:Close toast"))
	}
	openRestore()
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-restore-unstaged.png")))
	}
	check(s.ClickLabel("button:还原未暂存改动"))
	wait(func() bool { return gitUI.request == nil && gitUI.restore == nil })
	if got := readDisk(); got != "staged" || strings.TrimSpace(git("show", ":"+name)) != "staged" {
		t.Fatalf("restore did not preserve the staged version: disk %q", got)
	}
	if data, err := os.ReadFile(filepath.Join(root, "untracked.txt")); err != nil || string(data) != "leave me\n" {
		t.Fatalf("restore affected an unrelated untracked file: %q, %v", data, err)
	}
}
