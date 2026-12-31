package editor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitPinnedTransferStashRestoresIndexAndUntrackedFiles(t *testing.T) {
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, ".gitignore", "*.local\n")
	writeGitWorkflowFile(t, root, "doc.txt", "base\n")
	run("add", "--", ".gitignore", "doc.txt")
	run("commit", "-m", "base")
	base := strings.TrimSpace(run("rev-parse", "HEAD"))
	writeGitWorkflowFile(t, root, "doc.txt", "staged\n")
	run("add", "--", "doc.txt")
	writeGitWorkflowFile(t, root, "doc.txt", "working\n")
	writeGitWorkflowFile(t, root, "draft.txt", "draft\n")
	writeGitWorkflowFile(t, root, "settings.local", "local\n")
	run("stash", "push", "--all", "-m", "mixed changes")
	stash := strings.TrimSpace(run("rev-parse", "stash@{0}"))
	ctx := context.Background()
	git, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	plan, err := prepareGitRepoPlan(ctx, gitRepoPlan{root: root, action: gitFromStash, revision: stash})
	workflowCheck(t, err)
	plan.name = "restored-mixed"
	workflowCheck(t, plan.execute(ctx, git))
	if run("show", ":doc.txt") != "staged\n" || strings.TrimSpace(run("branch", "--show-current")) != plan.name ||
		strings.TrimSpace(run("rev-parse", "HEAD")) != base || strings.TrimSpace(run("rev-parse", "stash@{0}")) != stash {
		t.Fatal("stash restore changed the staged version, branch baseline, or stash")
	}
	for name, want := range map[string]string{"doc.txt": "working\n", "draft.txt": "draft\n", "settings.local": "local\n"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		workflowCheck(t, err)
		if string(data) != want {
			t.Fatalf("%s = %q, want %q", name, data, want)
		}
	}
}

func TestGitPinnedTransferExplicitRemoteWithCurrent(t *testing.T) {
	upstream, remote, root, run := gitPullRecoveryFixture(t)
	remote("branch", "trunk", "HEAD")
	run(upstream, "config", "receive.denyCurrentBranch", "ignore")
	fork := filepath.Join(t.TempDir(), "fork")
	run(root, "clone", "--bare", "--", upstream, fork)
	run(root, "remote", "add", "fork", fork)
	run(root, "config", "branch.main.pushRemote", "fork")
	run(root, "config", "branch.main.merge", "refs/heads/trunk")
	run(root, "config", "push.default", "current")
	run(root, "fetch", "--all")
	run(root, "commit", "--allow-empty", "-m", "pending")
	native := run(root, "push", "--dry-run", "--porcelain", "origin")
	if !strings.Contains(native, "refs/heads/main:refs/heads/main") {
		t.Fatalf("unexpected native target: %s", native)
	}
	ctx := context.Background()
	git, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	status, err := readGitStatus(ctx, git, root)
	workflowCheck(t, err)
	branch := status.branchRef()
	target := gitPushTarget(branch, "origin")
	t.Logf("native=%q EditorX=%q current push config=%q", native, target, branch.pushDefault)
	if target != "main" {
		t.Fatalf("choosing origin implicitly selected a different branch: %q", target)
	}
}

func TestGitPinnedTransferRetryAfterRemoteRewind(t *testing.T) {
	upstream, remote, root, run := gitPullRecoveryFixture(t)
	previous := run(upstream, "rev-parse", "HEAD")
	remote("commit", "--allow-empty", "-m", "previously published")
	run(root, "pull", "--ff-only")
	run(root, "commit", "--allow-empty", "-m", "only reviewed commit")
	run(upstream, "config", "receive.denyCurrentBranch", "refuse")
	ctx := context.Background()
	plan, err := readGitPushPlan(ctx, root, "refs/heads/main", "origin", "main")
	workflowCheck(t, err)
	if len(plan.commits) != 1 {
		t.Fatal("expected initial range of one commit")
	}
	failed := runReviewedGitPush(ctx, plan)
	if failed.fail == "" || failed.pushTarget.retry == nil {
		t.Fatal("expected ordinary refusal retaining retry data")
	}
	run(upstream, "update-ref", "refs/heads/main", previous, plan.remoteHead)
	retry := failed.pushTarget
	review, err := prepareGitPush(ctx, root, retry.ref, retry.remote, "main",
		gitPushOptions{until: retry.until, addressKey: retry.addressKey, followTags: retry.followTags, retry: retry.retry})
	t.Logf("error=%v original range %s..%s (%d), retry range %s..%s (%d)", err,
		plan.remoteHead, plan.head, len(plan.commits), review.remoteHead, review.head, len(review.commits))
	if err == nil || !strings.Contains(err.Error(), "原推送范围无法保留") {
		t.Fatal("retry includes an additional commit after the remote moved backward")
	}
}
