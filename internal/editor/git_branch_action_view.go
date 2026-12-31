package editor

import (
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

type gitBranchActionDialog struct {
	open, working bool
	repo          gitWorkspaceRepository
	branch        gitBranchRef
	action        gitAction
	name          ui.Field
	remote        string
	push          *gitPushReview
}

func (m *editorApp) openGitBranchAction(repo gitWorkspaceRepository, branch gitBranchRef, action gitAction) {
	if !m.bindToolbarGit(repo) {
		return
	}
	s := &m.workspaceToolbar.git
	m.tools.git.issue = ""
	dialog := &gitBranchActionDialog{open: true, repo: repo, branch: branch, action: action}
	if action == gitRenameBranch {
		dialog.name.SetText(branch.name)
	}
	if action == gitPushBranch {
		dialog.remote = branchRemote(repo, branch)
		dialog.push = &gitPushReview{}
		dialog.resetPushTarget()
	}
	s.open, s.confirm = false, dialog
}

func (m *editorApp) openToolbarGitPush(repo gitWorkspaceRepository) {
	if repo.head == "" || repo.detached || len(repo.remotes) == 0 {
		return
	}
	ref := "refs/heads/" + repo.head
	if i := slices.IndexFunc(repo.branches, func(branch gitBranchRef) bool { return branch.ref == ref }); i >= 0 {
		m.openGitBranchAction(repo, repo.branches[i], gitPushBranch)
	}
}

func branchRemote(repo gitWorkspaceRepository, branch gitBranchRef) string {
	if branch.push.remote != "" {
		if slices.Contains(repo.remotes, branch.push.remote) {
			return branch.push.remote
		}
		return ""
	}
	if slices.Contains(repo.remotes, branch.mapping.remote) {
		return branch.mapping.remote
	}
	for _, remote := range repo.remotes {
		if strings.HasPrefix(branch.upstream, "refs/remotes/"+remote+"/") {
			return remote
		}
	}
	if len(repo.remotes) == 1 {
		return repo.remotes[0]
	}
	if slices.Contains(repo.remotes, "origin") {
		return "origin"
	}
	return ""
}

func (m *editorApp) showGitBranchAction(c ui.C) {
	s := &m.workspaceToolbar.git
	dialog := s.confirm
	if dialog == nil {
		return
	}
	if dialog.action == gitPushBranch {
		m.showGitPushReview(c, dialog)
		return
	}
	git := &m.tools.git
	title := uiText(string(dialog.action))
	busy := dialog.working || git.request != nil
	if ui.ModalWith(c, &dialog.open, title, ui.ModalSpec{Width: 450, NoClose: busy}, func() {
		ui.Column(c).FillWidth().Gap(7).Children(func() {
			scope := m.gitRepositoryLabel(dialog.repo.root)
			if dialog.branch.name != "" {
				scope += " · " + dialog.branch.name
			}
			ui.Wrap(c, scope).FillWidth().Bold()
			switch dialog.action {
			case gitRenameBranch:
				ui.TextField(c.Part("name"), &dialog.name, uiText("分支名称"), uiText("输入分支名称")).FillWidth().Disabled(busy)
			case gitMergeBranch, gitRebaseBranch, gitSwitchRebase:
				ui.Wrap(c, uiText("当前分支")+" · "+dialog.repo.head).FillWidth().Muted()
			case gitDeleteBranch:
				ui.Wrap(c, uiText("Git 会拒绝删除未合并或正在使用的分支。")).FillWidth().Muted()
			case gitAbortBranch:
				ui.Wrap(c, uiText("中止将还原到操作开始前的状态。")).FillWidth().Muted()
			}
			if git.issue != "" {
				ui.Wrap(c.Part("problem"), git.issue).FillWidth().Color(m.theme.Danger)
			}
		})
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Disabled(busy).Clicked() {
			s.confirm = nil
		}
		ready := !busy
		var values []string
		switch dialog.action {
		case gitRenameBranch:
			name := strings.TrimSpace(dialog.name.Text())
			ready = ready && name != "" && name != dialog.branch.name
			values = []string{name}
		}
		button := ui.Button(c.Part("apply"), title).Disabled(!ready)
		if dialog.action == gitDeleteBranch || dialog.action == gitAbortBranch {
			button.Destructive()
		}
		if button.Clicked() {
			c.After(func() {
				m.startGit(dialog.action, dialog.branch.ref, values)
				dialog.working = git.request != nil
			})
		}
	}) {
		s.confirm = nil
	}
}

func (m *editorApp) gitSelectedBranchMenu(c ui.C, menu *ui.MenuItems, repo gitWorkspaceRepository, branch gitBranchRef, busy bool) {
	state := &m.workspaceToolbar.git
	favorite := "收藏分支"
	if state.favorite(repo.root, branch.ref) {
		favorite = "取消收藏分支"
	}
	if menu.Item(uiText(favorite)).Icon(passwordFavoriteIcon).Disabled(busy).Clicked() {
		c.After(func() { state.toggleFavorite(repo.root, branch.ref); state.highlight = 0 })
	}
	if menu.Item(uiText("查看此分支的提交")).Icon(historyCompareIcon).Disabled(busy).Clicked() {
		c.After(func() { state.open = false; m.openGitDockedLog(repo.root, branch.ref) })
	}
	menu.Separator()
	current := !branch.remote() && branch.name == repo.head
	ongoing := repo.operation != ""
	if menu.Item(uiText("签出分支")).Disabled(busy || current || ongoing).Clicked() {
		c.After(func() { m.checkoutToolbarBranch(repo, branch) })
	}
	if menu.Item(uiText("从此分支新建…")).Icon(gitNewBranchIcon).Disabled(busy || ongoing).Clicked() {
		c.After(func() { m.openCreateToolbarBranch(repo, branch.ref) })
	}
	if menu.Item(uiText("签出并变基到当前分支…")).Disabled(busy || current || ongoing || repo.head == "").Clicked() {
		c.After(func() { m.openGitBranchAction(repo, branch, gitSwitchRebase) })
	}
	if menu.Item(uiText("签出并更新")).Disabled(busy || ongoing || !branch.remote() && branch.upstream == "").Clicked() {
		c.After(func() {
			if m.bindToolbarGit(repo) {
				m.startGit(gitSwitchUpdate, branch.ref, nil)
			}
		})
	}
	menu.Separator()
	for _, action := range []gitAction{gitCompareBranch, gitCompareWorking} {
		if menu.Item(uiText(string(action))).Icon(historyCompareIcon).Disabled(busy || current && action == gitCompareBranch).Clicked() {
			c.After(func() {
				if m.bindToolbarGit(repo) {
					m.startGit(action, branch.ref, nil)
				}
			})
		}
	}
	menu.Separator()
	for _, operation := range []struct {
		action gitAction
		label  string
	}{{gitRebaseBranch, "将当前分支变基到此分支…"}, {gitMergeBranch, "合并到当前分支…"}} {
		if menu.Item(uiText(operation.label)).Disabled(busy || ongoing || current || repo.detached).Clicked() {
			c.After(func() { m.openGitBranchAction(repo, branch, operation.action) })
		}
	}
	if menu.Item(uiText("从此分支新建工作树…")).Icon(folderIcon).Disabled(busy).Clicked() {
		c.After(func() {
			m.openGitReferenceDialog(repo, true)
			state.task.revision.SetText(branch.ref)
		})
	}
	if branch.remote() {
		for _, action := range []gitAction{gitTrackRemote, gitChoosePull, gitDeleteRemoteBranch} {
			if menu.Item(uiText(string(action)) + "…").Disabled(busy || ongoing).Clicked() {
				c.After(func() { m.openGitRepoAction(action, repo.root, branch.ref) })
			}
		}
		return
	}
	menu.Separator()
	if menu.Item(uiText("更新分支")).Icon(gitPullIcon).Disabled(busy || ongoing || branch.upstream == "").Clicked() {
		c.After(func() {
			if m.bindToolbarGit(repo) {
				m.startGit(gitUpdateBranch, branch.ref, nil)
			}
		})
	}
	if menu.Item(uiText("推送分支…")).Icon(exportIcon).Disabled(busy || len(repo.remotes) == 0).Clicked() {
		c.After(func() { m.openGitBranchAction(repo, branch, gitPushBranch) })
	}
	if upstream := strings.TrimPrefix(branch.upstream, "refs/remotes/"); upstream != "" && upstream != branch.upstream {
		menu.Sub(uiText("跟踪分支")+" · "+upstream, func(tracked *ui.MenuItems) {
			for _, action := range []gitAction{gitCompareBranch, gitCompareWorking} {
				if tracked.Item(uiText(string(action))).Disabled(busy).Clicked() {
					c.After(func() {
						if m.bindToolbarGit(repo) {
							m.startGit(action, branch.upstream, nil)
						}
					})
				}
			}
		}).Icon(gitFetchIcon)
	}
	if menu.Item(uiText("重命名分支…")).Disabled(busy || ongoing).Clicked() {
		c.After(func() { m.openGitBranchAction(repo, branch, gitRenameBranch) })
	}
	if menu.Item(uiText("删除分支…")).Icon(aiDeleteIcon).Destructive().Disabled(busy || ongoing || current).Clicked() {
		c.After(func() { m.openGitBranchAction(repo, branch, gitDeleteBranch) })
	}
}

func (m *editorApp) gitBranchOperationControls(c ui.C, root, operation string, busy bool) {
	if operation == "" {
		return
	}
	label := "合并进行中"
	switch operation {
	case "rebase":
		label = "变基进行中"
	case "cherry-pick":
		label = "拣选进行中"
	case "revert":
		label = "撤销进行中"
	}
	ui.Flow(c).FillWidth().Gap(6).LineGap(4).Children(func() {
		ui.Text(c, uiText(label)).FontSize(12).Muted().PadY(5)
		current := strings.EqualFold(root, m.tools.git.snapshot.root)
		if current && m.tools.git.snapshot.hasConflicts() {
			m.gitConflictsButton(c.Part("conflict-list"), busy)
		}
		if ui.Button(c.Part("continue"), uiText("继续 Git 操作")).Secondary().Height(27).Disabled(busy || current && m.tools.git.snapshot.hasConflicts()).Clicked() {
			c.After(func() {
				repo := m.workspaceToolbar.git.repository(root)
				if current || m.bindToolbarGit(repo) {
					m.startGit(gitContinueBranch, "", nil)
				}
			})
		}
		if ui.Button(c.Part("abort"), uiText("中止 Git 操作")).Ghost().Height(27).Disabled(busy).Clicked() {
			c.After(func() {
				repo := m.workspaceToolbar.git.repository(root)
				m.openGitBranchAction(repo, gitBranchRef{}, gitAbortBranch)
			})
		}
	})
}

func (m *editorApp) openCreateToolbarBranch(repo gitWorkspaceRepository, base string) {
	if !m.bindToolbarGit(repo) {
		return
	}
	m.workspaceToolbar.git.open = false
	branches := &m.tools.git.branches
	branches.creating, branches.focusName, branches.startRef = true, true, base
	branches.name.SetText("")
	m.tools.git.issue = ""
}
