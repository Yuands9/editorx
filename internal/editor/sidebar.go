package editor

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (m *editorApp) toggleFiles() {
	m.revealWorkbenchPanel(panelProject)
	m.showFiles = !m.projectPanelVisible()
	m.showProjectWithGit = m.compactGit && m.showFiles
	m.filesVisibilityChosen = true
	m.fileMenu = false
	m.focusActiveSource()
}

func (m *editorApp) projectPanelVisible() bool {
	if !m.showFiles || m.compactGit && !m.showProjectWithGit {
		return false
	}
	if m.ide != nil || m.workspace != nil || m.filesVisibilityChosen {
		return true
	}
	tab := m.active
	if m.compactMarkdown && tab != nil && tab.markdownMode == "分屏" && tab.format() == "Markdown" {
		return false
	}
	return tab != nil && (tab.doc.path != "" || tab.source.text.RuneCount() != 0 || tab.source.text.CompositionActive())
}

func (m *editorApp) textEditorSidebar(c ui.C, t *editorTab, blocked bool) {
	ui.Row(c).FillWidth().Height(60).PadX(8).Gap(8).Items(ui.Center).Children(func() {
		m.mainMenu(c, t, blocked)
		ui.Text(c, applicationName).FontSize(15).Bold().Grow(1)
		m.panelMaximizeButton(c.Part("maximize"), panelProject, blocked)
		label := m.menuText("收起文件栏")
		if ui.Button(c, label).Icon(leftPanelIcon).IconOnly().Ghost().Size(32, 32).
			Tooltip(m.shortcutHint(label, shortcutFiles)).Disabled(blocked).Clicked() {
			c.After(m.toggleFiles)
		}
	})
	ui.Column(c).FillWidth().PadX(10).Gap(6).Children(func() {
		for _, action := range []struct {
			label    string
			shortcut editorShortcut
			icon     gfx.Icon
			run      func()
		}{
			{"打开文件", shortcutOpenFile, fileIcon, m.open},
			{"添加项目", shortcutOpenProject, folderIcon, m.openFolder},
		} {
			label := m.menuText(action.label)
			row := ui.Row(c).FillWidth().Height(42).PadX(10).Gap(10).Items(ui.Center).Radius(14).
				HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked}).
				Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover))
			row.Children(func() {
				ui.Icon(c, action.icon).Size(18, 18)
				ui.Text(c, label).FontSize(14).Grow(1).MinWidth(0).Ellipsis()
				if key := m.keyBindings.chord(action.shortcut).Label(); key != "" {
					ui.Text(c, key).FontSize(11).Muted()
				}
			})
			if row.Clicked() && !blocked {
				c.After(action.run)
			}
		}
	})
	ui.Slot(c).Height(12)
	if m.workspace != nil {
		m.filePanel(c.Part("files"), blocked)
	}
}

func (m *editorApp) sidebar(c ui.C, t *editorTab, blocked bool) {
	if m.ide == nil {
		m.textEditorSidebar(c, t, blocked)
		return
	}
	ui.Row(c.Part("project-header")).FillWidth().Height(36).PadX(12).Gap(4).Items(ui.Center).Children(func() {
		ui.Text(c, m.menuText("项目")).FontSize(14).Bold().Grow(1).MinWidth(0).Ellipsis()
		m.panelMaximizeButton(c.Part("maximize"), panelProject, blocked)
		if m.sidebarPrefs.HideProject || m.maximizedPanel == panelProject {
			label := m.menuText("收起文件栏")
			if ui.Button(c.Part("collapse"), label).Icon(leftPanelIcon).IconOnly().Ghost().Size(28, 28).
				Tooltip(m.shortcutHint(label, shortcutFiles)).Disabled(blocked).Clicked() {
				c.After(m.toggleFiles)
			}
		}
	})
	m.filePanel(c.Part("files"), blocked)
}
