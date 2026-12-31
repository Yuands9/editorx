package editor

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var gitBranchIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(6, 7), gfx.LineTo(6, 16), gfx.MoveTo(6, 13), gfx.CubicTo(15, 13, 17, 11, 17, 7),
	gfx.MoveTo(8, 5), gfx.QuadTo(6, 1, 4, 5), gfx.QuadTo(6, 9, 8, 5),
	gfx.MoveTo(8, 18), gfx.QuadTo(6, 14, 4, 18), gfx.QuadTo(6, 22, 8, 18),
	gfx.MoveTo(19, 5), gfx.QuadTo(17, 1, 15, 5), gfx.QuadTo(17, 9, 19, 5),
}}

var gitFetchIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(5, 4), gfx.LineTo(19, 4),
	gfx.MoveTo(12, 8), gfx.LineTo(12, 19), gfx.MoveTo(7, 14), gfx.LineTo(12, 19), gfx.LineTo(17, 14),
}}

var gitPullIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(12, 3), gfx.LineTo(12, 14), gfx.MoveTo(8, 10), gfx.LineTo(12, 14), gfx.LineTo(16, 10),
	gfx.MoveTo(4, 15), gfx.LineTo(4, 20), gfx.LineTo(20, 20), gfx.LineTo(20, 15),
}}

var gitCommitIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(3, 12), gfx.LineTo(8, 12), gfx.MoveTo(16, 12), gfx.LineTo(21, 12),
	gfx.MoveTo(16, 12), gfx.CubicTo(16, 17.3, 8, 17.3, 8, 12), gfx.CubicTo(8, 6.7, 16, 6.7, 16, 12),
}}

var shellIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(3, 5), gfx.LineTo(21, 5), gfx.LineTo(21, 19), gfx.LineTo(3, 19), gfx.ClosePath(),
	gfx.MoveTo(6, 9), gfx.LineTo(9, 12), gfx.LineTo(6, 15), gfx.MoveTo(12, 15), gfx.LineTo(17, 15),
}}

type projectTools struct {
	gitOpen, terminalOpen bool
	split, gitSplit       ui.SplitterState
	git                   gitPanelState
	repositories          projectGitRepositories
	terminal              *localShell
	terminals             []*localShell
	nextTerminalID        int
	terminalMenu          bool
	gitDrafts             map[string]gitCommitDraft
	gitLogDock            *gitReviewState
	gitLogDockOpen        bool
	gitOverview           gitRepositoryOverview
	gitStatuses           map[string]gitCachedStatus
}

type gitPanelState struct {
	directory, remote, message, issue                                              string
	remoteSelected                                                                 bool
	snapshot                                                                       gitStatus
	request                                                                        *ui.EffectState[gitResult, int]
	changeSearch                                                                   ui.Field
	changeQuery                                                                    string
	changeSearchOpen, selectedStaged                                               bool
	commit, address                                                                ui.Field
	commitAI                                                                       gitCommitAIState
	commitProblem                                                                  string
	commitAttempt                                                                  *gitCommitAttempt
	commitReview                                                                   *gitCommitReview
	focusCommit                                                                    bool
	tree                                                                           ui.TreeState
	branches                                                                       gitBranchDialogs
	fileHashes                                                                     map[string][32]byte
	review                                                                         *gitReviewState
	watch                                                                          gitWatchState
	conflict                                                                       *editorTab
	mergeEditor                                                                    *gitMergeEditor
	tasks                                                                          gitTaskPanel
	conflicts                                                                      gitConflictDialog
	restore                                                                        *gitRestoreDialog
	tags                                                                           *gitTagDialog
	remotesDialog                                                                  *gitRemoteDialog
	interactive                                                                    *gitInteractiveDialog
	pullBlock                                                                      gitPullBlockDialog
	notifyRefresh                                                                  bool
	rows                                                                           []gitChangeRow
	rowsEnglish                                                                    bool
	collapsed                                                                      map[string]bool
	selectedFile                                                                   string
	commitSelection                                                                map[string]bool
	moreCommitMenu, repositoryMenu                                                 bool
	requestAction                                                                  gitAction
	refreshOnActivate                                                              bool
	projectScope                                                                   projectGitScope
	flatChanges, groupRepository, groupModule, showIgnored, collapseAll, groupMenu bool
	ignored, commitMessages, stashes                                               []string
	amend, messageMenu, stashConfirm                                               bool
	stashPage                                                                      string
	stashDiscard                                                                   *gitStashDiscard
	stashList                                                                      ui.ListState
	stashMessage                                                                   ui.Field
	pushAfterCommit, pushBranch                                                    string
}

func (git *gitPanelState) canChangeRepository() bool {
	return (git.request == nil || git.requestAction == gitRefresh && git.projectScope.path == "") &&
		(git.review == nil || git.review.apply == nil)
}

type gitCommitDraft struct {
	message   string
	amend     bool
	selection map[string]bool
}

func (m *editorApp) setGitDirectory(path string) {
	git := &m.tools.git
	if strings.EqualFold(git.directory, path) {
		return
	}
	key := strings.ToLower(git.directory)
	if git.directory != "" && (git.commit.Text() != "" || git.amend || len(git.commitSelection) != 0) {
		if m.tools.gitDrafts == nil {
			m.tools.gitDrafts = make(map[string]gitCommitDraft)
		}
		m.tools.gitDrafts[key] = gitCommitDraft{message: git.commit.Text(), amend: git.amend, selection: git.commitSelection}
	} else {
		delete(m.tools.gitDrafts, key)
	}
	git.watch.close()
	overview := m.tools.gitOverview.project
	if overview != "" && gitPathWithin(overview, git.directory) && gitPathWithin(overview, path) {
		*git = gitPanelState{directory: path, tree: git.tree, collapsed: git.collapsed, collapseAll: git.collapseAll,
			flatChanges: git.flatChanges, groupRepository: git.groupRepository, groupModule: git.groupModule, showIgnored: git.showIgnored,
			changeSearch: git.changeSearch, changeQuery: git.changeQuery, changeSearchOpen: git.changeSearchOpen}
	} else {
		*git = gitPanelState{directory: path}
	}
	key = strings.ToLower(path)
	if draft, ok := m.tools.gitDrafts[key]; ok {
		git.commit.SetText(draft.message)
		git.amend, git.commitSelection = draft.amend, draft.selection
		delete(m.tools.gitDrafts, key)
	}
	if cached, ok := m.tools.gitStatuses[key]; ok {
		git.snapshot = cached.status
		git.setDefaultRemote()
	}
}

func (m *editorApp) gitPanelProjects() []string {
	if m.ide == nil {
		return m.gitProjects()
	}
	project := m.currentToolbarProject()
	if roots := m.tools.repositories.byProject[project]; len(roots) != 0 {
		return slices.Clone(roots)
	}
	if project == "" {
		return nil
	}
	return []string{project}
}

func (m *editorApp) gitProjectDirectory() string {
	if m.ide == nil && m.active != nil && m.active.doc.path != "" {
		if root := nearestGitWorktree(filepath.Dir(m.active.doc.path)); root != "" {
			return root
		}
	}
	paths := m.gitPanelProjects()
	if len(paths) == 0 {
		return ""
	}
	if slices.Contains(paths, m.tools.git.directory) {
		return m.tools.git.directory
	}
	if _, scanned := m.tools.repositories.byProject[m.currentToolbarProject()]; m.tools.repositories.scan != nil && !scanned {
		if m.gitPanelInCurrentProject(m.tools.git.directory) {
			return m.tools.git.directory
		}
		return ""
	}
	if m.active != nil {
		if repository := m.gitRepositoryAt(m.active.doc.path); slices.Contains(paths, repository) {
			return repository
		}
		project := m.projectRoot(m.active.doc.path)
		for _, path := range paths {
			if m.projectRoot(path) == project {
				return path
			}
		}
	}
	return paths[0]
}

func (m *editorApp) toolDirectories() []string {
	paths := m.projectDirectories()
	if active := m.active; active != nil && active.doc.path != "" && !slices.ContainsFunc(paths, func(path string) bool {
		return gitPathWithin(path, active.doc.path)
	}) {
		paths = append(paths, filepath.Dir(active.doc.path))
	}
	return paths
}

func (m *editorApp) toolDirectory() string {
	paths := m.toolDirectories()
	if len(paths) == 0 {
		return ""
	}
	if m.active != nil {
		best := ""
		for _, path := range paths {
			if len(path) > len(best) && gitPathWithin(path, m.active.doc.path) {
				best = path
			}
		}
		if best != "" {
			return best
		}
	}
	return paths[0]
}

func (m *editorApp) openGitCommitPanel() {
	if !m.tools.gitOpen {
		m.useTool("Git")
	} else {
		m.leavePasswordVault()
	}
	m.tools.git.stashPage = ""
	m.tools.git.focusCommit = true
	if m.ide != nil {
		m.ide.gitCommitRail = true
	}
}

func (m *editorApp) useTool(name string) {
	returningFromVault := m.leavePasswordVault()
	if name == "Git" {
		if m.ide != nil {
			m.ide.gitCommitRail = false
		}
		if m.tools.gitOpen && !returningFromVault {
			m.tools.gitOpen = false
			m.focusActiveSource()
			return
		}
		m.openProjectGit(m.gitProjectDirectory())
		return
	}
	if name == "终端" {
		if m.ideToolVisible(ideTerminal) && !returningFromVault {
			m.hideIDETool(ideTerminal)
			return
		}
		if m.ide == nil && m.tools.terminalOpen && !returningFromVault {
			m.tools.terminalOpen = false
			m.focusActiveSource()
			return
		}
		if m.ide == nil {
			m.revealWorkbenchPanel(panelTerminal)
		}
		directory := ""
		if m.tools.terminal != nil {
			directory = m.tools.terminal.directory
		}
		m.openLocalShell(directory)
	}
}

func (m *editorApp) showProjectGitPanel() {
	m.revealWorkbenchPanel(panelGit)
	m.closeTodoXPanel()
	m.leavePasswordVault()
	if m.ai.open {
		m.toggleAIPanel()
	}
	m.translation, m.templatePanel = nil, nil
	if !m.tools.gitOpen {
		m.tools.gitOpen = true
		if m.tools.gitSplit.Ratio == 0 {
			m.tools.gitSplit = m.newAssetSplit()
			if m.ide != nil {
				m.tools.gitSplit.Ratio = .33
			}
		}
	}
}

func (m *editorApp) openProjectGit(path string) {
	git := &m.tools.git
	m.showProjectGitPanel()
	if !git.canChangeRepository() || git.request != nil && strings.EqualFold(git.directory, path) {
		return
	}
	m.setGitDirectory(path)
	if path != "" && !m.tools.gitStatuses[strings.ToLower(path)].fresh() {
		m.startGit(gitRefresh, "", nil)
	}
}

func (m *editorApp) startGit(action gitAction, input string, paths []string) {
	git := &m.tools.git
	event := "git." + string(action)
	if git.request != nil || git.directory == "" || git.review != nil && git.review.apply != nil {
		m.recordDiagnostic(event+".start", errDiagnosticUnavailable)
		if action.reportsResult() {
			m.notifyGitResult(string(action), uiText("当前无法执行 Git 操作，请稍后重试。"))
		}
		return
	}
	if action != gitRefresh {
		git.commitAI.request, git.commitAI.paths, git.commitAI.original = nil, nil, ""
	}
	directory := git.directory
	if action == gitPull || action == gitPullRebase {
		if input == "" || input == git.snapshot.branch+"\x00"+git.snapshot.tracking {
			input = gitPullSelection(git.snapshot.branch, git.snapshot.tracking, git.snapshot.trackingSource())
		}
	}
	var openFiles []string
	if action.updatesOpenFiles() {
		requiresSavedFiles := action == gitShelfSave || action == gitStashApply || action == gitStashPop || action == gitSwitchRebase || action == gitMergeBranch || action == gitRebaseBranch || action == gitInteractiveRebase ||
			action == gitContinueBranch || action == gitAbortBranch || action == gitSkipBranch || action == gitPullRebase || action == gitPullWithStash || action == gitPullRebaseWithStash || action == gitRestorePullStash ||
			action == gitCherryPickCommit || action == gitRevertCommit || action == gitApplyPatch
		git.fileHashes = make(map[string][32]byte)
		for _, tab := range m.tabs {
			owner := m.gitRepositoryAt(tab.doc.path)
			if owner != "" && !strings.EqualFold(owner, git.snapshot.root) ||
				owner == "" && !gitPathWithin(git.snapshot.root, tab.doc.path) {
				continue
			}
			resolvingBySide := action == gitResolveConflict && input != "" && len(paths) == 1 &&
				strings.EqualFold(filepath.Join(git.snapshot.root, paths[0]), tab.doc.path)
			stashingTaskFile := action == gitTaskStash && slices.ContainsFunc(paths, func(path string) bool {
				return editorPathsEqual(filepath.Join(git.snapshot.root, path), tab.doc.path)
			})
			restoringFile := (action == gitRestoreWorktree || action == gitRestoreHunk || action == gitRestoreRevision) && len(paths) > 0 &&
				editorPathsEqual(filepath.Join(git.snapshot.root, paths[0]), tab.doc.path)
			if (requiresSavedFiles || resolvingBySide || stashingTaskFile || restoringFile) && tab.doc.path != "" &&
				(tab.modified() || tab.hasResultDraft() || tab.savingText != nil || tab.source.text != nil && tab.source.text.CompositionActive()) {
				m.recordDiagnostic(event+".unsaved-tabs", errDiagnosticUnavailable)
				git.issue = uiText("请先保存或关闭有未保存修改的标签：") + tab.title()
				m.notifyGitResult(string(action), git.issue)
				return
			}
			if aiTextTab(tab) && tab.doc.path != "" {
				openFiles = append(openFiles, tab.doc.path)
				git.fileHashes[tab.doc.path] = tab.doc.diskHash
			}
		}
	}
	git.requestAction = action
	if action != gitRefresh {
		m.recordDiagnostic(event+".start", nil)
	}
	if action == gitListMessages {
		git.commitProblem = ""
	} else {
		git.issue, git.message = "", ""
		if action != gitRefresh {
			git.message = fmt.Sprintf(uiText("正在执行 %s…"), uiText(string(action)))
		}
	}
	git.request = ui.NewEffect[gitResult, int](func(ctx context.Context) (gitResult, error) {
		return runProjectGit(m.gitCommandContext(ctx), directory, action, input, paths, openFiles), nil
	})
}

func (m *editorApp) startGitBranchBatch(roots []string, branch gitBranchRef) {
	git := &m.tools.git
	if git.request != nil || len(roots) == 0 {
		return
	}
	fileHashes := make(map[string][32]byte)
	var openFiles []string
	for _, tab := range m.tabs {
		path := tab.doc.path
		if path == "" {
			continue
		}
		owner := m.gitRepositoryAt(path)
		inRange := slices.ContainsFunc(roots, func(root string) bool {
			if owner != "" {
				return strings.EqualFold(owner, root)
			}
			return gitPathWithin(root, path)
		})
		if !inRange {
			continue
		}
		if tab.modified() || tab.hasResultDraft() {
			git.issue = uiText("请先保存或关闭有未保存修改的标签：") + tab.title()
			m.notifyGitResult(string(gitSwitchBranches), git.issue)
			return
		}
		if aiTextTab(tab) {
			openFiles = append(openFiles, path)
			fileHashes[path] = tab.doc.diskHash
		}
	}
	active := git.snapshot.root
	git.fileHashes, git.requestAction = fileHashes, gitSwitchBranches
	git.issue, git.message = "", ""
	git.request = ui.NewEffect[gitResult, int](func(ctx context.Context) (gitResult, error) {
		return switchGitBranches(ctx, active, roots, branch, openFiles), nil
	})
}

func (m *editorApp) updateProjectGit(c ui.C) {
	git := &m.tools.git
	m.updateAutoFetch(c.Part("auto-fetch"))
	m.updateGitCommitAI(c.Part("git-commit-ai"))
	m.updateGitWatch(c.Part("git-watch"))
	if git.request == nil {
		if git.refreshOnActivate && (git.review == nil || git.review.inline) && git.commitReview == nil {
			git.refreshOnActivate = false
			m.startGit(gitRefresh, "", nil)
		}
		return
	}
	ui.Effect(c, git.request, 0)
	result, err, done := git.request.Take()
	if !done {
		return
	}
	git.request = nil
	notifyRefresh := git.notifyRefresh
	git.notifyRefresh = false
	if result.statusValid {
		git.refreshOnActivate = false
		current := result.status
		if current.root == "" && git.projectScope.path == "" {
			delete(m.tools.gitStatuses, strings.ToLower(git.directory))
		}
		m.cacheGitStatus(current, time.Now())
		m.syncGitOverviewStatuses()
		if strings.EqualFold(current.root, git.watch.root) {
			git.watch.acceptStatus(result.statusReadAt)
		}
	}
	m.refreshGitWorkspaceAfterResult(result)
	keepCommitDraft := false
	if attempt := git.commitAttempt; attempt != nil && !attempt.open {
		if result.commitWarning != "" {
			if m.gitPanelInCurrentProject(attempt.root) {
				attempt.warning, attempt.open = result.commitWarning, true
			} else {
				git.commitAttempt = nil
			}
			return
		}
		git.commitAttempt = nil
		if d := attempt.lines; d != nil {
			keepCommitDraft = git.amend || strings.TrimSpace(git.commit.Text()) != attempt.message
			if !result.committed {
				d.problem = result.commitProblem
				if d.problem == "" {
					d.problem = result.fail
				}
				if err != nil {
					d.problem = err.Error()
				}
				m.gitActivity.partial = d
			}
		}
		if result.commitProblem != "" {
			git.commitProblem = result.commitProblem
			m.notifyGitResult(string(result.action), result.commitProblem)
			m.checkFiles = true
			m.invalidator.Invalidate()
			return
		}
		if result.committed && attempt.pushRemote != "" {
			git.pushAfterCommit, git.pushBranch = attempt.pushRemote, attempt.branch
		}
	}
	scope := git.projectScope
	git.projectScope = projectGitScope{}
	fileHashes := git.fileHashes
	git.fileHashes = nil
	if err != nil {
		m.recordDiagnostic("git."+string(git.requestAction)+".complete", err)
		git.issue = err.Error()
		if scope.path != "" {
			m.notifyGitResult(string(scope.action), git.issue)
		} else if notifyRefresh || git.requestAction.reportsResult() {
			m.notifyGitResult(string(git.requestAction), git.issue)
		}
		return
	}
	if result.action != gitRefresh || result.fail != "" {
		m.recordDiagnosticOutcome("git."+string(result.action)+".complete", result.fail != "")
	}
	if result.action == gitPullBatch {
		m.finishGitBatch(result, fileHashes)
		return
	}
	details := result.fail
	conflicted := result.fail != "" && result.statusValid && result.status.hasConflicts() && result.action.updatesOpenFiles() &&
		result.action != gitResolveConflict && (result.action != gitAbortBranch || result.restoringPullBackup)
	if conflicted {
		result.fail = uiText("检测到 Git 冲突，请逐个解决冲突文件。")
		if result.restoringPullBackup {
			result.fail = uiText("恢复本地改动时出现冲突，备份仍在 Git 贮藏中。")
		}
	}
	if notifyRefresh || result.action.reportsResult() {
		notice := gitOperationNotice{action: string(result.action), root: result.status.root, problem: result.fail, details: details, note: result.note, backupRef: result.backupRef}
		m.attachGitReport(&notice, result)
		switch {
		case result.backupRef != "":
			notice.next = gitNoticeBackup
		case conflicted:
			notice.next = gitNoticeConflicts
		case result.fixup != nil:
			notice.next, notice.fixup = gitNoticeFixup, result.fixup
		case result.pullBlocked != nil:
			notice.problem, notice.next = uiText("本地改动阻止了拉取"), gitNoticePullBlock
		case result.action == gitPushBranch && result.fail != "" && result.pushTarget.ref != "":
			notice.push, notice.next = result.pushTarget, gitNoticePreviewPush
			if len(result.pushChecks) > 0 {
				notice.details += "\n" + result.note
			}
		}
		m.addGitNotice(notice)
		if result.fail == "" && (result.action == gitFetch || notice.next == gitNoticeUpdate) {
			m.gitActivity.markFetched(notice.root)
		}
		if notice.next == gitNoticeUpdate && m.gitActivity.preferences.ShowUpdates && notice.report.head != notice.report.base && m.gitActivity.retry == nil {
			m.openGitReport(notice)
		}
	}
	if result.action == gitListMessages {
		git.commitProblem = result.fail
		git.commitMessages = result.items
		if git.amend && strings.TrimSpace(git.commit.Text()) == "" && len(git.commitMessages) > 0 {
			git.commit.SetText(strings.TrimSpace(git.commitMessages[0]))
			git.focusCommit = true
		}
		return
	}
	if scope.path != "" && (result.fail != "" || result.statusValid && result.status.root == "") {
		git.issue = result.fail
		if git.issue == "" {
			git.issue = uiText("此目录还没有 Git 仓库")
		}
		m.notifyGitResult(string(scope.action), git.issue)
		return
	}
	if scope.path != "" && result.statusValid && result.status.root != "" {
		project := m.projectRoot(scope.path)
		if project == "" && m.ide != nil {
			return
		}
		directory := project
		if project == "" || gitPathWithin(project, result.status.root) {
			directory = result.status.root
		}
		if !strings.EqualFold(git.directory, directory) || !strings.EqualFold(git.snapshot.root, result.status.root) {
			m.setGitDirectory(directory)
		}
	}
	git.issue, git.message = result.fail, ""
	switch result.action {
	case gitListIgnored:
		git.ignored, git.rows = result.items, nil
		return
	case gitListStashes:
		git.stashes = result.items
		return
	}
	switch result.action {
	case gitListBranches:
		git.branches.available = result.branches
		git.branches.list = ui.ListState{}
		return
	case gitCompareBranch, gitCompareWorking, gitComparePushTarget:
		if result.fail == "" {
			git.branches.switching = false
			m.workspaceToolbar.git.open = false
			m.openGitBranchComparison(result.status.root, result.branchComparison)
		}
		return
	case gitSwitchBranches:
		m.tools.gitOverview.refresh = true
		m.refreshGitFiles(result, fileHashes)
		if result.statusValid {
			git.snapshot, git.rows, git.commitSelection = result.status, nil, nil
		}
		if result.fail == "" {
			git.branches.switching = false
			m.workspaceToolbar.git.open = false
		}
		m.checkFiles = true
		m.invalidator.Invalidate()
		return
	}
	if result.statusValid {
		git.snapshot, git.rows = result.status, nil
		if project := m.projectRoot(git.directory); project != "" && gitPathWithin(project, result.status.root) && gitPathWithin(result.status.root, git.directory) {
			git.directory = result.status.root
		}
	}
	if result.statusValid && len(git.commitSelection) > 0 {
		present := make(map[string]bool, len(git.snapshot.changes))
		for _, change := range git.snapshot.changes {
			present[change.path] = true
		}
		for path := range git.commitSelection {
			if !present[path] {
				delete(git.commitSelection, path)
			}
		}
	}
	m.invalidator.Invalidate()
	previousRemote := git.remote
	git.setDefaultRemote()
	if result.action.updatesOpenFiles() {
		m.checkFiles = true
		m.refreshGitFiles(result, fileHashes)
	}
	if restore := git.restore; restore != nil && result.action == restore.action {
		restore.working = false
		review := git.review
		samePreview := review != nil && review.revision == "" &&
			review.change.path == restore.path && strings.EqualFold(review.root, restore.root)
		if result.fail == "" {
			git.restore = nil
			if samePreview {
				if result.action == gitRestoreHunk {
					review.readDiff()
				} else {
					m.closeGitInlineDiff()
				}
			}
		} else {
			restore.problem = result.fail
			restore.fingerprint = ""
			if samePreview {
				review.readDiff()
			}
		}
	}
	if result.action == gitInteractiveRebase && git.interactive != nil {
		git.interactive.working = false
		if result.fail == "" || result.statusValid && result.status.operation == "rebase" {
			git.interactive = nil
			if result.status.operation == "rebase" {
				m.showProjectGitPanel()
			}
		} else {
			git.interactive.problem = result.fail
		}
	}
	// Restoring a file does not move HEAD. Keep the exact history selection,
	// comparison, scroll position and navigation stack for the next file.
	restoredFile := result.action == gitRestoreRevision || result.action == gitRestoreWorktree || result.action == gitRestoreHunk || result.action == gitRestoreMany || result.action == gitReverseFile
	if result.committed || !restoredFile && result.action.updatesOpenFiles() && (result.fail == "" || result.status.operation != "" || result.action == gitFixup) {
		m.refreshChangedGitLog(result.status.root)
	}
	if discard := git.stashDiscard; result.action == gitStashDrop && discard != nil {
		discard.working = false
		if result.fail == "" {
			git.stashDiscard = nil
		} else {
			discard.problem = result.fail
		}
	}
	if restore := m.gitRevisionRestore; result.action == gitRestoreRevision && restore != nil && restore.working {
		restore.working = false
		if result.fail == "" {
			m.gitRevisionRestore = nil
		} else {
			restore.problem = result.fail
		}
	}
	if patch := m.gitPatchImport; patch != nil && result.action == gitApplyPatch && patch.applying {
		if result.fail == "" {
			m.gitPatchImport = nil
		} else {
			patch.applying, patch.problem = false, result.fail
		}
	}
	if remotes := git.remotesDialog; remotes != nil && remotes.action != "" && remotes.action == result.action {
		remotes.action, remotes.problem = "", result.fail
		if result.fail == "" {
			switch result.action {
			case gitAddRemote:
				remotes.name, remotes.adding = strings.TrimSpace(remotes.newName.Text()), false
			case gitRenameRemote:
				next := strings.TrimSpace(remotes.newName.Text())
				if previousRemote == remotes.name && slices.Contains(git.snapshot.remotes, next) {
					git.remote = next
				}
				remotes.name = next
			case gitRemoveRemote:
				remotes.name = git.remote
			}
			remotes.managing = ""
			remotes.reload()
		}
	}
	if tags := git.tags; tags != nil && tags.action != "" && tags.action == result.action {
		tags.action, tags.problem = "", result.fail
		if result.fail == "" {
			if result.action == gitCreateTag {
				tags.name.SetText("")
				tags.annotation.SetText("")
			}
			tags.reload()
		}
	}
	if result.statusValid {
		m.updateGitConflictDialog(result, conflicted)
		if result.pullBlocked != nil {
			git.pullBlock = newGitPullBlock(result, details)
			m.workspaceToolbar.git.open = false
			m.showProjectGitPanel()
		} else if result.action == gitPullWithStash || result.action == gitPullRebaseWithStash ||
			(result.action == gitPull || result.action == gitPullRebase) && result.fail == "" {
			git.pullBlock = gitPullBlockDialog{}
		}
	}
	if dialog := m.workspaceToolbar.git.confirm; dialog != nil && dialog.working {
		dialog.working = false
		if dialog.push != nil && len(result.pushChecks) > 0 && result.fail != "" {
			dialog.push.options.until, dialog.push.options.retry = result.pushTarget.until, result.pushTarget.retry
			dialog.push.plan, dialog.push.page = nil, nil
			dialog.push.checks = result.pushChecks
			dialog.push.options.force, dialog.push.confirmedForce = false, false
		}
		if result.fail == "" || result.pullBlocked != nil || result.status.operation != "" && result.action.updatesOpenFiles() {
			m.workspaceToolbar.git.confirm = nil
		}
		if result.status.operation != "" && result.action.updatesOpenFiles() {
			m.showProjectGitPanel()
		}
	}
	if result.fail != "" {
		if result.action == gitCommit || result.action == gitAmend || result.action == gitCommitSelected || result.action == gitAmendSelected {
			git.pushAfterCommit, git.pushBranch = "", ""
			if result.committed && !keepCommitDraft {
				git.commit.SetText("")
				git.amend, git.commitMessages = false, nil
			}
		}
		return
	}
	if retry := m.gitActivity.retry; retry != nil && editorPathsEqual(retry.root, result.status.root) {
		switch result.action {
		case gitPull, gitPullRebase, gitPullWithStash, gitPullRebaseWithStash, gitContinueBranch, gitSkipBranch:
			if result.status.operation == "" && !result.status.hasConflicts() {
				m.gitActivity.retry = nil
				if retry.push.ref == "refs/heads/"+result.status.branch && result.status.mapping.remote == retry.push.remote && result.status.mapping.ref == retry.push.target {
					m.followGitNotice(*retry)
				}
			}
		case gitAbortBranch, gitSwitchBranch, gitSwitchBranchRef, gitSwitchRevision:
			m.gitActivity.retry = nil
		}
	}
	if result.action == gitCommit || result.action == gitAmend || result.action == gitCommitSelected || result.action == gitAmendSelected {
		if m.ide != nil {
			m.ide.gitBlame.next = time.Time{}
		}
		if !keepCommitDraft {
			git.commit.SetText("")
			git.amend, git.commitMessages = false, nil
		}
		remote, branch := git.pushAfterCommit, git.pushBranch
		git.pushAfterCommit, git.pushBranch = "", ""
		if remote != "" {
			if result.report != nil && m.gitPanelInCurrentProject(result.status.root) && branch == result.status.branch && slices.Contains(result.status.remotes, remote) {
				m.openGitStatusPush(result.status, remote)
				if dialog := m.workspaceToolbar.git.confirm; dialog != nil && dialog.push != nil {
					dialog.push.options.until = result.report.head
					dialog.previewPush()
				}
				return
			}
			git.issue = uiText("已提交。分支或远程仓库已更改，请确认后手动推送。")
		}
	}
	if scope.path != "" {
		m.applyProjectGitScope(scope)
		return
	}
	if result.action == gitAddRemote {
		git.address.SetText("")
	}
	if result.action == gitInit {
		m.tools.repositories.refresh = true
	}
	if result.action == gitCreateBranch {
		git.commitSelection = nil
		git.branches.creating = false
	}
	if result.action == gitSwitchBranch || result.action == gitSwitchBranchRef || result.action == gitSwitchRevision ||
		result.action == gitSwitchUpdate || result.action == gitSwitchRebase {
		if result.action == gitSwitchRevision {
			m.workspaceToolbar.git.task = nil
		}
		git.commitSelection = nil
		git.branches.switching = false
		m.workspaceToolbar.git.open = false
	}
	if result.action == gitFetch && git.branches.switching {
		m.startGit(gitListBranches, "", nil)
		return
	}
	if git.stashPage != "" && (result.action == gitShelfSave || result.action == gitStashSave || result.action == gitStashApply || result.action == gitStashPop || result.action == gitStashDrop) {
		git.stashMessage.SetText("")
		m.startGit(gitListStashes, "", nil)
	} else if git.showIgnored && (result.action == gitRefresh || result.action == gitStage || result.action == gitStageAll || result.action == gitUnstage) {
		m.startGit(gitListIgnored, "", nil)
	}
}

func (git *gitPanelState) setDefaultRemote() {
	if git.remoteSelected && slices.Contains(git.snapshot.remotes, git.remote) {
		return
	}
	git.remoteSelected = false
	git.remote = branchRemote(gitWorkspaceRepository{remotes: git.snapshot.remotes}, git.snapshot.branchRef())
}

func (m *editorApp) refreshGitWorkspaceAfterResult(result gitResult) {
	git := &m.tools.git
	automatic, metadata := git.watch.refreshing, git.watch.refreshingMetadata
	git.watch.refreshing, git.watch.refreshingMetadata = false, false
	if m.ide == nil {
		return
	}
	if result.action == gitSwitchBranches {
		for _, root := range result.affectedRepositories {
			var status *gitStatus
			if result.statusValid && strings.EqualFold(root, result.status.root) {
				status = &result.status
			}
			m.workspaceToolbar.git.refreshRepository(root, status)
			if strings.EqualFold(root, git.watch.root) {
				git.watch.metadataDirty = false
			}
		}
		return
	}
	switch result.action {
	case gitListBranches, gitCompareBranch, gitCompareWorking, gitComparePushTarget, gitListStashes, gitListIgnored, gitListMessages,
		gitStage, gitStageAll, gitUnstage, gitStashSave, gitStashApply, gitStashPop:
		return
	case gitRefresh:
		before, after := git.snapshot, result.status
		if automatic && !metadata && (!result.statusValid ||
			before.branch == after.branch && before.tracking == after.tracking && before.operation == after.operation && slices.Equal(before.remotes, after.remotes)) {
			return
		}
	case gitCommit, gitAmend, gitCommitSelected, gitAmendSelected, gitCherryPickCommit, gitRevertCommit:
		if !result.committed && !result.status.hasConflicts() {
			return
		}
	}
	root := result.status.root
	if root == "" {
		return
	}
	var status *gitStatus
	if result.statusValid {
		status = &result.status
	}
	m.workspaceToolbar.git.refreshRepository(root, status)
	// The queued refs read covers Git metadata events already observed for this
	// repository. A later event can still independently request another read.
	if strings.EqualFold(root, git.watch.root) {
		git.watch.metadataDirty = false
	}
}

const terminalPanelRadius = 12

func (m *editorApp) terminalPanel(c ui.C, blocked bool) {
	maximized := m.maximizedPanel == panelTerminal || m.maximizedPanel == panelIDETool(ideTerminal)
	headingHeight := float32(34)
	if maximized {
		headingHeight = 42
	}
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).MarginX(workspaceInset).MarginBottom(workspaceInset).
		Background(m.theme.Background).Radius(terminalPanelRadius).Clip().Children(func() {
		ui.Row(c).FillWidth().Height(headingHeight).PadX(10).Gap(5).Items(ui.Center).Children(func() {
			if m.ide == nil {
				ui.Text(c, uiText("终端")).Bold().FontSize(12)
			}
			m.shellActions(c.Part("shell-controls"), blocked)
			if m.ide == nil {
				m.panelMaximizeButton(c.Part("maximize"), panelTerminal, blocked)
			}
			if m.ide == nil && ui.Button(c, uiText("收起底部面板")).Icon(closeIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
				c.After(func() {
					m.tools.terminalOpen = false
					m.focusActiveSource()
				})
			}
		})
		m.shellTabs(c.Part("shell-tabs"), blocked)
		ui.Slot(c).FillWidth().Height(1).Background(m.workbenchEdge())
		if maximized {
			ui.Column(c.Part("maximized-terminal")).FillWidth().Grow(1).MinHeight(0).Pad(8).
				Children(func() { m.shellPanel(c.Part("terminal"), blocked) })
		} else {
			m.shellPanel(c.Part("terminal"), blocked)
		}
	})
}

func (m *editorApp) refreshGitFiles(result gitResult, fileHashes map[string][32]byte) {
	unchangedTab := func(path string) *editorTab {
		tab := m.tabAtPath(path)
		hash, tracked := fileHashes[path]
		if !tracked || !aiTextTab(tab) || tab.doc.diskHash != hash || tab.modified() || tab.hasResultDraft() {
			return nil
		}
		if _, composing := tab.source.text.Composition(); composing {
			return nil
		}
		return tab
	}
	for path, doc := range result.updated {
		tab := unchangedTab(path)
		if tab == nil || doc.diskHash == tab.doc.diskHash {
			continue
		}
		caret := tab.source.text.Caret()
		tab.doc = doc
		tab.source.replace(doc.saved)
		tab.source.text.MoveTo(min(caret, tab.source.text.RuneCount()), false)
		tab.search.refresh()
		m.results.dirty = true
	}
	for _, path := range result.missing {
		if tab := unchangedTab(path); tab != nil {
			tab.name = tab.title()
			tab.doc.path, tab.doc.saved, tab.doc.diskHash = "", "", [32]byte{}
			m.results.dirty = true
		}
	}
	if m.workspace != nil {
		for _, root := range m.workspace.roots {
			changed := func(path string) bool {
				return path != "" && (gitPathWithin(path, root.path) || gitPathWithin(root.path, path))
			}
			if root.loaded && (changed(result.status.root) || slices.ContainsFunc(result.switched, changed)) {
				m.refreshProject(root, "")
			}
		}
	}
}

func (m *editorApp) gitPanelInCurrentProject(directory string) bool {
	project := m.currentToolbarProject()
	return m.ide == nil || project == "" || directory == "" || gitPathWithin(project, directory)
}

func (m *editorApp) gitPanel(c ui.C, blocked bool) {
	git := &m.tools.git
	busy := blocked || git.request != nil
	snapshot := git.snapshot
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).PadX(9).PadY(7).Gap(5).Children(func() {
		if m.gitSidebarHeight(c) < 430 && snapshot.root != "" && git.stashPage == "" && m.gitPanelInCurrentProject(git.directory) {
			ui.Scroll(c.Part("short-git-panel")).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() {
				ui.Column(c).FillWidth().Gap(5).Children(func() {
					m.gitPanelContents(c, blocked, true)
				})
			})
			m.gitCommitComposer(c.Part("commit"), busy || snapshot.operation != "")
			return
		}
		m.gitPanelContents(c, blocked, false)
	})
}

func (m *editorApp) gitPanelContents(c ui.C, blocked, pinComposer bool) {
	git := &m.tools.git
	busy := blocked || git.request != nil
	snapshot := git.snapshot
	paths := m.gitPanelProjects()
	if !m.gitPanelInCurrentProject(git.directory) {
		ui.Text(c, uiText("正在切换 Git 仓库…")).Muted().FontSize(12)
		return
	}
	if git.directory == "" {
		ui.Row(c).Gap(8).Items(ui.Center).Children(func() {
			label := uiText("添加项目后可查看 Git 状态")
			if m.ide == nil {
				label = uiText("打开仓库中的文件或添加项目以查看 Git 状态")
			}
			if m.tools.repositories.scan != nil {
				label = uiText("正在查找项目中的 Git 仓库…")
			}
			if git.issue != "" {
				label = git.issue
			}
			ui.Text(c, label).Muted().FontSize(12)
			if ui.Button(c, uiText("添加项目")).Outline().Height(28).Disabled(busy).Clicked() {
				c.After(m.openFolder)
			}
		})
		return
	}
	multiple := m.ide != nil && len(paths) > 1
	if snapshot.root != "" && c.Bounds().Width < 1120 && m.gitActivity.collapsed {
		if ui.Button(c.Part("expand-repo"), m.gitRepositoryLabel(snapshot.root)+" · "+snapshot.branch).Ghost().Icon(chevronRightIcon).Height(25).FillWidth().Ellipsis().Tooltip(uiText("展开或收起仓库信息")).Clicked() {
			m.gitActivity.collapsed = false
		}
	} else {
		m.gitRepositoryHeader(c.Part("repository"), paths, busy)
	}
	if snapshot.root != "" {
		m.gitRemoteControls(c.Part("remotes"), busy, multiple)
	}
	if git.issue != "" {
		ui.Wrap(c, git.issue).FillWidth().MaxHeight(52).Clip().Color(m.theme.Danger).FontSize(12)
	} else if git.request != nil && git.message != "" {
		ui.Text(c, git.message).Muted().FontSize(11).Ellipsis()
	}
	if snapshot.root == "" && !multiple {
		if git.request == nil {
			git.focusCommit = false
		}
		if git.request == nil && git.issue == "" {
			ui.Row(c).Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, uiText("此项目尚未初始化 Git")).Muted().FontSize(12)
				if ui.Button(c, uiText("初始化仓库")).Outline().Height(28).Disabled(busy).Clicked() {
					c.After(func() { m.startGit(gitInit, "", nil) })
				}
			})
		}
		return
	}
	m.gitBranchOperationControls(c.Part("operation"), snapshot.root, snapshot.operation, busy)
	if snapshot.pullBackup.oid != "" && snapshot.branch == snapshot.pullBackup.branch && snapshot.operation == "" &&
		ui.Button(c.Part("restore-pull-backup"), uiText(string(gitRestorePullStash))).Secondary().Height(27).Disabled(busy || snapshot.hasConflicts()).Clicked() {
		c.After(func() { m.startGit(gitRestorePullStash, "", nil) })
	}
	if snapshot.operation == "" && snapshot.hasConflicts() {
		m.gitConflictsButton(c.Part("conflict-list"), busy)
	}
	if git.mergeEditor == nil || m.active != git.conflict {
		m.gitConflictToolbar(c.Part("conflicts"), blocked)
	}
	if git.stashPage != "" {
		m.gitStashesView(c.Part("stashes"), busy)
		return
	}
	changes := func() {
		m.gitCommitTools(c.Part("changes-toolbar"), busy)
		m.gitChangesView(c.Part("changes"), blocked || git.projectScope.path != "" || git.request != nil && git.requestAction != gitRefresh)
	}
	if pinComposer {
		ui.Column(c).FillWidth().Height(110).Gap(4).Children(changes)
		return
	}
	commit := func() { m.gitCommitComposer(c.Part("commit"), busy || snapshot.root == "" || snapshot.operation != "") }
	if m.maximizedPanel != panelGit || c.Bounds().Width < 850 {
		changes()
		commit()
		return
	}
	ui.Row(c.Part("git-columns")).FillWidth().Grow(1).MinHeight(0).Gap(12).Children(func() {
		ui.Column(c.Part("git-files")).Grow(1).FillHeight().MinWidth(0).MinHeight(0).Pad(9).
			Radius(9).Background(m.theme.Card).Children(changes)
		ui.Scroll(c.Part("git-composer")).Width(360).FillHeight().Shrink(0).MinHeight(0).Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Children(commit)
		})
	})
}

func (m *editorApp) gitRepositoryHeader(c ui.C, roots []string, busy bool) {
	git := &m.tools.git
	selected := git.directory
	if !slices.Contains(roots, selected) {
		roots = append(slices.Clone(roots), selected)
	}
	ui.Column(c).FillWidth().PadX(7).PadY(5).Gap(2).Radius(8).
		Background(m.theme.Card).Border(1, m.workbenchEdge()).Children(func() {
		ui.Row(c.Part("active")).FillWidth().Items(ui.Center).Gap(6).Children(func() {
			ui.Icon(c, folderIcon).Size(14, 14).Color(m.theme.MutedForeground).Shrink(0)
			if len(roots) == 1 {
				ui.Text(c, m.gitRepositoryLabel(selected)).Bold().FontSize(13).MinWidth(0).Ellipsis().Grow(1)
			} else if ui.Select(c.Part("repository-selector"), &selected, roots, m.gitRepositoryLabel).
				Label(uiText("Git 项目")).Grow(1).MinWidth(0).Height(26).Disabled(busy).Changed() {
				c.After(func() { m.openProjectGit(selected) })
			}
			if git.snapshot.root == "" {
				m.gitRepositoryActions(c.Part("more"), busy, m.ide != nil && len(roots) > 1)
			} else if c.Bounds().Width < 1120 && ui.Button(c.Part("collapse-repo"), uiText("展开或收起仓库信息")).Icon(chevronDownIcon).IconOnly().Ghost().Size(23, 22).Tooltip(uiText("展开或收起仓库信息")).Clicked() {
				m.gitActivity.collapsed = true
			}
		})
		if git.snapshot.root != "" {
			ui.Row(c.Part("branch")).FillWidth().Items(ui.Center).Gap(4).Children(func() {
				m.gitBranchControls(c.Part("controls"), busy)
			})
		}
	})
}

func (m *editorApp) gitRemoteControls(c ui.C, busy, multiple bool) {
	git := &m.tools.git
	status := git.snapshot
	ui.Row(c).FillWidth().Gap(2).Items(ui.Center).Children(func() {
		for _, command := range []struct {
			action   gitAction
			icon     gfx.Icon
			hint     string
			disabled bool
		}{
			{gitPull, gitPullIcon, "拉取并合并当前分支的上游", status.tracking == "" || status.operation != ""},
			{gitPush, exportIcon, "推送当前分支", git.remote == "" || status.branch == "" || strings.HasPrefix(status.branch, "HEAD ")},
			{gitFetch, gitFetchIcon, "获取远程更新", len(status.remotes) == 0},
		} {
			label := string(command.action)
			button := ui.Button(c.Key(label), uiText(label)).Icon(command.icon).Ghost().Height(28).PadX(6).MinWidth(0).
				FontSize(12).Tooltip(uiText(command.hint)).Disabled(busy || command.disabled)
			if command.action == gitPull {
				button.Secondary()
			}
			if button.Clicked() {
				c.After(func() {
					if command.action == gitPush {
						m.openGitStatusPush(status, git.remote)
						return
					}
					m.startGit(command.action, git.remote, nil)
				})
			}
		}
		ui.Slot(c).Grow(1)
		if ui.Button(c.Part("log"), uiText("提交记录")).Icon(historyCompareIcon).IconOnly().Ghost().Size(27, 28).Shrink(0).
			Tooltip(uiText("浏览 Git 提交记录")).Disabled(busy).Clicked() {
			c.After(func() { m.openGitDockedLog(git.snapshot.root, "") })
		}
		m.gitRepositoryActions(c.Part("more"), busy, multiple)
	})
	if len(status.remotes) > 1 {
		if ui.Select(c.Part("remote"), &git.remote, status.remotes, func(s string) string { return s }).Label(uiText("推送远程")).FillWidth().Height(29).Disabled(busy).Changed() {
			git.remoteSelected = true
		}
	}
	if len(status.remotes) == 0 {
		ui.Row(c.Part("add-remote")).FillWidth().Gap(7).Items(ui.Center).Children(func() {
			link := ui.TextField(c, &git.address, uiText("远程仓库地址"), uiText("远程仓库地址")).Height(27).Grow(1).MinWidth(70).Disabled(busy)
			canAdd := !busy && strings.TrimSpace(git.address.Text()) != ""
			button := ui.Button(c, uiText("添加远程")).Outline().Height(27).FontSize(12).Disabled(!canAdd)
			if canAdd && (button.Clicked() || link.Submitted()) {
				c.After(func() { m.startGit(gitAddRemote, git.address.Text(), nil) })
			}
		})
	}
}

func (m *editorApp) gitRepositoryActions(c ui.C, busy, multiple bool) {
	git := &m.tools.git
	label := uiText("更多 Git 操作")
	button := ui.Button(c.Part("trigger"), label).Icon(projectActionsIcon).IconOnly().Ghost().Size(27, 28).Shrink(0).
		Tooltip(label).Disabled(busy)
	if button.Clicked() {
		git.repositoryMenu = !git.repositoryMenu
	}
	ui.Menu(c, button, &git.repositoryMenu, func(items *ui.MenuItems) {
		m.gitManagementMenu(c, items, git.snapshot.root)
		if items.Item(uiText("更新选项…")).Icon(gitPullIcon).Disabled(git.snapshot.root == "").Clicked() {
			c.After(m.openGitUpdateOptions)
		}
		if items.Item(uiText("刷新 Git 状态")).Icon(refreshIcon).Clicked() {
			c.After(func() {
				m.tools.repositories.refresh, m.tools.gitOverview.refresh = true, true
				m.startGit(gitRefresh, "", nil)
				git.notifyRefresh = git.request != nil
			})
		}
		status := git.snapshot
		if items.Item(uiText(string(gitPullRebase))).Icon(gitPullIcon).
			Disabled(status.tracking == "" || status.operation != "").Clicked() {
			c.After(func() { m.startGit(gitPullRebase, status.branch+"\x00"+status.tracking, nil) })
		}
		if multiple && items.Item(uiText("批量更新仓库")).Icon(gitPullIcon).Clicked() {
			c.After(m.openGitBatchUpdate)
		}
		if len(m.gitPanelProjects()) > 1 && items.Item(uiText("批量审阅推送")).Icon(exportIcon).Clicked() {
			c.After(m.openGitPushBatch)
		}
		if items.Item(uiText("管理 Git 远程仓库")).Disabled(status.root == "").Clicked() {
			c.After(func() { m.openGitRemotes(status.root) })
		}
		if items.Item(uiText("管理 Git 标签")).Icon(historyCompareIcon).Disabled(status.root == "").Clicked() {
			c.After(func() { m.openGitTags(status.root, "HEAD") })
		}
		items.Separator()
		if items.Item(uiText("导入补丁…")).Icon(gitPullIcon).Disabled(status.root == "").Clicked() {
			c.After(func() { m.openGitPatch(status.root) })
		}
		if items.Item(uiText("从剪贴板导入补丁")).Icon(gitPullIcon).Disabled(status.root == "").Clicked() {
			c.After(func() { m.openGitClipboardPatch(status.root) })
		}
		patchPaths := git.selectedCommitPaths()
		exportLabel := "导出工作区补丁…"
		if len(patchPaths) > 0 {
			exportLabel = "导出所选变更补丁…"
		}
		if items.Item(uiText(exportLabel)).Icon(exportIcon).
			Disabled(status.root == "" || len(status.changes) == 0 || status.hasConflicts() || m.gitPatchExport != nil).Clicked() {
			c.After(func() { m.exportGitPatch(gitPatchSource{root: status.root, paths: patchPaths}) })
		}
		items.Separator()
		if items.Item(uiText("Git 操作记录")).Icon(historyCompareIcon).Clicked() {
			c.After(func() { m.gitOperations.open = true })
		}
	})
}
