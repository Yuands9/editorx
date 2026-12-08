package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestGitLogComparesCommitWithWorkingTree(t *testing.T) {
	root, git := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "note.txt", "older\n")
	writeGitWorkflowFile(t, root, "removed.txt", "will be removed\n")
	git("add", ".")
	git("commit", "-m", "older")
	older := strings.TrimSpace(git("rev-parse", "HEAD"))
	writeGitWorkflowFile(t, root, "committed.txt", "new since the selected commit\n")
	git("add", ".")
	git("commit", "-m", "newer")
	head := strings.TrimSpace(git("rev-parse", "HEAD"))
	writeGitWorkflowFile(t, root, "note.txt", "staged\n")
	git("add", "note.txt")
	writeGitWorkflowFile(t, root, "note.txt", "on disk\n")
	writeGitWorkflowFile(t, root, "新文件.txt", "untracked\n")
	if err := os.Remove(filepath.Join(root, "removed.txt")); err != nil {
		t.Fatal(err)
	}
	index := git("diff", "--cached", "--binary")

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
		check(s.WaitFor(func(app.Snapshot) bool { return ready() }, 18*time.Second))
	}
	click := func(label string) { t.Helper(); check(s.ClickLabel(label)); check(s.Frame()) }
	g := &m.tools.git
	wait(func() bool { return g.request == nil && g.snapshot.hasCommit })
	click("button:提交记录")
	wait(func() bool { return m.tools.gitLogDock != nil && len(m.tools.gitLogDock.commits) == 2 })
	log := m.tools.gitLogDock
	check(s.RightClickLabel("button:查看提交 " + older))
	click("menuitem:与工作区比对")
	wait(func() bool { return g.review != nil && g.review.branch != nil && g.review.data != nil })
	review := g.review
	if review.parent != older || len(review.branch.changes) != 4 || !s.HasText("当前工作区（磁盘）") {
		t.Fatalf("unexpected baseline or files: %+v", review.branch)
	}
	click("button:已修改 · note.txt")
	wait(func() bool { return review.data != nil && review.data.path == "note.txt" })
	if diff := review.data.comparison; diff.old.saved != "older\n" || diff.current.saved != "on disk\n" {
		t.Fatalf("expected the selected commit and disk, got %q and %q", diff.old.saved, diff.current.saved)
	}
	click("button:已删除 · removed.txt")
	wait(func() bool { return review.data != nil && review.data.path == "removed.txt" })
	if diff := review.data.comparison; diff.old.saved != "will be removed\n" || diff.current.saved != "" {
		t.Fatal("the removed file did not compare against an empty working version")
	}
	click("button:已添加 · 新文件.txt")
	wait(func() bool { return review.data != nil && review.data.path == "新文件.txt" })
	writeGitWorkflowFile(t, root, "新文件.txt", "changed since the comparison opened\n")
	writeGitWorkflowFile(t, root, "another.txt", "new while comparing\n")
	click("button:刷新工作区比对")
	wait(func() bool { return review.branch != nil && len(review.branch.changes) == 5 && review.data != nil })
	if review.data.path != "新文件.txt" || review.data.comparison.current.saved != "changed since the comparison opened\n" {
		t.Fatal("refreshing the working comparison lost the selected file or left its diff stale")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-commit-versus-working.png")))
	}
	click("button:关闭")
	if log.revision != head || strings.TrimSpace(git("rev-parse", "HEAD")) != head || git("diff", "--cached", "--binary") != index {
		t.Fatal("a read-only comparison changed the log selection, checkout, or index")
	}
	click("button:查看提交 " + older)
	click("button:与工作区比对")
	wait(func() bool { return g.review != nil && g.review.parent == older })
}

func TestGitClipboardPatchPreviewsFrozenTextBeforeApply(t *testing.T) {
	root, git := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "note.txt", "base\n")
	writeGitWorkflowFile(t, root, "other.txt", "other\n")
	git("add", ".")
	git("commit", "-m", "base")
	writeGitWorkflowFile(t, root, "other.txt", "already staged\n")
	git("add", "other.txt")
	staged := git("diff", "--cached", "--binary")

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
		check(s.WaitFor(func(app.Snapshot) bool { return ready() }, 18*time.Second))
	}
	click := func(label string) { t.Helper(); check(s.ClickLabel(label)); check(s.Frame()) }
	importClipboard := func(text string) {
		t.Helper()
		s.Driver().SetClipboard(text)
		click("button:更多 Git 操作")
		click("menuitem:从剪贴板导入补丁")
	}
	g := &m.tools.git
	wait(func() bool { return g.request == nil && g.snapshot.hasCommit })
	importClipboard("")
	if m.gitPatchImport != nil || len(m.gitOperations.items) == 0 || m.gitOperations.items[len(m.gitOperations.items)-1].problem != "剪贴板中没有补丁文本" {
		t.Fatal("empty clipboard did not report a missing patch")
	}
	importClipboard("普通文字")
	wait(func() bool { return m.gitPatchImport != nil && m.gitPatchImport.read == nil })
	if d := m.gitPatchImport; d.problem == "" || len(d.data.files) != 0 {
		t.Fatal("arbitrary clipboard text was accepted as a Git patch")
	}
	click("button:取消")

	patch := "diff --git a/note.txt b/note.txt\n--- a/note.txt\n+++ b/note.txt\n@@ -1 +1 @@\n-base\n+from clipboard\n"
	patch += "diff --git a/new.txt b/new.txt\nnew file mode 100644\n--- /dev/null\n+++ b/new.txt\n@@ -0,0 +1 @@\n+added from clipboard\n"
	importClipboard(strings.ReplaceAll(strings.TrimSuffix(patch, "\n"), "\n", "\r\n"))
	wait(func() bool { return m.gitPatchImport != nil && m.gitPatchImport.read == nil })
	d := m.gitPatchImport
	if d.problem != "" || len(d.data.files) != 2 || !s.HasText("可以应用到工作区") || s.HasText("Git · 检查补丁失败") {
		t.Fatalf("valid Windows clipboard patch did not preview: %q, %+v", d.problem, d.data.files)
	}
	click("button:查看补丁文件 · new.txt")
	if !strings.Contains(d.content.Text(), "+added from clipboard") {
		t.Fatal("selecting the added file did not show its diff")
	}
	if _, err := os.Stat(filepath.Join(root, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("opening the preview wrote a file: %v", err)
	}
	s.Driver().SetClipboard(strings.ReplaceAll(patch, "clipboard", "different content"))
	click("button:重新检查")
	wait(func() bool { return d.read == nil && d.problem == "" })
	if d.data.text != patch || d.data.files[d.selected].path != "new.txt" {
		t.Fatal("rechecking changed the captured patch or selected file")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-clipboard-patch.png")))
	}
	click("button:应用补丁")
	wait(func() bool { return m.gitPatchImport == nil && g.request == nil })
	for name, want := range map[string]string{"note.txt": "from clipboard", "new.txt": "added from clipboard"} {
		content, err := os.ReadFile(filepath.Join(root, name))
		check(err)
		if strings.TrimRight(string(content), "\r\n") != want {
			t.Fatalf("%s = %q", name, content)
		}
	}
	if git("diff", "--cached", "--binary") != staged {
		t.Fatal("applying from the clipboard changed the staging area")
	}
}
