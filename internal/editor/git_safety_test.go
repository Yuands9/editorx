package editor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitSafetyPartialLines(t *testing.T) {
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "lines.txt", "a\nb\nc\nd\n")
	run("add", ".")
	run("commit", "-m", "initial")
	writeGitWorkflowFile(t, root, "lines.txt", "A\nB\nC\nd\n")
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.root != "" })
	m.tools.git.commit.SetText("other draft")
	workflowCheck(t, s.Resize(900, 560))
	workflowCheck(t, s.Frame())
	if m.projectPanelVisible() || !m.showFiles {
		t.Fatal("narrow Git view should temporarily hide the project tree")
	}
	m.toggleFiles()
	workflowCheck(t, s.Frame())
	if !m.projectPanelVisible() {
		t.Fatal("cannot reopen project tree in a narrow view")
	}
	m.openGitPartial(filepath.Join(root, "lines.txt"), 1, 1)
	waitGitWorkflow(t, s, func() bool { return m.gitActivity.partial.read == nil })
	d := m.gitActivity.partial
	if d.problem != "" {
		t.Fatal(d.problem)
	}
	d.message.SetText("first line only")
	workflowCheck(t, s.Frame())
	clickGitWorkflow(t, s, "预览提交结果")
	waitGitWorkflow(t, s, func() bool { return d.previewRead == nil })
	workflowCheck(t, s.Frame())
	if d.preview == nil || !strings.Contains(strings.Join(d.preview.committed, "\n"), "+A\n b\n c") {
		t.Fatalf("unexpected preview %+v, %s", d.preview, d.problem)
	}
	if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(dir, "git-partial-preview.png")))
	}
	if !strings.Contains(strings.Join(d.preview.remaining, "\n"), "-b\n-c\n+B\n+C") {
		t.Fatalf("unexpected remaining lines %q", d.preview.remaining)
	}
	clickGitWorkflow(t, s, "提交所选行")
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil })
	if got := run("show", "HEAD:lines.txt"); got != "A\nb\nc\nd\n" {
		t.Fatalf("wrong committed order %q", got)
	}
	if m.tools.git.commit.Text() != "other draft" {
		t.Fatal("a separate sidebar draft was lost")
	}
	disk, err := os.ReadFile(filepath.Join(root, "lines.txt"))
	workflowCheck(t, err)
	if string(disk) != "A\nB\nC\nd\n" {
		t.Fatalf("worktree modified: %q", disk)
	}
}

func TestGitSafetyPartialLocalOnly(t *testing.T) {
	_, remote, root, run := gitPullRecoveryFixture(t)
	remote("commit", "--allow-empty", "-m", "remote new")
	writeGitWorkflowFile(t, root, "index.txt", "updated\n")
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.tracking != "" })
	m.openGitPartial(filepath.Join(root, "index.txt"), 1, 1)
	waitGitWorkflow(t, s, func() bool { return m.gitActivity.partial.read == nil })
	d := m.gitActivity.partial
	d.message.SetText("selected line")
	workflowCheck(t, s.Frame())
	for _, action := range []string{"返回", "仅提交到本地"} {
		clickGitWorkflow(t, s, "提交所选行")
		waitGitWorkflow(t, s, func() bool { return m.tools.git.commitAttempt != nil && m.tools.git.commitAttempt.open })
		clickGitWorkflow(t, s, action)
		waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil })
		if action == "返回" && (m.gitActivity.partial != d || d.message.Text() != "selected line" || d.data.selectedPatch() == "") {
			t.Fatal("partial selection or message lost when going back")
		}
	}
	if run(root, "log", "-1", "--format=%s") != "selected line" || run(root, "show", "HEAD:index.txt") != "updated" {
		t.Fatalf("local-only failed: %s", m.tools.git.commitProblem)
	}
}

func TestGitSafetyResetIgnoredPaths(t *testing.T) {
	ctx := context.Background()
	exe, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "settings.local", "template\n")
	run("add", ".")
	run("commit", "-m", "template")
	target := strings.TrimSpace(run("rev-parse", "HEAD"))
	run("rm", "settings.local")
	writeGitWorkflowFile(t, root, ".gitignore", "settings.local\n")
	run("add", ".")
	run("commit", "-m", "ignore user options")
	head := run("rev-parse", "HEAD")
	p, err := prepareGitRepoPlan(ctx, gitRepoPlan{action: gitResetTo, root: root, revision: target})
	workflowCheck(t, err)
	if p.resetProblem != "" || !strings.Contains(p.detail, "settings.local") {
		t.Fatalf("wrong reset preview %+v", p)
	}
	p.mode = "hard"
	writeGitWorkflowFile(t, root, "settings.local", "local options\n")
	if err := p.execute(ctx, exe); err == nil || !strings.Contains(err.Error(), "settings.local") {
		t.Fatalf("new ignored path accepted: %v", err)
	}
	content, err := os.ReadFile(filepath.Join(root, "settings.local"))
	workflowCheck(t, err)
	if string(content) != "local options\n" || run("rev-parse", "HEAD") != head {
		t.Fatal("reset changed local file or HEAD")
	}
	review, err := prepareGitRepoPlan(ctx, gitRepoPlan{action: gitResetTo, root: root, revision: target})
	workflowCheck(t, err)
	if !strings.Contains(review.resetProblem, "settings.local") {
		t.Fatal("ignored file missing from preview")
	}
	workflowCheck(t, os.Rename(filepath.Join(root, "settings.local"), filepath.Join(t.TempDir(), "saved")))
	workflowCheck(t, os.Mkdir(filepath.Join(root, "settings.local"), 0700))
	writeGitWorkflowFile(t, root, "settings.local/extra", "keep me\n")
	if err := p.execute(ctx, exe); err == nil {
		t.Fatal("ignored directory replaced by a file")
	}
	workflowCheck(t, os.Rename(filepath.Join(root, "settings.local"), filepath.Join(t.TempDir(), "saved-dir")))
	workflowCheck(t, p.execute(ctx, exe))
	if run("show", "HEAD:settings.local") != "template\n" {
		t.Fatal("clean hard reset did not reach target")
	}
}

func TestGitSafetyFixupKeepsOtherCommits(t *testing.T) {
	ctx := context.Background()
	exe, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	root, run := gitReviewFixture(t)
	run("commit", "--allow-empty", "-m", "base")
	writeGitWorkflowFile(t, root, "a", "one\n")
	run("add", ".")
	run("commit", "-m", "target")
	target := strings.TrimSpace(run("rev-parse", "HEAD"))
	writeGitWorkflowFile(t, root, "b", "two\n")
	run("add", ".")
	run("commit", "-m", "story")
	writeGitWorkflowFile(t, root, "b", "three\n")
	run("commit", "--fixup=HEAD", "-a")
	writeGitWorkflowFile(t, root, "a", "four\n")
	run("add", "a")
	before := run("log", "--format=%s")
	p, err := prepareGitRepoPlan(ctx, gitRepoPlan{action: gitFixup, root: root, revision: target})
	workflowCheck(t, err)
	workflowCheck(t, p.execute(ctx, exe))
	if run("log", "--format=%s") != before || run("show", "HEAD~2:a") != "four\n" ||
		run("show", "HEAD^:b") != "two\n" || run("show", "HEAD:b") != "three\n" {
		t.Fatal("fixup changed an unrelated commit")
	}
}

func TestGitSafetyLimitedRetry(t *testing.T) {
	upstream, remote, root, run := gitPullRecoveryFixture(t)
	writeGitWorkflowFile(t, root, "feature.txt", "release\n")
	run(root, "add", ".")
	run(root, "commit", "-m", "ready")
	first := run(root, "rev-parse", "HEAD")
	writeGitWorkflowFile(t, root, "later.txt", "other work\n")
	run(root, "add", ".")
	run(root, "commit", "-m", "not ready")
	writeGitWorkflowFile(t, upstream, "index.txt", "remote change\n")
	remote("commit", "-am", "remote new")
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.tracking != "" })
	m.openGitStatusPush(m.tools.git.snapshot, "origin")
	d := m.workspaceToolbar.git.confirm
	d.push.options.until = first
	d.previewPush()
	waitGitWorkflow(t, s, func() bool { return d.push.notice.next == gitNoticeComparePush })
	workflowCheck(t, s.Resize(900, 560))
	workflowCheck(t, s.Frame())
	if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(dir, "git-limited-before.png")))
	}
	clickGitWorkflow(t, s, "变基更新")
	waitGitWorkflow(t, s, func() bool {
		next := m.workspaceToolbar.git.confirm
		return next != nil && next != d && next.push.read == nil
	})
	review := m.workspaceToolbar.git.confirm.push
	if review.options.until != first || review.plan != nil || review.problem == "" || run(upstream, "log", "-1", "--format=%s") != "remote new" {
		t.Fatal("limited push silently expanded or pushed without confirmation")
	}
	if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(dir, "git-limited-after.png")))
	}
	clickGitWorkflow(t, s, "重新选择截止提交")
	if m.tools.gitLogDock == nil || m.workspaceToolbar.git.confirm != nil {
		t.Fatal("cannot reselect the range")
	}
	waitGitWorkflow(t, s, func() bool { return m.tools.gitLogDock.log == nil })
	commits := m.tools.gitLogDock.commits
	if len(commits) < 2 || commits[1].hash == first || commits[1].hash != run(root, "rev-parse", "HEAD^") {
		t.Fatal("picker retained the previous history after rebase")
	}
	if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(dir, "reselect-current.png")))
	}
	next := commits[1]
	clickGitWorkflow(t, s, next.hash[:8]+"   "+next.subject+"   ·   "+next.author)
	waitGitWorkflow(t, s, func() bool {
		current := m.workspaceToolbar.git.confirm
		return current != nil && current.push.read == nil
	})
	reopened := m.workspaceToolbar.git.confirm.push
	if reopened.plan == nil || reopened.plan.head != next.hash || len(reopened.plan.commits) != 1 || run(upstream, "log", "-1", "--format=%s") != "remote new" {
		t.Fatalf("reselection should only preview the new range: %s", reopened.problem)
	}
}

func TestGitSafetyPushTargetsAndTags(t *testing.T) {
	upstream, _, root, run := gitPullRecoveryFixture(t)
	ctx := context.Background()
	run(root, "commit", "--allow-empty", "-m", "first")
	first := run(root, "rev-parse", "HEAD")
	run(root, "commit", "--allow-empty", "-m", "second")
	options := gitPushOptions{until: first, followTags: true}
	p, err := prepareGitPush(ctx, root, "refs/heads/main", "origin", "snapshot", options)
	workflowCheck(t, err)
	run(root, "tag", "-a", "after-review", first, "-m", "created after review")
	if result := runReviewedGitPush(ctx, p); result.fail == "" || run(upstream, "branch", "--list", "snapshot") != "" || run(upstream, "tag") != "" {
		t.Fatal("tag list changed after preview without blocking the push")
	}
	p, err = prepareGitPush(ctx, root, "refs/heads/main", "origin", "snapshot", options)
	workflowCheck(t, err)
	if len(p.tags) != 1 || p.tags[0].name != "after-review" || p.setUpstream {
		t.Fatalf("unexpected plan %+v", p)
	}
	if result := runReviewedGitPush(ctx, p); result.fail != "" {
		t.Fatal(result.fail)
	}
	if run(upstream, "rev-parse", "snapshot") != first || run(upstream, "tag") != "after-review" ||
		run(root, "rev-parse", "--abbrev-ref", "@{upstream}") != "origin/main" {
		t.Fatal("target, tags or tracking changed")
	}
}

func TestGitSafetyPullSource(t *testing.T) {
	ctx := context.Background()
	exe, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	upstream, _, root, run := gitPullRecoveryFixture(t)
	other := filepath.Join(t.TempDir(), "other")
	run(root, "clone", "--", upstream, other)
	run(other, "-c", "user.name=demo", "-c", "user.email=demo@example.invalid", "commit", "--allow-empty", "-m", "other source")
	p, err := prepareGitRepoPlan(ctx, gitRepoPlan{action: gitChoosePull, root: root, revision: "refs/remotes/origin/main"})
	workflowCheck(t, err)
	if p.sources["origin"].key == "" {
		t.Fatal("missing fetch address")
	}
	run(root, "remote", "set-url", "origin", other)
	if err := p.execute(ctx, exe); err == nil {
		t.Fatal("accepted changed fetch address")
	}
	input := gitPullSelection("main", "origin/main", p.sources["origin"])
	if result := runProjectGit(ctx, root, gitPull, input, nil, nil); result.fail == "" || run(root, "log", "-1", "--format=%s") != "base" {
		t.Fatal("regular pull accepted changed fetch address")
	}
}

func TestGitSafetyUpdateSettings(t *testing.T) {
	_, sources := gitRemoteSources("origin\thttps://user@example.invalid/team/demo.git?view=1 (fetch)\norigin\thttps://example.invalid/push (push)\n")
	if sources["origin"].label != "https://example.invalid/team/demo.git" {
		t.Fatal("fetch source shown with user information, query or push URL")
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	root := t.TempDir()
	m.addProjects(root)
	s := openTestSession(t, m)
	workflowCheck(t, s.Resize(900, 560))
	batch := &gitBatchUpdate{open: true, project: m.currentToolbarProject(), rebase: true}
	for _, name := range []string{"web", "api", "worker", "desktop", "common", "plugins", "docs"} {
		batch.rows = append(batch.rows, gitBatchRepository{root: filepath.Join(root, name), source: sources["origin"],
			branch: "main", tracking: "origin/main", known: true, selected: name == "web"})
	}
	m.gitBatch = batch
	workflowCheck(t, s.Frame())
	workflowCheck(t, s.Frame())
	if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(dir, "git-update-small.png")))
	}
	clickGitWorkflow(t, s, "更新设置")
	workflowCheck(t, s.Frame())
	if !batch.settings || batch.options.Rebase {
		t.Fatal("one-off rebase selection changed the default method")
	}
	batch.protected.SetText("release/*")
	clickGitWorkflow(t, s, "返回")
	if m.gitActivity.preferences.Protected != "" || !batch.rebase {
		t.Fatal("discarding settings changed preferences or one-off method")
	}
	clickGitWorkflow(t, s, "更新设置")
	workflowCheck(t, s.Frame())
	batch.protected.SetText("stable")
	clickGitWorkflow(t, s, "保存选项")
	if m.gitActivity.preferences.Protected != "stable" || batch.settings {
		t.Fatalf("settings not saved: %s", batch.problem)
	}
}
