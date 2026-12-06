package editor

import (
	"fmt"
	"slices"

	"github.com/vivaui/viva/ui"
)

type projectContentResults struct {
	tabs       []*projectContentResultTab
	active     *projectContentResultTab
	nextID     int
	visibleTab *projectContentResultTab
	stripWidth float32
}

type projectContentResultTab struct {
	id                int
	pinned            bool
	key               projectContentKey
	projects, modules []string
	result            directorySearchResult
	problem           string
	list              ui.ListState
	scroll            float32
	run               *projectContentRun
}

func (panel *projectContentResults) close(tab *projectContentResultTab) {
	index := slices.Index(panel.tabs, tab)
	if index < 0 {
		return
	}
	panel.tabs = slices.Delete(panel.tabs, index, index+1)
	if panel.active != tab {
		return
	}
	panel.active = nil
	if len(panel.tabs) != 0 {
		panel.active = panel.tabs[min(index, len(panel.tabs)-1)]
	}
}

func (m *editorApp) updateProjectContentTabs(c ui.C) {
	for _, tab := range m.ide.contentResults.tabs {
		if tab.run != nil && tab.run.poll(c.KeyInt(tab.id)) {
			tab.result, tab.problem, tab.run = tab.run.result, tab.run.problem, nil
			tab.list.Select(0)
			tab.list.ScrollTo(0, ui.ListStart)
			tab.scroll = 0
		}
	}
}

func (m *editorApp) projectContentResultsPanel(c ui.C, blocked bool) {
	panel := &m.ide.contentResults
	tab := panel.active
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).PadX(8).PadBottom(5).Gap(4).Children(func() {
		ui.Row(c.Part("tools")).FillWidth().Gap(4).Items(ui.Center).Children(func() {
			m.projectContentResultTabs(c.Part("tabs"), panel, blocked)
			options := uiText("搜索选项")
			if ui.Button(c.Part("options"), options).Icon(searchIcon).IconOnly().Ghost().Size(27, 27).Shrink(0).
				Tooltip(options).Disabled(blocked).Clicked() {
				c.After(func() { m.editProjectContentResult(tab.key) })
			}
			pinLabel := uiText("固定搜索结果")
			if tab.pinned {
				pinLabel = uiText("取消固定搜索结果")
			}
			pin := ui.Button(c.Part("pin"), pinLabel).Icon(pinIcon).IconOnly().Ghost().Size(27, 27).Shrink(0).
				Tooltip(pinLabel).Disabled(blocked)
			if tab.pinned {
				pin.Secondary()
			}
			if pin.Clicked() {
				tab.pinned = !tab.pinned
			}
			rerun := uiText("重新搜索")
			if ui.Button(c.Part("rerun"), rerun).Icon(refreshIcon).IconOnly().Ghost().Size(27, 27).Shrink(0).
				Tooltip(rerun).Disabled(blocked || tab.run != nil).Clicked() {
				c.After(func() {
					run := m.startProjectContentSearch(tab.key, tab.projects, tab.modules, nil)
					if run.request == nil {
						tab.problem = run.problem
						return
					}
					tab.run = &run
				})
			}
		})
		scope := tab.key.target
		if tab.key.mode == contentInScope {
			scope = projectContentScopeName(tab.key.scope)
		} else if scope == "" {
			scope = uiText("所有已打开项目")
		}
		status := fmt.Sprintf(uiText("%d 个匹配 · %d 个文件"), len(tab.result.hits), tab.result.matchedFiles)
		if tab.run != nil {
			status += " · " + uiText("正在搜索…")
		} else if tab.problem != "" {
			status = tab.problem
		}
		if tab.result.partial {
			status += " · " + uiText("结果不完整")
		}
		if tab.result.skipped > 0 {
			status += fmt.Sprintf(uiText(" · 跳过 %d 个文件"), tab.result.skipped)
		}
		ui.Text(c.Part("status"), scope+" · "+status).FillWidth().Ellipsis().FontSize(11).Muted()
		m.directorySearchHitList(c.KeyInt(tab.id), tab.result.hits, &tab.list, &tab.scroll, blocked, func(index int) {
			if index >= 0 && index < len(tab.result.hits) {
				m.openProjectContentMatch(tab.result.hits[index], tab.result.query, tab.key.mode == contentInScope && tab.key.scope == contentUnsavedFiles)
			}
		})
	})
}

func (m *editorApp) editProjectContentResult(key projectContentKey) {
	m.openProjectContentSearch(false)
	search := m.ide.contentSearch
	search.mode, search.scope, search.recursive = key.mode, key.scope, key.recursive
	search.regexp, search.caseSensitive, search.wholeWord = key.regexp, key.caseSensitive, key.wholeWord
	search.query.SetText(key.query)
	search.mask.SetText(key.mask)
	switch key.mode {
	case contentInProject:
		search.project = key.target
	case contentInModule:
		search.module = key.target
	case contentInDirectory:
		search.directory.SetText(key.target)
	}
}

func (m *editorApp) projectContentResultTabs(c ui.C, panel *projectContentResults, blocked bool) {
	const tabWidth, tabGap = 155, 4
	strip := ui.Scroll(c).Sideways().Scrollbars().ScrollbarSize(4).Grow(1).MinWidth(0).Height(29).Shrink(0)
	scroll := strip.ScrollState()
	if scroll.ViewportWidth == 0 {
		panel.stripWidth = 0
	}
	strip.Children(func() {
		width := float32(len(panel.tabs)*tabWidth + (len(panel.tabs)-1)*tabGap)
		ui.Row(c.Part("items")).MinWidth(width).Height(28).Items(ui.Center).Gap(tabGap).Children(func() {
			for _, tab := range panel.tabs {
				item := c.KeyInt(tab.id)
				ui.Row(item).Width(tabWidth).Shrink(0).Gap(2).Items(ui.Center).Children(func() {
					button := ui.Button(item.Part("select"), tab.key.query).Ghost().Grow(1).MinWidth(0).Height(26).
						FontSize(12).PadX(7).Tooltip(tab.key.query).Disabled(blocked)
					if tab.pinned {
						button.Icon(pinIcon)
					}
					if panel.active == tab {
						button.Secondary()
					}
					if button.Clicked() {
						panel.active = tab
					}
					closeLabel := fmt.Sprintf(uiText("关闭搜索结果 %s"), tab.key.query)
					if ui.Button(item.Part("close"), closeLabel).Icon(closeIcon).IconOnly().Ghost().Size(22, 24).Shrink(0).
						Tooltip(closeLabel).Disabled(blocked).Clicked() {
						c.After(func() { panel.close(tab) })
					}
				})
			}
		})
	})
	strip.DrawOver(func(d *ui.DrawContext) {
		if scroll.ViewportWidth <= 0 || panel.visibleTab == panel.active && panel.stripWidth == scroll.ViewportWidth {
			return
		}
		panel.visibleTab, panel.stripWidth = panel.active, scroll.ViewportWidth
		left := float32(slices.Index(panel.tabs, panel.active) * (tabWidth + tabGap))
		offset := min(left, max(scroll.OffsetX, left+tabWidth-scroll.ViewportWidth))
		if offset != scroll.OffsetX {
			scroll.ScrollToX(offset)
			d.Canvas.RequestFrameIn(0)
		}
	})
}
