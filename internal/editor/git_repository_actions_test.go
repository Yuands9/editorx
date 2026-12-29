package editor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitActivityPartialCommit(t *testing.T) {
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "a b.txt", "one\ntwo\nthree\nfour\nfive\nsix\n")
	writeGitWorkflowFile(t, root, "other", "outside\n")
	run("add", ".")
	run("commit", "-m", "start")
	writeGitWorkflowFile(t, root, "other", "staged\n")
	run("add", "other")
	value := "ONE\ntwo\nthree\ninsert\nfour\nfive\nSIX\n"
	writeGitWorkflowFile(t, root, "a b.txt", value)
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.root != "" })
	m.openGitPartial(filepath.Join(root, "a b.txt"), 1, 1)
	waitGitWorkflow(t, s, func() bool { return m.gitActivity.partial.read == nil })
	d := m.gitActivity.partial
	if d.problem != "" {
		t.Fatal(d.problem)
	}
	var otherTask gitTaskLines
	for i, r := range d.data.rows {
		if r.text == "+insert\n" {
			otherTask.Rows = append(otherTask.Rows, r.key)
		}
		if r.text == "+SIX\n" || r.text == "-six\n" {
			d.data.rows[i].selected = true
		}
	}
	d.message.SetText("partial")
	workflowCheck(t, s.Frame())
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(preview, "partial.png")))
	}
	clickGitWorkflow(t, s, "提交所选行")
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil })
	if got := run("show", "HEAD:a b.txt"); got != "ONE\ntwo\nthree\nfour\nfive\nSIX\n" {
		t.Fatalf("bad commit %q, %v / %v", got, m.tools.git.issue, m.tools.git.commitProblem)
	}
	if run("show", ":other") != "staged\n" || run("show", "HEAD:other") != "outside\n" || run("diff", "--cached", "--name-only") != "other\n" {
		t.Fatal("changed unrelated staging")
	}
	disk, err := os.ReadFile(filepath.Join(root, "a b.txt"))
	workflowCheck(t, err)
	if string(disk) != value {
		t.Fatal("worktree modified")
	}
	remaining, err := readGitPartial(context.Background(), filepath.Join(root, "a b.txt"))
	workflowCheck(t, err)
	next := &gitPartialDialog{data: remaining}
	next.loadTaskSelection(otherTask)
	if next.problem != "" || !strings.Contains(next.data.selectedPatch(), "+insert") {
		t.Fatalf("other task lost: %s", next.problem)
	}
	writeGitWorkflowFile(t, root, "a b.txt", strings.ReplaceAll(value, "insert", "changed"))
	next.data, err = readGitPartial(context.Background(), filepath.Join(root, "a b.txt"))
	workflowCheck(t, err)
	next.loadTaskSelection(otherTask)
	if next.problem == "" || next.data.selectedPatch() != "" {
		t.Fatal("outdated selection accepted")
	}
}

func TestGitActivityRepositoryPlans(t *testing.T) {
	ctx := context.Background()
	exe, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "a", "one\n")
	run("add", "a")
	run("commit", "-m", "one")
	base := strings.TrimSpace(run("rev-parse", "HEAD"))
	writeGitWorkflowFile(t, root, "a", "two\n")
	run("commit", "-am", "two")
	head := strings.TrimSpace(run("rev-parse", "HEAD"))
	prepare := func(action gitAction, revision string, paths ...string) gitRepoPlan {
		p, err := prepareGitRepoPlan(ctx, gitRepoPlan{action: action, root: root, revision: revision, paths: paths})
		workflowCheck(t, err)
		return p
	}
	tag, err := gitTagArgs(ctx, exe, root, gitCreateTag, "sample", []string{head, "annotation"})
	workflowCheck(t, err)
	run(tag...)
	if run("cat-file", "-t", "sample") != "tag\n" {
		t.Fatal("not an annotated tag")
	}
	undo := prepare(gitUndoLocal, head)
	reverse := prepare(gitReverseFile, head, "a")
	workflowCheck(t, reverse.execute(ctx, exe))
	if !strings.Contains(run("diff"), "+one") {
		t.Fatal("file not reverted")
	}
	restore := prepare(gitRestoreMany, "", "a")
	writeGitWorkflowFile(t, root, "a", "new\n")
	if restore.execute(ctx, exe) == nil {
		t.Fatal("replaced a newer change")
	}
	workflowCheck(t, prepare(gitRestoreMany, "", "a").execute(ctx, exe))
	workflowCheck(t, undo.execute(ctx, exe))
	if strings.TrimSpace(run("rev-parse", "HEAD")) != base || run("diff", "--name-only") != "a\n" {
		t.Fatal("undo discarded contents")
	}
	writeGitWorkflowFile(t, root, "a [1].tmp", "ignore")
	workflowCheck(t, prepare(gitIgnorePath, "", "a [1].tmp").execute(ctx, exe))
	if strings.Contains(run("status", "--porcelain"), "a [1].tmp") {
		t.Fatal("ignore failed")
	}
}

func TestGitActivityHistoryAndConsole(t *testing.T) {
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "file a", "one\ntwo\n")
	run("add", ".")
	run("commit", "-m", "initial")
	run("tag", "initial-release")
	writeGitWorkflowFile(t, root, "file a", "one\nsecond\n")
	run("commit", "-am", "second")
	ctx := context.Background()
	for _, q := range []gitLogQuery{{text: "initial-release"}, {scope: filepath.Join(root, "file a"), first: 1, last: 1}} {
		page, err := readGitLogPage(ctx, root, q)
		workflowCheck(t, err)
		if len(page.commits) != 1 || page.commits[0].subject != "initial" {
			t.Fatalf("bad history: %+v", page.commits)
		}
	}
	writeGitWorkflowFile(t, root, "file a", "new\none\nsecond\n")
	if _, err := readGitLogPage(ctx, root, gitLogQuery{scope: filepath.Join(root, "file a"), first: 1, last: 1}); err == nil {
		t.Fatal("local line shift ignored")
	}
	m := newIDEEditorApp()
	git, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	_, err = runGitCommand(m.gitCommandContext(ctx), git, root, "commit", "--allow-empty", "-m", "local-private-message")
	workflowCheck(t, err)
	lines := m.gitActivity.console.lines
	if len(lines) != 1 || !strings.Contains(lines[0], "git commit") || strings.Contains(lines[0], "local-private-message") {
		t.Fatal(lines)
	}
}

func TestGitActivityIndependentShelf(t *testing.T) {
	root, run := gitReviewFixture(t)
	ctx := context.Background()
	exe, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	writeGitWorkflowFile(t, root, "example", "one\n")
	run("add", ".")
	run("commit", "-m", "initial")
	writeGitWorkflowFile(t, root, "example", "saved\n")
	run("stash", "push", "-m", "keep")
	original := run("stash", "list")
	writeGitWorkflowFile(t, root, "example", "shelf\n")
	writeGitWorkflowFile(t, root, "added", "new\n")
	action := func(a gitAction, input string) gitResult {
		r := runProjectGit(ctx, root, a, input, nil, nil)
		if r.fail != "" {
			t.Fatalf("%s failed: %s", a, r.fail)
		}
		return r
	}
	action(gitShelfSave, "review")
	items := action(gitListStashes, "").items
	if len(items) != 6 || !strings.HasPrefix(items[3], gitShelfActive) || run("stash", "list") != original {
		t.Fatal(items)
	}
	files, err := readGitStashReview(ctx, root, items[3], items[4])
	workflowCheck(t, err)
	if len(files) != 2 {
		t.Fatal(files)
	}
	for _, f := range files {
		workflowCheck(t, restoreGitShelfFile(ctx, exe, root, f.revision, f.change.path))
		if f.change.path == "example" && !strings.Contains(run("diff"), "+shelf") {
			t.Fatal("tracked file missing")
		}
		if f.untracked && restoreGitShelfFile(ctx, exe, root, f.revision, f.change.path) == nil {
			t.Fatal("overwrote existing file")
		}
	}
	run("stash", "push", "-u", "-m", "external")
	action(gitStashApply, items[3]+"\x00"+items[4])
	applied := action(gitListStashes, "").items
	if len(applied) != 9 || !strings.HasPrefix(applied[6], gitShelfApplied) {
		t.Fatal(applied)
	}
	action(gitStashDrop, applied[6]+"\x00"+applied[7])
	if len(action(gitListStashes, "").items) != 6 {
		t.Fatal("failed to discard")
	}
}

func TestGitActivityCommitChecks(t *testing.T) {
	root, run := gitReviewFixture(t)
	ctx := context.Background()
	exe, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	rules := gitCommitChecks{Format: true, Imports: true, TODO: true, Prefix: "{branch}: ", ShortSubject: true}
	if rules.messageError("wrong", "main") == nil || rules.messageError("main: "+strings.Repeat("x", 80), "main") == nil {
		t.Fatal("rules ignored")
	}
	workflowCheck(t, rules.messageError("main: ok", "main"))
	identity := gitIdentity{"Demo User", "demo@example.invalid"}
	workflowCheck(t, identity.save(ctx, exe, root))
	if got := readGitIdentity(ctx, exe, root); got != identity {
		t.Fatal(got)
	}
	writeGitWorkflowFile(t, root, "a.json", "{\"a\":1}\n")
	writeGitWorkflowFile(t, root, "T.java", "import java.util.List;\nimport java.util.Date;\nclass T { List<Integer> list; }\n")
	a := gitCommitAttempt{action: gitCommitSelected, root: root, paths: []string{"a.json", "T.java"}}
	version, err := readGitCommitReviewVersion(ctx, exe, a)
	workflowCheck(t, err)
	a.reviewedVersion = &version
	changed, err := prepareGitSources(ctx, rules, a)
	workflowCheck(t, err)
	if changed != 2 {
		t.Fatalf("changed %d", changed)
	}
	if _, err := prepareGitSources(ctx, rules, a); err == nil {
		t.Fatal("stale snapshot")
	}
	run("add", ".")
	run("commit", "-m", "first")
	writeGitWorkflowFile(t, root, "T.java", "// TODO\n")
	if checkGitTODO(ctx, exe, a) == nil {
		t.Fatal("new TODO not detected")
	}
	a.action = gitCommit
	a.paths = nil
	workflowCheck(t, checkGitTODO(ctx, exe, a))
	run("add", "T.java")
	if checkGitTODO(ctx, exe, a) == nil {
		t.Fatal("staged TODO not detected")
	}
	if gitCommitTest(ctx, root, "unknown command") == nil {
		t.Fatal("unrecognized command")
	}
}
