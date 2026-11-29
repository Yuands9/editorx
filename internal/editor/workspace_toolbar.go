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
}

func (m *editorApp) currentToolbarProject() string {
	projects := m.projectDirectories()
	if selected := m.workspaceToolbar.project; selected != "" && slices.ContainsFunc(projects, func(path string) bool {
		return strings.EqualFold(selected, path)
	}) {
		return selected
	}
	if len(projects) > 0 {
		return projects[0]
	}
	return ""
}

func (m *editorApp) chooseToolbarProject(path string) {
	if !strings.EqualFold(m.workspaceToolbar.project, path) {
		m.workspaceToolbar.git.selectRepository("")
		m.workspaceToolbar.git.common = false
	}
	m.workspaceToolbar.project = path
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
	ui.Row(c).FillWidth().Height(workspaceToolbarHeight).PadX(8).Gap(6).Items(ui.Center).Children(func() {
		m.mainMenu(c.Part("main-menu"), m.active, blocked)
		m.projectToolbarButton(c.Part("project"), project, blocked)
		if project != "" {
			m.gitWorkspaceButton(c.Part("git"), project, blocked)
		}
		if m.ide.restore != nil {
			ui.Text(c, uiText("正在恢复 EditorX IDE 会话…")).FontSize(12).Muted().Ellipsis()
		}
		ui.Slot(c.Part("spacer")).Grow(1)
		m.ideRunButton(c, blocked)
		if m.desktop != nil {
			m.windowModeButton(c.Part("text-editor"), blocked)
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
		button := ui.Row(c).Size(52, 30).Shrink(0).Items(ui.Center).Justify(ui.Center).Gap(4).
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

func (m *editorApp) projectToolbarButton(c ui.C, project string, blocked bool) {
	state := &m.workspaceToolbar
	label := uiText("项目")
	if project != "" {
		label = filepath.Base(project)
	}
	button := ui.Row(c.Part("button")).MinWidth(67).MaxWidth(185).Height(28).PadX(8).Gap(6).Items(ui.Center).Radius(7).
		HitWith(ui.ID(c.Part("project-button")), uiText("切换项目"), gfx.HitOptions{Role: gfx.RoleButton, Value: label, Disabled: blocked}).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover))
	button.Children(func() {
		ui.Icon(c, folderIcon).Size(14, 14).Shrink(0).Color(m.theme.Ring)
		ui.Text(c, label).FontSize(13).Bold().MinWidth(0).Ellipsis()
		ui.Icon(c, chevronDownIcon).Size(10, 10).Shrink(0).Color(m.theme.MutedForeground)
	})
	if blocked {
		state.projectMenu = false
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
