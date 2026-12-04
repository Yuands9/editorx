package editor

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type workbenchPanelID int

const (
	panelNone workbenchPanelID = iota
	panelProject
	panelStructure
	panelVault
	panelGit
	panelAI
	panelTranslation
	panelTemplates
	panelTodoX
	panelTerminal
	panelDirectoryResults
	panelIDEBase
)

func panelIDETool(tool ideToolWindow) workbenchPanelID {
	return panelIDEBase + workbenchPanelID(tool.dockKey())
}

func (m *editorApp) activeSidePanel() workbenchPanelID {
	switch {
	case m.vaultActive():
		return panelVault
	case m.tools.gitOpen:
		return panelGit
	case m.ai.open:
		return panelAI
	case m.translation != nil:
		return panelTranslation
	case m.templatePanel != nil:
		return panelTemplates
	case m.todoPanel != nil:
		return panelTodoX
	}
	return panelNone
}

func (m *editorApp) revealWorkbenchPanel(panel workbenchPanelID) {
	if m.maximizedPanel != panel {
		m.maximizedPanel = panelNone
	}
}

func (m *editorApp) renderMaximizedPanel(c ui.C, tab *editorTab, blocked bool) bool {
	panel := m.maximizedPanel
	if panel == panelNone {
		return false
	}
	workArea := c
	if m.ide != nil {
		workArea = c.Part("ide-dock").Part("editor")
	}
	switch {
	case panel == panelProject && m.showFiles:
		m.maximizedNavigationPanel(c.Part("maximized-project"), 1120, func() { m.sidebar(workArea, tab, blocked) })
	case panel == panelStructure && m.ide != nil && m.ide.java.structureOpen && m.javaTab(tab) && m.editorSplit == nil:
		m.maximizedNavigationPanel(c.Part("maximized-structure"), 1000, func() {
			m.javaStructurePanel(workArea.Part("document-panes"), tab, blocked)
		})
	case panel == m.activeSidePanel():
		ui.Column(c.Part("maximized-side-panel")).FillWidth().Grow(1).Basis(0).MinHeight(0).
			PadTop(workspaceInset).PadLeft(workspaceInset).PadBottom(workspaceInset).
			Children(func() { m.sideToolPanel(workArea, blocked) })
	case panel == panelTerminal && m.ide == nil && m.tools.terminalOpen:
		m.terminalPanel(c.Part("terminal"), blocked)
	case panel == panelDirectoryResults && m.ide == nil && m.directorySearch != nil && m.directorySearch.panelOpen:
		m.maximizedNavigationPanel(c.Part("maximized-directory"), 1280, func() {
			m.directoryResultsPanel(c.Part("directory-results"), blocked)
		})
	case panel >= panelIDEBase && m.ideToolVisible(ideToolWindow(panel-panelIDEBase)):
		tool := ideToolWindow(panel - panelIDEBase)
		dock := &m.ide.dock
		visible := dock.open[dock.position(tool)]
		m.ideToolWindows(c.Part("ide-dock").Part("window").KeyInt(int(visible)), visible, blocked)
	default:
		m.maximizedPanel = panelNone
		return false
	}
	return true
}

func (m *editorApp) maximizedNavigationPanel(c ui.C, width float32, content func()) {
	m.workspacePanel(c).FillWidth().Grow(1).MinHeight(0).Margin(workspaceInset).Pad(10).Items(ui.Center).Children(func() {
		ui.Column(c.Part("body")).FillWidth().MaxWidth(width).Grow(1).MinHeight(0).Children(content)
	})
}

func (m *editorApp) panelMaximizeButton(c ui.C, panel workbenchPanelID, blocked bool) {
	label, icon := uiText("全屏显示面板"), maximizePanelIcon
	if m.maximizedPanel == panel {
		label, icon = uiText("还原面板大小"), restorePanelIcon
	}
	if ui.Button(c, label).Icon(icon).IconOnly().Ghost().Size(28, 28).Shrink(0).Tooltip(label).Disabled(blocked).Clicked() {
		c.After(func() {
			if m.maximizedPanel == panel {
				m.maximizedPanel = panelNone
			} else {
				m.maximizedPanel = panel
				if panel >= panelIDEBase {
					dock := &m.ide.dock
					dock.active = dock.open[dock.position(ideToolWindow(panel-panelIDEBase))]
				}
			}
			m.invalidator.Invalidate()
		})
	}
}

var maximizePanelIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(9, 4), gfx.LineTo(4, 4), gfx.LineTo(4, 9),
	gfx.MoveTo(15, 4), gfx.LineTo(20, 4), gfx.LineTo(20, 9),
	gfx.MoveTo(4, 15), gfx.LineTo(4, 20), gfx.LineTo(9, 20),
	gfx.MoveTo(15, 20), gfx.LineTo(20, 20), gfx.LineTo(20, 15),
}}

var restorePanelIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(4, 9), gfx.LineTo(9, 9), gfx.LineTo(9, 4),
	gfx.MoveTo(15, 4), gfx.LineTo(15, 9), gfx.LineTo(20, 9),
	gfx.MoveTo(4, 15), gfx.LineTo(9, 15), gfx.LineTo(9, 20),
	gfx.MoveTo(15, 20), gfx.LineTo(15, 15), gfx.LineTo(20, 15),
}}
