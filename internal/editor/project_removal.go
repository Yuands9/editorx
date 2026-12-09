package editor

import (
	"slices"

	"github.com/vivaui/viva/ui"
)

func (m *editorApp) projectRemovalDialog(c ui.C) {
	root := m.projectRemoval
	if root == nil {
		return
	}
	open := true
	cancel := func() {
		m.projectRemoval = nil
		m.focusActiveSource()
	}
	ui.ModalWith(c, &open, uiText("移除项目？"), ui.ModalSpec{Width: 460}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Wrap(c, root.path).FillWidth()
			ui.Wrap(c, uiText("移除项目会关闭该项目的标签页。项目文件仍保留在磁盘上。")).FillWidth().Muted().FontSize(12)
		})
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Outline().AutoFocus().Clicked() {
			c.After(cancel)
		}
		if ui.Button(c.Part("remove"), uiText("确认移除")).Clicked() {
			c.After(func() {
				m.projectRemoval = nil
				m.closeProjectTabsAndRemove(root)
			})
		}
	})
	if !open {
		cancel()
	}
}

func (m *editorApp) releaseRemovedIDEProject(root string) {
	ide := m.ide
	belongs := func(path string) bool {
		return path != "" && editorPathsEqual(m.projectRoot(path), root)
	}
	if belongs(ide.coverage.report.root) {
		m.clearIDECoverage()
	}
	state := &ide.java
	if state.recent.index != nil && belongs(state.recent.index.root) {
		state.recent = recentJavaProject{}
	}
	if state.cacheNext != nil && belongs(state.cacheNext.index.root) {
		state.cacheNext = nil
	}
	if belongs(state.cacheRoot) {
		state.cacheJob, state.cacheRoot = nil, ""
	}
	if belongs(state.root) {
		recent := state.recent
		state.stop()
		state.recent = recent
		state.locations, state.routes, state.routeMatches = nil, nil, nil
		state.routeFilterReady = false
		state.status, state.panel = "", ""
	} else if belongs(state.warmRoot) {
		state.warmRoot, state.warm, state.warmProgress, state.afterWarm = "", nil, nil, nil
	}
	if help := state.assistance; help != nil && help.tab != nil && belongs(help.tab.doc.path) {
		state.assistance = nil
	}
	if state.refactor != nil && belongs(state.refactor.root) {
		state.refactor = nil
	}
	if len(state.refactorUndo) != 0 && belongs(state.refactorUndo[0].path) {
		state.refactorUndo = nil
	}
	if m.palette != nil && m.palette.java != nil && belongs(m.palette.java.root) {
		m.palette = nil
	}
	if belongs(ide.python.root) {
		ide.python.stopLanguage()
	}
	frontend := &ide.frontend
	if belongs(frontend.root) {
		frontend.stop()
		frontend.locations = nil
	}
	if frontend.checkingTab != nil && belongs(frontend.checkingTab.doc.path) {
		frontend.checkingTab, frontend.checkDrafts = nil, nil
	}
	if frontend.lintCheck != nil && belongs(frontend.lintCheck.root) {
		frontend.lintCheck, frontend.lint = nil, nil
	}
}

func (m *editorApp) closeProjectTabsAndRemove(root *fileNode) {
	if m.workspace == nil || !slices.Contains(m.workspace.roots, root) {
		return
	}
	var tabs []*editorTab
	for _, tab := range m.tabs {
		if editorPathsEqual(m.projectRoot(tab.doc.path), root.path) {
			tabs = append(tabs, tab)
		}
	}
	// Keep every tab open until all save/discard choices are made. Cancel abandons the removal.
	m.reviewTabClosures(tabs, false, nil, func() {
		for _, tab := range tabs {
			m.removeTab(tab)
		}
		removedCurrentProject := m.ide != nil && editorPathsEqual(m.currentToolbarProject(), root.path)
		m.removeProject(root)
		if project := m.currentToolbarProject(); removedCurrentProject && m.active == nil && project != "" {
			m.focusToolbarProject(project)
		}
	})
}
