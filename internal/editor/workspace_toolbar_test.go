package editor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestWorkspaceToolbarOpenSwitchAndCreateProjects(t *testing.T) {
	parent := t.TempDir()
	first, second := filepath.Join(parent, "project-one"), filepath.Join(parent, "project-two")
	for _, path := range []string{first, second} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.addProjects(first, second)
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	m.focusToolbarProject(second)
	check(session.Frame())
	check(session.ClickLabel("button:切换项目"))
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(session.Screenshot(filepath.Join(output, "workspace-project-menu.png")))
	}
	check(session.ClickLabel("menuitem:project-one"))
	if m.currentToolbarProject() != first {
		t.Fatal("project selection did not switch")
	}
	check(session.Driver().QueueOpenDirectory(parent, nil))
	check(session.ClickLabel("button:切换项目"))
	check(session.ClickLabel("menuitem:新建项目…"))
	check(session.Type("created"))
	check(session.ClickLabel("button:创建项目"))
	if m.currentToolbarProject() != filepath.Join(parent, "created") {
		t.Fatal("created folder was not opened")
	}
}

func TestGitWorkspaceToolbarCommonBranchesKeyboard(t *testing.T) {
	git, err := exec.LookPath("git.exe")
	if err != nil {
		t.Skip("Git not installed")
	}
	project := filepath.Join(t.TempDir(), "market")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	roots := []string{filepath.Join(project, "service"), filepath.Join(project, "shared")}
	ctx := context.Background()
	for i, root := range roots {
		check(os.MkdirAll(root, 0700))
		run := func(args ...string) { t.Helper(); _, err := runGitCommand(ctx, git, root, args...); check(err) }
		run("init", "--initial-branch=main")
		run("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "first")
		run("branch", "common-feature")
		if i == 0 {
			run("branch", "private-feature")
		}
		run("update-ref", "refs/remotes/origin/team", "HEAD")
	}
	m := newIDEEditorApp()
	m.addProjects(project)
	session := openTestSession(t, m)
	state := &m.workspaceToolbar.git
	check(session.WaitFor(func(app.Snapshot) bool { return len(state.data) == 2 && state.request == nil }, 15*time.Second))
	sharedFile := m.addTab(document{path: filepath.Join(roots[1], "shared.txt"), eol: "LF"}, "shared.txt")
	m.addTab(document{path: filepath.Join(roots[0], "service.txt"), eol: "LF"}, "service.txt")
	m.activate(sharedFile)
	check(session.Frame())
	if state.root != roots[1] {
		t.Fatalf("Git toolbar did not follow the active file: %s", state.root)
	}
	check(session.Resize(900, 560))
	check(session.ClickLabel("button:Git 分支"))
	check(session.ClickLabel("button:显示共同分支"))
	check(session.WaitFor(func(app.Snapshot) bool { return state.request == nil }, 15*time.Second))
	if _, err := session.Locate("button:private-feature"); err == nil {
		t.Fatal("a branch unique to one repository appeared as common")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(session.Screenshot(filepath.Join(output, "workspace-git-menu.png")))
	}
	if _, err := session.Locate("button:common-feature"); err != nil {
		t.Fatal(err)
	}
	check(session.ClickLabel("搜索 Git 分支"))
	check(session.Type("common-"))
	check(session.Keys("enter"))
	check(session.WaitFor(func(app.Snapshot) bool { return m.tools.git.request == nil && !state.open }, 20*time.Second))
	for _, root := range roots {
		head, err := runGitCommand(ctx, git, root, "branch", "--show-current")
		if err != nil || strings.TrimSpace(head) != "common-feature" {
			t.Fatalf("%s: head=%q err=%v issue=%s", root, head, err, m.tools.git.issue)
		}
	}
}

func TestWorkspaceToolbarCloneRevisionAndWorktree(t *testing.T) {
	root, run := gitReviewFixture(t)
	run("commit", "--allow-empty", "-m", "initial")
	run("tag", "version-one")
	run("commit", "--allow-empty", "-m", "second")
	ctx := context.Background()
	parent := t.TempDir()
	clone, err := cloneProject(ctx, root, parent, "clone")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(clone, ".git")); err != nil {
		t.Fatal(err)
	}
	worktree, err := createGitWorktree(ctx, root, parent, "worktree", "version-one", "worktree-feature")
	if err != nil {
		t.Fatal(err)
	}
	git, _ := exec.LookPath("git.exe")
	head, err := runGitCommand(ctx, git, worktree, "branch", "--show-current")
	if err != nil || strings.TrimSpace(head) != "worktree-feature" {
		t.Fatalf("worktree head=%q err=%v", head, err)
	}
	if main := strings.TrimSpace(run("branch", "--show-current")); main != "main" {
		t.Fatalf("original branch changed: %s", main)
	}
	result := runProjectGit(ctx, clone, gitSwitchRevision, "version-one", nil, nil)
	expected := strings.TrimSpace(run("rev-parse", "version-one"))
	actual, err := runGitCommand(ctx, git, clone, "rev-parse", "HEAD")
	if err != nil || result.fail != "" || strings.TrimSpace(actual) != expected || !strings.HasPrefix(result.status.branch, "HEAD ") {
		t.Fatalf("tag checkout failed: %q %v %+v", actual, err, result)
	}
}
