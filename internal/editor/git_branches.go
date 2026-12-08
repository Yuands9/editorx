package editor

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var gitNewBranchIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(6, 7), gfx.LineTo(6, 16), gfx.MoveTo(6, 13), gfx.CubicTo(11, 13, 13, 11, 14, 9),
	gfx.MoveTo(8, 5), gfx.QuadTo(6, 1, 4, 5), gfx.QuadTo(6, 9, 8, 5),
	gfx.MoveTo(8, 18), gfx.QuadTo(6, 14, 4, 18), gfx.QuadTo(6, 22, 8, 18),
	gfx.MoveTo(18, 3), gfx.LineTo(18, 10), gfx.MoveTo(14.5, 6.5), gfx.LineTo(21.5, 6.5),
}}

type gitBranchDialogs struct {
	creating, switching   bool
	focusName, focusQuery bool
	name                  ui.Field
	startRef              string
	available             []gitBranchRef
	query                 ui.Field
	list                  ui.ListState
	repositoryList        ui.ListState
	selected              map[string]*bool
}

func (m *editorApp) gitBranchControls(c ui.C, busy bool) {
	git := &m.tools.git
	label := git.snapshot.branch
	if label == "" {
		label = uiText("分支")
	}
	hint := uiText("切换分支") + " · " + m.gitRepositoryLabel(git.snapshot.root) + " · " + label
	if git.snapshot.tracking != "" {
		hint += " → " + git.snapshot.tracking
	}
	tracking := git.snapshot.tracking
	repo := m.workspaceToolbar.git.repository(git.snapshot.root)
	if tracking != "" && repo.head == git.snapshot.branch && repo.tracking == tracking {
		hint += " · " + gitWorkspaceTrackingLabel(repo)
	}
	context := c.Part("switch")
	control := ui.Row(context).Grow(1).MinWidth(0).Height(25).Gap(6).PadRight(4).Radius(5).Items(ui.Center)
	control.HitWith(ui.ID(context), uiText("切换分支"), gfx.HitOptions{Role: gfx.RoleButton, Value: label, Disabled: busy}).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover)).Tooltip(hint)
	control.Children(func() {
		ui.Icon(c, gitBranchIcon).Size(14, 14).Shrink(0).Color(m.theme.Ring)
		ui.Text(c, label).FontSize(13).Bold().Grow(1).MinWidth(0).Ellipsis()
		if tracking != "" {
			ui.Text(c, tracking).FontSize(11).Muted().MaxWidthPercent(48).MinWidth(0).Ellipsis()
		} else if git.snapshot.branch != "" && git.snapshot.hasCommit && !strings.HasPrefix(git.snapshot.branch, "HEAD ") {
			ui.Text(c, uiText("没有上游")).FontSize(10).Muted().Ellipsis()
		}
		ui.Icon(c, chevronDownIcon).Size(10, 10).Shrink(0).Color(m.theme.MutedForeground)
	})
	if control.Clicked() {
		c.After(m.openGitBranchPicker)
	}
	if ui.Button(c.Part("create"), uiText("新建分支")).Icon(gitNewBranchIcon).IconOnly().
		Ghost().Size(28, 28).Shrink(0).Tooltip(uiText("新建分支")).Disabled(busy).Clicked() {
		c.After(func() {
			git.branches.creating, git.branches.focusName, git.branches.startRef = true, true, ""
			git.branches.name.SetText("")
			git.issue = ""
		})
	}
}

func (m *editorApp) openGitBranchPicker() {
	git := &m.tools.git
	git.branches.switching, git.branches.focusQuery = true, true
	git.branches.available, git.branches.selected = nil, nil
	git.branches.query.SetText("")
	git.branches.repositoryList = ui.ListState{}
	m.startGit(gitListBranches, "", nil)
}

func (m *editorApp) gitBranchDialog(c ui.C) {
	git := &m.tools.git
	if git.branches.creating {
		m.gitCreateBranchDialog(c.Part("create"))
	}
	if git.branches.switching {
		m.gitSwitchBranchDialog(c.Part("switch"))
	}
}

func (m *editorApp) gitCreateBranchDialog(c ui.C) {
	git := &m.tools.git
	state := &git.branches
	busy := git.request != nil
	submitted := false
	ui.ModalWith(c, &state.creating, uiText("新建分支"), ui.ModalSpec{Width: 382}, func() {
		if state.startRef != "" {
			ui.Text(c, uiText("起始分支")+" · "+strings.TrimPrefix(strings.TrimPrefix(state.startRef, "refs/heads/"), "refs/remotes/")).Muted().Ellipsis()
		}
		field := ui.TextField(c, &state.name, uiText("分支名称"), uiText("输入分支名称")).FillWidth().Disabled(busy)
		if state.focusName {
			field.AutoFocus()
			state.focusName = false
		}
		submitted = field.Submitted()
		if git.issue != "" {
			ui.Wrap(c, git.issue).FillWidth().Color(m.theme.Danger).FontSize(12)
		}
	}, func() {
		if ui.Button(c, uiText("取消")).Ghost().Clicked() {
			c.After(func() { state.creating = false })
		}
		name := strings.TrimSpace(state.name.Text())
		_, composing := state.name.GetEditor().Composition()
		ready := !busy && !composing && name != ""
		if ui.Button(c, uiText("创建并切换")).Disabled(!ready).Clicked() || ready && submitted {
			c.After(func() {
				var base []string
				if state.startRef != "" {
					base = []string{state.startRef}
				}
				m.startGit(gitCreateBranch, name, base)
			})
		}
	})
}

func (m *editorApp) gitSwitchBranchDialog(c ui.C) {
	git := &m.tools.git
	state := &git.branches
	busy := git.request != nil
	roots := m.branchRepositories()
	ui.ModalWith(c, &state.switching, uiText("切换分支"), ui.ModalSpec{Width: 640, NoClose: busy}, func() {
		if len(roots) > 1 {
			m.gitBranchRepositories(c.Part("repositories"), roots, busy)
		}
		ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
			query := ui.TextField(c.Part("query"), &state.query, uiText("筛选分支"), uiText("输入本地或远程分支名称")).Grow(1).MinWidth(0)
			if state.focusQuery {
				query.AutoFocus()
				state.focusQuery = false
			}
			if ui.Button(c.Part("fetch"), uiText("获取远程更新")).Icon(refreshIcon).Secondary().Disabled(busy || len(git.snapshot.remotes) == 0).Clicked() {
				c.After(func() { m.startGit(gitFetch, "", nil) })
			}
		})
		if git.issue != "" {
			ui.Scroll(c.Part("problems")).FillWidth().MaxHeight(100).Scrollbars().Children(func() {
				ui.Wrap(c, git.issue).FillWidth().Color(m.theme.Danger).FontSize(12)
			})
		}
		var visible []gitBranchRef
		query := strings.ToLower(strings.TrimSpace(state.query.Text()))
		for _, branch := range state.available {
			if strings.Contains(strings.ToLower(branch.name), query) {
				visible = append(visible, branch)
			}
		}
		if len(visible) == 0 {
			label := uiText("没有匹配的本地或远程分支")
			if busy {
				label = uiText("正在读取 Git…")
			}
			ui.Text(c, label).Muted()
			return
		}
		targets := selectedBranchRepositories(roots, state.selected)
		ui.List(c, &state.list, len(visible), func(row ui.ListRow) {
			branch := visible[row.Index]
			selected := !branch.remote() && branch.name == git.snapshot.branch
			row.Element.Height(36).PadX(4).Gap(8).Items(ui.Center).Children(func() {
				icon := gitBranchIcon
				kind := uiText("本地")
				if branch.remote() {
					icon, kind = gitFetchIcon, uiText("远程")
				}
				activeOnly := len(targets) == 1 && strings.EqualFold(targets[0], git.snapshot.root)
				disabled := busy || len(targets) == 0 || selected && activeOnly
				nameContext := row.C.Part("branch")
				name := ui.Row(nameContext).Grow(1).MinWidth(0).Height(32).Gap(7).PadX(5).Radius(8).Items(ui.Center).
					HitWith(ui.ID(nameContext), branch.name, gfx.HitOptions{Role: gfx.RoleButton, Disabled: disabled}).
					Hover(ui.Look{}.Background(m.theme.Hover))
				if selected {
					name.Background(m.theme.Selection)
				}
				name.Children(func() {
					ui.Icon(nameContext, icon).Size(14, 14).Shrink(0).Color(m.theme.MutedForeground)
					ui.Text(nameContext, branch.name).Grow(1).MinWidth(0).Ellipsis()
					ui.Text(nameContext, kind).Muted().FontSize(11).Shrink(0)
				})
				if ui.Button(row.C.Part("compare"), uiText("比对")).Ghost().Height(28).Disabled(busy || selected || !git.snapshot.hasCommit).
					Tooltip(uiText("比对当前提交与此分支")).Clicked() {
					c.After(func() { m.startGit(gitCompareBranch, branch.ref, nil) })
				}
				label := uiText("切换")
				if branch.remote() {
					label = uiText("签出并跟踪")
				} else if selected && activeOnly {
					label = uiText("当前分支")
				}
				checkout := ui.Button(row.C.Part("checkout"), label).Secondary().Height(28).Disabled(disabled)
				if !disabled && (name.Clicked() || checkout.Clicked()) {
					c.After(func() {
						if activeOnly {
							m.startGit(gitSwitchBranchRef, branch.ref, nil)
						} else {
							m.startGitBranchBatch(targets, branch)
						}
					})
				}
			})
		}).FillWidth().Height(min(float32(290), float32(len(visible))*36)).Scrollbars().Label(uiText("本地和远程分支"))
	}, nil)
}

func (m *editorApp) branchRepositories() []string {
	active := m.tools.git.snapshot.root
	roots := []string{active}
	for _, project := range m.projectDirectories() {
		for _, root := range m.tools.repositories.byProject[project] {
			if !strings.EqualFold(root, active) {
				roots = append(roots, root)
			}
		}
	}
	return roots
}

func selectedBranchRepositories(roots []string, selected map[string]*bool) []string {
	if selected == nil {
		return roots[:min(1, len(roots))]
	}
	var result []string
	for _, root := range roots {
		if checked := selected[root]; checked != nil && *checked {
			result = append(result, root)
		}
	}
	return result
}

func (m *editorApp) gitBranchRepositories(c ui.C, roots []string, busy bool) {
	state := &m.tools.git.branches
	if state.selected == nil {
		state.selected = make(map[string]*bool, len(roots))
		state.selected[roots[0]] = new(true)
	}
	ui.Text(c, uiText("切换范围")).Bold().FontSize(12)
	ui.List(c.Part("list"), &state.repositoryList, len(roots), func(row ui.ListRow) {
		root := roots[row.Index]
		enabled := state.selected[root]
		if enabled == nil {
			enabled = new(bool)
			state.selected[root] = enabled
		}
		row.Element.Height(26).Items(ui.Center).Children(func() {
			ui.Checkbox(row.C, enabled, m.gitRepositoryLabel(root)).Disabled(busy).Tooltip(root)
		})
	}).FillWidth().Height(min(float32(104), float32(len(roots))*26)).Scrollbars()
}
