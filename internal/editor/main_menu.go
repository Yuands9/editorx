package editor

import "github.com/vivaui/viva/ui"

func (m *editorApp) mainMenu(c ui.C, t *editorTab, blocked bool) {
	label := m.menuText("主菜单")
	button := ui.Button(c, label).Ghost().Tooltip(label).Disabled(blocked)
	if m.workbenchStyle == classicWorkbench {
		button.Height(27).Width(78).PadX(6).Radius(0)
	} else {
		button.Icon(menuIcon).IconOnly().Size(32, 32)
	}
	if button.Clicked() {
		m.fileMenu = !m.fileMenu
	}
	ui.Menu(c, button, &m.fileMenu, func(menu *ui.MenuItems) {
		menu.WidthRange(250, 300)
		menu.RowHeight(28)
		if m.shortcutMenu(menu.Item(m.menuText("新建")).Icon(plusIcon), shortcutNewFile).Clicked() {
			c.After(m.newDocument)
		}
		if m.shortcutMenu(menu.Item(m.menuText("打开…")).Icon(fileIcon), shortcutOpenFile).Clicked() {
			c.After(m.open)
		}
		if m.shortcutMenu(menu.Item(m.menuText("快速打开文件…")).Icon(searchIcon), shortcutQuickOpen).Clicked() {
			c.After(func() { m.openNavigationPalette(false) })
		}
		menu.Separator()
		if m.shortcutMenu(menu.Item(m.menuText("保存")).Icon(saveIcon).Disabled(!t.canSaveDocument()), shortcutSave).Clicked() {
			c.After(func() { m.saveTab(t, false) })
		}
		if m.shortcutMenu(menu.Item(m.menuText("全部保存")).Icon(blankMenuIcon).Disabled(!m.navigationCommandEnabled(shortcutSaveAll)), shortcutSaveAll).Clicked() {
			c.After(m.saveAllTabs)
		}
		menu.Sub(m.menuText("文件与标签"), func(items *ui.MenuItems) {
			items.RowHeight(28)
			items.Sub(m.menuText("新建格式与模板"), func(options *ui.MenuItems) { m.newFileOptions(c, options) }).Icon(plusIcon)
			if m.shortcutMenu(items.Item(m.menuText("新建窗口")).Icon(blankMenuIcon), shortcutNewWindow).Disabled(m.newWindow == nil || !m.modeEnabled(false)).Clicked() {
				c.After(m.newWindow)
			}
			items.Sub(m.menuText("按编码打开"), func(options *ui.MenuItems) {
				for _, enc := range textEncodings {
					if options.Item(string(enc)).Icon(blankMenuIcon).Clicked() {
						c.After(func() { m.openWithEncoding(enc) })
					}
				}
			}).Icon(blankMenuIcon)
			if m.shortcutMenu(items.Item(m.menuText("打开链接文件…")).Icon(linkIcon), shortcutOpenLink).Clicked() {
				c.After(m.openLinkedFileDialog)
			}
			if m.shortcutMenu(items.Item(m.menuText("添加项目…")).Icon(folderIcon), shortcutOpenProject).Clicked() {
				c.After(m.openFolder)
			}
			if m.shortcutMenu(items.Item(m.menuText("最近打开…")).Icon(blankMenuIcon).Disabled(m.store == nil), shortcutRecentFiles).Clicked() {
				c.After(func() { m.runEditorShortcut(shortcutRecentFiles) })
			}
			if items.Item(uiText("工作区快照…")).Icon(folderIcon).Disabled(m.store == nil).Clicked() {
				c.After(m.openNamedWorkspaces)
			}
			if items.Item(uiText("草稿与恢复记录…")).Icon(folderOpenIcon).Disabled(m.store == nil).Clicked() {
				c.After(m.openRecoveryCenter)
			}
			items.Separator()
			if m.shortcutMenu(items.Item(m.menuText("另存为…")).Icon(blankMenuIcon).Disabled(!t.canSaveDocument()), shortcutSaveAs).Clicked() {
				c.After(func() { m.saveTab(t, true) })
			}
			if t != nil {
				m.protectedFileMenu(c, items, t)
			}
			if m.shortcutMenu(items.Item(m.menuText("关闭当前标签")).Icon(closeIcon).Disabled(t == nil && !m.vaultActive()), shortcutCloseTab).Clicked() {
				c.After(func() { m.runEditorShortcut(shortcutCloseTab) })
			}
			if m.shortcutMenu(items.Item(m.menuText("恢复关闭标签")).Icon(blankMenuIcon).Disabled(len(m.closedTabs) == 0), shortcutReopenTab).Clicked() {
				c.After(m.reopenClosedTab)
			}
		}).Icon(folderIcon)
		menu.Sub(m.menuText("编辑与查找"), func(items *ui.MenuItems) {
			items.RowHeight(28)
			if m.ide != nil {
				item := items.Item(uiText("搜索项目内容…")).Icon(searchIcon)
				if chord := m.projectContentSearchShortcut(); chord.Valid() {
					item = item.Keys(chord.Modifiers, chord.Name())
				}
				if item.Clicked() {
					c.After(func() { m.openProjectContentSearch(true) })
				}
			}
			for _, action := range []editorShortcut{shortcutDirectorySearch, shortcutDirectoryReplace, shortcutFind, shortcutReplace, shortcutComplete, shortcutSelectNext, shortcutSelectAllMatches, shortcutSplitSelection, shortcutCaretAbove, shortcutCaretBelow, shortcutGotoLine, shortcutDuplicateLine, shortcutDeleteLine, shortcutWrap} {
				if m.shortcutMenu(items.Item(m.menuText(editorShortcutSpecs[action].label)).Icon(blankMenuIcon).Disabled(!m.navigationCommandEnabled(action)), action).Clicked() {
					c.After(func() { m.runEditorShortcut(action) })
				}
			}
			if items.Item(m.menuText("搜索结果")).Icon(blankMenuIcon).Disabled(m.results.query == "").Clicked() {
				c.After(m.showDocumentSearchResults)
			}
			if t != nil {
				items.Sub(m.menuText("文本操作"), func(options *ui.MenuItems) { m.textActions(c, options, t) }).Icon(blankMenuIcon)
			}
		}).Icon(searchIcon)
		if m.ide != nil {
			menu.Sub(m.menuText("视图"), func(items *ui.MenuItems) { m.ideViewMenu(c, items) }).Icon(leftPanelIcon)
			menu.Sub(m.menuText("代码"), func(items *ui.MenuItems) { m.ideCodeActions(c, items) }).Icon(codeIcon)
			if m.ideToolAvailable(ideBuild) {
				menu.Sub(m.menuText("构建"), func(items *ui.MenuItems) { m.ideBuildActions(c, items) }).Icon(ideBuildIcon)
			}
		}
		menu.Sub(m.menuText("工具与模板"), func(items *ui.MenuItems) {
			items.RowHeight(28)
			if items.Item(m.menuText("密码本")).Icon(passwordVaultIcon).Clicked() {
				c.After(m.openPasswordVault)
			}
			if m.vaultActive() && items.Item(m.menuText("关闭密码本")).Icon(closeIcon).Clicked() {
				c.After(m.closePasswordVault)
			}
			if items.Item(m.menuText("AI 助手")).Icon(aiIcon).Checked(m.ai.open).Clicked() {
				c.After(m.toggleAIPanel)
			}
			if m.translationEnabled {
				if items.Item(m.menuText("翻译")).Icon(translationIcon).Checked(m.translation != nil).Clicked() {
					c.After(m.toggleTranslation)
				}
				if items.Item(m.menuText("翻译选区…")).Icon(blankMenuIcon).Disabled(!editableTextSource(t)).Clicked() {
					c.After(func() { m.openTranslation(true) })
				}
			}
			if m.shortcutMenu(items.Item("Git").Icon(gitBranchIcon), shortcutGit).Clicked() {
				c.After(func() { m.useTool("Git") })
			}
			if m.shortcutMenu(items.Item(m.menuText("本地终端")).Icon(shellIcon), shortcutTerminal).Clicked() {
				c.After(func() { m.useTool("终端") })
			}
			if t != nil {
				items.Separator()
				if items.Item(m.menuText("插入模板…")).Icon(blankMenuIcon).Disabled(!editableTextSource(t)).Clicked() {
					c.After(func() { m.openTemplatePicker("", true) })
				}
				m.templateSaveActions(c, items, t)
			}
		}).Icon(aiIcon)
		menu.Sub(m.menuText("工作流"), func(items *ui.MenuItems) {
			items.RowHeight(28)
			for _, action := range workflowActions {
				if items.Item(m.menuText(action.label)).Icon(blankMenuIcon).Disabled(!m.workflowEnabled(action.id)).Clicked() {
					c.After(func() { m.runWorkflow(action.id) })
				}
			}
		}).Icon(historyCompareIcon)
		menu.Separator()
		railLabel := "隐藏工具栏"
		if m.sidebarPrefs.Hidden {
			railLabel = "显示工具栏"
		}
		if menu.Item(uiText(railLabel)).Icon(leftPanelIcon).Clicked() {
			c.After(m.toggleToolRailVisibility)
		}
		if m.shortcutMenu(menu.Item(m.menuText("命令面板…")).Icon(blankMenuIcon), shortcutCommandPalette).Clicked() {
			c.After(func() { m.openNavigationPalette(true) })
		}
		if m.shortcutMenu(menu.Item(m.menuText("设置")).Icon(settingsIcon), shortcutOpenSettings).Clicked() {
			c.After(m.openApplicationSettings)
		}
		if m.companionModeVisible() {
			label, icon, open := m.windowModeAction()
			if menu.Item(label).Icon(icon).Clicked() {
				c.After(open)
			}
		}
		if m.desktop != nil {
			if menu.Item(m.menuText("退出 EditorX")).Icon(blankMenuIcon).Clicked() {
				c.After(m.desktop.quit)
			}
		}
	})
}
