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

func TestGitLogMergeParentAndBackRestoresPreview(t *testing.T) {
	root, git := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "shared.txt", "base\n")
	git("add", ".")
	git("commit", "-m", "base")
	git("branch", "side")
	writeGitWorkflowFile(t, root, "shared.txt", "left\n")
	writeGitWorkflowFile(t, root, "left.txt", "left only\n")
	git("add", ".")
	git("commit", "-m", "left parent")
	left := strings.TrimSpace(git("rev-parse", "HEAD"))
	git("switch", "side")
	writeGitWorkflowFile(t, root, "shared.txt", "right\n")
	writeGitWorkflowFile(t, root, "right.txt", "right only\n")
	git("add", ".")
	git("commit", "-m", "right parent")
	right := strings.TrimSpace(git("rev-parse", "HEAD"))
	git("switch", "main")
	git("merge", "-s", "ours", "--no-commit", "--no-ff", "side")
	writeGitWorkflowFile(t, root, "shared.txt", "merged\n")
	writeGitWorkflowFile(t, root, "right.txt", "right only\n")
	git("add", ".")
	git("commit", "-m", "merge")
	merge := strings.TrimSpace(git("rev-parse", "HEAD"))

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
		if err := s.WaitFor(func(app.Snapshot) bool { return ready() }, 18*time.Second); err != nil {
			t.Fatalf("%v; log %+v", err, m.tools.gitLogDock)
		}
	}
	click := func(label string) { t.Helper(); check(s.ClickLabel(label)); check(s.Frame()) }
	g := &m.tools.git
	wait(func() bool { return g.request == nil && g.snapshot.hasCommit })
	click("button:提交记录")
	wait(func() bool { return m.tools.gitLogDock != nil && m.tools.gitLogDock.parent == left })
	log := m.tools.gitLogDock
	click("button:查看提交文件 shared.txt")
	wait(func() bool { return g.review != nil && g.review.data != nil })
	if g.review.data.comparison.old.saved != "left\n" {
		t.Fatal("the default was not the first parent")
	}
	click("combobox:选择比对父提交")
	click("option:父提交 2 · " + right[:8])
	wait(func() bool {
		return log.parent == right && g.review != nil && g.review.parent == right && g.review.data != nil
	})
	if g.review.data.path != "shared.txt" || g.review.data.comparison.old.saved != "right\n" ||
		g.review.data.comparison.current.saved != "merged\n" ||
		!slices.ContainsFunc(log.changes, func(change gitChange) bool { return change.path == "left.txt" }) ||
		slices.ContainsFunc(log.changes, func(change gitChange) bool { return change.path == "right.txt" }) {
		t.Fatal("changing parent did not update both the list and active diff")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-merge-parent-preview.png")))
	}
	check(s.RightClickLabel("button:查看提交 " + merge))
	click("menuitem:跳到父提交")
	wait(func() bool { return log.logNavigation != nil && len(log.logNavigation.choices) == 2 })
	click("button:定位提交 " + left)
	wait(func() bool { return log.revision == left && log.files == nil })
	if g.review != nil {
		t.Fatal("the old merge diff remained open after navigating to its parent")
	}
	click("button:返回上一次提交位置")
	wait(func() bool {
		return log.revision == merge && log.parent == right && g.review != nil && g.review.data != nil
	})
	if g.review.data.path != "shared.txt" || g.review.data.comparison.old.saved != "right\n" || len(log.logBack) != 0 {
		t.Fatal("back did not restore the commit, parent, and file")
	}
}

func TestGitPatchAppliesOnlyReviewedFilesAfterMapping(t *testing.T) {
	root, git := gitReviewFixture(t)
	if err := os.Mkdir(filepath.Join(root, "mapped"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"note [1].txt": "before\n", "note 1.txt": "before\n", "blocked.txt": "diverged\n", "old.txt": "rename me\n",
	} {
		writeGitWorkflowFile(t, root, "mapped/"+name, text)
	}
	git("add", ".")
	git("commit", "-m", "base")
	patch := "diff --git a/incoming/note [1].txt b/incoming/note [1].txt\n--- a/incoming/note [1].txt\n+++ b/incoming/note [1].txt\n@@ -1 +1 @@\n-before\n+chosen\n" +
		"diff --git a/incoming/note 1.txt b/incoming/note 1.txt\n--- a/incoming/note 1.txt\n+++ b/incoming/note 1.txt\n@@ -1 +1 @@\n-before\n+should not apply\n" +
		"diff --git a/incoming/blocked.txt b/incoming/blocked.txt\n--- a/incoming/blocked.txt\n+++ b/incoming/blocked.txt\n@@ -1 +1 @@\n-not on disk\n+blocked\n" +
		"diff --git a/incoming/old.txt b/incoming/new.txt\nsimilarity index 100%\nrename from incoming/old.txt\nrename to incoming/new.txt\n"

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
		if err := s.WaitFor(func(app.Snapshot) bool { return ready() }, 18*time.Second); err != nil {
			t.Fatalf("%v; patch %+v", err, m.gitPatchImport)
		}
	}
	click := func(label string) { t.Helper(); check(s.ClickLabel(label)); check(s.Frame()) }
	wait(func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.hasCommit })
	s.Driver().SetClipboard(patch)
	click("button:更多 Git 操作")
	click("menuitem:从剪贴板导入补丁")
	wait(func() bool { return m.gitPatchImport != nil && m.gitPatchImport.read == nil })
	d := m.gitPatchImport
	d.strip.SetText("2")
	d.directory.SetText("mapped")
	check(s.Frame())
	click("button:重新检查")
	wait(func() bool { return d.read == nil && len(d.data.files) == 4 && d.problem != "" })

	click("button:取消全选补丁文件")
	if !s.HasText("请勾选至少一个补丁文件") {
		t.Fatal("the dialog did not show the empty selection")
	}
	click("checkbox:应用补丁到 · mapped/note [1].txt")
	click("checkbox:应用补丁到 · mapped/new.txt")
	if !s.HasText("已更改勾选，请重新检查所选文件") {
		t.Fatal("the file selection did not invalidate the previous check")
	}
	click("button:应用所选文件")
	if m.tools.git.request != nil || git("diff", "--name-only") != "" {
		t.Fatal("an unchecked selection was applied")
	}
	click("button:重新检查")
	wait(func() bool { return d.read == nil && d.problem == "" && len(d.data.selected) == 2 })
	if !slices.Equal(d.data.selected, []string{"mapped/note [1].txt", "mapped/new.txt"}) {
		t.Fatalf("wrong selection was approved: %v", d.data.selected)
	}
	click("button:查看补丁文件 · mapped/note [1].txt")
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-patch-selected-files.png")))
	}
	click("button:应用所选文件")
	wait(func() bool { return m.gitPatchImport == nil && m.tools.git.request == nil })
	for name, want := range map[string]string{
		"note [1].txt": "chosen", "note 1.txt": "before", "blocked.txt": "diverged", "new.txt": "rename me",
	} {
		text, err := os.ReadFile(filepath.Join(root, "mapped", name))
		check(err)
		if strings.TrimRight(string(text), "\r\n") != want {
			t.Fatalf("%s = %q", name, text)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "mapped", "old.txt")); !os.IsNotExist(err) {
		t.Fatalf("selected rename did not remove its old path: %v", err)
	}
	if git("diff", "--cached", "--name-only") != "" {
		t.Fatal("applying the selection modified the staging area")
	}
}
