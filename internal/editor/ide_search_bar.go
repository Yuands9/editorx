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
	disabled := blocked || search.composing() || search.query.String() == "" ||
		search.errorText != "" || large && tab.largeText.busyEditing()
	ui.Row(c).FillWidth().PadRight(8).Children(func() {
		ui.Slot(c.Part("space")).Grow(1)
		m.ideSearchControls(c.Part("controls"), tab, blocked, disabled)
	})
}

func (m *editorApp) ideSearchControls(c ui.C, tab *editorTab, blocked, disabled bool) {
	search, large := &tab.search, tab.hasLargeEdit()
	ui.Column(c).Width(730).MinWidth(0).Shrink(1).Pad(4).Gap(2).Radius(7).Background(m.theme.Card).Children(func() {
		ui.Row(c.Part("query")).FillWidth().Gap(5).Items(ui.Center).Children(func() {
			toggle := ui.Button(c.Part("toggle-replace"), uiText("替换")).Icon(chevronRightIcon).IconOnly().Ghost().Size(28, 29).
				Tooltip(m.shortcutHint(uiText("替换"), shortcutReplace)).Disabled(blocked)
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
			field := ui.TextArea(c.Part("find"), &search.field, uiText("搜索内容"), uiText("输入查找内容")).
				Grow(1).MinWidth(48).MinHeight(30).Height(30).OnKey(search.inputKey).Disabled(blocked)
			if search.focus && !blocked {
				field.AutoFocus()
				search.focus = false
			}
			regex := search.options.mode == searchRegexp
			if ui.Checkbox(c.Part("case"), &search.options.CaseSensitive, "Aa").Tooltip(uiText("区分大小写")).Disabled(blocked).Changed() {
				m.invalidator.Invalidate()
			}
			ui.Checkbox(c.Part("word"), &search.options.WholeWord, "W").Tooltip(uiText("全词匹配")).Disabled(blocked)
			if ui.Checkbox(c.Part("regex"), &regex, ".*").Tooltip(uiText("正则表达式")).Disabled(blocked).Changed() {
				search.options.mode = searchText
				if regex {
					search.options.mode = searchRegexp
				}
			}
			selected := search.selectionOnly
			if ui.Checkbox(c.Part("selection"), &selected, uiText("选区内")).Disabled(blocked).
				Tooltip(m.shortcutHint("仅在选区内查找", shortcutFindSelection)).Changed() {
				c.After(func() { m.toggleSearchSelection(tab) })
			}
			if !large && search.pattern != "" && search.errorText == "" {
				ui.Text(c.Part("matches"), fmt.Sprintf("%d / %d", search.current+1, len(search.matches))).Muted().FontSize(12).Shrink(0)
			}
			if ui.Button(c.Part("previous"), uiText("上一个匹配")).Icon(historyUpIcon).IconOnly().Ghost().Size(28, 29).Disabled(disabled).Clicked() {
				c.After(func() { m.stepSearch(tab, -1) })
			}
			if ui.Button(c.Part("next"), uiText("下一个匹配")).Icon(historyDownIcon).IconOnly().Ghost().Size(28, 29).Disabled(disabled).Clicked() {
				c.After(func() { m.stepSearch(tab, 1) })
			}
			if tab.protection == nil && ui.Button(c.Part("all"), uiText("查找当前文档全部")).Icon(searchIcon).IconOnly().Ghost().Size(28, 29).Disabled(disabled).Clicked() {
				c.After(func() { m.findAll(tab, false) })
			}
			if ui.Button(c.Part("close"), uiText("关闭搜索")).Icon(closeIcon).IconOnly().Ghost().Size(28, 29).Disabled(blocked).Clicked() {
				c.After(func() { search.close(); m.focusActiveSource() })
			}
		})
		if search.replacing {
			ui.Row(c.Part("replacement")).FillWidth().Gap(5).Items(ui.Center).Children(func() {
				ui.Slot(c).Width(28)
				ui.TextArea(c.Part("input"), &search.replaceField, uiText("替换为"), uiText("替换为（留空删除）")).
					Grow(1).MinWidth(48).MinHeight(30).Height(30).OnKey(search.inputKey).Disabled(blocked)
				readOnly := search.target == nil || search.target.readOnly
				if ui.Button(c.Part("replace"), uiText("替换当前匹配")).Ghost().Height(30).Disabled(disabled || readOnly).Clicked() {
					c.After(func() {
						if large {
							tab.replaceInLargeEdit(false)
						} else {
							search.replaceCurrent()
						}
					})
				}
				if ui.Button(c.Part("replace-all"), uiText("替换当前文件全部")).Secondary().Height(30).Disabled(disabled || readOnly).Clicked() {
					c.After(func() { m.replaceAll(tab, false) })
				}
			})
		}
		if search.errorText != "" {
			ui.Text(c.Part("message"), search.errorText).Color(m.theme.Danger).FontSize(12).FillWidth().Ellipsis()
		} else if search.message != "" {
			ui.Text(c.Part("message"), search.message).Muted().FontSize(12).FillWidth().Ellipsis()
		}
	})
}
