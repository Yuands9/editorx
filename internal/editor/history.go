package editor

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (m *editorApp) historyDialog(c ui.C) {
	if !m.showHistory || m.store == nil {
		m.clearPinnedHistory = false
		return
	}
	ui.ModalWith(c, &m.showHistory, uiText("最近打开"), ui.ModalSpec{Width: 760}, func() {
		ui.Scroll(c).FillWidth().Height(340).Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				for i, item := range m.store.history {
					ui.Row(c.KeyInt(i)).FillWidth().Gap(8).Items(ui.Center).Children(func() {
						row := ui.Row(c).Grow(1).MinWidth(0).Height(56).PadX(10).Gap(10).Items(ui.Center).Radius(10)
						row.HitWith(ui.ID(c), uiText("打开历史 ")+item.Path, gfx.HitOptions{Role: gfx.RoleButton}).Hover(ui.Look{}.Background(m.theme.Hover)).Tooltip(item.Path)
						row.Children(func() {
							icon, color := m.fileAppearance(item.Path)
							if item.Directory {
								icon = folderIcon
							}
							ui.Icon(c, icon).Width(18).Height(18).Color(color)
							ui.Column(c).Grow(1).MinWidth(0).Children(func() {
								ui.Text(c, filepath.Base(item.Path)).FontSize(14).Ellipsis().FillWidth()
								ui.Text(c, item.Path).FontSize(11).Muted().Ellipsis().FillWidth()
							})
							ui.Text(c, item.OpenedAt.Format("01-02 15:04")).FontSize(11).Shrink(0).Muted()
						})
						if row.Clicked() {
							c.After(func() {
								m.showHistory = false
								if item.Directory {
									m.chooseProjectWindow(item.Path)
								} else {
									m.load(item.Path)
								}
							})
						}
						if !item.Directory {
							m.recentPinButton(c.KeyInt(i).Part("pin"), i, false)
						}
						if ui.Button(c, uiText("移除历史 ")+item.Path).Icon(closeIcon).IconOnly().Ghost().Width(28).Tooltip(uiText("移除此记录")).Clicked() {
							c.After(func() { m.store.history = slices.Delete(m.store.history, i, i+1) })
						}
					})
				}
				if len(m.store.history) == 0 {
					ui.Text(c, uiText("暂无打开记录")).Pad(20).Muted()
				}
			})
		})
	}, func() {
		pinned := 0
		for _, item := range m.store.history {
			if item.Pinned {
				pinned++
			}
		}
		if pinned > 0 {
			ui.Checkbox(c.Part("clear-pinned"), &m.clearPinnedHistory, uiText("同时清除固定项"))
		}
		if ui.Button(c, uiText("清空打开历史")).Outline().Disabled(len(m.store.history) == 0 || !m.clearPinnedHistory && pinned == len(m.store.history)).Clicked() {
			m.store.history = slices.DeleteFunc(m.store.history, func(item recentPath) bool {
				return !item.Pinned || m.clearPinnedHistory
			})
			m.clearPinnedHistory = false
		}
		if ui.Button(c, uiText("关闭历史")).Clicked() {
			m.showHistory = false
		}
	})
}

func (m *editorApp) openingPage(c ui.C, blocked bool) {
	if m.ide != nil && m.currentToolbarProject() != "" {
		return
	}
	if blocked {
		m.openingMore = false
	}
	title := uiText("开始编辑")
	if m.ide != nil {
		title = applicationIDEName
	}
	ui.Column(c).Fill().Center().Pad(24).Children(func() {
		ui.Column(c).Width(520).MaxWidthPercent(100).Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(22).Bold()
			ui.Flow(c).FillWidth().Justify(ui.Center).Gap(10).LineGap(8).MarginTop(4).Children(func() {
				if ui.Button(c.Part("open-project"), uiText("打开项目")).Icon(folderOpenIcon).Ghost().
					Height(40).PadX(16).Radius(10).Disabled(blocked).Clicked() {
					c.After(m.openFolder)
				}
				if m.ide != nil {
					if ui.Button(c.Part("clone"), uiText("克隆仓库…")).Icon(gitBranchIcon).Ghost().
						Height(40).PadX(16).Radius(10).Disabled(blocked).Clicked() {
						c.After(func() { m.workspaceToolbar.clone = &cloneProjectDialog{open: true, focus: true} })
					}
					return
				}
				if ui.Button(c.Part("open-file"), uiText("打开文件")).Icon(fileIcon).Ghost().
					Height(40).PadX(16).Radius(10).Disabled(blocked).Clicked() {
					c.After(m.open)
				}
				more := ui.Button(c.Part("more"), uiText("更多")).Icon(chevronDownIcon).Ghost().
					Height(40).PadX(12).Radius(10).Disabled(blocked)
				if more.Clicked() {
					m.openingMore = !m.openingMore
				}
				ui.Menu(c, more, &m.openingMore, func(menu *ui.MenuItems) {
					if len(m.tabs) > 0 && m.shortcutMenu(menu.Item(uiText("已打开文件")).Icon(searchIcon), shortcutOpenTabs).Clicked() {
						c.After(m.openTabPalette)
					}
					if m.shortcutMenu(menu.Item(uiText("打开链接文件…")).Icon(linkIcon), shortcutOpenLink).Clicked() {
						c.After(m.openLinkedFileDialog)
					}
				})
			})
			if m.ide == nil {
				ui.Row(c.Part("recent-head")).FillWidth().PadX(8).Items(ui.Center).Children(func() {
					label := m.shortcutHint(uiText("快速打开文件"), shortcutQuickOpen)
					if ui.Button(c.Part("quick-open"), label).Icon(searchIcon).Ghost().Height(32).Disabled(blocked).Clicked() {
						c.After(func() { m.openNavigationPalette(false) })
					}
					ui.Row(c).Grow(1)
					if ui.Button(c.Part("recent-files"), uiText("最近打开文件")).Icon(chevronRightIcon).Ghost().
						Height(32).Disabled(blocked || m.store == nil).Tooltip(m.shortcutHint(uiText("最近打开文件"), shortcutRecentFiles)).Clicked() {
						m.showHistory = true
					}
				})
				m.quickRecentFiles(c.Part("recent"), blocked)
			} else if m.store != nil && len(m.store.recentProjects) > 0 {
				m.ideRecentProjectsWelcome(c.Part("recent-projects"), blocked)
			}
		})
	})
}

func (m *editorApp) recentPinButton(c ui.C, index int, blocked bool) {
	item := m.store.history[index]
	label := uiText("固定到首页")
	if item.Pinned {
		label = uiText("取消固定")
	} else {
		count := 0
		for _, recent := range m.store.history {
			if recent.Pinned {
				count++
			}
		}
		if count >= 3 {
			label = uiText("首页已固定 3 个文件")
			blocked = true
		}
	}
	if ui.Button(c, label+" "+item.Path).Icon(pinStateIcon(item.Pinned)).IconOnly().Ghost().Size(28, 28).Tooltip(label).Disabled(blocked).Clicked() {
		c.After(func() {
			for i, entry := range m.store.history {
				if entry.Path == item.Path {
					m.store.history[i].Pinned = !item.Pinned
					break
				}
			}
		})
	}
}

// The tab list disambiguates from the path's end. On the smaller home
// screen omit the shared tail but keep enough parents to identify the file.
func recentFolderLabel(items []navigationItem, index int) string {
	item := items[index]
	prefix := ""
	for _, part := range strings.Split(item.folder, string(filepath.Separator)) {
		prefix = filepath.Join(prefix, part)
		unique := true
		for i, other := range items {
			if i != index && strings.EqualFold(other.label, item.label) && (strings.EqualFold(other.folder, prefix) ||
				strings.HasPrefix(strings.ToLower(other.folder), strings.ToLower(prefix)+string(filepath.Separator))) {
				unique = false
				break
			}
		}
		if unique {
			return prefix
		}
	}
	return item.folder
}

func (m *editorApp) quickRecentFiles(c ui.C, blocked bool) {
	if m.store == nil {
		return
	}
	var recent []int
	limit := 3
	for _, pinned := range []bool{true, false} {
		if !pinned && len(recent) == limit {
			limit++
		}
		for index, item := range m.store.history {
			if !item.Directory && item.Pinned == pinned && len(recent) < limit {
				recent = append(recent, index)
			}
		}
	}
	items := make([]navigationItem, len(recent))
	for i, index := range recent {
		path := m.store.history[index].Path
		items[i] = navigationItem{path: path, label: filepath.Base(path)}
	}
	distinguishOpenTabs(items)
	for count, index := range recent {
		item := m.store.history[index]
		if count > 0 && !item.Pinned && m.store.history[recent[count-1]].Pinned {
			ui.Row(c.Part("recent-divider")).FillWidth().Height(1).Background(m.theme.Border)
		}
		place := c.KeyInt(count)
		row := ui.Row(place).FillWidth().Height(52).PadX(12).Gap(12).Items(ui.Center).Radius(12)
		row.HitWith(ui.ID(place), uiText("最近文件 ")+item.Path, gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked}).Tooltip(item.Path).
			Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover))
		row.Children(func() {
			icon, color := m.fileAppearance(item.Path)
			ui.Icon(place, icon).Size(18, 18).Color(color).Shrink(0)
			ui.Column(place).Grow(1).MinWidth(0).Gap(3).Children(func() {
				title := items[count].label
				if folder := recentFolderLabel(items, count); folder != "" {
					title = folder + "  ·  " + title
				}
				ui.Text(place, title).FontSize(14).FillWidth().Ellipsis()
				dir := filepath.Dir(item.Path)
				if chars := []rune(dir); len(chars) > 48 {
					dir = string(chars[:23]) + "…" + string(chars[len(chars)-22:])
				}
				ui.Text(place, dir).FontSize(11).Muted().Ellipsis().FillWidth()
			})
			m.recentPinButton(place.Part("pin"), index, blocked)
		})
		if row.Clicked() && !blocked {
			c.After(func() { m.load(item.Path) })
		}
	}
}
