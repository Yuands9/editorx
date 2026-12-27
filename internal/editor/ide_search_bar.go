package editor

import (
	"fmt"

	"github.com/vivaui/viva/ui"
)

func (m *editorApp) ideSearchBar(c ui.C, tab *editorTab, blocked bool) {
	search := &tab.search
	large := tab.hasLargeEdit()
	if !search.open || !large && tab.localSearchPane() == nil {
		return
	}
	if large {
		tab.refreshLargeEditSearch()
	}
	inputBlocked := blocked || search.composing()
	disabled := inputBlocked || search.query.String() == "" ||
		search.errorText != "" || large && tab.largeText.busyEditing()

	m.workbenchFrame(ui.Column(c).FillWidth().MarginX(4).MarginY(4).Pad(5).Gap(4), 7).
		Background(m.theme.Card).Children(func() {
		ui.Row(c.Part("toolbar")).FillWidth().Gap(3).Children(func() {
			toggle := ui.Button(c.Part("toggle-replace"), uiText("替换")).Icon(chevronRightIcon).
				IconOnly().Ghost().Size(26, 30).Tooltip(m.shortcutHint("替换", shortcutReplace)).Disabled(inputBlocked)
			if search.replacing {
				toggle.Icon(chevronDownIcon).Secondary()
			}
			if toggle.Clicked() {
				if search.replacing {
					c.After(tab.openSearch)
				} else {
					c.After(tab.openReplace)
				}
			}

			ui.Column(c.Part("inputs")).Width(530).MinWidth(0).Shrink(1).Gap(4).Children(func() {
				m.ideSearchInput(c.Part("find"), search, blocked)
				if search.replacing {
					ui.TextArea(c.Part("replacement"), &search.replaceField, uiText("替换为"), uiText("替换为（留空删除）")).
						FillWidth().MinHeight(30).Height(30).PadX(8).PadY(3).Radius(5).Border(1, m.workbenchEdge()).
						OnKey(search.inputKey).Disabled(blocked)
				}
			})

			ui.Column(c.Part("actions")).Shrink(0).Gap(4).Children(func() {
				ui.Row(c.Part("navigation")).Height(30).Gap(3).Items(ui.Center).Children(func() {
					if !large {
						count := ""
						if search.pattern != "" && search.errorText == "" {
							count = fmt.Sprintf("%d/%d", search.base+search.current+1, search.base+len(search.matches))
							if search.truncated {
								count += "+"
							}
						}
						ui.Text(c.Part("matches"), count).Width(76).TextCenter().Muted().FontSize(12)
					}
					if ui.Button(c.Part("previous"), uiText("上一个匹配")).Icon(historyUpIcon).IconOnly().Ghost().Size(23, 26).
						Tooltip(m.shortcutHint("上一个匹配", shortcutFindPrevious)).Disabled(disabled).Clicked() {
						c.After(func() { m.stepSearch(tab, -1) })
					}
					if ui.Button(c.Part("next"), uiText("下一个匹配")).Icon(historyDownIcon).IconOnly().Ghost().Size(23, 26).
						Tooltip(m.shortcutHint("下一个匹配", shortcutFindNext)).Disabled(disabled).Clicked() {
						c.After(func() { m.stepSearch(tab, 1) })
					}
					m.ideSearchScopeMenu(c.Part("scope"), tab, inputBlocked, disabled)
				})
				if search.replacing {
					m.ideSearchReplaceActions(c.Part("replace-actions"), tab, disabled)
				}
			})

			ui.Slot(c.Part("spacer")).Grow(1)
			if ui.Button(c.Part("close"), uiText("关闭搜索")).Icon(closeIcon).IconOnly().Ghost().Size(26, 30).
				Tooltip(uiText("关闭 · Esc")).Disabled(inputBlocked).Clicked() {
				c.After(func() {
					search.close()
					m.focusActiveSource()
				})
			}
		})
		if search.errorText != "" {
			ui.Text(c.Part("message"), search.errorText).Color(m.theme.Danger).FontSize(12).PadLeft(31).FillWidth().Ellipsis()
		} else if search.message != "" {
			ui.Text(c.Part("message"), search.message).Muted().FontSize(12).PadLeft(31).FillWidth().Ellipsis()
		}
	})
}

func (m *editorApp) ideSearchInput(c ui.C, search *documentSearch, blocked bool) {
	m.workbenchFrame(ui.Row(c).FillWidth().Height(30).PadRight(2).Items(ui.Center), 5).
		Background(m.theme.Muted).Children(func() {
		ui.Icon(c.Part("icon"), searchIcon).Size(15, 15).MarginLeft(6).Shrink(0).Color(m.theme.MutedForeground)
		field := ui.TextArea(c.Part("query"), &search.field, uiText("搜索内容"), uiText("输入查找内容")).
			Grow(1).MinWidth(0).MinHeight(28).Height(28).PadX(8).PadY(3).Radius(4).OnKey(search.inputKey).Disabled(blocked)
		if search.focus && !blocked {
			field.AutoFocus()
			search.focus = false
		}
		optionsBlocked := blocked || search.composing()
		if search.query.String() != "" {
			if ui.Button(c.Part("clear"), uiText("清空搜索")).Icon(closeIcon).IconOnly().Ghost().Size(23, 24).
				Tooltip(uiText("清空搜索")).Disabled(optionsBlocked).Clicked() {
				c.After(func() {
					search.field.SetText("")
					search.focus = true
				})
			}
		}
		if ideSearchOption(c.Part("case"), "Aa", "区分大小写", search.options.CaseSensitive, optionsBlocked) {
			search.options.CaseSensitive = !search.options.CaseSensitive
		}
		if ideSearchOption(c.Part("word"), "W", "全词匹配", search.options.WholeWord, optionsBlocked) {
			search.options.WholeWord = !search.options.WholeWord
		}
		regex := search.options.mode == searchRegexp
		if ideSearchOption(c.Part("regex"), ".*", "正则表达式", regex, optionsBlocked) {
			search.options.mode = searchRegexp
			if regex {
				search.options.mode = searchText
			}
		}
	})
}

func ideSearchOption(c ui.C, label, hint string, enabled, blocked bool) bool {
	button := ui.Button(c, label).Ghost().Size(25, 24).PadX(0).Radius(4).FontSize(12).Tooltip(uiText(hint)).Disabled(blocked)
	if enabled {
		button.Secondary()
	}
	return button.Clicked()
}

func (m *editorApp) ideSearchScopeMenu(c ui.C, tab *editorTab, blocked, disabled bool) {
	search := &tab.search
	label := uiText("查找范围")
	if search.selectionOnly {
		label = uiText("选区内")
	}
	button := ui.Button(c.Part("button"), label).Icon(dropdownIcon(search.scopeMenuOpen)).Height(26).
		FontSize(12).PadX(5).Gap(3).Tooltip(uiText("查找范围")).Disabled(blocked)
	if search.selectionOnly {
		button.Secondary()
	} else {
		button.ButtonRecipe(dropdownButtonRecipe(search.scopeMenuOpen))
	}
	if blocked {
		search.scopeMenuOpen = false
	} else if button.Clicked() {
		search.scopeMenuOpen = !search.scopeMenuOpen
	}

	ui.Menu(c, button, &search.scopeMenuOpen, func(menu *ui.MenuItems) {
		if tab.protection == nil {
			findCurrent := uiText("查找当前文档全部")
			if search.selectionOnly {
				findCurrent = uiText("查找全部")
			}
			if menu.Item(findCurrent).Disabled(disabled).Clicked() {
				c.After(func() { m.findAll(tab, false) })
			}
			if menu.Item(uiText("查找全部已打开文档")).Disabled(disabled || search.selectionOnly).Clicked() {
				c.After(func() { m.findAll(tab, true) })
			}
			directory := m.directorySearch
			directoryBusy := directory != nil && (directory.request != nil || directory.planRequest != nil || directory.replacing || directory.replaceJob != nil)
			if m.shortcutMenu(menu.Item(m.menuText("在目录中查找")), shortcutDirectorySearch).
				Disabled(search.selectionOnly || directoryBusy).Clicked() {
				c.After(func() { m.openDirectorySearchFromBar(tab, false) })
			}
			if search.replacing && m.shortcutMenu(menu.Item(m.menuText("在目录中替换")), shortcutDirectoryReplace).
				Disabled(search.selectionOnly || directoryBusy).Clicked() {
				c.After(func() { m.openDirectorySearchFromBar(tab, true) })
			}
			menu.Separator()
		}
		if m.shortcutMenu(menu.Item(uiText("仅在选区内查找")).Checked(search.selectionOnly), shortcutFindSelection).Clicked() {
			c.After(func() { m.toggleSearchSelection(tab) })
		}
	})
}

func (m *editorApp) openDirectorySearchFromBar(tab *editorTab, replace bool) {
	search := &tab.search
	m.openDirectorySearch("")
	directory := m.directorySearch
	directory.query.SetText(search.query.CommittedString())
	directory.caseSensitive = search.options.CaseSensitive
	directory.wholeWord = search.options.WholeWord
	directory.regularExpression = search.options.mode == searchRegexp
	directory.replaceMode = replace
	if replace {
		directory.replacement.SetText(search.replacement.CommittedString())
	}
	search.close()
}

func (m *editorApp) ideSearchReplaceActions(c ui.C, tab *editorTab, disabled bool) {
	search := &tab.search
	disabled = disabled || search.target == nil || search.target.readOnly
	ui.Row(c).Height(30).Gap(4).Items(ui.Center).Children(func() {
		if ui.Button(c.Part("replace"), uiText("替换当前匹配")).Outline().Height(28).
			FontSize(12).PadX(8).Disabled(disabled).Clicked() {
			c.After(func() {
				if tab.hasLargeEdit() {
					tab.replaceInLargeEdit(false)
				} else {
					search.replaceCurrent()
				}
			})
		}
		if ui.Button(c.Part("replace-all"), uiText("替换当前文件全部")).Outline().Height(28).
			FontSize(12).PadX(8).Disabled(disabled).Clicked() {
			c.After(func() { m.replaceAll(tab, false) })
		}
	})
}
