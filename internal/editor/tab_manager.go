package editor

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/vivaui/viva/ui"
)

func (m *editorApp) tabPaletteActions(c ui.C, state *navigationPalette) {
	ui.Flow(c).FillWidth().Gap(8).LineGap(4).Items(ui.Center).Children(func() {
		changed := ui.Checkbox(c.Part("dirty-only"), &state.dirtyOnly, uiText("仅看未保存")).Changed()
		if len(state.tabProjects) > 1 {
			choice := ui.Select(c.Part("projects"), &state.tabProject, state.tabProjects, func(root string) string {
				if root == "" {
					return uiText("所有项目")
				}
				return filepath.Base(root)
			}).Width(108).Height(28)
			changed = choice.Changed() || changed
		}
		if len(state.tabGroupIDs) > 1 {
			choice := ui.Select(c.Part("groups"), &state.tabGroup, state.tabGroupIDs, func(group int) string {
				if group == 0 {
					return uiText("所有分组")
				}
				return state.tabGroupNames[group]
			}).Width(108).Height(28)
			changed = choice.Changed() || changed
		}
		if changed {
			state.dirty, state.focus, state.closeSavedTargets = true, true, nil
			state.filter()
		}
		if ui.Button(c.Part("previous"), uiText("上一活动标签")).Ghost().Height(28).Disabled(len(m.tabs) < 2).Clicked() {
			c.After(func() {
				var previous *editorTab
				for _, tab := range m.tabs {
					if tab != m.active && (previous == nil || tab.lastActivated > previous.lastActivated) {
						previous = tab
					}
				}
				if previous != nil {
					m.palette = nil
					m.activate(previous)
					m.focusActiveSource()
				}
			})
		}
		targets := m.savedTabsInPalette(state)
		if !slices.Equal(state.closeSavedTargets, targets) {
			state.closeSavedTargets = nil
		}
		if len(state.closeSavedTargets) != 0 {
			if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Height(28).Clicked() {
				state.closeSavedTargets = nil
			}
			if ui.Button(c.Part("confirm"), uiText("确认关闭已保存标签")).Destructive().Height(28).Clicked() {
				c.After(func() {
					state.filter()
					approved := state.closeSavedTargets
					state.closeSavedTargets, state.focus = nil, true
					if len(approved) == 0 || !slices.Equal(approved, m.savedTabsInPalette(state)) {
						return
					}
					m.closeTabs(approved, true)
					m.collectTabPaletteItems(state)
					state.filter()
				})
			}
		} else if ui.Button(c.Part("close-saved"), uiText("关闭已保存…")).Ghost().Height(28).
			Disabled(len(targets) == 0).
			Tooltip(uiText("有勾选时只关闭勾选的已保存标签，保留当前、固定和未保存标签")).Clicked() {
			state.closeSavedTargets = targets
		}
	})
	if len(state.tabSelection) != 0 {
		selected := m.selectedVisibleTabs(state)
		ui.Flow(c.Part("selection")).FillWidth().Gap(8).LineGap(4).Items(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf(uiText("已勾选 %d 项，当前筛选中 %d 项"), len(state.tabSelection), len(selected))).FontSize(12).Muted()
			if ui.Button(c.Part("clear-selection"), uiText("清除勾选")).Ghost().Height(26).Clicked() {
				clear(state.tabSelection)
				state.closeSavedTargets = nil
			}
			move := func(group *tabGroup) {
				for _, tab := range m.selectedVisibleTabs(state) {
					m.moveToGroup(tab, group)
				}
				state.closeSavedTargets = nil
				m.collectTabPaletteItems(state)
				state.filter()
			}
			if ui.Button(c.Part("new-group"), uiText("新建分组")).Ghost().Height(26).Disabled(len(selected) == 0).
				Tooltip(uiText("将勾选项新建为分组")).Clicked() {
				c.After(func() {
					tabs := m.selectedVisibleTabs(state)
					if len(tabs) != 0 {
						m.newTabGroup(tabs[0])
						move(tabs[0].group)
					}
				})
			}
			ui.Select(c.Part("move-group"), &state.tabMoveGroup, state.tabGroupIDs, func(id int) string {
				if id == 0 {
					return uiText("无分组")
				}
				return state.tabGroupNames[id]
			}).Width(120).Height(26)
			if ui.Button(c.Part("apply-group"), uiText("移动勾选项")).Outline().Height(26).Disabled(len(selected) == 0).Clicked() {
				c.After(func() {
					var group *tabGroup
					if state.tabMoveGroup != 0 {
						for _, tab := range m.tabs {
							if tab.group != nil && tab.group.ID == state.tabMoveGroup {
								group = tab.group
								break
							}
						}
						if group == nil {
							return
						}
					}
					move(group)
				})
			}
		})
	}
	if len(state.closeSavedTargets) != 0 {
		ui.Text(c.Part("close-count"), fmt.Sprintf(uiText("将关闭 %d 个标签，保留当前、固定和未保存标签。"), len(state.closeSavedTargets))).
			Muted().FontSize(12)
	}
}

func (m *editorApp) selectedVisibleTabs(state *navigationPalette) []*editorTab {
	if len(state.tabSelection) == 0 {
		return nil
	}
	visible := make(map[int]bool)
	for _, item := range state.matches {
		if state.tabSelection[item.tabID] {
			visible[item.tabID] = true
		}
	}
	var selected []*editorTab
	for _, tab := range m.tabs {
		if visible[tab.id] {
			selected = append(selected, tab)
		}
	}
	return selected
}

func (m *editorApp) savedTabsInPalette(state *navigationPalette) []*editorTab {
	visible := make(map[int]bool, len(state.matches))
	for _, item := range state.matches {
		if len(state.tabSelection) == 0 || state.tabSelection[item.tabID] {
			visible[item.tabID] = true
		}
	}
	var targets []*editorTab
	for _, tab := range m.tabs {
		if visible[tab.id] && tab != m.active && tab.doc.path != "" && !tab.isPinned() && !tab.modified() &&
			tab.savingText == nil && tab.office == nil && tab.protection == nil &&
			(tab.largeText == nil || tab.largeText.saving == nil) {
			targets = append(targets, tab)
		}
	}
	return targets
}
