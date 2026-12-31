package editor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestGitPullWithStashFromBlockedDialog(t *testing.T) {
	upstream, upstreamGit, root, run := gitPullRecoveryFixture(t)
	write := func(dir, name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	separator := strings.Repeat("unchanged line\n", 12)
	write(root, "merge.txt", "local\n"+separator+"base\n")
	write(root, "index.txt", "staged\n")
	write(root, "draft.txt", "untracked\n")
	run(root, "add", "index.txt")
	write(upstream, "merge.txt", "base\n"+separator+"incoming\n")
	upstreamGit("commit", "-am", "upstream update")

	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	session := openTestSession(t, m)
	git := &m.tools.git
	wait := func(ready func() bool) {
		t.Helper()
		if err := session.WaitFor(func(app.Snapshot) bool { return ready() }, 25*time.Second); err != nil {
			t.Fatalf("%v (Git %q, issue %q)", err, git.requestAction, git.issue)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := session.ClickLabel("button:" + label); err != nil {
			t.Fatal(err)
		}
	}
	wait(func() bool { return git.request == nil && git.snapshot.tracking != "" })
	m.startGit(gitPull, "", nil)
	session.Frame()
	wait(func() bool { return git.request == nil && git.pullBlock.open })
	if !slices.Equal(git.pullBlock.paths, []string{"merge.txt"}) {
		t.Fatalf("wrong blocked paths: %v", git.pullBlock.paths)
	}
	click("稍后处理")
	m.openGitWorkingReview(gitChange{status: " M", path: "merge.txt"})
	git.review.inline = true
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	click("查看受影响文件")
	wait(func() bool { return git.pullBlock.open })
	click("查看改动 · merge.txt")
	wait(func() bool { return git.review != nil && git.review.data != nil })
	click("关闭")
	wait(func() bool { return git.review == nil })
	m.openGitWorkingReview(gitChange{status: " M", path: "merge.txt"})
	git.review.inline = true
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	click(string(gitPullWithStash))
	wait(func() bool { return git.request == nil && git.requestAction == gitPullWithStash })
	if git.issue != "" || git.snapshot.hasConflicts() {
		t.Fatalf("stash and pull failed: %q, %+v", git.issue, git.snapshot.changes)
	}
	data, err := os.ReadFile(filepath.Join(root, "merge.txt"))
	if err != nil || string(data) != "local\n"+separator+"incoming\n" {
		t.Fatalf("working changes were not restored on the fetched revision: %q %v", data, err)
	}
	if got := run(root, "show", ":index.txt"); got != "staged" {
		t.Fatalf("index was not restored: %q", got)
	}
	if data, err := os.ReadFile(filepath.Join(root, "draft.txt")); err != nil || string(data) != "untracked\n" {
		t.Fatalf("untracked file was not restored: %q %v", data, err)
	}
	if !strings.Contains(run(root, "stash", "list"), "EditorX pull") {
		t.Fatal("the original stash backup is missing")
	}
	if err := session.Advance(6 * time.Second); err != nil {
		t.Fatal(err)
	}
	click("更多 Git 操作")
	if err := session.ClickLabel("menuitem:Git 操作记录"); err != nil {
		t.Fatal(err)
	}
	if !session.HasText("Git · 贮藏并拉取已完成") || !session.HasText("本地改动已恢复，备份保留在 Git 贮藏中。") {
		t.Fatal("Git operation history did not retain the restore result")
	}
}

func TestGitPullWithStashRestoresAfterMerge(t *testing.T) {
	upstream, upstreamGit, root, run := gitPullRecoveryFixture(t)
	write := func(dir, name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(root, "merge.txt", "local commit")
	run(root, "add", "--", "merge.txt")
	run(root, "commit", "-m", "local commit")
	localHead := run(root, "rev-parse", "HEAD")
	write(root, "index.txt", "local draft")
	run(root, "add", "index.txt")
	write(upstream, "merge.txt", "upstream commit")
	write(upstream, "index.txt", "upstream draft")
	upstreamGit("commit", "-am", "upstream commit")
	run(root, "fetch")

	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	summary := readGitUpstreamSummary(ctx, git, root)
	if !summary.available || summary.incoming != 1 || len(summary.outgoing) != 1 || !summary.outgoing[localHead] {
		t.Fatalf("wrong results for diverged upstream: %+v", summary)
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wait := func(ready func() bool) {
		t.Helper()
		check(session.WaitFor(func(app.Snapshot) bool { return ready() }, 20*time.Second))
	}
	wait(func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.tracking != "" })
	m.openGitLog()
	check(session.Frame())
	wait(func() bool {
		review := m.tools.git.review
		return review != nil && review.log == nil && len(review.logGraph) == len(review.commits)
	})
	if !session.HasText("本地独有 1") || !session.HasText("上游独有 1") || !session.HasText("待推送") {
		t.Fatal("commit history should show the divergence and outgoing commit")
	}
	check(session.ClickLabel("button:本地独有 1"))
	wait(func() bool {
		review := m.tools.git.review
		return review.log == nil && review.logQuery.reference == gitLogOutgoing && len(review.commits) == 1 && review.commits[0].hash == localHead
	})
	check(session.ClickLabel("button:上游独有 1"))
	upstreamHead := run(root, "rev-parse", "origin/main")
	wait(func() bool {
		review := m.tools.git.review
		return review.log == nil && review.logQuery.reference == gitLogIncoming && len(review.commits) == 1 && review.commits[0].hash == upstreamHead
	})
	check(session.ClickLabel("button:关闭"))
	m.openGitStatusPush(m.tools.git.snapshot, "origin")
	check(session.Frame())
	wait(func() bool {
		dialog := m.workspaceToolbar.git.confirm
		return dialog != nil && dialog.push != nil && dialog.push.notice.next == gitNoticeComparePush
	})
	check(session.ClickLabel("button:取消"))
	wait(func() bool { return m.workspaceToolbar.git.confirm == nil })
	check(session.ClickLabel("button:比对远端"))
	wait(func() bool {
		return m.tools.git.request == nil && m.tools.git.review != nil && m.tools.git.review.branch != nil
	})
	comparison := m.tools.git.review.branch
	if comparison.ahead != 1 || comparison.behind != 1 || comparison.source != "main" {
		t.Fatalf("remote comparison should identify the diverged commits: %+v", comparison)
	}
	check(session.ClickLabel("button:关闭"))
	merged := runProjectGit(ctx, root, gitPullWithStash, "main\x00origin/main", nil, nil)
	if merged.fail == "" || merged.status.operation != "merge" || merged.status.pullBackup.oid == "" ||
		slices.ContainsFunc(merged.status.changes, func(change gitChange) bool { return change.path == "index.txt" && change.conflicted() }) {
		t.Fatalf("unresolved merge should leave a recorded backup: %+v", merged)
	}
	pending, err := readGitStatus(ctx, git, root)
	if err != nil || pending.pullBackup != merged.status.pullBackup {
		t.Fatalf("the pending backup was not recovered from disk: %+v, %v", pending.pullBackup, err)
	}
	resolution := runProjectGit(ctx, root, gitResolveConflict, "theirs", []string{"merge.txt"}, nil)
	if resolution.fail != "" || resolution.status.hasConflicts() || resolution.status.pullBackup.oid == "" {
		t.Fatalf("the backup must wait for the merge commit: %+v", resolution)
	}
	restored := runProjectGit(ctx, root, gitContinueBranch, "", nil, nil)
	if !restored.restoringPullBackup || restored.fail == "" || restored.status.operation != "" || !restored.status.hasConflicts() {
		t.Fatalf("continue must finish the merge and report a restore conflict: %+v", restored)
	}
	if restored.status.pullBackup.oid != "" || !strings.Contains(run(root, "stash", "list", "--format=%H"), pending.pullBackup.oid) {
		t.Fatal("a failed restore should leave the original stash without scheduling it twice")
	}
}

func gitPullRecoveryFixture(t *testing.T) (string, func(...string) string, string, func(string, ...string) string) {
	t.Helper()
	upstream, upstreamGit := gitReviewFixture(t)
	for name, value := range map[string]string{
		"merge.txt": "base\n" + strings.Repeat("unchanged line\n", 12) + "base\n", "index.txt": "base index\n",
	} {
		if err := os.WriteFile(filepath.Join(upstream, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	upstreamGit("add", ".")
	upstreamGit("commit", "-m", "base")
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(dir string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		value, err := runGitCommand(ctx, git, dir, args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(value)
	}
	parent := t.TempDir()
	root := filepath.Join(parent, "work")
	run(parent, "clone", "-c", "core.autocrlf=false", "--", upstream, root)
	run(root, "config", "user.name", "EditorX Fixture")
	run(root, "config", "user.email", "fixture@example.invalid")
	run(root, "config", "core.autocrlf", "false")
	return upstream, upstreamGit, root, run
}

func TestGitCommitGraphFollowsParentsAcrossFilters(t *testing.T) {
	log := []gitCommitRecord{
		{hash: "merge", parents: "main topic"},
		{hash: "topic", parents: "base"},
		{hash: "main", parents: "base"},
		{hash: "base"},
	}
	graph, width := gitCommitGraph(log, false)
	if width <= 21 || !graph[0].merge || len(graph[0].parents) != 2 || graph[0].parents[0] == graph[0].parents[1] {
		t.Fatalf("merge needs distinct parent lanes: %+v", graph)
	}
	if !graph[1].incoming || !graph[2].incoming || !graph[3].incoming || graph[1].parents[0] != graph[2].parents[0] {
		t.Fatalf("branches should meet again at their shared parent: %+v", graph)
	}
	page, _ := gitCommitGraph(log[:2], true)
	if len(page[1].parents) == 0 || page[1].parents[0] != graph[1].parents[0] {
		t.Fatalf("the page boundary should preserve unfinished edges: %+v", page)
	}
	filtered, _ := gitCommitGraph([]gitCommitRecord{log[0], log[3]}, false)
	if len(filtered[0].parents) != 0 || filtered[1].incoming {
		t.Fatalf("filtered-out parents must not be replaced by unrelated rows: %+v", filtered)
	}
}
