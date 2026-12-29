package editor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestGitHistoryCherryPickAndRevert(t *testing.T) {
	root, git := gitReviewFixture(t)
	const name = "shared.txt"
	writeGitWorkflowFile(t, root, name, "base\n")
	git("add", ".")
	git("commit", "-m", "base")
	git("switch", "-c", "feature")
	writeGitWorkflowFile(t, root, name, "incoming\n")
	git("commit", "-am", "pick this")
	incoming := strings.TrimSpace(git("rev-parse", "HEAD"))
	git("switch", "main")
	writeGitWorkflowFile(t, root, name, "local\n")
	git("commit", "-am", "local")

	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	session := openTestSession(t, m)
	waitGitWorkflow(t, session, func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.branch == "main" })
	m.openGitLog()
	m.tools.git.review.logQuery.reference = "all"
	m.tools.git.review.loadLog(false)
	waitGitWorkflow(t, session, func() bool {
		review := m.tools.git.review
		return review != nil && review.log == nil && slices.ContainsFunc(review.commits, func(record gitCommitRecord) bool { return record.hash == incoming })
	})
	if err := session.RightClickLabel("button:查看提交 " + incoming); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("menuitem:拣选到当前分支"); err != nil {
		t.Fatal(err)
	}
	waitGitWorkflow(t, session, func() bool { return m.gitReplay != nil && m.gitReplay.read == nil })
	preview := m.gitReplay.preview
	if preview.branch != "main" || len(preview.files.changes) != 1 || preview.files.changes[0].path != name {
		t.Fatalf("cherry-pick preview did not list the affected file: %+v", preview)
	}
	clickGitWorkflow(t, session, "拣选提交")
	waitGitWorkflow(t, session, func() bool {
		return m.tools.git.request == nil && m.tools.git.snapshot.operation == "cherry-pick" && m.tools.git.conflicts.open
	})
	clickGitWorkflow(t, session, "采用整个传入版本")
	waitGitWorkflow(t, session, func() bool { return m.tools.git.request == nil && !m.tools.git.snapshot.hasConflicts() })
	clickGitWorkflow(t, session, "继续拣选")
	waitGitWorkflow(t, session, func() bool { return m.tools.git.request == nil && m.tools.git.snapshot.operation == "" })
	if strings.TrimSpace(git("show", "HEAD:"+name)) != "incoming" {
		t.Fatal("the selected resolution was not committed")
	}

	picked := strings.TrimSpace(git("rev-parse", "HEAD"))
	m.openGitLog()
	waitGitWorkflow(t, session, func() bool {
		review := m.tools.git.review
		return review != nil && review.log == nil && len(review.commits) > 0 && review.commits[0].hash == picked
	})
	if err := session.RightClickLabel("button:查看提交 " + picked); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("menuitem:撤销此提交"); err != nil {
		t.Fatal(err)
	}
	waitGitWorkflow(t, session, func() bool { return m.gitReplay != nil && m.gitReplay.read == nil })
	clickGitWorkflow(t, session, "撤销提交")
	waitGitWorkflow(t, session, func() bool { return m.tools.git.request == nil && m.gitReplay == nil })
	if strings.TrimSpace(git("show", "HEAD:"+name)) != "local" || strings.TrimSpace(git("rev-parse", "HEAD^")) != picked {
		t.Fatal("revert should create a new inverse commit on the current branch")
	}

	writeGitWorkflowFile(t, root, name, "later edit\n")
	git("commit", "-am", "later edit")
	head := strings.TrimSpace(git("rev-parse", "HEAD"))
	conflict := runProjectGit(t.Context(), root, gitRevertCommit, picked, []string{"main", head, "0"}, nil)
	if conflict.fail == "" || conflict.status.operation != "revert" || !conflict.status.hasConflicts() {
		t.Fatalf("revert conflict did not enter the continuation flow: %+v", conflict)
	}
	aborted := runProjectGit(t.Context(), root, gitAbortBranch, "", nil, nil)
	if aborted.fail != "" || aborted.status.operation != "" || strings.TrimSpace(git("rev-parse", "HEAD")) != head {
		t.Fatalf("abort did not restore the original branch: %+v", aborted)
	}
}

func TestGitHistoryUsesSelectedMergeParent(t *testing.T) {
	root, git := gitReviewFixture(t)
	writeGitWorkflowFile(t, root, "base.txt", "base\n")
	git("add", ".")
	git("commit", "-m", "base")
	base := strings.TrimSpace(git("rev-parse", "HEAD"))
	git("switch", "-c", "side")
	writeGitWorkflowFile(t, root, "side.txt", "side\n")
	git("add", ".")
	git("commit", "-m", "side")
	git("switch", "main")
	writeGitWorkflowFile(t, root, "main.txt", "main\n")
	git("add", ".")
	git("commit", "-m", "main")
	git("merge", "--no-ff", "-m", "merge side", "side")
	merge := strings.TrimSpace(git("rev-parse", "HEAD"))
	git("switch", "-c", "destination", base)
	ctx := t.Context()
	stale := runProjectGit(ctx, root, gitCherryPickCommit, merge, []string{"main", base, "1"}, nil)
	if stale.fail == "" || strings.TrimSpace(git("rev-parse", "HEAD")) != base {
		t.Fatal("a changed destination was accepted")
	}
	result := runProjectGit(ctx, root, gitCherryPickCommit, merge, []string{"destination", base, "1"}, nil)
	if result.fail != "" || strings.TrimSpace(git("show", "HEAD:side.txt")) != "side" {
		t.Fatalf("mainline cherry-pick failed: %+v", result)
	}
	if _, err := os.Stat(filepath.Join(root, "main.txt")); !os.IsNotExist(err) {
		t.Fatalf("first-parent changes were incorrectly included: %v", err)
	}
}

func TestGitTaskListStashKeepsOtherStagedFiles(t *testing.T) {
	root, git := gitReviewFixture(t)
	const selected, other, added, untracked = "selected.txt", "other.txt", "selected [draft].txt", "unrelated draft.txt"
	for _, name := range []string{selected, other} {
		writeGitWorkflowFile(t, root, name, "base\n")
	}
	git("add", ".")
	git("commit", "-m", "base")
	for _, name := range []string{selected, other} {
		writeGitWorkflowFile(t, root, name, "staged\n")
	}
	git("add", ".")
	for _, name := range []string{selected, other, added, untracked} {
		writeGitWorkflowFile(t, root, name, "working\n")
	}

	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.openProjectGit(root)
	session := openTestSession(t, m)
	state := &m.tools.git
	waitGitWorkflow(t, session, func() bool { return state.request == nil && len(state.snapshot.changes) == 4 })
	before := git("--no-optional-locks", "status", "--porcelain=v1")
	state.commitSelection = map[string]bool{selected: true, added: true}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	waitGitWorkflow(t, session, func() bool { return state.request == nil })
	clickGitWorkflow(t, session, "变更选项")
	if err := session.ClickLabel("menuitem:移动已选变更"); err != nil {
		t.Fatal(err)
	}
	waitGitWorkflow(t, session, func() bool { return state.tasks.open })
	if err := session.ClickLabel("任务列表名称"); err != nil {
		t.Fatal(err)
	}
	if err := session.Type("当前需求"); err != nil {
		t.Fatal(err)
	}
	clickGitWorkflow(t, session, "新建任务列表")
	waitGitWorkflow(t, session, func() bool { return !state.tasks.open })
	if git("--no-optional-locks", "status", "--porcelain=v1") != before || !slices.Equal(state.tasks.book.Names, []string{"当前需求"}) {
		t.Fatal("assigning a list should only change EditorX metadata")
	}
	saved, err := readGitTaskBook(gitTaskBookFile(m.dataDirectory, root))
	if err != nil || saved.Files[selected] != "当前需求" || saved.Files[added] != "当前需求" || saved.Files[other] != "" {
		t.Fatalf("wrong saved task assignments: %+v, %v", saved, err)
	}
	state.commitSelection[other] = true
	if err := session.ClickLabel("combobox:任务列表"); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("option:当前需求"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(state.selectedCommitPaths(), []string{added, selected}) {
		t.Fatalf("task filter leaked another file into commit scope: %v", state.selectedCommitPaths())
	}
	clickGitWorkflow(t, session, "变更选项")
	if err := session.ClickLabel("menuitem:贮藏此列表"); err != nil {
		t.Fatal(err)
	}
	clickGitWorkflow(t, session, "贮藏此列表")
	waitGitWorkflow(t, session, func() bool { return state.request == nil && state.requestAction == gitTaskStash })
	if state.issue != "" {
		t.Fatal(state.issue)
	}
	if got := strings.TrimSpace(git("diff", "--cached", "--name-only")); got != other {
		t.Fatalf("other staged files changed: %q", got)
	}
	if value, err := os.ReadFile(filepath.Join(root, other)); err != nil || string(value) != "working\n" {
		t.Fatalf("other working file changed: %q (%v)", value, err)
	}
	if got := strings.TrimSpace(git("diff", "--name-only", "stash@{0}^1", "stash@{0}")); got != selected {
		t.Fatalf("stash worktree has unselected files: %q", got)
	}
	if got := strings.TrimSpace(git("diff", "--name-only", "stash@{0}^1", "stash@{0}^2")); got != selected {
		t.Fatalf("stash index has unselected paths: %q", got)
	}
	if got := strings.TrimSpace(git("ls-tree", "--name-only", "stash@{0}^3")); got != added {
		t.Fatalf("wrong untracked files in stash: %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, added)); !os.IsNotExist(err) {
		t.Fatalf("selected untracked file was not stashed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, untracked)); err != nil {
		t.Fatal(err)
	}
}

func TestGitBatchUpdateKeepsIndependentOutcomes(t *testing.T) {
	remoteA, gitA, rootA, runA := gitPullRecoveryFixture(t)
	remoteB, gitB, rootB, _ := gitPullRecoveryFixture(t)
	parent := t.TempDir()
	if err := os.Rename(rootA, filepath.Join(parent, "alpha")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(rootB, filepath.Join(parent, "beta")); err != nil {
		t.Fatal(err)
	}
	rootA, rootB = filepath.Join(parent, "alpha"), filepath.Join(parent, "beta")
	writeGitWorkflowFile(t, rootA, "merge.txt", "local alpha\n")
	runA(rootA, "commit", "-am", "local alpha")
	writeGitWorkflowFile(t, remoteA, "merge.txt", "incoming alpha\n")
	gitA("commit", "-am", "incoming alpha")
	writeGitWorkflowFile(t, remoteB, "merge.txt", "incoming beta\n")
	gitB("commit", "-am", "incoming beta")
	runA(rootA, "fetch")
	runA(rootB, "fetch")

	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(parent)
	m.openProjectGit(rootB)
	session := openTestSession(t, m)
	waitGitWorkflow(t, session, func() bool { return m.tools.git.request == nil && len(m.gitPanelProjects()) == 2 })
	clickGitWorkflow(t, session, "更多 Git 操作")
	if err := session.ClickLabel("menuitem:批量更新仓库"); err != nil {
		t.Fatal(err)
	}
	waitGitWorkflow(t, session, func() bool { return m.gitBatch != nil && m.gitBatch.read == nil && len(m.gitBatch.rows) == 2 })
	if !session.HasText("待拉取 1 · 待推送 1") || !session.HasText("待拉取 1 · 待推送 0") {
		t.Fatal("repository preview did not show separate incoming and outgoing counts")
	}
	clickGitWorkflow(t, session, "全选可更新仓库")
	clickGitWorkflow(t, session, "更新 2 个仓库")
	waitGitWorkflow(t, session, func() bool { return len(m.gitBatch.outcomes) >= 1 })
	waitGitWorkflow(t, session, func() bool { return m.tools.git.request == nil && len(m.gitBatch.outcomes) == 2 })
	if got := runA(rootB, "show", "HEAD:merge.txt"); got != "incoming beta" {
		t.Fatalf("a conflict in alpha blocked beta: %q", got)
	}
	if !session.HasText("待拉取 0 · 待推送 0") {
		t.Fatal("batch results still show the counts from before pulling")
	}
	clickGitWorkflow(t, session, "关闭")
	writeGitWorkflowFile(t, remoteB, "merge.txt", "sidebar pull\n")
	gitB("commit", "-am", "sidebar pull")
	clickGitWorkflow(t, session, "拉取")
	waitGitWorkflow(t, session, func() bool { return m.tools.git.request == nil && m.tools.git.requestAction == gitPull })
	if got := runA(rootB, "show", "HEAD:merge.txt"); got != "sidebar pull" {
		t.Fatalf("individual sidebar pull stopped working: %q, %s", got, m.tools.git.issue)
	}
	clickGitWorkflow(t, session, "更多 Git 操作")
	if err := session.ClickLabel("menuitem:批量更新仓库"); err != nil {
		t.Fatal(err)
	}
	clickGitWorkflow(t, session, "查看冲突 · "+m.gitRepositoryLabel(rootA))
	waitGitWorkflow(t, session, func() bool { return m.tools.git.conflicts.open && m.tools.git.snapshot.operation == "merge" })
	if !editorPathsEqual(m.tools.git.snapshot.root, rootA) || m.gitBatch.open {
		t.Fatal("batch outcome did not open the repository with the conflict")
	}
}

func waitGitWorkflow(t *testing.T, session *headless.Session, ready func() bool) {
	t.Helper()
	if err := session.WaitFor(func(app.Snapshot) bool { return ready() }, 25*time.Second); err != nil {
		t.Fatal(err)
	}
}

func clickGitWorkflow(t *testing.T, session *headless.Session, label string) {
	t.Helper()
	if err := session.ClickLabel("button:" + label); err != nil {
		t.Fatal(err)
	}
}

func writeGitWorkflowFile(t *testing.T, root, name, value string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}
