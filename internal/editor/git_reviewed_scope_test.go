package editor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitReviewedScopePushCurrentRestrictedFetch(t *testing.T) {
	upstream, remote, root, run := gitPullRecoveryFixture(t)
	remote("branch", "trunk", "HEAD")
	run(upstream, "config", "receive.denyCurrentBranch", "ignore")
	run(root, "config", "remote.origin.fetch", "+refs/heads/trunk:refs/remotes/origin/trunk")
	run(root, "config", "branch.main.merge", "refs/heads/trunk")
	run(root, "config", "push.default", "current")
	run(root, "fetch", "origin")
	run(root, "commit", "--allow-empty", "-m", "push main")
	native := run(root, "push", "--dry-run", "--porcelain")
	if !strings.Contains(native, "refs/heads/main:refs/heads/main") {
		t.Fatalf("unexpected native push: %s", native)
	}
	ctx := context.Background()
	git, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	status, err := readGitStatus(ctx, git, root)
	workflowCheck(t, err)
	branch := status.branchRef()
	target := gitPushTarget(branch, branchRemote(gitWorkspaceRepository{remotes: status.remotes}, branch))
	t.Logf("native=%q; fallback target=%q; push ref=%+v; fetch ref=%+v", native, target, branch.push, branch.mapping)
	if target != "main" {
		t.Fatal("EditorX selected a different branch than Git")
	}
}

func TestGitReviewedScopePushPreflightRetry(t *testing.T) {
	upstream, _, root, run := gitPullRecoveryFixture(t)
	second := filepath.Join(t.TempDir(), "second")
	run(root, "clone", "--bare", "--", upstream, second)
	run(upstream, "config", "receive.denyCurrentBranch", "ignore")
	before := run(root, "rev-parse", "HEAD")
	run(root, "remote", "set-url", "--push", "origin", upstream)
	run(root, "commit", "--allow-empty", "-m", "reviewed commit")
	run(root, "tag", "-a", "reviewed-tag", "-m", "reviewed-tag")
	ctx := context.Background()
	plan, err := prepareGitPush(ctx, root, "refs/heads/main", "origin", "main", gitPushOptions{followTags: true})
	workflowCheck(t, err)
	run(root, "remote", "set-url", "--add", "--push", "origin", second)
	run(root, "tag", "-a", "later-tag", "-m", "later-tag")
	failed := runReviewedGitPush(ctx, plan)
	if failed.fail == "" {
		t.Fatal("changed endpoint should stop confirmation")
	}
	target := failed.pushTarget
	retry, err := prepareGitPush(ctx, root, target.ref, target.remote, strings.TrimPrefix(target.target, "refs/heads/"),
		gitPushOptions{until: target.until, addressKey: target.addressKey, followTags: target.followTags, retry: target.retry})
	t.Logf("preflight failure=%q; retry error=%v; endpoint count before=%d after=%d; tags before=%v after=%v",
		failed.fail, err, len(plan.endpoints), len(retry.endpoints), plan.tags, retry.tags)
	if err != nil || len(retry.endpoints) != 1 || retry.endpoints[0] != plan.endpoints[0] || retry.head != plan.head || len(retry.tags) != 1 || retry.tags[0] != plan.tags[0] {
		t.Fatal("retry review expanded the original destination or tag set")
	}
	if result := runReviewedGitPush(ctx, retry); result.fail != "" {
		t.Fatal(result.fail)
	}
	if run(upstream, "rev-parse", "HEAD") != plan.head || run(second, "rev-parse", "HEAD") != before ||
		run(upstream, "tag", "--list") != "reviewed-tag" || run(second, "tag", "--list") != "" {
		t.Fatal("retry sent a commit or tag outside the original scope")
	}
}

func TestGitReviewedScopePushURLRewrite(t *testing.T) {
	upstream, _, root, run := gitPullRecoveryFixture(t)
	run(upstream, "config", "receive.denyCurrentBranch", "ignore")
	original := filepath.ToSlash(upstream)
	second := filepath.ToSlash(filepath.Join(t.TempDir(), "second"))
	run(root, "clone", "--bare", "--", original, second)
	before := run(root, "rev-parse", "HEAD")
	run(root, "remote", "set-url", "--push", "origin", original)
	run(root, "config", "url."+second+".pushInsteadOf", original)
	run(root, "commit", "--allow-empty", "-m", "reviewed commit")
	ctx := context.Background()
	git, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	_, addresses, err := reviewedGitEndpoints(ctx, git, root, "origin", "")
	workflowCheck(t, err)
	plan, err := prepareGitPush(ctx, root, "refs/heads/main", "origin", "main", gitPushOptions{addressKey: addresses[0].key})
	workflowCheck(t, err)
	result := runReviewedGitPush(ctx, plan)
	originalHead, secondHead := run(upstream, "rev-parse", "HEAD"), run(second, "rev-parse", "HEAD")
	t.Logf("selected=%v; result=%q; original unchanged=%t; unselected remote updated=%t", plan.endpoints, result.fail, originalHead == before, secondHead != before)
	if result.fail != "" || originalHead != plan.head || secondHead != before {
		t.Fatal("push updated an unselected repository")
	}
}

func TestGitReviewedScopeDoesNotRewriteResolvedURLAgain(t *testing.T) {
	upstream, _, root, run := gitPullRecoveryFixture(t)
	intended := filepath.ToSlash(upstream)
	other := filepath.ToSlash(filepath.Join(t.TempDir(), "repo=other"))
	run(root, "clone", "--bare", "--", intended, other)
	run(upstream, "config", "receive.denyCurrentBranch", "ignore")
	const token = "editorx-fixture:alias"
	run(root, "remote", "set-url", "--push", "origin", token)
	run(root, "config", "url."+intended+".insteadOf", token)
	run(root, "config", "url."+other+".insteadOf", intended)
	before := run(root, "rev-parse", "HEAD")
	run(root, "commit", "--allow-empty", "-m", "reviewed")
	ctx := context.Background()
	git, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	_, addresses, err := reviewedGitEndpoints(ctx, git, root, "origin", "")
	workflowCheck(t, err)
	plan, err := prepareGitPush(ctx, root, "refs/heads/main", "origin", "main", gitPushOptions{addressKey: addresses[0].key})
	workflowCheck(t, err)
	if len(plan.endpoints) != 1 || plan.endpoints[0] != intended || plan.remoteHead != before {
		t.Fatalf("push reviewed a different endpoint: %v", plan.endpoints)
	}
	result := runReviewedGitPush(ctx, plan)
	if result.fail != "" || run(upstream, "rev-parse", "HEAD") != plan.head || run(other, "rev-parse", "HEAD") != before {
		t.Fatalf("push wrote to a rewritten URL: %q", result.fail)
	}
}

func TestGitReviewedScopeStashCreatesIgnoredFileAfterCheckout(t *testing.T) {
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, ".gitignore", "*.local\n")
	writeGitWorkflowFile(t, root, "work.txt", "base\n")
	run("add", ".")
	run("commit", "-m", "base")
	writeGitWorkflowFile(t, root, "settings.local", "stashed text\n")
	run("add", "-f", "--", "settings.local")
	run("stash", "push", "-m", "staged settings")
	stash := strings.TrimSpace(run("rev-parse", "stash@{0}"))
	git, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	hooks := t.TempDir()
	run("config", "core.hooksPath", filepath.ToSlash(hooks))
	workflowCheck(t, os.WriteFile(filepath.Join(hooks, "post-checkout"), []byte("#!/bin/sh\nprintf 'local checkout configuration\n' > settings.local\n"), 0700))
	ctx := context.Background()
	plan, err := prepareGitRepoPlan(ctx, gitRepoPlan{root: root, action: gitFromStash, revision: stash})
	workflowCheck(t, err)
	plan.name = "restore-config"
	err = plan.execute(ctx, git)
	current, readErr := os.ReadFile(filepath.Join(root, "settings.local"))
	workflowCheck(t, readErr)
	t.Logf("operation=%v; checked-out branch=%q; disk=%q; stash=%q", err, run("branch", "--show-current"), current, run("rev-parse", "stash@{0}"))
	if err == nil || !strings.Contains(err.Error(), "settings.local") || strings.TrimSpace(run("branch", "--show-current")) != plan.name || strings.TrimSpace(run("rev-parse", "stash@{0}")) != stash || string(current) != "local checkout configuration\n" {
		t.Fatal("stash application overwrote the local file created by checkout")
	}
}

func TestGitReviewedScopeSwitchReportClearsOldInlineDiff(t *testing.T) {
	first, _ := gitReviewFixture(t)
	second, _ := gitReviewFixture(t)
	m := newIDEEditorApp()
	m.addProjects(first, second)
	report := &gitSyncReport{kind: gitNoticeUpdate, base: "old", head: "new", revision: "old..new"}
	m.openGitReport(gitOperationNotice{root: first, report: report})
	m.openGitLogFile(m.gitActivity.report, gitChange{path: "first.txt", status: "M"})
	if m.tools.git.review == nil {
		t.Fatal("expected the first inline diff")
	}
	m.openGitReport(gitOperationNotice{root: second, report: report})
	if old := m.tools.git.review; old != nil && old.root != second {
		t.Fatalf("report changed to %q while the editor still held the previous diff from %q", second, old.root)
	}
}

func TestGitReviewedScopeResetBackupReceipt(t *testing.T) {
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "settings.txt", "before\n")
	run("add", ".")
	run("commit", "-m", "before")
	target := strings.TrimSpace(run("rev-parse", "HEAD"))
	writeGitWorkflowFile(t, root, "settings.txt", "after\n")
	run("commit", "-am", "after")
	before := strings.TrimSpace(run("rev-parse", "HEAD"))
	m := newIDEEditorApp()
	m.addProjects(root)
	m.dataDirectory = t.TempDir()
	session := openTestSession(t, m)
	workflowCheck(t, session.Resize(900, 560))
	m.openGitRepoAction(gitResetTo, root, target)
	workflowCheck(t, session.Frame())
	waitGitWorkflow(t, session, func() bool { return m.gitActivity.action != nil && m.gitActivity.action.read == nil })
	dialog := m.gitActivity.action
	if dialog.problem != "" {
		t.Fatal(dialog.problem)
	}
	dialog.plan.mode = "hard"
	workflowCheck(t, session.Frame())
	if !session.HasText("当前提交") || !session.HasText("目标提交") || !session.HasText("创建本地备份分支") {
		t.Fatal("reset confirmation is incomplete")
	}
	if len(dialog.plan.resetFiles) != 1 {
		t.Fatal("expected one reset file")
	}
	clickGitWorkflow(t, session, "查看差异")
	waitGitWorkflow(t, session, func() bool {
		return dialog.preview != nil && dialog.preview.data != nil
	})
	if dialog.preview.parent != before || dialog.preview.revision != target || dialog.preview.change.path != "settings.txt" {
		t.Fatal("reset file preview did not preserve the reviewed pair")
	}
	clickGitWorkflow(t, session, "返回回退确认")
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		workflowCheck(t, session.Screenshot(filepath.Join(preview, "reset-confirmation-900x560.png")))
	}
	workflowCheck(t, session.ClickLabel("checkbox:创建本地备份分支，保留回退前的提交"))
	workflowCheck(t, session.ClickLabel("checkbox:已核对目标和影响范围"))
	clickGitWorkflow(t, session, "执行 Hard 回退")
	waitGitWorkflow(t, session, func() bool { return m.tools.git.request == nil && len(m.gitOperations.items) > 0 })
	notice := m.gitOperations.items[len(m.gitOperations.items)-1]
	if notice.next != gitNoticeBackup || !strings.HasPrefix(notice.backupRef, "refs/heads/editorx-backup-") ||
		strings.TrimSpace(run("rev-parse", "HEAD")) != target || strings.TrimSpace(run("rev-parse", notice.backupRef)) != before {
		t.Fatalf("wrong reset or backup receipt: %+v", notice)
	}
	clickGitWorkflow(t, session, "查看备份分支")
	waitGitWorkflow(t, session, func() bool {
		log := m.tools.gitLogDock
		return log != nil && log.log == nil && len(log.commits) != 0 && log.commits[0].hash == before
	})
}
