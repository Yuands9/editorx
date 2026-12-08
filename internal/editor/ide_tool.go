package editor

import (
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

type ideToolWindow int

const (
	ideFind ideToolWindow = iota
	ideUsages
	ideEndpoints
	ideProblems
	ideBuild
	ideTerminal
	ideDebug
	ideMaven
	ideTests
	ideGitLog
	ideToolCount
)

var ideProblemIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(12, 3), gfx.LineTo(22, 20), gfx.LineTo(2, 20), gfx.ClosePath(),
	gfx.MoveTo(12, 9), gfx.LineTo(12, 13), gfx.MoveTo(12, 16), gfx.LineTo(12, 16.4),
}}

var ideDebugIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(8, 9), gfx.CubicTo(8, 3, 16, 3, 16, 9), gfx.LineTo(16, 15),
	gfx.CubicTo(16, 21, 8, 21, 8, 15), gfx.ClosePath(),
	gfx.MoveTo(8, 10), gfx.LineTo(16, 10),
	gfx.MoveTo(5, 7), gfx.LineTo(8, 9), gfx.MoveTo(3, 12), gfx.LineTo(8, 12), gfx.MoveTo(5, 17), gfx.LineTo(8, 15),
	gfx.MoveTo(19, 7), gfx.LineTo(16, 9), gfx.MoveTo(21, 12), gfx.LineTo(16, 12), gfx.MoveTo(19, 17), gfx.LineTo(16, 15),
}}

var ideToolEntries = [...]struct {
	tool       ideToolWindow
	label, key string
	icon       gfx.Icon
}{
	{ideFind, "查找", "3", searchIcon},
	{ideEndpoints, "接口", "", linkIcon},
	{ideProblems, "问题", "6", ideProblemIcon},
	{ideBuild, "构建输出", "", ideBuildIcon},
	{ideTests, "测试", "", runTaskIcon},
	{ideDebug, "调试", "5", ideDebugIcon},
	{ideTerminal, "终端", "F12", shellIcon},
	{ideMaven, "Maven", "", mavenToolIcon},
}

type ideToolWindows struct {
	active                                        ideToolWindow
	expanded, pythonUsages, pythonDebug, hasDebug bool
	frontendUsages                                bool
	frontendDebug                                 bool
	findInDocuments, findUsages                   bool
	findProjectContent                            bool
	moveMenus                                     [ideToolCount]bool
	open                                          [4]ideToolWindow
	edges                                         [ideToolCount]string
	sizes                                         [4]ui.SplitterState
}

func (m *editorApp) showIDETool(tool ideToolWindow) {
	if m.ide == nil {
		return
	}
	m.revealWorkbenchPanel(panelIDETool(tool))
	dock := &m.ide.dock
	if !dock.expanded {
		dock.open = [4]ideToolWindow{ideToolCount, ideToolCount, ideToolCount, ideToolCount}
	}
	dock.open[dock.position(tool)] = tool
	dock.active, dock.expanded = tool, true
	if tool == ideFind || tool == ideUsages {
		dock.findUsages = tool == ideUsages
	}
	m.tools.terminalOpen = m.ideToolVisible(ideTerminal)
	m.invalidator.Invalidate()
}

func (m *editorApp) ideToolVisible(tool ideToolWindow) bool {
	return m.ide != nil && m.ide.dock.expanded &&
		m.ide.dock.open[m.ide.dock.position(tool)].dockKey() == tool.dockKey()
}

func (m *editorApp) hideIDETools() {
	m.hideIDETool(m.ide.dock.active)
}

func (m *editorApp) hideIDETool(tool ideToolWindow) {
	if !m.ideToolVisible(tool) {
		return
	}
	dock := &m.ide.dock
	dock.open[dock.position(tool)] = ideToolCount
	if tool.dockKey() == dock.active.dockKey() {
		dock.expanded = false
		for _, visible := range dock.open {
			if visible != ideToolCount {
				dock.active, dock.expanded = visible, true
				break
			}
		}
	}
	m.tools.terminalOpen = m.ideToolVisible(ideTerminal)
	m.focusActiveSource()
	m.invalidator.Invalidate()
}

func (m *editorApp) activateIDETool(tool ideToolWindow) {
	if tool == ideTerminal {
		m.useTool("终端")
		return
	}
	if m.ideToolVisible(tool) {
		m.hideIDETool(tool)
		return
	}
	dock := &m.ide.dock
	switch tool {
	case ideFind:
		if dock.findUsages {
			tool = ideUsages
		}
	case ideEndpoints:
		if m.ide.java.routes == nil && m.ide.java.request == nil {
			m.requestJava("routes")
		}
	case ideBuild:
		if !m.ide.build.open {
			m.ide.build.open, m.ide.build.refresh = true, true
		}
	}
	m.showIDETool(tool)
}

func (m *editorApp) ideToolWindows(c ui.C, tool ideToolWindow, blocked bool) {
	dock := &m.ide.dock
	if !dock.expanded {
		return
	}
	maximized := m.maximizedPanel == panelIDETool(tool)
	panel := ui.Column(c.KeyInt(int(tool))).Fill().MinHeight(0).Margin(4).Radius(8).Background(m.theme.Background).Clip()
	headingHeight := float32(32)
	if maximized {
		panel.Margin(workspaceInset).Radius(12).Items(ui.Center)
		headingHeight = 42
	}
	if tool == ideTerminal {
		panel.Radius(terminalPanelRadius)
	}
	panel.Children(func() {
		heading := ui.Row(c.Part("heading")).FillWidth().Height(headingHeight).Shrink(0).PadX(10).Gap(7).Items(ui.Center)
		if tool != ideTerminal {
			heading.Background(m.theme.Card)
		}
		heading.Children(func() {
			if tool == ideGitLog {
				ui.Icon(c, historyCompareIcon).Size(15, 15).Color(m.theme.MutedForeground)
				ui.Text(c, m.gitDockedLogTitle()).Bold().FontSize(13).MinWidth(0).Ellipsis()
			}
			for _, entry := range ideToolEntries {
				if entry.tool == tool.dockKey() {
					ui.Icon(c, entry.icon).Size(15, 15).Color(m.theme.MutedForeground)
					ui.Text(c, uiText(entry.label)).Bold().FontSize(13)
					break
				}
			}
			ui.Slot(c).Grow(1)
			if tool == ideBuild && slices.ContainsFunc(m.ide.build.mavenTabs, func(tab *mavenRunTab) bool { return tab.run == nil }) {
				label := uiText("关闭已完成的 Maven 运行")
				if ui.Button(c.Part("close-completed"), label).Icon(storageClearIcon).IconOnly().Ghost().Size(28, 26).Disabled(blocked).Clicked() {
					c.After(m.closeCompletedMavenRuns)
				}
			}
			m.ideToolMoveMenu(c.Part("move"), tool, blocked)
			m.panelMaximizeButton(c.Part("maximize"), panelIDETool(tool), blocked)
			hide := uiText("收起底部工具窗口")
			if dock.position(tool) != 0 {
				hide = uiText("收起工具窗口")
			}
			button := ui.Button(c.Part("hide"), hide).Icon(minusIcon).IconOnly().Ghost().Size(28, 26).Disabled(blocked)
			if tool != ideMaven && (tool != ideBuild || !m.ide.build.mavenConsole) {
				button.Tooltip(hide + " · Shift+Esc")
			}
			if button.Clicked() {
				c.After(func() { m.hideIDETool(tool) })
			}
		})
		content := func() {
			switch tool {
			case ideGitLog:
				m.gitDockedLogBody(c.Part("git-log"))
			case ideFind, ideUsages:
				m.ideFindPanel(c.Part("find"), blocked)
			case ideEndpoints:
				m.javaRoutePanel(c.Part("endpoints"), blocked)
			case ideProblems:
				m.ideProblemsPanel(c.Part("problems"), blocked)
			case ideBuild:
				m.mavenRunTabs(c.Part("maven-tabs"), blocked)
				if m.ide.build.mavenConsole && m.ide.build.mavenActive != nil {
					m.mavenConsolePanel(c.Part("maven-console"), blocked)
				} else if m.ide.build.python {
					m.idePythonPanel(c.Part("run"), blocked)
				} else {
					m.ideBuildPanel(c.Part("build"), blocked)
				}
			case ideTests:
				m.ideTestExplorerPanel(c.Part("tests"), blocked)
			case ideMaven:
				m.mavenToolPanel(c.Part("maven"), blocked)
			case ideTerminal:
				m.terminalPanel(c.Part("terminal"), blocked)
			case ideDebug:
				if dock.frontendDebug {
					m.browserDebugPanel(c.Part("browser-debug"), blocked)
				} else if dock.pythonDebug {
					m.pythonDebugPanel(c.Part("python-debug"), blocked)
				} else {
					m.javaDebugPanel(c.Part("java-debug"), blocked)
				}
			}
		}
		if !maximized {
			content()
			return
		}
		body := ui.Column(c.Part("maximized-tool-body")).FillWidth().Grow(1).MinHeight(0).Pad(9).Gap(4)
		switch tool {
		case ideFind, ideUsages, ideEndpoints, ideProblems, ideTests, ideMaven:
			body.MaxWidth(1280)
		}
		body.Children(content)
	})
}

func (m *editorApp) ideToolAvailable(tool ideToolWindow) bool {
	switch tool {
	case ideMaven:
		return m.activeIDEProjectType()&ideProjectMaven != 0 || m.ideToolVisible(ideMaven)
	case ideEndpoints:
		return m.ide.java.routes != nil || m.activeIDEProjectType()&ideProjectJava != 0
	case ideBuild:
		return m.ide.build.open || m.ide.build.output != nil || m.activeIDEProjectType()&ideProjectBuild != 0
	case ideDebug:
		return m.ide.dock.hasDebug
	default:
		return true
	}
}

func (m *editorApp) ideToolButtonVisible(tool ideToolWindow) bool {
	if !m.ideToolAvailable(tool) || m.sidebarPrefs.HiddenIDETools&(1<<tool) != 0 ||
		tool == ideTerminal && m.sidebarPrefs.HideTerminal {
		return false
	}
	return tool != ideFind || m.ideToolVisible(ideFind) || m.results.query != "" ||
		m.ide.contentResults.active != nil || m.directorySearch != nil && m.directorySearch.panelOpen || len(m.ide.java.locations) != 0 ||
		len(m.ide.python.locations) != 0 || len(m.ide.frontend.locations) != 0
}

func ideToolButtonEdge(tool ideToolWindow) string {
	if tool == ideEndpoints || tool == ideMaven {
		return "right"
	}
	return "left"
}

func (m *editorApp) ideToolEdgeAvailable(edge string) bool {
	p := m.sidebarPrefs
	if edge == m.projectPanelEdge() && !p.HideProject || edge == "left" && (!p.HideCommit || !p.HideSearch || !p.HideGit) ||
		edge == "right" && !p.HideStructure {
		return true
	}
	for _, entry := range ideToolEntries {
		if ideToolButtonEdge(entry.tool) == edge && m.ideToolButtonVisible(entry.tool) {
			return true
		}
	}
	return false
}

func (m *editorApp) ideToolWindowButtons(c ui.C, edge string, blocked bool) {
	for _, entry := range ideToolEntries {
		if ideToolButtonEdge(entry.tool) != edge || !m.ideToolButtonVisible(entry.tool) {
			continue
		}
		label := m.menuText(entry.label)
		hint := label
		if entry.key != "" {
			hint += " · Alt+" + entry.key
		}
		button := ui.Button(c.Key(entry.label), label).Icon(entry.icon).IconTransform(ideRailIconTransform).IconOnly().Ghost().Size(32, 34).Disabled(blocked)
		if entry.tool != ideMaven {
			button.Tooltip(hint)
		}
		if m.ideToolVisible(entry.tool) {
			button.Secondary()
		}
		if entry.tool == ideProblems && (len(m.ide.java.inspection.result.problems) != 0 || len(m.ide.build.activeOutput().diagnostics) != 0 ||
			m.active != nil && m.active.frontendProblems.current(m.active) && m.active.frontendProblems.count() != 0) {
			button.ButtonRecipe(m.diagnosticButtonLook(false))
		}
		if button.Clicked() {
			c.After(func() {
				if m.appSettings.open {
					m.closeSettings()
				}
				m.activateIDETool(entry.tool)
			})
		}
	}
}

func (m *editorApp) ideToolShortcuts(c ui.C) {
	for _, entry := range ideToolEntries {
		if len(entry.key) != 1 || !m.ideToolAvailable(entry.tool) {
			continue
		}
		if m.keyBindings.actionFor(keymap.Chord{Modifiers: ui.Alt, Char: entry.key[0]}) == shortcutNone &&
			ui.Shortcut(c.Key(entry.label), ui.Alt, entry.key) {
			c.After(func() { m.activateIDETool(entry.tool) })
		}
	}
	for _, tool := range []struct {
		key       byte
		available bool
		run       func()
	}{
		{'1', true, m.toggleFiles},
		{'7', m.javaTab(m.active) && m.editorSplit == nil, m.toggleJavaStructure},
		{'9', m.currentToolbarProject() != "" || m.tools.gitOpen, func() { m.useTool("Git") }},
	} {
		if tool.available && m.keyBindings.actionFor(keymap.Chord{Modifiers: ui.Alt, Char: tool.key}) == shortcutNone &&
			ui.Shortcut(c.Key(string(tool.key)), ui.Alt, string(tool.key)) {
			c.After(tool.run)
		}
	}
}

func (m *editorApp) ideViewMenu(c ui.C, items *ui.MenuItems) {
	items.Sub(m.menuText("工具窗口"), func(menu *ui.MenuItems) {
		if menu.Item(m.menuText("项目工具窗口")).Icon(folderIcon).Keys(ui.Alt, "1").Clicked() {
			c.After(m.toggleFiles)
		}
		if menu.Item(m.menuText("结构")).Icon(codeIcon).Keys(ui.Alt, "7").Disabled(!m.javaTab(m.active) || m.editorSplit != nil).Clicked() {
			c.After(m.toggleJavaStructure)
		}
		if menu.Item(m.menuText("版本控制")).Icon(gitBranchIcon).Keys(ui.Alt, "9").Clicked() {
			c.After(func() { m.useTool("Git") })
		}
		menu.Separator()
		for _, entry := range ideToolEntries {
			if !m.ideToolAvailable(entry.tool) {
				continue
			}
			item := menu.Item(m.menuText(entry.label)).Icon(entry.icon).Checked(m.ideToolVisible(entry.tool))
			if entry.key != "" {
				item.Keys(ui.Alt, strings.ToLower(entry.key))
			}
			if item.Clicked() {
				c.After(func() { m.activateIDETool(entry.tool) })
			}
		}
	}).Icon(leftPanelIcon)
}

func (m *editorApp) showDocumentSearchResults() {
	m.results.open = true
	if m.ide != nil {
		m.ide.dock.findInDocuments = true
		m.showIDETool(ideFind)
	}
}

func (m *editorApp) ideFindPanel(c ui.C, blocked bool) {
	dock := &m.ide.dock
	hasUsages := len(m.ide.java.locations) != 0 || len(m.ide.python.locations) != 0 || len(m.ide.frontend.locations) != 0
	hasProject := m.ide.contentResults.active != nil
	hasDirectory := m.directorySearch != nil && m.directorySearch.panelOpen
	showProject := hasProject && (dock.findProjectContent || !hasDirectory)
	if m.results.hasRuns() || hasUsages || hasProject && hasDirectory {
		ui.Row(c.Part("scopes")).FillWidth().PadX(8).Gap(4).Children(func() {
			for index, label := range []string{"项目文件", "打开的文件", "查找用法", "目录搜索"} {
				if index == 1 && !m.results.hasRuns() || index == 2 && !hasUsages || index == 3 && (!hasProject || !hasDirectory) {
					continue
				}
				button := ui.Button(c.Key(label), uiText(label)).Ghost().Height(26).Disabled(blocked)
				selected := [4]bool{!dock.findInDocuments && (showProject || !hasProject), dock.findInDocuments, dock.findUsages, !dock.findInDocuments && !showProject}
				if selected[index] && (index == 2 || !dock.findUsages) {
					button.Secondary()
				}
				if button.Clicked() {
					if index == 2 {
						m.showIDETool(ideUsages)
					} else {
						dock.findInDocuments = index == 1
						dock.findProjectContent = index == 0 && hasProject
						m.results.open = dock.findInDocuments
						m.showIDETool(ideFind)
					}
				}
			}
		})
	}
	if dock.findUsages {
		if dock.frontendUsages {
			s := &m.ide.frontend
			m.ideLocationPanel(c.Part("frontend-usages"), m.menuText("查找用法"), &s.list, &s.scroll,
				s.locations, blocked, m.hideIDETools, func(location lspLocation) { m.openIDELocation(location, lspURIPath(location.URI)) })
		} else if dock.pythonUsages {
			m.pythonReferencesPanel(c.Part("python-usages"), blocked)
		} else {
			m.ideJavaPanel(c.Part("java-usages"), blocked)
		}
	} else if dock.findInDocuments && m.results.hasRuns() {
		m.searchResultsView(c.Part("documents"))
	} else if showProject {
		m.projectContentResultsPanel(c.Part("project"), blocked)
	} else if hasDirectory {
		m.directoryResultsPanel(c.Part("directory"), blocked)
	} else if ui.Button(c.Part("find-in-files"), uiText("在文件中查找")).Icon(searchIcon).Secondary().MarginX(10).MarginY(8).Disabled(blocked).Clicked() {
		c.After(func() { m.openDirectorySearch(m.currentToolbarProject()) })
	}
}

// Viva drops scroll areas when a tab leaves the layout. Keep the position, rather
// than the scroll state owned by the view.
func preserveIDEToolScroll(area ui.Box, offset, horizontal *float32) {
	scroll := area.ScrollState()
	if scroll.Viewport == 0 {
		scroll.ScrollTo(*offset)
		if horizontal != nil {
			scroll.ScrollToX(*horizontal)
		}
	}
	area.DrawOver(func(*ui.DrawContext) {
		*offset = scroll.Offset
		if horizontal != nil {
			*horizontal = scroll.OffsetX
		}
	})
}
