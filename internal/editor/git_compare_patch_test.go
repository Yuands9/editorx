package editor

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func TestGitCompareAnyTwoCommitsInLog(t *testing.T) {
	root, git := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "note.txt", "base\n")
	writeGitWorkflowFile(t, root, "old.txt", "same content\n")
	git("add", ".")
	git("commit", "-m", "base")
	git("branch", "right")
	writeGitWorkflowFile(t, root, "note.txt", "left version\n")
	git("commit", "-am", "left")
	left := strings.TrimSpace(git("rev-parse", "HEAD"))
	git("switch", "right")
	writeGitWorkflowFile(t, root, "note.txt", "right version\n")
	git("mv", "old.txt", "new.txt")
	git("commit", "-am", "right")
	right := strings.TrimSpace(git("rev-parse", "HEAD"))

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
	click := func(label string) { t.Helper(); check(s.ClickLabel(label)); check(s.Frame()) }
	wait(func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.hasCommit })
	click("button:提交记录")
	wait(func() bool { return m.tools.gitLogDock != nil && m.tools.gitLogDock.log == nil })
	log := m.tools.gitLogDock
	log.logQuery.reference = "all"
	log.loadLog(false)
	check(s.Frame())
	wait(func() bool { return len(log.commits) == 3 && log.files == nil })
	click("button:查看提交 " + left)
	modifier := gfx.KeyControlLeft
	if keymap.Primary == gfx.ModifierMeta {
		modifier = gfx.KeyMetaLeft
	}
	check(s.Driver().KeyDown(modifier, ""))
	click("button:查看提交 " + right)
	check(s.Driver().KeyUp(modifier, ""))
	if log.logAnchor.hash != left || log.revision != right {
		t.Fatalf("modifier click did not select a pair: %s → %s", log.logAnchor.hash, log.revision)
	}
	click("button:比对所选提交")
	g := &m.tools.git
	wait(func() bool { return g.review != nil && g.review.branch != nil && g.review.data != nil })
	review := g.review
	if review.parent != left || review.revision != right || len(review.branch.changes) != 2 {
		t.Fatalf("incorrect comparison %+v", review.branch)
	}
	click("button:已修改 · note.txt")
	wait(func() bool { return review.data != nil && review.data.path == "note.txt" })
	if data := review.data; data.comparison.old.saved != "left version\n" || data.comparison.current.saved != "right version\n" {
		t.Fatal("comparison did not diff the two selected trees")
	}
	click("button:交换比对方向")
	wait(func() bool { return review.data != nil && review.parent == right })
	if review.data.path != "note.txt" || review.data.comparison.old.saved != "right version\n" {
		t.Fatal("swapping comparison lost the selected file or direction")
	}
	click("button:已重命名 · new.txt → old.txt")
	wait(func() bool { return review.data != nil && review.data.path == "old.txt" })
	if review.data.comparison.old.saved != "same content\n" || review.data.comparison.current.saved != "same content\n" {
		t.Fatal("the rename compared the wrong paths")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-two-commits.png")))
	}
	destination := filepath.Join(t.TempDir(), "comparison.patch")
	check(s.Driver().QueueSaveFile(destination, nil))
	click("button:导出比对补丁…")
	wait(func() bool { return m.gitPatchExport == nil })
	patch, err := os.ReadFile(destination)
	check(err)
	if !bytes.Contains(patch, []byte("+left version")) || !bytes.Contains(patch, []byte("rename from new.txt")) {
		t.Fatalf("comparison export lost the swapped direction: %s", patch)
	}
	click("button:关闭")
	if log.logAnchor.hash != left || log.revision != right || m.tools.gitLogDock != log {
		t.Fatal("closing the comparison lost the log selection")
	}
	commitDestination := filepath.Join(t.TempDir(), "commit.patch")
	check(s.Driver().QueueSaveFile(commitDestination, nil))
	check(s.RightClickLabel("button:查看提交 " + right))
	click("menuitem:导出此提交的补丁…")
	wait(func() bool { return m.gitPatchExport == nil })
	commitPatch, err := os.ReadFile(commitDestination)
	check(err)
	if !bytes.Contains(commitPatch, []byte("+right version")) || bytes.Contains(commitPatch, []byte("left version")) {
		t.Fatalf("commit export did not use the selected commit and its parent: %s", commitPatch)
	}
	click("button:清除比对起点")
	check(s.RightClickLabel("button:查看提交 " + left))
	click("menuitem:设为比对起点")
	check(s.RightClickLabel("button:查看提交 " + right))
	click("menuitem:与比对起点比对")
	wait(func() bool { return g.review != nil && g.review.parent == left && g.review.revision == right })
}

func TestGitPatchRoundTripThroughSidebar(t *testing.T) {
	root, git := gitReviewFixture(t)
	for name, value := range map[string]string{"note.txt": "base\n", "old name.txt": "same content\n", "unrelated.txt": "unrelated\n"} {
		writeGitWorkflowFile(t, root, name, value)
	}
	git("add", ".")
	git("commit", "-m", "base")
	target := t.TempDir()
	git("clone", "--", root, target)
	writeGitWorkflowFile(t, root, "note.txt", "staged content\n")
	git("add", "note.txt")
	writeGitWorkflowFile(t, root, "note.txt", "disk content\n")
	git("mv", "old name.txt", "新名称.txt")
	binary := []byte{0, 1, 2, 255}
	if err := os.WriteFile(filepath.Join(root, "binary.dat"), binary, 0600); err != nil {
		t.Fatal(err)
	}
	before := git("diff", "--cached", "--binary")

	exe, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		t.Fatal(err)
	}
	selected, err := createGitPatch(t.Context(), exe, gitPatchSource{root: root, paths: []string{"note.txt"}})
	if err != nil || !strings.Contains(selected, "+disk content") || strings.Contains(selected, "binary.dat") {
		t.Fatalf("selected export: %v, %q", err, selected)
	}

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
	wait(func() bool { return m.tools.git.request == nil && len(m.tools.git.snapshot.changes) >= 3 })
	destination := filepath.Join(t.TempDir(), "workspace changes.patch")
	check(s.Driver().QueueSaveFile(destination, nil))
	click("button:更多 Git 操作")
	click("menuitem:导出工作区补丁…")
	wait(func() bool { return m.gitPatchExport == nil && len(m.gitOperations.items) != 0 })
	patch, err := os.ReadFile(destination)
	check(err)
	if !bytes.Contains(patch, []byte("GIT binary patch")) || !bytes.Contains(patch, []byte("rename from old name.txt")) || git("diff", "--cached", "--binary") != before {
		t.Fatal("export lost binary or rename data, or changed the real index")
	}

	other := newIDEEditorApp()
	other.addProjects(target)
	other.openProjectGit(target)
	s = openTestSession(t, other)
	writeGitWorkflowFile(t, target, "unrelated.txt", "already staged\n")
	_, err = runGitCommand(t.Context(), exe, target, "add", "unrelated.txt")
	check(err)
	wait(func() bool { return other.tools.git.request == nil && other.tools.git.snapshot.hasCommit })
	check(s.Driver().QueueOpenFiles([]string{destination}, nil))
	click("button:更多 Git 操作")
	click("menuitem:导入补丁…")
	wait(func() bool { return other.gitPatchImport != nil && other.gitPatchImport.read == nil })
	d := other.gitPatchImport
	if d.problem != "" || len(d.data.files) != 3 {
		t.Fatalf("patch preview error %q, files %+v", d.problem, d.data.files)
	}
	click("button:查看补丁文件 · 新名称.txt")
	if !strings.Contains(d.content.Text(), "rename from old name.txt") || strings.Contains(d.content.Text(), "GIT binary patch") {
		t.Fatalf("wrong file preview %q", d.content.Text())
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-patch-import.png")))
	}
	writeGitWorkflowFile(t, target, "note.txt", "incompatible\n")
	click("button:应用补丁")
	wait(func() bool { return other.tools.git.request == nil && !d.applying && d.problem != "" })
	if _, err := os.Stat(filepath.Join(target, "binary.dat")); !os.IsNotExist(err) {
		t.Fatalf("failed apply wrote a partial result: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "old name.txt")); err != nil {
		t.Fatal("failed apply removed the old path", err)
	}
	writeGitWorkflowFile(t, target, "note.txt", "base\n")
	click("button:重新检查")
	wait(func() bool { return d.read == nil && d.problem == "" })
	click("button:应用补丁")
	wait(func() bool { return other.tools.git.request == nil && other.gitPatchImport == nil })
	installed, err := os.ReadFile(filepath.Join(target, "binary.dat"))
	check(err)
	if !slices.Equal(installed, binary) {
		t.Fatalf("binary differs: %v", installed)
	}
	note, err := os.ReadFile(filepath.Join(target, "note.txt"))
	check(err)
	if strings.ReplaceAll(string(note), "\r\n", "\n") != "disk content\n" {
		t.Fatalf("incorrect applied text %q", note)
	}
	cached, err := runGitCommand(t.Context(), exe, target, "diff", "--cached", "--name-only")
	check(err)
	if strings.TrimSpace(cached) != "unrelated.txt" {
		t.Fatalf("applying a patch changed the index: %q", cached)
	}
}

func TestGitPatchHandlesUnbornBranchAndFirstCommit(t *testing.T) {
	root, git := gitReviewFixture(t)
	exe, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		t.Fatal(err)
	}
	writeGitWorkflowFile(t, root, "first.txt", "first file\n")
	working, err := createGitPatch(t.Context(), exe, gitPatchSource{root: root})
	if err != nil || !strings.Contains(working, "+first file") {
		t.Fatalf("unborn branch patch: %v, %q", err, working)
	}
	git("add", ".")
	git("commit", "-m", "first")
	history, err := createGitPatch(t.Context(), exe, gitPatchSource{root: root, revision: "HEAD"})
	if err != nil || history != working {
		t.Fatalf("root commit patch: %v, %q", err, history)
	}
}
