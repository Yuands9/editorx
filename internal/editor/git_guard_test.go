package editor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestGitGuardUpdateBackup(t *testing.T) {
	up, remote, root, run := gitPullRecoveryFixture(t)
	writeGitWorkflowFile(t, up, ".gitignore", "*.local\n")
	remote("add", ".gitignore")
	remote("commit", "-m", "ignore preferences")
	run(root, "pull", "--ff-only")
	const name = "custom.local"
	writeGitWorkflowFile(t, root, name, "mine\n")
	writeGitWorkflowFile(t, up, name, "incoming\n")
	remote("add", "-f", name)
	remote("commit", "-m", "track preferences")
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	g := &m.tools.git
	waitGitWorkflow(t, s, func() bool { return g.request == nil && g.snapshot.tracking != "" })
	workflowCheck(t, s.Resize(900, 560))
	m.startGit(gitPull, "", nil)
	workflowCheck(t, s.Frame())
	waitGitWorkflow(t, s, func() bool { return g.request == nil })
	if !g.pullBlock.open || !g.pullBlock.collision || !slices.Equal(g.pullBlock.paths, []string{name}) {
		t.Fatalf("missing ignored file warning: %s %v", g.issue, g.pullBlock.paths)
	}
	if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(dir, "ignored-local.png")))
	}
	if _, err := moveGitLocalBackup(root, name, root); err == nil {
		t.Fatal("accepted a backup inside the repository")
	}
	folder := t.TempDir()
	run(root, "add", "-f", name)
	if _, err := moveGitLocalBackup(root, name, folder); err == nil {
		t.Fatal("moved a file added to the index while choosing a folder")
	}
	run(root, "restore", "--staged", "--", name)
	dir, err := moveGitLocalBackup(root, name, folder)
	workflowCheck(t, err)
	g.pullBlock.backups = map[string]string{name: dir}
	workflowCheck(t, s.Frame())
	clickGitWorkflow(t, s, "重新检查并更新")
	waitGitWorkflow(t, s, func() bool { return g.request == nil })
	local, err := os.ReadFile(filepath.Join(dir, name))
	workflowCheck(t, err)
	incoming, err := os.ReadFile(filepath.Join(root, name))
	workflowCheck(t, err)
	if string(local) != "mine\n" || string(incoming) != "incoming\n" || g.issue != "" || g.pullBlock.open {
		t.Fatalf("backup %q, updated file %q, issue %q", local, incoming, g.issue)
	}
}

func TestGitGuardRemoteMapping(t *testing.T) {
	ctx := context.Background()
	_, remote, root, run := gitPullRecoveryFixture(t)
	git, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	run(root, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/custom/*")
	remote("branch", "release-x")
	remote("branch", "custom/release-x")
	remote("branch", "feature")
	run(root, "fetch", "origin")
	plan := gitRepoPlan{action: gitDeleteRemoteBranch, root: root, revision: "refs/remotes/origin/custom/release-x"}
	p, err := prepareGitRepoPlan(ctx, plan)
	workflowCheck(t, err)
	run(root, "config", "--add", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	if p.execute(ctx, git) == nil || remote("branch", "--list", "release-x") == "" {
		t.Fatal("deleted a branch after its mapping became ambiguous")
	}
	run(root, "config", "--replace-all", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/custom/*")
	workflowCheck(t, p.execute(ctx, git))
	if remote("branch", "--list", "release-x") != "" || remote("branch", "--list", "custom/release-x") == "" {
		t.Fatal("deleted wrong branch despite equal commit IDs")
	}
	run(root, "switch", "--no-track", "-c", "custom/feature")
	run(root, "commit", "--allow-empty", "-m", "first push")
	push, err := readGitPushPlan(ctx, root, "refs/heads/custom/feature", "origin", "custom/feature")
	workflowCheck(t, err)
	if r := runReviewedGitPush(ctx, push); r.fail != "" {
		t.Fatal(r.fail)
	}
	mapping, err := readGitUpstream(ctx, git, root, push.ref)
	workflowCheck(t, err)
	if mapping.remote != "origin" || mapping.ref != "refs/heads/custom/feature" || mapping.local != "refs/remotes/origin/custom/custom/feature" {
		t.Fatalf("wrong upstream for next push: %+v", mapping)
	}
	run(root, "commit", "--allow-empty", "-m", "next push")
	if r := runProjectGit(ctx, root, gitPush, "origin", nil, nil); r.fail != "" {
		t.Fatal(r.fail)
	}
	if remote("log", "-1", "--format=%s", "custom/feature") != "next push\n" || remote("log", "-1", "--format=%s", "feature") != "base\n" {
		t.Fatal("second push went to the wrong branch")
	}
	status, err := readGitStatus(ctx, git, root)
	workflowCheck(t, err)
	selection := gitPullSelection(status.branch, status.tracking, status.trackingSource())
	run(root, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/custom/custom/*")
	run(root, "config", "branch.custom/feature.merge", "refs/heads/feature")
	if r := runProjectGit(ctx, root, gitPull, selection, nil, nil); r.fail == "" {
		t.Fatal("pull accepted remapping the same tracking name to a different remote branch")
	}
}

func TestGitGuardCommitHook(t *testing.T) {
	for _, mode := range []string{"files", "staged", "fixup", "amend"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			root, run := gitReviewFixture(t)
			git, err := exec.LookPath(toolName("git.exe"))
			workflowCheck(t, err)
			writeGitWorkflowFile(t, root, "work", "base\n")
			run("add", "work")
			run("commit", "-m", "base")
			run("commit", "--allow-empty", "-m", "target")
			target := strings.TrimSpace(run("rev-parse", "HEAD"))
			if mode == "fixup" {
				run("commit", "--allow-empty", "-m", "later")
			}
			before := run("rev-parse", "HEAD")
			writeGitWorkflowFile(t, root, "work", "selected\n")
			if mode != "files" {
				run("add", "work")
			}
			index := run("write-tree")
			hooks := t.TempDir()
			run("config", "core.hooksPath", hooks)
			script := "#!/bin/sh\necho extra > other.txt\ngit add -- other.txt\n"
			workflowCheck(t, os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte(script), 0700))
			var issue string
			switch mode {
			case "files":
				issue = runProjectGit(ctx, root, gitCommitSelected, "only work", []string{"work"}, nil).fail
			case "staged":
				issue = runProjectGit(ctx, root, gitCommit, "only staged", nil, nil).fail
			default:
				p, err := prepareGitRepoPlan(ctx, gitRepoPlan{root: root, action: gitFixup, revision: target})
				workflowCheck(t, err)
				if err := p.execute(ctx, git); err != nil {
					issue = err.Error()
				}
			}
			if !strings.Contains(issue, "other.txt") || run("rev-parse", "HEAD") != before || run("write-tree") != index {
				t.Fatalf("hook should stop before committing: %q, %s", issue, run("status", "--short"))
			}
		})
	}
}

func TestGitGuardBatchRetry(t *testing.T) {
	for _, mode := range []string{"single", "multiple"} {
		t.Run(mode, func(t *testing.T) {
			first, remote, root, run := gitPullRecoveryFixture(t)
			second := filepath.Join(t.TempDir(), "second")
			run(root, "clone", "--", first, second)
			run(second, "config", "receive.denyCurrentBranch", "refuse")
			remote("switch", "-c", "standby")
			if mode == "multiple" {
				run(root, "remote", "set-url", "--add", "--push", "origin", first)
			}
			run(root, "remote", "set-url", "--add", "--push", "origin", second)
			run(root, "commit", "--allow-empty", "-m", "reviewed")
			reviewed := run(root, "rev-parse", "HEAD")
			m := newIDEEditorApp()
			m.dataDirectory = t.TempDir()
			m.addProjects(root)
			m.openProjectGit(root)
			s := openTestSession(t, m)
			waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.tracking != "" })
			workflowCheck(t, s.Resize(900, 560))
			m.tools.repositories.byProject = map[string][]string{m.currentToolbarProject(): {root}}
			m.openGitPushBatch()
			workflowCheck(t, s.Frame())
			waitGitWorkflow(t, s, func() bool { return m.gitActivity.pushBatch.read == nil })
			b := m.gitActivity.pushBatch
			row := b.rows[0]
			row.checked = true
			workflowCheck(t, s.Frame())
			clickGitWorkflow(t, s, "确认推送 1 个仓库")
			waitGitWorkflow(t, s, func() bool { return b.push == nil && len(b.queue) == 0 })
			if row.problem == "" || mode == "multiple" && run(first, "rev-parse", "main") != reviewed || run(second, "rev-parse", "main") == reviewed {
				t.Fatalf("expected an incomplete push, got %q", row.problem)
			}
			run(root, "commit", "--allow-empty", "-m", "not reviewed")
			run(second, "switch", "-c", "standby")
			clickGitWorkflow(t, s, "单独预览")
			waitGitWorkflow(t, s, func() bool {
				dialog := m.workspaceToolbar.git.confirm
				return dialog != nil && dialog.push.read == nil
			})
			r := m.workspaceToolbar.git.confirm.push
			if r.plan == nil || r.plan.head != reviewed || !slices.Equal(r.plan.endpoints, []string{second}) || r.options.retry == nil {
				t.Fatalf("retry did not keep its original scope: %s", r.problem)
			}
			clickGitWorkflow(t, s, gitPushCount(r.plan.report.commits, len(r.plan.tags)))
			waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil })
			if run(second, "rev-parse", "main") != reviewed || mode == "multiple" && run(first, "rev-parse", "main") != reviewed {
				t.Fatal("batch retry included a later commit")
			}
		})
	}
}

func TestGitGuardLinePreview(t *testing.T) {
	root, run := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "sample.txt", "first\nmiddle\nlast\n")
	run("add", ".")
	run("commit", "-m", "base")
	writeGitWorkflowFile(t, root, "sample.txt", "++ TODO "+strings.Repeat("long text ", 18)+"\nmiddle\ndraft\n")
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.root != "" })
	workflowCheck(t, s.Resize(900, 560))
	m.openGitPartial(filepath.Join(root, "sample.txt"), 1, 1)
	workflowCheck(t, s.Frame())
	d := m.gitActivity.partial
	waitGitWorkflow(t, s, func() bool { return d.read == nil })
	if err := checkGitTODO(context.Background(), "", gitCommitAttempt{partial: d.data.selectedPatch()}); err == nil {
		t.Fatal("missed ++ TODO in a diff hunk")
	}
	d.message.SetText("one line")
	workflowCheck(t, s.Frame())
	clickGitWorkflow(t, s, "预览提交结果")
	waitGitWorkflow(t, s, func() bool { return d.previewRead == nil })
	p := d.preview
	if p == nil || p.added != [2]int{1, 1} || p.removed != [2]int{1, 1} {
		t.Fatalf("wrong line counts: %+v, %s", p, d.problem)
	}
	clickGitWorkflow(t, s, "展开长行 · 本次提交")
	if !strings.Contains(p.expanded[0], "++ TODO") {
		t.Fatal("long line was not expanded")
	}
	if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(dir, "long-line.png")))
	}
	clickGitWorkflow(t, s, "展开长行 · 保留在工作区")
	if !strings.Contains(p.expanded[1], "++ TODO") {
		t.Fatal("long context line was not expanded on the right")
	}
	clickGitWorkflow(t, s, "收起长行 · 本次提交")
	clickGitWorkflow(t, s, "收起长行 · 保留在工作区")
	if p.expanded != [2]string{} {
		t.Fatal("long line was not collapsed")
	}
}

func TestGitGuardRebaseKeepsOtherBranch(t *testing.T) {
	upstream, remote, root, run := gitPullRecoveryFixture(t)
	writeGitWorkflowFile(t, root, "mine.txt", "local\n")
	run(root, "add", "mine.txt")
	run(root, "commit", "-m", "local")
	run(root, "branch", "keep")
	old := run(root, "rev-parse", "keep")
	writeGitWorkflowFile(t, upstream, "index.txt", "incoming\n")
	remote("commit", "-am", "incoming")
	run(root, "config", "rebase.updateRefs", "true")
	result := runProjectGit(context.Background(), root, gitPullRebase, "", nil, nil)
	if result.fail != "" || run(root, "rev-parse", "keep") != old ||
		run(root, "rev-parse", "HEAD") == old || run(root, "show", "HEAD:index.txt") != "incoming" ||
		run(root, "show", "HEAD:mine.txt") != "local" {
		t.Fatalf("rebase did not stay on main: %s", result.fail)
	}
}

func TestGitGuardRelativePushAddress(t *testing.T) {
	root, run := gitReviewFixture(t)
	actual := filepath.Join(root, "mirror")
	unrelated := t.TempDir()
	run("init", "--bare", actual)
	run("init", "--bare", unrelated)
	run("remote", "add", "origin", actual)
	run("remote", "add", "mirror", unrelated)
	run("config", "remote.origin.pushurl", "mirror")
	run("commit", "--allow-empty", "-m", "reviewed")
	ctx := context.Background()
	git, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	_, addresses, err := reviewedGitEndpoints(ctx, git, root, "origin", "")
	workflowCheck(t, err)
	plan, err := prepareGitPush(ctx, root, "refs/heads/main", "origin", "topic", gitPushOptions{addressKey: addresses[0].key})
	workflowCheck(t, err)
	if result := runReviewedGitPush(ctx, plan); result.fail != "" {
		t.Fatal(result.fail)
	}
	if oid := strings.TrimSpace(run("-C", actual, "rev-parse", "refs/heads/topic")); oid != plan.head ||
		run("-C", unrelated, "branch", "--list", "topic") != "" {
		t.Fatal("push addressed the remote named mirror instead of the relative path")
	}
	if runtime.GOOS == "windows" {
		volume := filepath.VolumeName(actual)
		if len(volume) == 2 && volume[1] == ':' {
			// Git for Windows also accepts /c/... using the MSYS drive syntax.
			msys := "/" + strings.ToLower(volume[:1]) + filepath.ToSlash(strings.TrimPrefix(actual, volume))
			run("config", "remote.origin.pushurl", msys)
			endpoints, err := gitPushEndpoints(ctx, git, root, "origin")
			workflowCheck(t, err)
			if !slices.Equal(endpoints, []string{msys}) {
				t.Fatalf("changed rooted Git for Windows address: %v", endpoints)
			}
			tip, err := gitPushRemoteHead(ctx, git, root, plan.target, endpoints)
			workflowCheck(t, err)
			if tip != plan.head {
				t.Fatal("could not read the branch using its rooted address")
			}
		}
	}
}

func TestGitGuardCommitLockRechecksSelection(t *testing.T) {
	for _, staged := range []bool{false, true} {
		root, run := gitReviewFixture(t)
		run("commit", "--allow-empty", "-m", "base")
		before := run("rev-parse", "HEAD")
		writeGitWorkflowFile(t, root, "chosen.txt", "reviewed\n")
		run("add", "chosen.txt")
		ctx := context.Background()
		git, err := exec.LookPath(toolName("git.exe"))
		workflowCheck(t, err)
		attempt := gitCommitAttempt{root: root, paths: []string{"chosen.txt"}, action: gitCommitSelected}
		if staged {
			attempt.action = gitCommit
		}
		version, err := readGitCommitReviewVersion(ctx, git, attempt)
		workflowCheck(t, err)
		location, err := readGitCommitLocation(ctx, git, root)
		workflowCheck(t, err)
		location.staged, location.reviewed = staged, &version
		if staged {
			writeGitWorkflowFile(t, root, "extra.txt", "unreviewed\n")
			run("add", "extra.txt")
		} else {
			writeGitWorkflowFile(t, root, "chosen.txt", "unreviewed\n")
		}
		index := run("write-tree")
		committed, err := commitSelectedGitFiles(ctx, git, location, "reviewed", attempt.paths, false)
		if committed || err == nil || !strings.Contains(err.Error(), "提交内容已变化") ||
			run("rev-parse", "HEAD") != before || run("write-tree") != index {
			t.Fatalf("commit accepted a changed selection (staged=%t): %v", staged, err)
		}
	}
}
