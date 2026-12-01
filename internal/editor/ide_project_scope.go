package editor

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (m *editorApp) projectPanelEdge() string {
	if m.ide != nil && m.sidebarPrefs.ProjectsOnRight {
		return "right"
	}
	return "left"
}

func (m *editorApp) hasMultipleIDEProjects() bool {
	return m.ide != nil && m.workspace != nil && len(m.workspace.roots) > 1
}

func (m *editorApp) projectsInTopBar() bool {
	return m.hasMultipleIDEProjects() && !m.sidebarPrefs.ProjectsOnRight
}

func (m *editorApp) syncProjectTreeScope() {
	tree := m.workspace
	if tree == nil {
		return
	}
	var visible *fileNode
	if m.projectsInTopBar() {
		visible = tree.project(m.currentToolbarProject())
	}
	if tree.visibleRoot == visible {
		return
	}
	m.stopProjectExpansion()
	tree.visibleRoot, tree.selectedPath = visible, ""
	tree.flatten()
	if len(tree.rows) > 0 {
		tree.state.ScrollIntoView(0)
	}
}

func (m *editorApp) onlyProjectFileTabs() bool {
	return m.workspaceToolbar.fileTabsScoped && m.hasMultipleIDEProjects()
}

func (m *editorApp) fileTabInScope(tab *editorTab) bool {
	return !m.onlyProjectFileTabs() || strings.EqualFold(m.projectRoot(tab.doc.path), m.currentToolbarProject())
}

func (m *editorApp) syncActiveFileTabScope() {
	if m.active == nil || !m.onlyProjectFileTabs() {
		return
	}
	root := m.projectRoot(m.active.doc.path)
	if root == "" {
		m.workspaceToolbar.fileTabsScoped = false
		return
	}
	if !strings.EqualFold(root, m.currentToolbarProject()) {
		m.chooseToolbarProject(root)
		m.tabReveal = true
	}
}

func (m *editorApp) scopedFileTabs(tabs []*editorTab) []*editorTab {
	if !m.onlyProjectFileTabs() {
		return tabs
	}
	return slices.DeleteFunc(slices.Clone(tabs), func(tab *editorTab) bool { return !m.fileTabInScope(tab) })
}

func (m *editorApp) fileTabScopePicker(c ui.C, blocked bool) {
	if !m.hasMultipleIDEProjects() {
		m.workspaceToolbar.fileTabsMenu = false
		return
	}
	state := &m.workspaceToolbar
	current := ""
	label := uiText("全部项目")
	if m.onlyProjectFileTabs() {
		current = m.currentToolbarProject()
		label = filepath.Base(current)
	}
	name := uiText("文件标签范围")
	button := ui.Row(c.Part("button")).Height(28).MaxWidth(138).PadX(8).Gap(5).Items(ui.Center).Radius(7).
		HitWith(ui.ID(c.Part("scope")), name, gfx.HitOptions{Role: gfx.RoleButton, Value: label, Disabled: blocked}).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring)).Tooltip(name)
	button.Children(func() {
		ui.Text(c, label).FontSize(12).MinWidth(0).Ellipsis()
		ui.Icon(c, chevronDownIcon).Size(9, 9).Shrink(0).Color(m.theme.MutedForeground)
	})
	if blocked {
		state.fileTabsMenu = false
	} else if button.Clicked() {
		state.fileTabsMenu = !state.fileTabsMenu
	}
	ui.Menu(c, button, &state.fileTabsMenu, func(menu *ui.MenuItems) {
		menu.WidthRange(240, 420)
		if menu.Item(uiText("全部项目")).Checked(current == "").Clicked() {
			c.After(func() {
				state.fileTabsScoped = false
				m.tabReveal = m.active != nil
			})
		}
		for _, root := range m.workspace.roots {
			if menu.Item(root.name).Description(root.path).Checked(strings.EqualFold(root.path, current)).Clicked() {
				c.After(func() {
					state.fileTabsScoped = true
					m.focusToolbarProject(root.path)
					m.tabReveal = m.active != nil
				})
			}
		}
	})
}
