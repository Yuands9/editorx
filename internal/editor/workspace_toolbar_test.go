package editor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestIDEProjectTreeAndFileTabScope(t *testing.T) {
	parent := t.TempDir()
	first, second := filepath.Join(parent, "first-project"), filepath.Join(parent, "second-project")
	firstFile, secondFile := filepath.Join(first, "alpha.txt"), filepath.Join(second, "beta.txt")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{firstFile, secondFile} {
		check(os.MkdirAll(filepath.Dir(path), 0700))
		check(os.WriteFile(path, []byte("example"), 0600))
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(first, second)
	session := openTestSession(t, m)
	check(session.Resize(1200, 800))
	m.load(firstFile)
	firstTab := m.active
	m.load(secondFile)
	secondTab := m.active
	check(session.Frame())
	treeRootNames := func() []string {
		var names []string
		for _, row := range m.workspace.rows {
			if row.depth == 0 {
				names = append(names, row.node.name)
			}
		}
		return names
	}
	fileTabHit := func(tab *editorTab) (gfx.Hit, bool) {
		for _, hit := range session.Snapshot().Hits {
			if hit.ID == tab.tabHit && !hit.IsLabel {
				return hit, true
			}
		}
		return gfx.Hit{}, false
	}
	hasFileTab := func(tab *editorTab) bool {
		_, visible := fileTabHit(tab)
		return visible
	}
	if !m.onlyProjectFileTabs() || !slices.Equal(treeRootNames(), []string{"second-project"}) ||
		hasFileTab(firstTab) || !hasFileTab(secondTab) || len(m.tabs) != 2 {
		t.Fatal("the tree and file tabs should follow the current project by default", treeRootNames())
	}
	check(session.ClickLabel("button:文件标签范围"))
	check(session.ClickLabel("menuitem:全部项目"))
	if m.onlyProjectFileTabs() || !hasFileTab(firstTab) || !hasFileTab(secondTab) {
		t.Fatal("selecting all projects did not show both file tabs")
	}
	allProjectsSession := newIDEEditorApp()
	allProjectsSession.restoreSession(m.snapshotSession())
	if allProjectsSession.onlyProjectFileTabs() || len(allProjectsSession.tabs) != 2 {
		t.Fatal("session restore lost the explicit all-projects choice")
	}
	check(session.ClickLabel("button:文件标签范围"))
	check(session.ClickLabel("menuitem:first-project"))
	if !m.onlyProjectFileTabs() || m.active != firstTab || !hasFileTab(firstTab) || hasFileTab(secondTab) || len(m.tabs) != 2 ||
		!slices.Equal(treeRootNames(), []string{"first-project"}) {
		t.Fatal("setting the file scope should switch the tree and hide the other project's file tab")
	}
	m.stepTab(1)
	if m.active != firstTab {
		t.Fatal("tab cycling moved outside the current project scope")
	}
	clickProjectTab := func(name string) {
		t.Helper()
		for _, hit := range session.Snapshot().Hits {
			if hit.Role == gfx.RoleTab && !hit.IsLabel && hit.Label == name {
				check(session.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2))
				return
			}
		}
		t.Fatalf("missing project tab %q", name)
	}
	clickProjectTab("second-project")
	if m.active != secondTab || hasFileTab(firstTab) || !hasFileTab(secondTab) ||
		!slices.Equal(treeRootNames(), []string{"second-project"}) {
		t.Fatal("the filtered file tabs and tree did not follow the top project tab")
	}
	m.chooseToolbarProject(first)
	check(session.Frame())
	if m.currentToolbarProject() != first || m.active != secondTab || !hasFileTab(secondTab) {
		t.Fatal("changing the tool project should preserve the open editor and the selected project")
	}
	clickProjectTab("second-project")
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(session.Screenshot(filepath.Join(preview, "ide-project-scope-top.png")))
	}

	m.showSettings(settingsProject)
	check(session.Frame())
	check(session.ClickLabel("combobox:多项目显示位置"))
	check(session.ClickLabel("option:右侧项目面板"))
	check(session.ClickLabel("button:返回上一页"))
	preferences, err := readApplicationPreferences(m.dataDirectory)
	check(err)
	if !preferences.forMode(true).Sidebar.ProjectsOnRight || !slices.Equal(treeRootNames(), []string{"first-project", "second-project"}) {
		t.Fatal("the right-side layout did not persist or show both projects")
	}
	for _, hit := range session.Snapshot().Hits {
		if hit.Role == gfx.RoleTab && (hit.Label == "first-project" || hit.Label == "second-project") {
			t.Fatal("the right-side layout still published top project tabs")
		}
	}
	file, visible := fileTabHit(secondTab)
	if !visible {
		t.Fatal("the active file tab was hidden after changing the project layout")
	}
	project, err := session.Locate("button:项目操作 " + first)
	check(err)
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(session.Screenshot(filepath.Join(preview, "ide-project-scope-right.png")))
	}
	if project.Bounds.X <= file.Bounds.X+file.Bounds.Width {
		t.Fatalf("the project panel was not on the right of the document area: project = %+v, file = %+v, split = %+v", project.Bounds, file.Bounds, m.ide.projectRightSplit)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(session.Screenshot(filepath.Join(preview, "ide-project-scope-right.png")))
	}
	row := m.workspace.state.RowID(0)
	clicked := false
	for _, hit := range session.Snapshot().Hits {
		if hit.ID == row && !hit.IsLabel {
			check(session.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2))
			clicked = true
			break
		}
	}
	if !clicked || m.active != firstTab || m.currentToolbarProject() != first || hasFileTab(secondTab) {
		t.Fatal("selecting a project on the right did not update the current file scope")
	}
	m.removeTab(firstTab)
	if m.active != nil || !m.onlyProjectFileTabs() || len(m.tabs) != 1 || m.tabs[0] != secondTab {
		t.Fatal("closing the last file in the current scope switched to a hidden project")
	}
	restored := newIDEEditorApp()
	restored.applyModePreferences(preferences.forMode(true))
	restored.restoreSession(m.snapshotSession())
	if restored.currentToolbarProject() != first || !restored.onlyProjectFileTabs() || restored.active != nil || len(restored.tabs) != 1 {
		t.Fatal("session restore lost the active project, file-tab scope, or hidden file")
	}
	m.newDocument()
	check(session.Frame())
	draft := m.active
	if m.onlyProjectFileTabs() || !hasFileTab(secondTab) {
		t.Fatal("an unassigned document should temporarily show all file tabs")
	}
	m.focusToolbarProject(second)
	check(session.Frame())
	if !m.onlyProjectFileTabs() || m.active != secondTab || hasFileTab(draft) || len(m.tabs) != 2 {
		t.Fatal("returning to a project should restore filtering and keep the unassigned draft")
	}
	m.focusToolbarProject(first)

	m.showSettings(settingsProject)
	check(session.Frame())
	check(session.ClickLabel("combobox:多项目显示位置"))
	check(session.ClickLabel("option:顶栏"))
	check(session.ClickLabel("button:返回上一页"))
	m.addProjects(filepath.Join(parent, "missing-project"))
	waitProjectLoads(t, m, session)
	if m.currentToolbarProject() != first || !slices.Equal(treeRootNames(), []string{"first-project"}) {
		t.Fatal("failed project loading did not restore the active project tree", treeRootNames())
	}
}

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

func TestWorkspaceToolbarProjectTabActions(t *testing.T) {
	parent := t.TempDir()
	first, second := filepath.Join(parent, "first-project"), filepath.Join(parent, "second-project")
	firstFile, secondFile := filepath.Join(first, "first.txt"), filepath.Join(second, "second.txt")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{firstFile, secondFile} {
		check(os.MkdirAll(filepath.Dir(path), 0700))
		check(os.WriteFile(path, []byte("on disk"), 0600))
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(first, second)
	m.load(firstFile)
	firstTab := m.active
	firstTab.source.replace("unsaved draft")
	m.load(secondFile)
	secondTab := m.active
	session := openTestSession(t, m)
	check(session.Resize(1180, 760))
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(session.Screenshot(filepath.Join(preview, "project-tabs-close.png")))
	}
	check(session.RightClickLabel("tab:first-project"))
	for _, label := range []string{"打开项目文件夹", "刷新项目", "在终端中打开", "关闭项目"} {
		_, err := session.Locate("menuitem:" + label)
		check(err)
	}
	if m.active != secondTab || m.currentToolbarProject() != second {
		t.Fatal("right clicking an inactive project changed the selected project")
	}
	check(session.ClickLabel("menuitem:关闭项目"))
	if m.confirmTab != firstTab {
		t.Fatal("closing the right-clicked project did not ask about its unsaved tab")
	}
	check(session.ClickLabel("button:取消"))
	if len(m.workspace.roots) != 2 || len(m.tabs) != 2 || firstTab.source.text.String() != "unsaved draft" {
		t.Fatal("canceling the close lost a project, tab, or its draft")
	}
	check(session.ClickLabel("button:关闭项目 first-project"))
	check(session.ClickLabel("button:放弃修改"))
	if len(m.workspace.roots) != 1 || len(m.tabs) != 1 || m.active != secondTab || m.currentToolbarProject() != second {
		t.Fatal("closing a tab did not keep the other project and its open file")
	}
	content, err := os.ReadFile(firstFile)
	check(err)
	if string(content) != "on disk" {
		t.Fatalf("closing the project changed the source file: %q", content)
	}
	check(session.ClickLabel("button:关闭项目 second-project"))
	if m.workspace != nil || len(m.tabs) != 0 {
		t.Fatal("the last project could not be closed from the top bar")
	}
}

func TestWorkspaceToolbarProjectTabsOverflow(t *testing.T) {
	parent := t.TempDir()
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	var roots []string
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= 13; i++ {
		path := filepath.Join(parent, fmt.Sprintf("project-%02d", i))
		check(os.Mkdir(path, 0700))
		roots = append(roots, path)
	}
	m.addProjects(roots...)
	session := openTestSession(t, m)
	check(session.Resize(900, 620))
	search, err := session.Locate("button:全局搜索")
	check(err)
	git, err := session.Locate("button:Git 分支")
	check(err)
	visible := func(frame app.Snapshot, path string) bool {
		for _, hit := range frame.Hits {
			if hit.Role == gfx.RoleTab && hit.Label == filepath.Base(path) && !hit.IsLabel &&
				hit.Bounds.X >= git.Bounds.X+git.Bounds.Width && hit.Bounds.X+hit.Bounds.Width <= search.Bounds.X &&
				hit.Bounds.Y < workspaceToolbarHeight && hit.Bounds.Width >= 90 {
				return true
			}
		}
		return false
	}
	if !visible(session.Snapshot(), roots[0]) || visible(session.Snapshot(), roots[12]) {
		t.Fatal("a crowded toolbar did not keep project tabs at a usable width")
	}
	m.focusToolbarProject(roots[12])
	check(session.WaitFor(func(frame app.Snapshot) bool { return visible(frame, roots[12]) }, 2*time.Second))
	check(session.ClickLabel("button:设置"))
	check(session.ClickLabel("button:返回上一页"))
	check(session.WaitFor(func(frame app.Snapshot) bool { return visible(frame, roots[12]) }, 2*time.Second))
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(session.Screenshot(filepath.Join(preview, "ide-project-tabs-overflow.png")))
	}
	check(session.Scroll(gfx.ScrollEvent{X: (git.Bounds.X + git.Bounds.Width + search.Bounds.X) / 2,
		Y: search.Bounds.Y + search.Bounds.Height/2, DeltaX: -2000, Precise: true}))
	if !visible(session.Snapshot(), roots[0]) || m.currentToolbarProject() != roots[12] {
		t.Fatal("scrolling the strip did not reveal earlier projects or changed the selection")
	}
}

func TestGitWorkspaceToolbarCommonBranchesKeyboard(t *testing.T) {
	git, err := exec.LookPath(toolName("git.exe"))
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

func TestGitWorkspaceToolbarKeepsExtraActionsInMoreMenu(t *testing.T) {
	root, git := gitReviewFixture(t)
	git("commit", "--allow-empty", "-m", "initial")
	git("remote", "add", "origin", root)
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	git("branch", "--set-upstream-to=origin/main", "main")

	m := newIDEEditorApp()
	m.addProjects(root)
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	state := &m.workspaceToolbar.git
	check(session.WaitFor(func(app.Snapshot) bool {
		return state.request == nil && state.repository(state.root).tracking == "origin/main"
	}, 15*time.Second))
	check(session.Resize(900, 620))
	check(session.ClickLabel("button:Git 分支"))
	var y float32
	for i, label := range []string{"获取", "更新项目", "推送", "提交记录", "提交变更", "更多"} {
		hit, err := session.Locate("button:" + label)
		check(err)
		if i == 0 {
			y = hit.Bounds.Y
		} else if hit.Bounds.Y != y {
			t.Fatalf("the main action %q wrapped onto another row", label)
		}
	}
	extra := []string{"拉取并变基", "新建分支", "新建工作树", "签出标签或提交", "管理 Git 远程仓库", "管理 Git 标签", "Git 操作记录"}
	for _, label := range extra {
		if _, err := session.Locate("button:" + label); err == nil {
			t.Fatalf("%q was visible before opening More", label)
		}
	}
	if directory := os.Getenv("VIVA_PREVIEW_DIR"); directory != "" {
		check(session.Screenshot(filepath.Join(directory, "git-toolbar-compact.png")))
	}

	check(session.ClickLabel("button:更多"))
	for _, label := range extra {
		_, err := session.Locate("menuitem:" + label)
		check(err)
	}
	if directory := os.Getenv("VIVA_PREVIEW_DIR"); directory != "" {
		check(session.Screenshot(filepath.Join(directory, "git-toolbar-more.png")))
	}
	check(session.ClickLabel("menuitem:管理 Git 远程仓库"))
	if m.tools.git.remotesDialog == nil || state.open || m.tools.git.remotesDialog.root != root {
		t.Fatal("More did not open remotes for the selected repository")
	}
	check(session.ClickLabel("button:关闭"))
	check(session.ClickLabel("button:Git 分支"))
	check(session.ClickLabel("搜索 Git 分支"))
	check(session.Type("工作树"))
	check(session.Frame())
	if _, err := session.Locate("button:新建工作树"); err != nil {
		t.Fatal("search did not reveal the hidden action", err)
	}
	if _, err := session.Locate("button:管理 Git 标签"); err == nil {
		t.Fatal("search showed an unrelated action from More")
	}
	check(session.ClickLabel("button:新建工作树"))
	if state.task == nil || state.open {
		t.Fatal("the matching search result did not open the worktree dialog")
	}
}

func TestGitWorkspaceToolbarRenamesAndDeletesBranch(t *testing.T) {
	root, git := gitReviewFixture(t)
	git("commit", "--allow-empty", "-m", "initial")
	git("switch", "-c", "feature")
	git("switch", "main")
	m := newIDEEditorApp()
	m.addProjects(root)
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	state := &m.workspaceToolbar.git
	check(session.WaitFor(func(app.Snapshot) bool { return len(state.data) == 1 && state.request == nil }, 15*time.Second))
	check(session.ClickLabel("button:Git 分支"))
	check(session.ClickLabel("button:最近"))
	check(session.ClickLabel("button:分支操作 feature"))
	check(session.ClickLabel("menuitem:重命名分支…"))
	if state.confirm == nil {
		t.Fatal("branch action did not open the rename dialog")
	}
	state.confirm.name.SetText("renamed")
	check(session.Frame())
	check(session.ClickLabel("button:" + string(gitRenameBranch)))
	check(session.WaitFor(func(app.Snapshot) bool { return state.confirm == nil && m.tools.git.request == nil }, 15*time.Second))
	git("show-ref", "--verify", "refs/heads/renamed")
	check(session.WaitFor(func(app.Snapshot) bool { return state.request == nil }, 15*time.Second))
	check(session.ClickLabel("button:Git 分支"))
	check(session.ClickLabel("button:本地"))
	check(session.RightClickLabel("button:renamed"))
	check(session.ClickLabel("menuitem:删除分支…"))
	check(session.ClickLabel("button:取消"))
	git("show-ref", "--verify", "refs/heads/renamed")

	check(session.ClickLabel("button:Git 分支"))
	check(session.ClickLabel("button:分支操作 renamed"))
	check(session.ClickLabel("menuitem:删除分支…"))
	check(session.ClickLabel("button:" + string(gitDeleteBranch)))
	check(session.WaitFor(func(app.Snapshot) bool { return state.confirm == nil && state.request == nil }, 15*time.Second))
	if strings.Contains(git("branch", "--list"), "renamed") {
		t.Fatal("confirmed deletion left the branch in Git")
	}
	for _, label := range session.Snapshot().Texts {
		if label.Value == "删除分支已完成" {
			t.Fatal("Git action result was displayed beside the branch picker")
		}
	}
	check(session.ClickLabel("button:Git 分支"))
	if _, err := session.Locate("button:renamed"); err == nil {
		t.Fatal("deleted branch was still visible in the branch list")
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
	git, _ := exec.LookPath(toolName("git.exe"))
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

func TestIDEGitSyncShortcuts(t *testing.T) {
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		t.Skip("Git not installed")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	run := func(root string, args ...string) string {
		t.Helper()
		output, err := runGitCommand(context.Background(), git, root, args...)
		check(err)
		return strings.TrimSpace(output)
	}
	parent := t.TempDir()
	remote := filepath.Join(parent, "remote.git")
	local := filepath.Join(parent, "worktree")
	run(parent, "init", "--initial-branch=main", remote)
	remoteNote := filepath.Join(remote, "note.txt")
	check(os.WriteFile(remoteNote, []byte("original"), 0600))
	run(remote, "add", "note.txt")
	run(remote, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "initial")
	run(parent, "clone", remote, local)

	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(local)
	m.load(filepath.Join(local, "note.txt"))
	s := openTestSession(t, m)
	state := &m.workspaceToolbar.git
	check(s.WaitFor(func(app.Snapshot) bool {
		return state.repository(state.root).tracking != ""
	}, 15*time.Second))
	original := run(local, "rev-parse", "HEAD")
	check(os.WriteFile(remoteNote, []byte("upstream"), 0600))
	run(remote, "add", "note.txt")
	run(remote, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "upstream")
	upstream := run(remote, "rev-parse", "HEAD")

	cmd := m.keyBindings.chord(shortcutGitOperations)
	// Deliver Control+V through the window shortcut route used by AppKit.
	check(s.Driver().Chord(cmd.Modifiers, string(cmd.Char)))
	if !state.open || !s.HasText("更新项目") {
		t.Fatal("Git operations shortcut did not open the menu")
	}
	if directory := os.Getenv("VIVA_PREVIEW_DIR"); directory != "" {
		check(s.Screenshot(filepath.Join(directory, "git-toolbar-menu.png")))
	}
	check(s.Keys("Escape"))
	check(s.Keys(testPrimaryKeys("Ctrl+Alt+Shift+F")))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.tools.git.request == nil && state.repository(state.root).aheadBehind == "<"
	}, 15*time.Second))
	if got := run(local, "rev-parse", "HEAD"); got != original {
		t.Fatalf("fetch changed HEAD from %s to %s", original, got)
	}
	if got := run(local, "rev-parse", "origin/main"); got != upstream {
		t.Fatalf("fetch did not advance origin/main: %s", got)
	}

	if state.open {
		check(s.Keys("Escape"))
	}
	check(s.Keys(testPrimaryKeys("Ctrl+T")))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.tools.git.request == nil && m.active.source.text.String() == "upstream"
	}, 15*time.Second))
	if got := run(local, "rev-parse", "HEAD"); got != upstream {
		t.Fatalf("update did not fast-forward HEAD: %s", got)
	}

	check(s.Keys(testPrimaryKeys("Ctrl+K")))
	if !m.tools.gitOpen || !m.ide.gitCommitRail {
		t.Fatal("commit shortcut did not open the commit panel")
	}
	check(s.WaitFor(func(app.Snapshot) bool { return m.tools.git.request == nil }, 15*time.Second))
	check(s.Keys(testPrimaryKeys("Ctrl+Shift+K")))
	if state.confirm == nil || state.confirm.action != gitPushBranch || state.confirm.repo.root != local {
		t.Fatal("push shortcut did not show confirmation for the current repository")
	}
}
