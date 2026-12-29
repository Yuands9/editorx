package editor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitProtectPartialEOF(t *testing.T) {
	root, run := gitReviewFixture(t)
	file := filepath.Join(root, "lines.txt")
	writeGitWorkflowFile(t, root, "lines.txt", "x\na\nremoved\nstable\nb")
	run("add", ".")
	run("commit", "-m", "base")
	writeGitWorkflowFile(t, root, "lines.txt", "X\na\nstable\nb\nc\n")
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.root != "" })
	workflowCheck(t, s.Resize(900, 560))
	m.openGitPartial(file, 1, 2)
	workflowCheck(t, s.Frame())
	waitGitWorkflow(t, s, func() bool { return m.gitActivity.partial.read == nil })
	d := m.gitActivity.partial
	if patch := d.data.selectedPatch(); !strings.Contains(patch, "+X\n") || strings.Contains(patch, "-removed\n") {
		t.Fatalf("selection included the next deletion: %q", patch)
	}
	// Select only the insertion, leaving both the old EOF and all other hunks unchecked.
	for i, row := range d.data.rows {
		d.data.rows[i].selected = row.text == "+c\n"
	}
	d.message.SetText("last line")
	workflowCheck(t, s.Frame())
	clickGitWorkflow(t, s, "预览提交结果")
	waitGitWorkflow(t, s, func() bool { return d.previewRead == nil })
	if d.preview == nil || !strings.Contains(strings.Join(d.preview.committed, "\n"), "+b\n+c") || !strings.Contains(strings.Join(d.preview.remaining, "\n"), "-removed") {
		t.Fatalf("bad EOF preview: %+v %s", d.preview, d.problem)
	}
	if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(dir, "line-eof.png")))
	}
	clickGitWorkflow(t, s, "提交所选行")
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil })
	if got := run("show", "HEAD:lines.txt"); got != "x\na\nremoved\nstable\nb\nc\n" {
		t.Fatalf("wrong committed lines %q", got)
	}
}

func TestGitScopePartialHook(t *testing.T) {
	ctx := context.Background()
	exe, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "lines.txt", "a\r\nb\r\nc\r\n")
	run("add", ".")
	run("commit", "-m", "base")
	before := run("rev-parse", "HEAD")
	writeGitWorkflowFile(t, root, "lines.txt", "a\r\nB")
	writeGitWorkflowFile(t, root, "other", "staged\n")
	run("add", "other")
	d, err := readGitPartial(ctx, filepath.Join(root, "lines.txt"))
	workflowCheck(t, err)
	for i, row := range d.rows {
		d.rows[i].selected = row.number == 2 && !row.header
	}
	location, err := readGitCommitLocation(ctx, exe, root)
	workflowCheck(t, err)
	location.partial = d.selectedPatch()
	hooks := t.TempDir()
	run("config", "core.hooksPath", hooks)
	workflowCheck(t, os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\ngit add -- lines.txt\n"), 0700))
	committed, err := commitSelectedGitFiles(ctx, exe, location, "only B", []string{"lines.txt"}, false)
	if committed || err == nil || run("rev-parse", "HEAD") != before || run("show", ":other") != "staged\n" {
		t.Fatalf("unexpected commit after restaging: %v %v", committed, err)
	}
	workflowCheck(t, os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\nexit 0\n"), 0700))
	workflowCheck(t, os.WriteFile(filepath.Join(hooks, "commit-msg"), []byte("#!/bin/sh\nprintf '\\nchecked\\n' >> \"$1\"\n"), 0700))
	committed, err = commitSelectedGitFiles(ctx, exe, location, "only B", []string{"lines.txt"}, false)
	workflowCheck(t, err)
	if !committed || run("show", "HEAD:lines.txt") != "a\r\nB\r\nc\r\n" || !strings.Contains(run("log", "-1", "--format=%B"), "checked") || run("diff", "--cached", "--name-only") != "other\n" {
		t.Fatal("changed line endings, lost commit hook or altered unrelated index entry")
	}
}

func TestGitScopeResetCaseTree(t *testing.T) {
	root, run := gitReviewFixture(t)
	if projectPathModeFor(root).caseSensitive {
		t.Skip("requires a case-insensitive filesystem")
	}
	exe, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	writeGitWorkflowFile(t, root, "base", "example\n")
	run("add", ".")
	run("commit", "-m", "base")
	blob := strings.TrimSpace(run("rev-parse", "HEAD:base"))
	run("config", "core.ignorecase", "false")
	for _, path := range []string{"sample", "sample/child"} {
		run("update-index", "--add", "--cacheinfo", "100644,"+blob+",Sample")
		run("update-index", "--add", "--cacheinfo", "100644,"+blob+","+path)
		run("commit", "-m", "case pair")
		target := strings.TrimSpace(run("rev-parse", "HEAD"))
		run("add", "-u")
		run("commit", "-m", "clean")
		head := run("rev-parse", "HEAD")
		p, err := prepareGitRepoPlan(context.Background(), gitRepoPlan{action: gitResetTo, root: root, revision: target})
		workflowCheck(t, err)
		p.mode = "hard"
		if !strings.Contains(p.resetProblem, "Sample") || p.execute(context.Background(), exe) == nil || run("rev-parse", "HEAD") != head || run("status", "--short") != "" {
			t.Fatalf("unsafe target %s: %s", path, p.resetProblem)
		}
	}
}

func TestGitScopeResumeFixup(t *testing.T) {
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "mine.conf", "template\n")
	writeGitWorkflowFile(t, root, "work", "one\n")
	run("add", ".")
	run("commit", "-m", "base")
	run("commit", "--allow-empty", "-m", "target")
	target := strings.TrimSpace(run("rev-parse", "HEAD"))
	run("rm", "mine.conf")
	writeGitWorkflowFile(t, root, ".gitignore", "*.conf\n")
	run("add", ".")
	run("commit", "-m", "ignore file")
	writeGitWorkflowFile(t, root, "work", "two\n")
	run("add", "work")
	hooks := t.TempDir()
	run("config", "core.hooksPath", hooks)
	workflowCheck(t, os.WriteFile(filepath.Join(hooks, "post-commit"), []byte("#!/bin/sh\nprintf 'local\\n' > mine.conf\n"), 0700))
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.root != "" })
	m.openGitRepoAction(gitFixup, root, target)
	workflowCheck(t, s.Frame())
	waitGitWorkflow(t, s, func() bool { return m.gitActivity.action.read == nil })
	m.runGitRepoPlan(m.gitActivity.action)
	workflowCheck(t, s.Frame())
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil })
	items := m.gitOperations.items
	if len(items) == 0 || items[len(items)-1].next != gitNoticeFixup {
		t.Fatalf("missing recovery: %s", m.tools.git.issue)
	}
	n := items[len(items)-1]
	if n.fixup.head != strings.TrimSpace(run("rev-parse", "HEAD")) || !strings.Contains(n.problem, n.fixup.head[:8]) {
		t.Fatalf("missing fixup hash: %s", n.problem)
	}
	run("config", "--unset", "core.hooksPath")
	workflowCheck(t, os.Rename(filepath.Join(root, "mine.conf"), filepath.Join(t.TempDir(), "backup")))
	m.followGitNotice(n)
	workflowCheck(t, s.Frame())
	if !strings.Contains(m.gitActivity.action.plan.pausedReason, "mine.conf") {
		t.Fatal("missing original blocking file")
	}
	if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(dir, "resume.png")))
	}
	clickGitWorkflow(t, s, "重新检查")
	waitGitWorkflow(t, s, func() bool { return m.gitActivity.action.read == nil })
	if p := m.gitActivity.action.plan; p.pausedReason != "" || p.resetProblem != "" {
		t.Fatalf("fixup still blocked: %s %s", p.pausedReason, p.resetProblem)
	}
	m.gitActivity.action.confirmed = true
	workflowCheck(t, s.Frame())
	clickGitWorkflow(t, s, "继续追加")
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil })
	if m.tools.git.issue != "" || run("log", "--format=%s") != "ignore file\ntarget\nbase\n" || run("show", "HEAD^:work") != "two\n" {
		t.Fatalf("unexpected history after resume: %s", m.tools.git.issue)
	}
}

func TestGitProtectReplayPaths(t *testing.T) {
	ctx := context.Background()
	exe, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "work", "one\n")
	writeGitWorkflowFile(t, root, ".gitignore", "*.conf\n")
	run("add", ".")
	run("commit", "-m", "base")
	run("commit", "--allow-empty", "-m", "target")
	target := strings.TrimSpace(run("rev-parse", "HEAD"))
	writeGitWorkflowFile(t, root, "Local.conf", "template\n")
	run("add", "-f", "Local.conf")
	run("commit", "-m", "intermediate template")
	template := strings.TrimSpace(run("rev-parse", "HEAD"))
	run("rm", "--", "Local.conf")
	run("commit", "-m", "remove template")
	head := run("rev-parse", "HEAD")
	reset, err := prepareGitRepoPlan(ctx, gitRepoPlan{action: gitResetTo, root: root, revision: template})
	workflowCheck(t, err)
	reset.mode = "hard"
	writeGitWorkflowFile(t, root, "local.conf", "mine\n")
	name := "local.conf"
	if _, err := os.Stat(filepath.Join(root, "Local.conf")); os.IsNotExist(err) {
		name = "Local.conf"
		workflowCheck(t, os.Rename(filepath.Join(root, "local.conf"), filepath.Join(root, name)))
	}
	if err := reset.execute(ctx, exe); err == nil || !strings.Contains(err.Error(), "Local.conf") {
		t.Fatalf("case alias accepted: %v", err)
	}
	writeGitWorkflowFile(t, root, "work", "two\n")
	run("add", "work")
	p, err := prepareGitRepoPlan(ctx, gitRepoPlan{action: gitFixup, root: root, revision: target})
	workflowCheck(t, err)
	if !strings.Contains(p.resetProblem, "Local.conf") || len(p.replayTitles) != 2 || !strings.Contains(p.detail, "work") {
		t.Fatalf("missing replay warning: %+v", p)
	}
	if err := p.execute(ctx, exe); err == nil || !strings.Contains(err.Error(), "Local.conf") {
		t.Fatalf("replay accepted a local file: %v", err)
	}
	disk, err := os.ReadFile(filepath.Join(root, name))
	workflowCheck(t, err)
	if string(disk) != "mine\n" || run("rev-parse", "HEAD") != head || run("show", ":work") != "two\n" {
		t.Fatal("blocked operation modified disk, HEAD or index")
	}
}

func TestGitProtectKeepIndex(t *testing.T) {
	ctx := context.Background()
	exe, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "work", "base\n")
	run("add", ".")
	run("commit", "-m", "base")
	base := strings.TrimSpace(run("rev-parse", "HEAD"))
	run("commit", "--allow-empty", "-m", "later")
	writeGitWorkflowFile(t, root, "work", "index\n")
	run("add", "work")
	writeGitWorkflowFile(t, root, "work", "disk\n")
	p, err := prepareGitRepoPlan(ctx, gitRepoPlan{action: gitResetTo, root: root, revision: base})
	workflowCheck(t, err)
	p.mode = "keep"
	if len(p.indexOnly) != 1 || p.execute(ctx, exe) == nil || run("show", ":work") != "index\n" {
		t.Fatal("keep did not protect the staged version")
	}
	p.discardIndex = true
	workflowCheck(t, p.execute(ctx, exe))
	disk, err := os.ReadFile(filepath.Join(root, "work"))
	workflowCheck(t, err)
	if string(disk) != "disk\n" || run("show", ":work") != "base\n" {
		t.Fatal("unexpected result after confirmed reset")
	}
}
