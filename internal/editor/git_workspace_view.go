package editor

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (m *editorApp) gitWorkspaceButton(c ui.C, project string, blocked bool) {
	state := &m.workspaceToolbar.git
	current := state.repository(state.root)
	label, hint := current.head, uiText("Git 分支")
	if current.head == "" {
		label = "Git"
	}
	if current.root != "" {
		hint = m.gitRepositoryLabel(current.root) + " · " + label
	}
	if current.detached {
		label = "HEAD · " + label
	}
	if chord := m.keyBindings.chord(shortcutGitOperations); chord.Valid() {
		hint += " · " + chord.Label()
	}
	button := ui.Row(c.Part("button")).MinWidth(60).MaxWidth(170).Height(28).PadX(8).Gap(6).Items(ui.Center).Radius(7).
		HitWith(ui.ID(c.Part("git-button")), uiText("Git 分支"), gfx.HitOptions{Role: gfx.RoleButton, Value: label, Disabled: blocked}).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover)).Tooltip(hint)
	button.Children(func() {
		ui.Icon(c, gitBranchIcon).Size(14, 14).Shrink(0).Color(m.theme.Ring)
		ui.Text(c, label).FontSize(13).Bold().MinWidth(0).Ellipsis()
		if current.aheadBehind == "<>" {
			ui.Text(c, "↕").FontSize(12).Color(m.theme.Danger).Shrink(0)
		}
		ui.Icon(c, chevronDownIcon).Size(10, 10).Shrink(0).Color(m.theme.MutedForeground)
	})
	if blocked {
		state.open = false
	}
	if button.Clicked() && !blocked {
		m.toggleGitWorkspaceOperations()
	}
	ui.PopoverWith(c, button, ui.PopoverSpec{Align: ui.Start, Width: min(615, c.Bounds().Width-24), Instant: true, Padding: 14}, &state.open, func() {
		m.gitWorkspacePopover(c.Part("branch-menu"), project)
	})
}

func (m *editorApp) toggleGitWorkspaceOperations() {
	state := &m.workspaceToolbar.git
	state.open = !state.open
	m.workspaceToolbar.projectMenu = false
	if state.open {
		state.refresh, state.focus = true, true
		state.query.SetText("")
		state.queryText, state.branchMenu = "", ""
		state.highlight = 0
		state.branches = ui.ListState{}
	}
}

func gitWorkspaceTrackingLabel(repo gitWorkspaceRepository) string {
	if repo.detached {
		return uiText("分离 HEAD")
	}
	if repo.tracking == "" {
		return uiText("尚未关联远程分支")
	}
	switch repo.aheadBehind {
	case "<":
		return uiText("落后于上游")
	case ">":
		return uiText("领先于上游")
	case "<>":
		return uiText("本地与上游已分叉")
	default:
		return uiText("与上游一致")
	}
}

func (m *editorApp) gitWorkspacePopover(c ui.C, project string) {
	state := &m.workspaceToolbar.git
	git := &m.tools.git
	busy := git.request != nil
	repo := state.repository(state.root)
	ui.Column(c).FillWidth().Gap(9).Children(func() {
		ui.Row(c.Part("heading")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				title := uiText("Git 分支")
				if repo.root != "" {
					title = m.gitRepositoryLabel(repo.root)
				}
				ui.Text(c, title).Bold().FontSize(15).Ellipsis()
				hint := uiText("选择仓库与分支")
				if repo.head != "" {
					hint = repo.head + " · " + gitWorkspaceTrackingLabel(repo)
					if repo.tracking != "" {
						hint += " · " + repo.tracking
					}
				}
				ui.Text(c, hint).FontSize(12).Muted().Ellipsis()
			})
			if ui.Button(c.Part("open-tools"), uiText("Git 面板")).Icon(gitBranchIcon).Secondary().Height(30).Disabled(busy).Clicked() {
				c.After(func() {
					state.open = false
					root := repo.root
					if root == "" {
						root = project
					}
					m.openProjectGit(root)
				})
			}
		})
		if busy || state.request != nil && repo.head == "" || repo.root == "" && m.tools.repositories.scan != nil {
			label := uiText("正在读取 Git…")
			if busy && git.message != "" {
				label = git.message
			}
			ui.Text(c.Part("pending"), label).FontSize(12).Muted().Ellipsis()
		}
		if repo.issue != "" {
			ui.Wrap(c, repo.issue).FillWidth().FontSize(12).Color(m.theme.Danger)
		}
		if git.issue != "" && strings.EqualFold(repo.root, git.directory) {
			ui.Scroll(c.Part("problem")).FillWidth().MaxHeight(62).Scrollbars().Children(func() {
				ui.Wrap(c, git.issue).FillWidth().FontSize(12).Color(m.theme.Danger)
			})
		}
		if repo.root == "" {
			if state.request == nil && m.tools.repositories.scan == nil {
				ui.Text(c, uiText("此项目暂无 Git 仓库")).Muted().FontSize(12)
			}
			return
		}
		m.gitWorkspaceSearch(c.Part("search"), repo, busy)
		m.gitBranchOperationControls(c.Part("ongoing"), repo.root, repo.operation, busy)
		m.gitWorkspaceActions(c.Part("actions"), repo, busy)
		if len(state.roots) > 1 {
			m.gitWorkspaceRepositories(c.Part("repositories"), busy)
		}
		m.gitWorkspaceBranches(c.Part("branches"), repo, busy)
	})
}

func (m *editorApp) gitWorkspaceActions(c ui.C, repo gitWorkspaceRepository, busy bool) {
	state := &m.workspaceToolbar.git
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		ui.Flow(c.Part("operation")).FillWidth().Gap(6).LineGap(5).Children(func() {
			for _, entry := range []struct {
				label    string
				icon     gfx.Icon
				action   gitAction
				shortcut editorShortcut
				hint     string
			}{
				{"获取", gitFetchIcon, gitFetch, shortcutGitFetch, "获取远端提交和分支信息，保留工作区内容"},
				{"更新项目", gitPullIcon, gitPull, shortcutGitUpdate, "拉取当前分支的上游，更新可快进时才应用"},
			} {
				if !state.matches(entry.label) {
					continue
				}
				if ui.Button(c.Key(entry.label), uiText(entry.label)).Icon(entry.icon).Secondary().Height(29).
					Tooltip(m.shortcutHint(entry.hint, entry.shortcut)).Disabled(busy || !repo.canSync(entry.action)).Clicked() {
					c.After(func() {
						if m.bindToolbarGit(repo) {
							m.startGit(entry.action, "", nil)
						}
					})
				}
			}
			if state.matches("推送") && ui.Button(c.Part("push"), uiText("推送")).Icon(exportIcon).Secondary().Height(29).
				Tooltip(m.shortcutHint("推送 Git 分支", shortcutGitPush)).Disabled(busy || repo.detached || repo.head == "" || len(repo.remotes) == 0).Clicked() {
				c.After(func() { m.openToolbarGitPush(repo) })
			}
			if state.matches("提交变更") && ui.Button(c.Part("commit"), uiText("提交变更")).Icon(gitCommitIcon).Secondary().Height(29).
				Tooltip(m.shortcutHint("打开 Git 提交面板", shortcutGitCommit)).Disabled(busy).Clicked() {
				c.After(func() {
					state.open = false
					m.openProjectGit(repo.root)
					m.tools.git.focusCommit = true
				})
			}
		})
		ui.Flow(c.Part("branching")).FillWidth().Gap(6).LineGap(5).Children(func() {
			if state.matches("新建分支") && ui.Button(c.Part("new"), uiText("新建分支")).Icon(gitNewBranchIcon).Secondary().Height(29).
				Disabled(busy || repo.head == "" || repo.operation != "").Clicked() {
				c.After(func() { m.openCreateToolbarBranch(repo, "") })
			}
			if state.matches("新建工作树") && ui.Button(c.Part("worktree"), uiText("新建工作树")).Icon(folderIcon).Secondary().Height(29).Disabled(busy || repo.head == "").Clicked() {
				c.After(func() { m.openGitReferenceDialog(repo, true) })
			}
			if state.matches("签出标签或提交") && ui.Button(c.Part("revision"), uiText("签出标签或提交")).Icon(historyCompareIcon).Secondary().Height(29).Disabled(busy || repo.head == "" || repo.operation != "").Clicked() {
				c.After(func() { m.openGitReferenceDialog(repo, false) })
			}
		})
	})
}

func (m *editorApp) bindToolbarGit(repo gitWorkspaceRepository) bool {
	git := &m.tools.git
	if repo.root == "" || git.request != nil || git.review != nil && git.review.apply != nil {
		return false
	}
	if !strings.EqualFold(git.directory, repo.root) {
		git.watch.close()
		*git = gitPanelState{directory: repo.root}
	}
	git.snapshot.root, git.snapshot.branch = repo.root, repo.head
	git.snapshot.remotes, git.snapshot.tracking, git.snapshot.operation = repo.remotes, repo.tracking, repo.operation
	return true
}

func (m *editorApp) gitWorkspaceRepositories(c ui.C, busy bool) {
	state := &m.workspaceToolbar.git
	var roots []string
	for _, root := range state.roots {
		if state.matches(root) {
			roots = append(roots, root)
		}
	}
	if len(roots) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(5).Pad(7).Background(m.theme.Card).Radius(8).Children(func() {
		ui.Row(c.Part("header")).FillWidth().Items(ui.Center).Gap(6).Children(func() {
			ui.Text(c, uiText("仓库")).Bold().FontSize(12).Grow(1)
			if ui.Button(c.Part("subset"), uiText("选择仓库批量切换")).Ghost().Height(26).Disabled(busy).Clicked() {
				c.After(func() {
					if m.bindToolbarGit(state.repository(state.root)) {
						state.open = false
						m.openGitBranchPicker()
					}
				})
			}
			scope := uiText("显示共同分支")
			if state.common {
				scope = uiText("共同分支")
			}
			button := ui.Button(c.Part("common"), scope).Ghost().Height(26).Disabled(busy)
			if state.common {
				button.Secondary()
			}
			if button.Clicked() {
				state.common = !state.common
				state.branchMenu = ""
				state.highlight = 0
				state.branches = ui.ListState{}
			}
		})
		ui.List(c.Part("repo-list"), &state.repositories, len(roots), func(row ui.ListRow) {
			root := roots[row.Index]
			data := state.repository(root)
			ctx := row.C.Part("pick")
			selected := strings.EqualFold(state.root, root)
			item := row.Element.Height(26).PadX(5).Items(ui.Center).Gap(7).Radius(6).
				HitWith(ui.ID(ctx), uiText("仓库 ")+m.gitRepositoryLabel(root), gfx.HitOptions{Role: gfx.RoleButton, Disabled: busy, Selected: selected}).
				Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover)).Tooltip(root)
			if selected {
				item.Background(m.theme.Selection)
			}
			item.Children(func() {
				ui.Icon(row.C, folderIcon).Size(13, 13).Color(m.theme.Ring).Shrink(0)
				ui.Text(row.C, filepath.Base(root)).FontSize(12).Grow(1).MinWidth(0).Ellipsis()
				ui.Text(row.C, data.head).FontSize(11).Muted().MaxWidth(155).Ellipsis()
			})
			if item.Clicked() && !busy {
				c.After(func() { state.selectRepository(root) })
			}
		}).FillWidth().Height(min(min(130, max(78, c.Bounds().Height-470)), float32(len(roots))*26)).Scrollbars().Label(uiText("项目仓库"))
	})
}

func (m *editorApp) gitWorkspaceSearch(c ui.C, repo gitWorkspaceRepository, busy bool) {
	state := &m.workspaceToolbar.git
	query := strings.ToLower(strings.TrimSpace(state.query.Text()))
	if query != state.queryText {
		state.queryText, state.branchMenu = query, ""
		state.repositories.ScrollTo(0, ui.ListStart)
		state.highlight = 0
		state.branches.ScrollTo(0, ui.ListStart)
	}
	visible := state.visibleBranches(repo)
	field := ui.TextField(c, &state.query, uiText("搜索 Git 分支"), uiText("搜索分支、操作或仓库…")).FillWidth()
	field.OnKey(func(event gfx.KeyEvent) gfx.EventResult {
		if event.Release || len(visible) == 0 || state.query.GetEditor().CompositionActive() {
			return gfx.EventResult{}
		}
		switch event.Key {
		case gfx.KeyUp:
			state.highlight = max(0, state.highlight-1)
		case gfx.KeyDown:
			state.highlight = min(len(visible)-1, state.highlight+1)
		case gfx.KeyEnter:
			if !busy {
				m.checkoutToolbarBranch(repo, visible[min(state.highlight, len(visible)-1)])
			}
		default:
			return gfx.EventResult{}
		}
		state.branches.ScrollIntoView(state.highlight)
		return gfx.EventResult{Handled: true, Repaint: true}
	})
	if state.focus {
		field.AutoFocus()
		state.focus = false
	}
}

func (m *editorApp) gitWorkspaceBranches(c ui.C, repo gitWorkspaceRepository, busy bool) {
	state := &m.workspaceToolbar.git
	visible := state.visibleBranches(repo)
	scope := uiText("分支")
	if state.common {
		scope = fmt.Sprintf(uiText("在 %d 个仓库中切换共同分支"), len(state.roots))
	}
	ui.Row(c.Part("filters")).FillWidth().Items(ui.Center).Gap(6).Children(func() {
		ui.Text(c, scope).FontSize(12).Bold().Grow(1).MinWidth(0).Ellipsis()
		for _, tab := range []struct{ id, label string }{{"", "全部"}, {"recent", "最近"}, {"local", "本地"}, {"remote", "远程"}} {
			button := ui.Button(c.Key("kind-"+tab.id), uiText(tab.label)).Ghost().Height(29)
			if state.kind == tab.id {
				button.Secondary()
			}
			if button.Clicked() {
				state.kind, state.branchMenu = tab.id, ""
				state.highlight = 0
				state.branches.ScrollTo(0, ui.ListStart)
			}
		}
	})
	if len(visible) == 0 {
		ui.Text(c, uiText("没有匹配的分支")).Muted().FontSize(12).PadY(4)
		return
	}
	ui.List(c.Part("branch-list"), &state.branches, len(visible), func(row ui.ListRow) {
		branch := visible[row.Index]
		current := !branch.remote() && branch.name == repo.head
		row.Element.Height(33).Items(ui.Center).Gap(6).Children(func() {
			ctx := row.C.Part("name")
			item := ui.Row(ctx).Grow(1).MinWidth(0).Height(30).PadX(6).Gap(6).Items(ui.Center).Radius(7).
				HitWith(ui.ID(ctx), branch.name, gfx.HitOptions{Role: gfx.RoleButton, Disabled: busy || repo.operation != "" || current && !state.common, Selected: current, SecondaryWhenDisabled: !busy && !state.common}).
				Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover)).Tooltip(branch.name)
			if current || row.Index == state.highlight && state.queryText != "" {
				item.Background(m.theme.Selection)
			}
			item.Children(func() {
				kind, icon := uiText("本地"), gitBranchIcon
				if branch.remote() {
					kind, icon = uiText("远程"), gitFetchIcon
				}
				if current {
					kind = uiText("当前分支")
				}
				ui.Icon(row.C, icon).Size(13, 13).Shrink(0).Color(m.theme.Ring)
				ui.Text(row.C, branch.name).FontSize(13).Grow(1).MinWidth(0).Ellipsis()
				ui.Text(row.C, kind).FontSize(11).Muted().Shrink(0)
			})
			if item.Clicked() && !busy {
				c.After(func() { m.checkoutToolbarBranch(repo, branch) })
			}
			if ui.Button(row.C.Part("diff"), uiText("比对")).Icon(historyCompareIcon).Ghost().Height(27).
				Disabled(busy || current || repo.head == "").Tooltip(uiText("比对当前提交与此分支")).Clicked() {
				c.After(func() {
					if m.bindToolbarGit(repo) {
						m.startGit(gitCompareBranch, branch.ref, nil)
					}
				})
			}
			label := uiText("切换")
			if branch.remote() {
				label = uiText("签出并跟踪")
			}
			if ui.Button(row.C.Part("checkout"), label).Secondary().Width(103).Height(27).Disabled(busy || repo.operation != "" || current && !state.common).Clicked() {
				c.After(func() { m.checkoutToolbarBranch(repo, branch) })
			}
			if !state.common && !busy {
				ui.ContextMenu(row.C.Part("context-menu"), item, func(menu *ui.MenuItems) {
					m.gitSelectedBranchMenu(row.C, menu, repo, branch, busy)
				})
			}
			if !state.common {
				actions := ui.Button(row.C.Part("actions"), uiText("分支操作")+" "+branch.name).
					Icon(projectActionsIcon).IconOnly().Ghost().Width(27).Height(27).Disabled(busy)
				if actions.Clicked() {
					state.branchMenuOpen = state.branchMenu != branch.ref || !state.branchMenuOpen
					state.branchMenu = branch.ref
				}
				if state.branchMenu == branch.ref {
					ui.Menu(row.C.Part("actions-menu"), actions, &state.branchMenuOpen, func(menu *ui.MenuItems) {
						m.gitSelectedBranchMenu(row.C, menu, repo, branch, busy)
					})
				}
			}
		})
	}).FillWidth().Height(min(min(198, max(100, c.Bounds().Height-385)), float32(len(visible))*33)).Scrollbars().Label(uiText("匹配分支"))
}

func (m *editorApp) checkoutToolbarBranch(repo gitWorkspaceRepository, branch gitBranchRef) {
	state := &m.workspaceToolbar.git
	if repo.operation != "" || !state.common && !branch.remote() && branch.name == repo.head {
		return
	}
	if !m.bindToolbarGit(repo) {
		return
	}
	if state.common && len(state.roots) > 1 {
		m.startGitBranchBatch(slices.Clone(state.roots), branch)
	} else {
		m.startGit(gitSwitchBranchRef, branch.ref, nil)
	}
}
