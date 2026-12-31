package editor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitReviewRepairStashBranch(t *testing.T) {
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "settings.local", "old tracked\n")
	writeGitWorkflowFile(t, root, "doc.txt", "base\n")
	run("add", ".")
	run("commit", "-m", "old base")
	writeGitWorkflowFile(t, root, "doc.txt", "stash value\n")
	run("stash", "push", "-m", "old draft")
	stash := strings.TrimSpace(run("rev-parse", "stash@{0}"))
	run("rm", "settings.local")
	writeGitWorkflowFile(t, root, ".gitignore", "*.local\n")
	run("add", ".gitignore")
	run("commit", "-m", "ignore local config")
	writeGitWorkflowFile(t, root, "settings.local", "my irreplaceable config\n")
	git, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	ctx := context.Background()
	p, err := prepareGitRepoPlan(ctx, gitRepoPlan{root: root, action: gitFromStash, revision: stash})
	if err == nil {
		t.Fatal("preview allowed overwriting the ignored file")
	}
	workflowCheck(t, os.Remove(filepath.Join(root, "settings.local")))
	p, err = prepareGitRepoPlan(ctx, gitRepoPlan{root: root, action: gitFromStash, revision: stash})
	workflowCheck(t, err)
	writeGitWorkflowFile(t, root, "settings.local", "my irreplaceable config\n")
	p.name = "resume-draft"
	err = p.execute(ctx, git)
	data, readErr := os.ReadFile(filepath.Join(root, "settings.local"))
	workflowCheck(t, readErr)
	t.Logf("action error=%v, branch=%q, settings=%q, stash=%s", err, run("branch", "--show-current"), data, run("stash", "list"))
	if err == nil || strings.TrimSpace(run("branch", "--show-current")) != "main" || string(data) != "my irreplaceable config\n" || strings.TrimSpace(run("rev-parse", "stash@{0}")) != stash {
		t.Fatal("branch, disk, or stash unexpectedly changed")
	}
	workflowCheck(t, os.Remove(filepath.Join(root, "settings.local")))
	workflowCheck(t, p.execute(ctx, git))
	data, err = os.ReadFile(filepath.Join(root, "doc.txt"))
	workflowCheck(t, err)
	if string(data) != "stash value\n" || strings.TrimSpace(run("branch", "--show-current")) != p.name {
		t.Fatal("stash failed to restore after moving the obstructing file")
	}
}

func TestGitReviewRepairStagedMerge(t *testing.T) {
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "work", "base\n")
	run("add", ".")
	run("commit", "-m", "base")
	run("switch", "-c", "incoming")
	writeGitWorkflowFile(t, root, "work", "incoming\n")
	run("commit", "-am", "incoming")
	run("switch", "main")
	writeGitWorkflowFile(t, root, "work", "local\n")
	run("commit", "-am", "local")
	ctx := context.Background()
	git, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	_, err = runGitCommand(ctx, git, root, "merge", "incoming")
	if err == nil {
		t.Fatal("fixture should conflict")
	}
	writeGitWorkflowFile(t, root, "work", "resolved\n")
	run("add", "work")
	before := run("rev-parse", "HEAD")
	result := runProjectGit(ctx, root, gitCommit, "resolved merge", nil, nil)
	t.Logf("operation=%q failed=%q committed=%v HEAD changed=%v parents=%q disk=%q", result.status.operation, result.fail, result.committed, run("rev-parse", "HEAD") != before, run("show", "-s", "--format=%P", "HEAD"), run("show", "HEAD:work"))
	if result.fail != "" || !result.committed || len(strings.Fields(run("show", "-s", "--format=%P", "HEAD"))) != 2 {
		t.Error("merge commit verification did not report the actual result")
	}
}

func TestGitReviewRepairFastForwardOnly(t *testing.T) {
	upstream, remote, root, run := gitPullRecoveryFixture(t)
	writeGitWorkflowFile(t, root, "local", "local\n")
	run(root, "add", "local")
	run(root, "commit", "-m", "local")
	writeGitWorkflowFile(t, upstream, "remote", "remote\n")
	remote("add", "remote")
	remote("commit", "-m", "remote")
	run(root, "config", "pull.ff", "only")
	git, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	ctx := context.Background()
	_, cli := runGitCommand(ctx, git, root, "pull")
	if cli == nil {
		t.Fatal("fixture must diverge")
	}
	before := run(root, "rev-parse", "HEAD")
	result := runProjectGit(ctx, root, gitPull, "", nil, nil)
	t.Logf("native git=%v; EditorX failure=%q HEAD changed=%v parents=%q", cli, result.fail, run(root, "rev-parse", "HEAD") != before, run(root, "show", "-s", "--format=%P"))
	if result.fail == "" || run(root, "rev-parse", "HEAD") != before {
		t.Error("pull fast-forward-only preference was ignored")
	}
}

func TestGitReviewRepairUpdateReport(t *testing.T) {
	upstream, remote, root, run := gitPullRecoveryFixture(t)
	remote("switch", "-c", "side")
	writeGitWorkflowFile(t, upstream, "side", "side\n")
	remote("add", "side")
	remote("commit", "-m", "side")
	side := run(upstream, "rev-parse", "HEAD")
	remote("switch", "main")
	writeGitWorkflowFile(t, upstream, "primary", "primary\n")
	remote("add", "primary")
	remote("commit", "-m", "primary")
	tip := run(upstream, "rev-parse", "HEAD")
	hooks := t.TempDir()
	run(root, "config", "core.hooksPath", hooks)
	workflowCheck(t, os.WriteFile(filepath.Join(hooks, "post-merge"), []byte("#!/bin/sh\ngit fetch origin refs/heads/side\n"), 0700))
	result := runProjectGit(context.Background(), root, gitPull, "", nil, nil)
	if result.fail != "" || result.report == nil {
		t.Fatalf("missing report: %+v", result)
	}
	t.Logf("actual=%s wanted=%s refetch=%s revision=%q", run(root, "rev-parse", "HEAD"), tip, side, result.report.revision)
	if !strings.HasSuffix(result.report.revision, tip) {
		t.Error("update report shows the wrong fetched commit")
	}
}

func TestGitReviewRepairPushDefault(t *testing.T) {
	upstream, _, root, run := gitPullRecoveryFixture(t)
	fork := filepath.Join(t.TempDir(), "fork")
	run(root, "clone", "--bare", "--", upstream, fork)
	run(root, "remote", "add", "fork", fork)
	run(root, "fetch", "fork")
	run(root, "config", "branch.main.pushRemote", "fork")
	run(root, "config", "push.default", "current")
	run(root, "commit", "--allow-empty", "-m", "local")
	gitDefault := run(root, "rev-parse", "--symbolic-full-name", "@{push}")
	git, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	status, err := readGitStatus(context.Background(), git, root)
	workflowCheck(t, err)
	branches, err := readGitBranches(context.Background(), git, root)
	workflowCheck(t, err)
	for _, b := range branches {
		if b.ref == "refs/heads/main" {
			remote := branchRemote(gitWorkspaceRepository{remotes: status.remotes}, b)
			t.Logf("Git push mapping=%q, EditorX default remote=%q, target=%q", gitDefault, remote, gitPushTarget(b, remote))
			if remote != "fork" || gitPushTarget(b, remote) != "main" || status.branchRef().push.remote != remote {
				t.Fatal("push preview defaults to the fetch remote instead of the configured push remote")
			}
			run(root, "config", "--unset", "branch.main.pushRemote")
			run(root, "config", "remote.pushDefault", "fork")
			run(root, "config", "remote.fork.push", "refs/heads/main:refs/heads/reviewed")
			status, err = readGitStatus(context.Background(), git, root)
			workflowCheck(t, err)
			b = status.branchRef()
			if branchRemote(gitWorkspaceRepository{remotes: status.remotes}, b) != "fork" || gitPushTarget(b, "fork") != "reviewed" || gitPushTarget(b, "origin") != "main" {
				t.Fatal("configured refspec or explicit remote was not preserved")
			}
			return
		}
	}
	t.Fatal("missing main branch")
}

func TestGitReviewRepairSinglePushRetry(t *testing.T) {
	upstream, _, root, run := gitPullRecoveryFixture(t)
	run(upstream, "config", "receive.denyCurrentBranch", "refuse")
	run(root, "commit", "--allow-empty", "-m", "reviewed A")
	ctx := context.Background()
	first, err := readGitPushPlan(ctx, root, "refs/heads/main", "origin", "main")
	workflowCheck(t, err)
	rejected := runReviewedGitPush(ctx, first)
	if rejected.fail == "" {
		t.Fatal("expected push refusal")
	}
	run(root, "commit", "--allow-empty", "-m", "new B")
	target := rejected.pushTarget
	retry, err := prepareGitPush(ctx, root, target.ref, target.remote, strings.TrimPrefix(target.target, "refs/heads/"),
		gitPushOptions{until: target.until, addressKey: target.addressKey, followTags: target.followTags, retry: target.retry})
	workflowCheck(t, err)
	t.Logf("old=%s, retry=%s, cutoff=%q, old pending=%d, retry pending=%d", first.head, retry.head, target.until, len(first.commits), len(retry.commits))
	if retry.head != first.head || len(retry.commits) != len(first.commits) || target.addressKey == "" {
		t.Fatal("ordinary retry changed the original scope")
	}
	run(upstream, "config", "receive.denyCurrentBranch", "ignore")
	final := runReviewedGitPush(ctx, retry)
	if final.fail != "" || run(upstream, "rev-parse", "HEAD") != first.head {
		t.Fatalf("retry published a different commit: %s", final.fail)
	}
}

func TestGitReviewRepairResetBackup(t *testing.T) {
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "sample.txt", "start\n")
	run("add", ".")
	run("commit", "-m", "start")
	base := strings.TrimSpace(run("rev-parse", "HEAD"))
	writeGitWorkflowFile(t, root, "sample.txt", "next\n")
	run("commit", "-am", "next")
	head := strings.TrimSpace(run("rev-parse", "HEAD"))
	ctx := context.Background()
	git, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	plan, err := prepareGitRepoPlan(ctx, gitRepoPlan{root: root, action: gitResetTo, revision: base})
	workflowCheck(t, err)
	plan.mode, plan.name = "hard", "editorx-backup-for-test"
	workflowCheck(t, plan.execute(ctx, git))
	if strings.TrimSpace(run("rev-parse", "HEAD")) != base ||
		strings.TrimSpace(run("rev-parse", "refs/heads/"+plan.name)) != head || run("status", "--short") != "" {
		t.Fatal("hard reset or backup branch points to an unexpected version")
	}
}
