package editor

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const workspaceToolbarHeight = 38

type workspaceToolbarState struct {
	project              string
	projectMenu, runMenu bool
	clone                *cloneProjectDialog
	git                  gitWorkspaceState
	springRuns           map[string]string
	recentTabs           map[string]int
	projectTabView       projectTabViewport
	showAllFileTabs      bool
	fileTabsMenu         bool
}

type projectTabViewport struct {
	project string
	index   int
	width   float32
}

func (m *editorApp) currentToolbarProject() string {
	if m.workspace == nil || len(m.workspace.roots) == 0 {
		return ""
	}
	if selected := m.workspaceToolbar.project; selected != "" {
		for _, root := range m.workspace.roots {
			if strings.EqualFold(selected, root.path) {
				return selected
			}
		}
	}
	return m.workspace.roots[0].path
}

func (m *editorApp) chooseToolbarProject(path string) {
	if !strings.EqualFold(m.workspaceToolbar.project, path) {
		m.workspaceToolbar.git.selectRepository("")
		m.workspaceToolbar.git.common = false
		m.workspaceToolbar.git.open = false
		if dialog := m.workspaceToolbar.git.confirm; dialog != nil && !dialog.working {
			m.workspaceToolbar.git.confirm = nil
		}
		if m.ide != nil && m.workspace != nil && m.workspace.selectedPath != "" && !strings.EqualFold(m.projectRoot(m.workspace.selectedPath), path) {
			m.workspace.selectedPath = ""
		}
	}
	m.workspaceToolbar.project = path
	m.syncProjectTreeScope()
}

func (m *editorApp) focusToolbarProject(path string) {
	m.chooseToolbarProject(path)
	m.showFiles = true
	if tree := m.workspace; tree != nil {
		if row := slices.IndexFunc(tree.rows, func(row fileRow) bool { return row.depth == 0 && strings.EqualFold(row.node.path, path) }); row >= 0 {
			tree.state.ScrollIntoView(row)
		}
	}
	if m.active != nil && strings.EqualFold(m.projectRoot(m.active.doc.path), path) {
		return
	}
	if id := m.workspaceToolbar.recentTabs[strings.ToLower(path)]; id != 0 {
		if tab := m.aiTab(id); tab != nil && strings.EqualFold(m.projectRoot(tab.doc.path), path) {
			m.activate(tab)
			return
		}
	}
	for _, tab := range m.tabs {
		if strings.EqualFold(m.projectRoot(tab.doc.path), path) {
			m.activate(tab)
			return
		}
	}
	m.editorSplit = nil
	m.activate(nil)
}

func (m *editorApp) workspaceTopBar(c ui.C, blocked bool) {
	project := m.currentToolbarProject()
	multipleProjects := m.projectsInTopBar()
	bar := ui.Row(c).FillWidth().Height(workspaceToolbarHeight).PadX(8).Gap(6).Items(ui.Center)
	if !m.backdropActive {
		bar.Background(m.wallpaperSurface(m.theme.Card))
	}
	bar.Children(func() {
		m.mainMenu(c.Part("main-menu"), m.active, blocked)
		m.projectToolbarButton(c.Part("project"), project, multipleProjects, blocked)
		if !multipleProjects && project != "" && m.projectPanelEdge() == "left" {
			m.toolbarProjectClose(c.Part("close-single-project"), m.workspace.project(project), blocked)
		}
		if project != "" {
			m.gitWorkspaceButton(c.Part("git"), project, blocked)
		}
		if m.ide.restore != nil {
			ui.Text(c, uiText("正在恢复 EditorX IDE 会话…")).FontSize(12).Muted().Ellipsis()
		}
		if multipleProjects {
			m.workspaceProjectTabs(c.Part("projects"), project, blocked)
		} else {
			m.workspaceToolbar.projectTabView = projectTabViewport{}
			ui.Slot(c.Part("left-space")).Grow(1)
		}
		search := ui.Button(c.Part("search"), uiText("全局搜索")).Icon(searchIcon).Ghost().Height(27).Radius(8).
			Tooltip(uiText("搜索文件、Java 符号或命令 · 双击 Shift")).Shrink(0).Disabled(blocked)
		if multipleProjects || c.Bounds().Width < 650 {
			search.IconOnly().Size(32, 30)
		}
		if search.Clicked() {
			c.After(m.openIDESearchEverywhere)
		}
		if !multipleProjects {
			ui.Slot(c.Part("right-space")).Grow(1)
		}
		m.ideRunButton(c, blocked)
		if m.companionModeVisible() {
			m.windowModeButton(c.Part("text-editor"), blocked)
		}
	})
	m.workbenchRule(c.Part("rule"))
}

func (m *editorApp) workspaceProjectTabs(c ui.C, project string, blocked bool) {
	const tabMinWidth, tabGap = 128, 4
	roots := m.workspace.roots
	active := 0
	scroll := ui.Scroll(c).Sideways().Scrollbars().ScrollbarSize(4).Grow(1).Basis(0).MinWidth(0).Height(32)
	state := scroll.ScrollState()
	if state.ViewportWidth == 0 {
		m.workspaceToolbar.projectTabView = projectTabViewport{}
	}
	scroll.Children(func() {
		width := float32(len(roots)*tabMinWidth + (len(roots)-1)*tabGap)
		ui.Row(c.Part("tabs")).FillWidth().MinWidth(width).Height(32).Gap(tabGap).Items(ui.Center).Children(func() {
			for index, root := range roots {
				path := root.path
				label := filepath.Base(path)
				item := c.Key(path)
				selected := strings.EqualFold(path, project)
				fill, foreground := m.theme.Muted.WithAlpha(.65), m.theme.MutedForeground
				if selected {
					active = index
					fill, foreground = m.theme.Secondary, m.theme.SecondaryForeground
				}
				tab := ui.Row(item).Width(tabMinWidth).Grow(1).Basis(0).MinWidth(tabMinWidth).Height(32).PadX(8).Gap(6).
					Items(ui.Center).Radius(8).Background(fill).
					HitWith(ui.ID(item), label, gfx.HitOptions{Role: gfx.RoleTab, Selected: selected, Disabled: blocked}).
					Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring)).Tooltip(path)
				tab.Children(func() {
					ui.Row(item.Part("title")).Grow(1).MinWidth(0).Gap(6).Items(ui.Center).Justify(ui.Center).Children(func() {
						ui.Icon(item, folderIcon).Size(14, 14).Shrink(0).Color(foreground)
						ui.Text(item, label).FontSize(13).Bold().MinWidth(0).Ellipsis().Color(foreground)
					})
					m.toolbarProjectClose(item.Part("close"), root, blocked)
				})
				if !blocked {
					ui.ContextMenu(item.Part("actions"), tab, func(menu *ui.MenuItems) { m.projectActions(item, menu, root, true) })
				}
				if tab.Clicked() && !blocked {
					c.After(func() { m.focusToolbarProject(path) })
				}
			}
		})
	})
	scroll.DrawOver(func(d *ui.DrawContext) {
		viewport := projectTabViewport{project: project, index: active, width: state.ViewportWidth}
		if viewport.width <= 0 || viewport == m.workspaceToolbar.projectTabView {
			return
		}
		m.workspaceToolbar.projectTabView = viewport
		if state.MaxX() == 0 {
			return
		}
		left := float32(active * (tabMinWidth + tabGap))
		offset := min(left, max(state.OffsetX, left+tabMinWidth-viewport.width))
		if offset != state.OffsetX {
			state.ScrollToX(offset)
			d.Canvas.RequestFrameIn(0)
		}
	})
}

func (m *editorApp) toolbarProjectClose(c ui.C, root *fileNode, blocked bool) {
	label := fmt.Sprintf(uiText("关闭项目 %s"), root.name)
	if ui.Button(c, label).Icon(closeIcon).IconTransform(gfx.IconTransform{Scale: .9}).IconOnly().Ghost().
		Size(24, 24).Shrink(0).Radius(6).Tooltip(label).Disabled(blocked).Clicked() {
		c.After(func() { m.closeProjectTabsAndRemove(root) })
	}
}

func (m *editorApp) ideDocumentPath(c ui.C, tab *editorTab, blocked bool) {
	root := m.projectRoot(tab.doc.path)
	if root == "" {
		return
	}
	relative, err := filepath.Rel(root, tab.doc.path)
	if err != nil || relative == "." {
		return
	}
	ui.Row(c).FillWidth().Height(25).PadX(6).Gap(3).Items(ui.Center).Children(func() {
		if ui.Button(c.Part("project"), filepath.Base(root)).Ghost().FontSize(11).Height(21).PadX(5).MaxWidth(142).
			Tooltip(root).Disabled(blocked).Clicked() {
			c.After(func() { m.revealProjectFile(root) })
		}
		ui.Icon(c, chevronRightIcon).Size(9, 9).Color(m.theme.MutedForeground)
		if directory := filepath.Dir(relative); directory != "." {
			label := strings.ReplaceAll(filepath.ToSlash(directory), "/", " / ")
			full := filepath.Join(root, directory)
			if ui.Button(c.Part("folder"), label).Ghost().FontSize(11).Height(21).PadX(5).Shrink(1).MinWidth(0).
				Tooltip(full).Disabled(blocked).Clicked() {
				c.After(func() { m.revealProjectFile(full) })
			}
			ui.Icon(c, chevronRightIcon).Size(9, 9).Color(m.theme.MutedForeground)
		}
		if ui.Button(c.Part("file"), filepath.Base(relative)).Ghost().FontSize(11).Height(21).PadX(5).MaxWidth(230).
			Tooltip(tab.doc.path).Disabled(blocked).Clicked() {
			c.After(func() { m.revealProjectFile(tab.doc.path) })
		}
	})
}

func (m *editorApp) windowModeAction() (string, gfx.Icon, func()) {
	if m.ide != nil {
		return fmt.Sprintf(m.menuText("打开 %s"), applicationName), openTextWindowIcon, func() { m.openTextWindow(true) }
	}
	return fmt.Sprintf(m.menuText("打开 %s"), applicationIDEName), codeIcon, func() { m.openIDE(false) }
}

func (m *editorApp) windowModeButton(c ui.C, blocked bool) {
	label, icon, open := m.windowModeAction()
	if m.ide == nil {
		button := ui.Row(c).Size(tabIDEActionWidth, tabActionSize).Shrink(0).Items(ui.Center).Justify(ui.Center).Gap(4).
			Radius(7).HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked}).
			Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover)).Tooltip(label)
		button.Children(func() {
			ui.Icon(c, icon).Size(13, 13).Color(m.theme.Ring)
			ui.Text(c, "IDE").FontSize(11).Bold()
		})
		if button.Clicked() && !blocked {
			c.After(open)
		}
		return
	}
	if ui.Button(c, label).Icon(icon).IconOnly().Ghost().Size(30, 30).
		Radius(7).Shrink(0).Tooltip(label).Disabled(blocked).Clicked() {
		c.After(open)
	}
}

func (m *editorApp) projectToolbarButton(c ui.C, project string, compact, blocked bool) {
	state := &m.workspaceToolbar
	label := uiText("项目")
	if project != "" {
		label = filepath.Base(project)
	}
	button := ui.Row(c.Part("button")).MinWidth(67).MaxWidth(185).Height(28).PadX(8).Gap(6).Items(ui.Center).Radius(7).
		HitWith(ui.ID(c.Part("project-button")), uiText("切换项目"), gfx.HitOptions{Role: gfx.RoleButton, Value: label, Disabled: blocked, Expandable: true, Expanded: state.projectMenu})
	m.dropdownFrame(button, state.projectMenu, blocked)
	if compact {
		button.Width(42).MinWidth(0).PadX(4).Justify(ui.Center).Tooltip(uiText("切换项目"))
	}
	button.Children(func() {
		ui.Icon(c, folderIcon).Size(14, 14).Shrink(0).Color(m.theme.Ring)
		if !compact {
			ui.Text(c, label).FontSize(13).Bold().MinWidth(0).Ellipsis()
		}
		ui.Icon(c, dropdownIcon(state.projectMenu)).Size(12, 12).Shrink(0).Color(m.theme.Foreground)
	})
	if blocked {
		state.projectMenu = false
	} else if !compact && project != "" && m.projectPanelEdge() == "left" {
		root := m.workspace.project(project)
		ui.ContextMenu(c.Part("project-actions"), button, func(menu *ui.MenuItems) { m.projectActions(c, menu, root, true) })
	}
	if button.Clicked() && !blocked {
		state.projectMenu = !state.projectMenu
		state.git.open = false
	}
	ui.Menu(c, button, &state.projectMenu, func(menu *ui.MenuItems) {
		menu.WidthRange(330, 465)
		menu.RowHeight(34)
		if menu.Item(uiText("新建项目…")).Icon(plusIcon).Clicked() {
			c.After(m.chooseNewProjectFolder)
		}
		if m.shortcutMenu(menu.Item(uiText("打开项目…")).Icon(folderOpenIcon), shortcutOpenProject).Clicked() {
			c.After(m.openFolder)
		}
		if menu.Item(uiText("克隆仓库…")).Icon(gitBranchIcon).Clicked() {
			c.After(func() { state.clone = &cloneProjectDialog{open: true, focus: true} })
		}
		projects := m.projectDirectories()
		if len(projects) > 0 {
			menu.Separator()
			menu.Label(uiText("已打开项目"))
			for _, path := range projects {
				if menu.Item(filepath.Base(path)).Icon(folderIcon).Description(path).Checked(strings.EqualFold(path, project)).Clicked() {
					c.After(func() { m.focusToolbarProject(path) })
				}
			}
		}
		if m.store == nil {
			return
		}
		menu.Separator()
		menu.Label(uiText("最近项目"))
		count := 0
		for _, item := range orderedIDERecentProjects(m.store.recentProjects) {
			if matchingProjectPath(projects, item.Path) != "" {
				continue
			}
			icon := folderOpenIcon
			if item.Pinned {
				icon = pinIcon
			}
			if menu.Item(filepath.Base(item.Path)).Icon(icon).Description(item.Path).Clicked() {
				c.After(func() { m.chooseProjectWindow(item.Path) })
			}
			count++
			if count == 7 {
				break
			}
		}
		if menu.Item(uiText("管理最近项目…")).Icon(historyCompareIcon).Clicked() {
			c.After(m.openIDERecentProjects)
		}
	})
}

func (m *editorApp) chooseNewProjectFolder() {
	directory, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: uiText("选择项目的父目录")})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		m.fail(err)
		return
	}
	m.projectFolder = &projectFolderDialog{open: true, addProject: true, directory: directory}
}
