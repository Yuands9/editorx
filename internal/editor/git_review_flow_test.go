package editor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func confirmTestGitCommit(t *testing.T, m *editorApp, session *headless.Session) {
	t.Helper()
	if err := session.WaitFor(func(app.Snapshot) bool {
		return m.tools.git.commitReview != nil && m.tools.git.commitReview.attempt.reviewedVersion != nil && m.tools.git.request == nil
	}, 25*time.Second); err != nil {
		t.Fatalf("commit review unavailable: %v, %#v", err, m.tools.git.commitReview)
	}
	if err := session.ClickLabel("button:确认提交"); err != nil {
		t.Fatal(err)
	}
}

func confirmTestGitPush(t *testing.T, m *editorApp, session *headless.Session) {
	t.Helper()
	// Commit and push preview are separate operations. Wait for the commit
	// before timing the preview, and report preflight failures directly.
	waitGitWorkflow(t, session, func() bool { return m.tools.git.request == nil })
	if m.workspaceToolbar.git.confirm == nil {
		t.Fatalf("push review did not open: %s %s", m.tools.git.issue, m.tools.git.commitProblem)
	}
	if err := session.WaitFor(func(app.Snapshot) bool {
		dialog := m.workspaceToolbar.git.confirm
		return dialog != nil && dialog.push != nil && dialog.push.plan != nil &&
			len(dialog.push.plan.commits) > 0 && dialog.push.diff.data != nil
	}, 20*time.Second); err != nil {
		dialog := m.workspaceToolbar.git.confirm
		if dialog != nil && dialog.push != nil {
			t.Fatalf("push review unavailable: %v, %s", err, dialog.push.problem)
		}
		t.Fatalf("push review unavailable: %v (%s)", err, m.tools.git.issue)
	}
	if directory := os.Getenv("VIVA_PREVIEW_DIR"); directory != "" {
		if err := session.Screenshot(filepath.Join(directory, "git-push-review.png")); err != nil {
			t.Fatal(err)
		}
	}
	count := m.workspaceToolbar.git.confirm.push.plan.report.commits
	if err := session.ClickLabel(fmt.Sprintf("button:推送 %d 条提交", count)); err != nil {
		t.Fatal(err)
	}
}

func TestReviewedGitPushRejectsChangedDestinationAndHead(t *testing.T) {
	root, git := gitReviewFixture(t)
	gitPath, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		t.Fatal(err)
	}
	remote := t.TempDir()
	ctx := context.Background()
	if _, err := runGitCommand(ctx, gitPath, remote, "init", "--bare", "--initial-branch=main"); err != nil {
		t.Fatal(err)
	}
	git("commit", "--allow-empty", "-m", "base")
	git("remote", "add", "origin", remote)
	git("push", "origin", "main")
	git("commit", "--allow-empty", "-m", "first outgoing")
	git("commit", "--allow-empty", "-m", "second outgoing")
	ref := "refs/heads/main"
	plan, err := readGitPushPlan(ctx, root, ref, "origin", "main")
	if err != nil || len(plan.commits) != 2 || plan.commits[0].subject != "second outgoing" ||
		plan.commits[1].subject != "first outgoing" || plan.remoteHead == "" {
		t.Fatalf("wrong push preview: %#v, %v", plan, err)
	}
	git("push", "origin", "HEAD~1:"+ref)
	if result := runReviewedGitPush(ctx, plan); result.fail != uiText("分支或推送目标已变化，请重新预览后确认") {
		t.Fatalf("push did not reject an updated remote tip: %#v", result)
	}
	existing, err := readGitPushPlan(ctx, root, ref, "origin", "main")
	if err != nil || len(existing.commits) != 1 {
		t.Fatalf("updated preview: %#v, %v", existing, err)
	}
	git("commit", "--allow-empty", "-m", "unreviewed")
	if result := runReviewedGitPush(ctx, existing); result.fail != uiText("分支或推送目标已变化，请重新预览后确认") {
		t.Fatalf("push did not reject a changed local tip: %#v", result)
	}
}

func TestCommitReviewDetectsWorkingAndStagedChanges(t *testing.T) {
	root, git := gitReviewFixture(t)
	path := filepath.Join(root, "sample.txt")
	write := func(value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("initial")
	git("add", ".")
	git("commit", "-m", "base")
	write("reviewed")
	git("add", ".")
	for _, action := range []gitAction{gitCommit, gitCommitSelected} {
		attempt := gitCommitAttempt{directory: root, root: root, branch: "main", action: action, paths: []string{"sample.txt"}}
		snapshot, err := readGitCommitReviewSnapshot(context.Background(), attempt)
		if err != nil || len(snapshot.changes) != 1 {
			t.Fatalf("%s review: %#v, %v", action, snapshot, err)
		}
		attempt.reviewedVersion = &snapshot.version
		write("changed after approval " + string(action))
		if action == gitCommit {
			git("add", ".")
		}
		if _, problem, _ := checkGitCommit(context.Background(), toolName("git.exe"), attempt, nil, true); problem != uiText("提交内容已变化，请重新审阅。") {
			t.Fatalf("%s passed stale review: %q", action, problem)
		}
	}
}

func TestIDEGitFollowsProjectAndKeepsCommitDraft(t *testing.T) {
	first, firstGit := gitReviewFixture(t)
	second, _ := gitReviewFixture(t)
	firstGit("commit", "--allow-empty", "-m", "base")
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(first, second)
	m.focusToolbarProject(first)
	m.openProjectGit(first)
	session := openTestSession(t, m)
	wait := func(path string) {
		t.Helper()
		if err := session.WaitFor(func(app.Snapshot) bool {
			return m.tools.git.request == nil && strings.EqualFold(path, m.tools.git.snapshot.root)
		}, 15*time.Second); err != nil {
			t.Fatalf("Git did not follow %s: %v, %q", path, err, m.tools.git.snapshot.root)
		}
	}
	wait(first)
	if err := session.WaitFor(func(app.Snapshot) bool {
		return m.workspaceToolbar.git.repository(first).head != "" && m.workspaceToolbar.git.request == nil
	}, 15*time.Second); err != nil {
		t.Fatal(err)
	}
	if !m.workspaceToolbar.git.repository(second).readAt.IsZero() {
		t.Fatal("the branch catalog loaded an inactive project's repository")
	}
	m.tools.git.commit.SetText("draft for first project")
	m.toggleGitWorkspaceOperations()
	m.focusToolbarProject(second)
	if m.workspaceToolbar.git.open {
		t.Fatal("previous project's branch popup stayed open")
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	wait(second)
	if m.tools.git.commit.Text() != "" || len(m.gitPanelProjects()) != 1 || m.gitPanelProjects()[0] != second {
		t.Fatal("the second project inherited the first project's Git context")
	}
	firstKey := strings.ToLower(first)
	firstStatus := m.tools.gitStatuses[firstKey]
	firstStatus.readAt = time.Now()
	m.tools.gitStatuses[firstKey] = firstStatus
	m.tools.git.requestAction = gitRefresh
	m.tools.git.request = ui.NewEffect[gitResult, int](func(ctx context.Context) (gitResult, error) {
		<-ctx.Done()
		return gitResult{}, ctx.Err()
	})
	m.focusToolbarProject(first)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if m.tools.git.snapshot.root != first || m.tools.git.request != nil {
		t.Fatal("switching to a cached repository waited for a slow refresh")
	}
	if m.tools.git.commit.Text() != "draft for first project" {
		t.Fatal("switching back lost the first project's commit draft")
	}
}
