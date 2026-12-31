package editor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestGitPullConflictDialogResolvesFilesAndContinues(t *testing.T) {
	upstream, upstreamGit := gitReviewFixture(t)
	const note, deleted, binary = "有 空格.txt", "removed.txt", "binary.dat"
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(root, name, content string) {
		t.Helper()
		check(os.WriteFile(filepath.Join(root, name), []byte(content+"\n"), 0600))
	}
	write(upstream, note, "base")
	write(upstream, deleted, "base")
	write(upstream, binary, "base\x00")
	upstreamGit("add", ".")
	upstreamGit("commit", "-m", "base")

	parent := t.TempDir()
	root := filepath.Join(parent, "worktree")
	executable, err := exec.LookPath(toolName("git.exe"))
	check(err)
	run := func(directory string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		output, err := runGitCommand(ctx, executable, directory, args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(output)
	}
	run(parent, "clone", "--", upstream, root)
	run(root, "config", "user.name", "EditorX Fixture")
	run(root, "config", "user.email", "fixture@example.invalid")
	run(root, "config", "pull.ff", "true")
	run(root, "config", "pull.rebase", "true")
	write(root, note, "current")
	write(root, deleted, "current change")
	write(root, binary, "current\x00")
	run(root, "commit", "-am", "local changes")
	localHead := run(root, "rev-parse", "HEAD")
	write(upstream, note, "incoming")
	write(upstream, binary, "incoming\x00")
	upstreamGit("rm", "--", deleted)
	upstreamGit("commit", "-am", "incoming changes")
	upstreamHead := strings.TrimSpace(upstreamGit("rev-parse", "HEAD"))
	run(root, "fetch")

	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.load(filepath.Join(root, note))
	m.openProjectGit(root)
	session := openTestSession(t, m)
	git := &m.tools.git
	wait := func(ready func() bool) {
		t.Helper()
		if err := session.WaitFor(func(app.Snapshot) bool { return ready() }, 20*time.Second); err != nil {
			t.Fatalf("%v (action=%s, issue=%q, operation=%q, changes=%+v)", err, git.requestAction, git.issue, git.snapshot.operation, git.snapshot.changes)
		}
	}
	click := func(label string) {
		t.Helper()
		check(session.ClickLabel("button:" + label))
	}
	wait(func() bool {
		workspace := &m.workspaceToolbar.git
		repo := workspace.repository(workspace.root)
		return git.request == nil && repo.ahead == 1 && repo.behind == 1 && repo.aheadBehind == "<>"
	})
	if !session.HasText("↑1") || !session.HasText("↓1") {
		t.Fatal("the top branch widget did not show both sync counts")
	}
	check(session.Keys(testPrimaryKeys("Ctrl+T")))
	wait(func() bool { return git.request == nil && git.conflicts.open && git.snapshot.operation == "merge" })
	if !session.HasText("Git · 拉取失败") || !session.HasText("还有 3 个冲突文件") {
		t.Fatal("pull should show a failure notice and all conflicting files")
	}
	if run(root, "rev-parse", "HEAD") != localHead || run(root, "rev-parse", "MERGE_HEAD") != upstreamHead {
		t.Fatal("the fetched commit should be pending merge")
	}
	click("中止 Git 操作")
	if !session.HasText("中止将还原到操作开始前的状态。") {
		t.Fatal("the conflict dialog did not ask before aborting")
	}
	click("返回冲突文件")
	if git.request != nil || !git.conflicts.open || git.snapshot.operation != "merge" {
		t.Fatal("cancelling abort changed the in-progress merge")
	}
	check(session.DoubleClickLabel("button:" + note))
	wait(func() bool {
		merge := git.mergeEditor
		return git.conflict == m.active && git.conflict != nil && merge != nil && merge.panes[0] != nil && merge.panes[1] != nil
	})
	if git.mergeEditor.panes[0].text.String() != "current\n" || git.mergeEditor.panes[1].text.String() != "incoming\n" ||
		!session.HasText("合并结果") || !session.HasText("下一个冲突文件") {
		t.Fatal("merge editor should present the two index stages around the editable result")
	}
	click("查看共同基线")
	wait(func() bool { return git.mergeEditor.basePane != nil })
	if base := git.mergeEditor.basePane.text.String(); base != run(root, "show", ":1:"+note)+"\n" {
		t.Fatalf("wrong conflict base: %q", base)
	}
	click("返回当前版本")
	click("采用传入分支")
	click("保存并标记已解决")
	wait(func() bool {
		return git.request == nil && git.conflicts.open && session.HasText("还有 2 个冲突文件")
	})
	if run(root, "show", ":"+note) != "incoming" {
		t.Fatal("the text resolution was not staged")
	}
	click(deleted)
	click("采用传入侧并删除文件")
	wait(func() bool {
		return git.request == nil && git.conflicts.open && session.HasText("还有 1 个冲突文件")
	})
	if _, err := os.Stat(filepath.Join(root, deleted)); !os.IsNotExist(err) {
		t.Fatalf("incoming deletion was not applied: %v", err)
	}
	click(binary)
	click("采用整个当前版本")
	wait(func() bool { return git.request == nil && git.conflicts.open && !git.snapshot.hasConflicts() })
	if value := run(root, "show", ":"+binary); value != "current\x00" {
		t.Fatalf("the selected binary version was not staged: %q", value)
	}
	click("继续合并")
	wait(func() bool { return git.request == nil && !git.conflicts.open && git.snapshot.operation == "" })
	if !session.HasText("Git · 继续 Git 操作已完成") || run(root, "show", "-s", "--format=%P", "HEAD") != localHead+" "+upstreamHead {
		t.Fatal("continue should finish the merge and show a success notice")
	}
}
