package editor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitActivityUpdateCommitAndRecovery(t *testing.T) {
	upstream, remote, root, run := gitPullRecoveryFixture(t)
	writeGitWorkflowFile(t, upstream, "index.txt", "remote 1\n")
	remote("commit", "-am", "remote one")
	writeGitWorkflowFile(t, upstream, "index.txt", "remote 2\n")
	remote("commit", "-am", "remote two")
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	s := openTestSession(t, m)
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.tracking != "" })
	m.openGitUpdateOptions()
	waitGitWorkflow(t, s, func() bool { return m.gitBatch != nil && m.gitBatch.read == nil && len(m.gitBatch.rows) == 1 })
	if !m.gitBatch.rows[0].selected {
		t.Fatal("active repository not selected")
	}
	clickGitWorkflow(t, s, "更新 1 个仓库")
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil && len(m.gitOperations.items) > 0 })
	notice := m.gitOperations.items[len(m.gitOperations.items)-1]
	if notice.next != gitNoticeUpdate || notice.report.commits != 2 || notice.report.files != 1 {
		t.Fatalf("update notice: %+v", notice)
	}
	clickGitWorkflow(t, s, "查看本次更新")
	waitGitWorkflow(t, s, func() bool {
		log := m.gitActivity.report
		return log != nil && log.log == nil && len(log.commits) == 2 && log.files == nil && m.tools.git.request == nil
	})
	if len(m.gitActivity.report.changes) != 1 || m.gitActivity.report.changes[0].path != "index.txt" {
		t.Fatal("update file missing")
	}
	clickGitWorkflow(t, s, "全部文件")
	waitGitWorkflow(t, s, func() bool {
		files := m.gitActivity.reportFiles
		return m.gitActivity.allFiles && files != nil && files.data != nil
	})
	if files := m.gitActivity.reportFiles; files.parent != notice.report.base || files.revision != notice.report.head {
		t.Fatal("aggregate diff changed the update range")
	}
	clickGitWorkflow(t, s, "本次提交")
	waitGitWorkflow(t, s, func() bool { return !m.gitActivity.allFiles })
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(preview, "git-update-activity.png")))
	}
	writeGitWorkflowFile(t, root, "merge.txt", "my local changes\n")
	m.startGit(gitCommitSelected, "local changes", []string{"merge.txt"})
	if m.tools.git.request == nil || m.tools.git.requestAction != gitCommitSelected {
		t.Fatal("local commit did not start")
	}
	workflowCheck(t, s.Frame())
	t.Cleanup(func() {
		if t.Failed() {
			git := &m.tools.git
			t.Logf("commit follow-up diagnostics: pending=%t action=%s notices=%d issue=%q commitProblem=%q HEAD=%q",
				git.request != nil, git.requestAction, len(m.gitOperations.items), git.issue, git.commitProblem, run(root, "rev-parse", "HEAD"))
		}
	})
	waitGitWorkflow(t, s, func() bool { return m.tools.git.request == nil && len(m.gitOperations.items) >= 2 })
	last := m.gitOperations.items[len(m.gitOperations.items)-1]
	if last.next != gitNoticePush || last.report.head != run(root, "rev-parse", "HEAD") {
		t.Fatalf("missing push follow up: %+v", last)
	}
	writeGitWorkflowFile(t, upstream, "index.txt", "newer\n")
	remote("commit", "-am", "remote three")
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(preview, "git-receipt.png")))
	}
	clickGitWorkflow(t, s, "预览推送至此提交")
	waitGitWorkflow(t, s, func() bool {
		d := m.workspaceToolbar.git.confirm
		return d != nil && d.push.options.until == last.report.head && d.push.notice.next == gitNoticeComparePush
	})
	clickGitWorkflow(t, s, "改为推送最新提交")
	waitGitWorkflow(t, s, func() bool {
		d := m.workspaceToolbar.git.confirm
		return d != nil && d.push.notice.next == gitNoticeComparePush
	})
	clickGitWorkflow(t, s, "变基更新")
	waitGitWorkflow(t, s, func() bool { d := m.workspaceToolbar.git.confirm; return d != nil && d.push.plan != nil })
	plan := m.workspaceToolbar.git.confirm.push.plan
	if len(plan.commits) != 1 || plan.commits[0].subject != "local changes" || plan.report.files != 1 {
		t.Fatalf("wrong review after rebase: %+v", plan)
	}
	clickGitWorkflow(t, s, "汇总文件")
	waitGitWorkflow(t, s, func() bool { r := m.workspaceToolbar.git.confirm.push; return r.summary && r.diff.data != nil })
	if run(root, "rev-parse", "HEAD") == run(upstream, "rev-parse", "HEAD") {
		t.Fatal("recovery pushed without confirmation")
	}
	clickGitWorkflow(t, s, "取消")
	m.openGitReport(notice)
	waitGitWorkflow(t, s, func() bool { return m.gitActivity.report.log == nil })
	if len(m.gitActivity.report.commits) != 2 || m.gitActivity.report.commits[0].subject != "remote two" {
		t.Fatal("old report changed after rebase")
	}
}

func TestGitActivityProtectedAndLimitedPush(t *testing.T) {
	upstream, remote, root, run := gitPullRecoveryFixture(t)
	ctx := context.Background()
	run(root, "switch", "-c", "work")
	run(root, "commit", "--allow-empty", "-m", "first")
	first := run(root, "rev-parse", "HEAD")
	run(root, "tag", "-a", "release-test", "-m", "release")
	run(root, "commit", "--allow-empty", "-m", "second")
	plan, err := prepareGitPush(ctx, root, "refs/heads/work", "origin", "work", gitPushOptions{until: first, followTags: true})
	workflowCheck(t, err)
	if result := runReviewedGitPush(ctx, plan); result.fail != "" || result.report == nil || result.report.head != first {
		t.Fatalf("limited push: %+v", result)
	}
	if run(upstream, "rev-parse", "work") != first || run(upstream, "rev-parse", "release-test^{}") != first {
		t.Fatal("unexpected published range or tag")
	}
	remote("commit", "--allow-empty", "-m", "remote")
	remote("branch", "-f", "work", "HEAD")
	run(root, "fetch")
	for _, target := range []string{"main", "work"} {
		if _, err := prepareGitPush(ctx, root, "refs/heads/work", "origin", target, gitPushOptions{force: true, protected: "wo*"}); err == nil {
			t.Fatal("protected target accepted")
		}
	}
	plan, err = prepareGitPush(ctx, root, "refs/heads/work", "origin", "work", gitPushOptions{force: true})
	workflowCheck(t, err)
	if plan.replaced != 1 {
		t.Fatalf("expected one displaced commit: %+v", plan)
	}
	remote("commit", "--allow-empty", "-m", "subsequent")
	remote("branch", "-f", "work", "HEAD")
	if result := runReviewedGitPush(ctx, plan); result.fail == "" {
		t.Fatal("stale force push accepted")
	}
	run(root, "fetch")
	plan, err = prepareGitPush(ctx, root, "refs/heads/work", "origin", "work", gitPushOptions{force: true})
	workflowCheck(t, err)
	if result := runReviewedGitPush(ctx, plan); result.fail != "" || run(upstream, "rev-parse", "work") != run(root, "rev-parse", "HEAD") {
		t.Fatal("lease push failed", result.fail)
	}
	if got := gitWebLink("git@github.com:org/project.git", "file", first, "a b/中文.md"); !strings.HasPrefix(got, "https://github.com/org/project/blob/"+first+"/a%20b/") {
		t.Fatal(got)
	}
}
