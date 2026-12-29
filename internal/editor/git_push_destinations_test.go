package editor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitProtectPushDestinations(t *testing.T) {
	root, run := gitReviewFixture(t)
	first, one := gitReviewFixture(t)
	second, two := gitReviewFixture(t)
	two("symbolic-ref", "HEAD", "refs/heads/snapshot")
	two("config", "receive.denyCurrentBranch", "refuse")
	run("commit", "--allow-empty", "-m", "ready")
	limit := strings.TrimSpace(run("rev-parse", "HEAD"))
	run("commit", "--allow-empty", "-m", "later")
	run("remote", "add", "origin", first)
	run("remote", "set-url", "--add", "--push", "origin", first)
	run("remote", "set-url", "--add", "--push", "origin", second)
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.root != "" })
	workflowCheck(t, s.Resize(900, 560))
	m.openGitStatusPush(m.tools.git.snapshot, "origin")
	d := m.workspaceToolbar.git.confirm
	d.push.options.until = limit
	d.push.target.SetText("snapshot")
	d.previewPush()
	waitGitWorkflow(t, s, func() bool { return d.push.read == nil })
	if d.push.plan == nil || len(d.push.addresses) != 2 || d.push.plan.head != limit {
		t.Fatalf("missing endpoints or limit: %s", d.push.problem)
	}
	if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(dir, "multi-push.png")))
	}
	clickGitWorkflow(t, s, "推送 1 条提交")
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil })
	if len(d.push.checks) != 2 || !d.push.checks[0].complete || d.push.checks[1].complete || d.push.plan != nil || strings.TrimSpace(one("rev-parse", "snapshot")) != limit || two("branch", "--list", "snapshot") != "" {
		t.Fatalf("unexpected outcome %+v (%s)", d.push.checks, m.tools.git.issue)
	}
	workflowCheck(t, s.Frame())
	if !s.HasText("推送至此提交 · " + limit[:8] + " · ready") {
		t.Fatal("push outcome lost the reviewed commit title")
	}
	if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(dir, "multi-outcome.png")))
	}
	two("symbolic-ref", "HEAD", "refs/heads/main")
	clickGitWorkflow(t, s, "单独预览")
	waitGitWorkflow(t, s, func() bool { return d.push.read == nil })
	p := d.push.plan
	if p == nil || len(p.endpoints) != 1 || p.options.addressKey != d.push.addresses[1].key || p.head != limit || p.setUpstream {
		t.Fatalf("retry did not preserve destination and cutoff: %s", d.push.problem)
	}
	clickGitWorkflow(t, s, "推送 1 条提交")
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil })
	if m.workspaceToolbar.git.confirm != nil || strings.TrimSpace(two("rev-parse", "snapshot")) != limit || strings.TrimSpace(one("rev-parse", "snapshot")) != limit {
		t.Fatalf("failed retry: %s", m.tools.git.issue)
	}
}

func TestGitProtectTagsOnly(t *testing.T) {
	upstream, remote, root, run := gitPullRecoveryFixture(t)
	initial := run(upstream, "rev-parse", "HEAD")
	run(root, "tag", "-a", "v-ready", "-m", "release tag")
	run(root, "commit", "--allow-empty", "-m", "later")
	run(root, "tag", "-a", "v-later", "-m", "not ready")
	plan, err := prepareGitPush(context.Background(), root, "refs/heads/main", "origin", "main", gitPushOptions{until: initial, followTags: true})
	workflowCheck(t, err)
	if len(plan.commits) != 0 || len(plan.tags) != 1 || gitPushCount(plan.report.commits, len(plan.tags)) != "推送 1 个标签" {
		t.Fatalf("invalid tag-only plan: %+v", plan)
	}
	result := runReviewedGitPush(context.Background(), plan)
	if result.fail != "" || run(upstream, "rev-parse", "main") != initial || remote("tag", "--list") != "v-ready\n" || result.report == nil || result.report.tags != 1 {
		t.Fatalf("tag-only push changed scope: %+v", result)
	}
}

func TestGitScopeUpstream(t *testing.T) {
	upstream, remote, root, run := gitPullRecoveryFixture(t)
	remote("switch", "-c", "stay")
	run(root, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/custom/*")
	run(root, "fetch", "origin")
	run(root, "commit", "--allow-empty", "-m", "new")
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.tracking != "" })
	status := m.tools.git.snapshot
	m.openGitStatusPush(status, "origin")
	d := m.workspaceToolbar.git.confirm
	workflowCheck(t, s.Frame())
	waitGitWorkflow(t, s, func() bool { return d.push.read == nil })
	p := d.push.plan
	if status.tracking != "origin/custom/main" || p == nil || p.target != "refs/heads/main" || len(p.commits) != 1 || p.setUpstream {
		t.Fatalf("bad mapped target %q: %s", d.push.target.Text(), d.push.problem)
	}
	run(root, "config", "branch.main.merge", "refs/heads/stay")
	if result := runReviewedGitPush(context.Background(), *p); result.fail == "" || run(upstream, "rev-parse", "main") == p.head {
		t.Fatal("push went ahead after tracking configuration changed")
	}
	run(root, "config", "branch.main.merge", "refs/heads/main")
	if result := runReviewedGitPush(context.Background(), *p); result.fail != "" || run(upstream, "rev-parse", "main") != p.head || remote("branch", "--list", "custom/main") != "" {
		t.Fatalf("push did not reach the configured branch: %s", result.fail)
	}
}

func TestGitScopeRetryTags(t *testing.T) {
	root, run := gitReviewFixture(t)
	first, one := gitReviewFixture(t)
	second, two := gitReviewFixture(t)
	two("symbolic-ref", "HEAD", "refs/heads/snapshot")
	two("config", "receive.denyCurrentBranch", "refuse")
	run("commit", "--allow-empty", "-m", "first")
	run("tag", "-a", "ready", "-m", "first")
	run("remote", "add", "origin", first)
	run("remote", "set-url", "--add", "--push", "origin", first)
	run("remote", "set-url", "--add", "--push", "origin", second)
	ctx := context.Background()
	p, err := prepareGitPush(ctx, root, "refs/heads/main", "origin", "snapshot", gitPushOptions{followTags: true})
	workflowCheck(t, err)
	result := runReviewedGitPush(ctx, p)
	r := result.pushTarget
	if result.fail == "" || r.addressKey == "" || r.until != p.head || r.retry == nil || len(r.retry.tags) != 1 {
		t.Fatalf("unexpected outcome: %s %+v", result.fail, result.pushChecks)
	}
	run("tag", "-a", "late", "-m", "tag created later")
	run("commit", "--allow-empty", "-m", "second")
	two("symbolic-ref", "HEAD", "refs/heads/main")
	options := gitPushOptions{until: r.until, addressKey: r.addressKey, followTags: true, retry: r.retry}
	retry, err := prepareGitPush(ctx, root, p.ref, p.remote, "snapshot", options)
	workflowCheck(t, err)
	if retry.head != p.head || len(retry.tags) != 1 || retry.tags[0] != p.tags[0] || len(retry.endpoints) != 1 {
		t.Fatal("retry included a later commit, tag or destination")
	}
	result = runReviewedGitPush(ctx, retry)
	if result.fail != "" || one("rev-parse", "snapshot") != two("rev-parse", "snapshot") || two("tag") != "ready\n" {
		t.Fatalf("retry changed scope: %s", result.fail)
	}
}
