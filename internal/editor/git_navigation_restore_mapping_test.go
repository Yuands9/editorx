package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestGitLogNavigatesParentsAndChildrenAcrossFilters(t *testing.T) {
	root, git := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "root.txt", "root\n")
	git("add", ".")
	git("commit", "-m", "root")
	base := strings.TrimSpace(git("rev-parse", "HEAD"))
	git("branch", "side")
	writeGitWorkflowFile(t, root, "main.txt", "main\n")
	git("add", ".")
	git("commit", "-m", "left branch")
	left := strings.TrimSpace(git("rev-parse", "HEAD"))
	git("switch", "side")
	writeGitWorkflowFile(t, root, "side.txt", "side\n")
	git("add", ".")
	git("commit", "-m", "right branch")
	right := strings.TrimSpace(git("rev-parse", "HEAD"))
	git("switch", "main")
	git("merge", "--no-ff", "--no-edit", "side")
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
			log := m.tools.gitLogDock
			if log != nil && log.logNavigation != nil {
				t.Fatalf("%v; navigation %+v", err, log.logNavigation)
			}
			t.Fatal(err)
		}
	}
	click := func(label string) { t.Helper(); check(s.ClickLabel(label)); check(s.Frame()) }
	wait(func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.hasCommit })
	click("button:提交记录")
	wait(func() bool { return m.tools.gitLogDock != nil && len(m.tools.gitLogDock.commits) == 4 })
	log := m.tools.gitLogDock
	check(s.RightClickLabel("button:查看提交 " + merge))
	click("menuitem:跳到父提交")
	wait(func() bool { return log.logNavigation != nil && len(log.logNavigation.choices) == 2 })
	click("button:定位提交 " + right)
	wait(func() bool { return log.revision == right && log.files == nil })

	log.logSearch.SetText("right branch")
	click("button:搜索提交")
	wait(func() bool { return log.log == nil && log.files == nil && len(log.commits) == 1 })
	check(s.RightClickLabel("button:查看提交 " + right))
	click("menuitem:跳到父提交")
	wait(func() bool { return log.revision == base && log.files == nil })
	if log.logPinned.hash != base || log.logSearch.Text() != "right branch" || len(log.commits) != 1 {
		t.Fatal("navigating outside the filter lost the original query")
	}
	click("button:跳到子提交")
	wait(func() bool { return log.logNavigation != nil && len(log.logNavigation.choices) == 2 })
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-log-relatives.png")))
	}
	click("button:定位提交 " + left)
	wait(func() bool { return log.revision == left && log.files == nil })
	click("button:跳到子提交")
	wait(func() bool { return log.revision == merge && log.files == nil })
	if log.logPinned.hash != merge {
		t.Fatal("child navigation selected a descendant other than the direct child")
	}
	for _, previous := range []string{left, base, right} {
		click("button:返回上一次提交位置")
		wait(func() bool { return log.revision == previous && log.files == nil })
	}
	if log.logPinned.hash != "" || log.logSearch.Text() != "right branch" || len(log.commits) != 1 {
		t.Fatal("returning through commits outside the filter lost the filtered position")
	}

	m.openGitLogAt(root, "", true)
	check(s.Frame())
	wait(func() bool { return m.tools.git.review != nil && len(m.tools.git.review.commits) == 4 })
	standalone := m.tools.git.review
	check(s.RightClickLabel("button:查看提交 " + merge))
	click("menuitem:跳到父提交")
	wait(func() bool { return standalone.logNavigation != nil && len(standalone.logNavigation.choices) == 2 })
	click("button:定位提交 " + left)
	wait(func() bool { return standalone.revision == left && standalone.files == nil })
	if m.tools.git.review != standalone {
		t.Fatal("the chooser closed the underlying history view")
	}
}

func TestGitRestoreOneHistoricalFileAfterPreview(t *testing.T) {
	root, git := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "note.txt", "historical\n")
	writeGitWorkflowFile(t, root, "archived.txt", "historical archived file\n")
	writeGitWorkflowFile(t, root, "unrelated.txt", "original\n")
	git("add", ".")
	git("commit", "-m", "older")
	older := strings.TrimSpace(git("rev-parse", "HEAD"))
	writeGitWorkflowFile(t, root, "note.txt", "current\n")
	git("rm", "archived.txt")
	git("commit", "-am", "newer")
	head := strings.TrimSpace(git("rev-parse", "HEAD"))
	writeGitWorkflowFile(t, root, "unrelated.txt", "staged\n")
	git("add", "unrelated.txt")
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
		if err := s.WaitFor(func(app.Snapshot) bool { return ready() }, 18*time.Second); err != nil {
			t.Fatalf("%v; issue %q", err, m.tools.git.issue)
		}
	}
	click := func(label string) { t.Helper(); check(s.ClickLabel(label)); check(s.Frame()) }
	text := func(name string) string {
		value, err := os.ReadFile(filepath.Join(root, name))
		check(err)
		return strings.TrimRight(string(value), "\r\n")
	}
	wait(func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.hasCommit })
	click("button:提交记录")
	wait(func() bool { return m.tools.gitLogDock != nil && len(m.tools.gitLogDock.commits) == 2 })
	click("button:查看提交 " + older)
	wait(func() bool { return m.tools.gitLogDock.files == nil && m.tools.gitLogDock.revision == older })
	check(s.RightClickLabel("button:查看提交文件 note.txt"))
	click("menuitem:还原到此历史版本…")
	wait(func() bool { return m.gitRevisionRestore != nil && m.gitRevisionRestore.read == nil })
	d := m.gitRevisionRestore
	if d.preview == nil || d.preview.data.comparison.old.saved != "current\n" ||
		d.preview.data.comparison.current.saved != "historical\n" || text("note.txt") != "current" {
		t.Fatalf("incorrect pre-restore preview: %q", d.problem)
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-restore-historical-file.png")))
	}
	writeGitWorkflowFile(t, root, "note.txt", "changed after preview\n")
	click("button:确认还原")
	wait(func() bool { return m.tools.git.request == nil && d.problem != "" })
	if text("note.txt") != "changed after preview" {
		t.Fatal("the stale preview overwrote the newer disk file")
	}
	click("button:重新预览")
	wait(func() bool { return d.read == nil && d.problem == "" && d.preview != nil })
	click("button:确认还原")
	wait(func() bool { return m.gitRevisionRestore == nil && m.tools.git.request == nil })
	if text("note.txt") != "historical" || git("diff", "--cached", "--binary") != index ||
		strings.TrimSpace(git("rev-parse", "HEAD")) != head || text("unrelated.txt") != "staged" {
		t.Fatal("historical restore changed the wrong file, index, or checkout")
	}
	click("button:查看提交文件 archived.txt")
	wait(func() bool {
		_, err := s.Locate("button:还原到此历史版本…")
		return err == nil && m.tools.git.request == nil
	})
	click("button:还原到此历史版本…")
	wait(func() bool { return m.gitRevisionRestore != nil && m.gitRevisionRestore.read == nil })
	if m.gitRevisionRestore.file.present || !s.HasText("文件当前不存在") {
		t.Fatal("missing worktree file was not identified in the preview")
	}
	click("button:确认还原")
	wait(func() bool { return m.gitRevisionRestore == nil && m.tools.git.request == nil })
	if text("archived.txt") != "historical archived file" || git("diff", "--cached", "--binary") != index {
		t.Fatal("historical restore did not recreate the deleted file without staging it")
	}
}

func TestGitPatchPreviewsAndAppliesMappedDestination(t *testing.T) {
	root, git := gitReviewFixture(t)
	for _, dir := range []string{"original", "target"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
		writeGitWorkflowFile(t, root, dir+"/note.txt", "before\n")
	}
	git("add", ".")
	git("commit", "-m", "base")
	patch := "diff --git a/original/note.txt b/original/note.txt\n--- a/original/note.txt\n+++ b/original/note.txt\n@@ -1 +1 @@\n-before\n+patched\n"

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
	if d.problem != "" || d.data.files[0].path != "original/note.txt" {
		t.Fatalf("initial patch preview is incorrect: %q, %+v", d.problem, d.data.files)
	}
	d.strip.SetText("2")
	d.directory.SetText("../outside")
	check(s.Frame())
	if !s.HasText("目标目录必须是仓库内的相对路径") {
		t.Fatal("an out-of-repository destination was not rejected")
	}
	d.directory.SetText("target")
	check(s.Frame())
	if !s.HasText("路径设置有变化，请重新检查目标文件") {
		t.Fatal("edited mapping did not invalidate the approved preview")
	}
	click("button:重新检查")
	wait(func() bool {
		return d.read == nil && d.problem == "" && len(d.data.files) == 1 && d.data.files[0].path == "target/note.txt"
	})
	if !s.HasText("目标文件 · target/note.txt") || git("diff", "--name-only") != "" {
		t.Fatal("mapping preview showed the wrong destination or changed the worktree")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-patch-path-mapping.png")))
	}
	click("button:应用补丁")
	wait(func() bool { return m.gitPatchImport == nil && m.tools.git.request == nil })
	if result := git("diff", "--name-only"); strings.TrimSpace(result) != "target/note.txt" || git("diff", "--cached", "--name-only") != "" {
		t.Fatalf("application used a different mapping from the preview: %q", result)
	}
}
