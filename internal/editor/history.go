package editor

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type recentFilesView struct {
	query   ui.Field
	list    ui.ListState
	focused bool
	last    string
}

func (m *editorApp) historyDialog(c ui.C) {
	if !m.showHistory || m.store == nil {
		m.clearPinnedHistory = false
		m.recentFiles = recentFilesView{}
		return
	}
	state := &m.recentFiles
	history := m.store.history
	items := make([]navigationItem, len(history))
	for i, item := range history {
		items[i] = navigationItem{label: filepath.Base(item.Path), path: item.Path,
			search: strings.ToLower(item.Path)}
	}
	distinguishOpenTabs(items)
	query := strings.ToLower(strings.TrimSpace(state.query.Text()))
	var visible []int
	for index, item := range items {
		if paletteMatch(item, query) >= 0 {
			visible = append(visible, index)
		}
	}
	pick := func(index int) {
		if index < 0 || index >= len(visible) {
			return
		}
		item := history[visible[index]]
		m.showHistory = false
		if item.Directory {
			m.chooseProjectWindow(item.Path)
		} else {
			m.load(item.Path)
		}
	}
	ui.ModalWith(c, &m.showHistory, uiText("最近打开"), ui.ModalSpec{Width: 760}, func() {
		field := ui.TextField(c.Part("search"), &state.query, uiText("搜索最近打开"), uiText("搜索文件名、目录或路径")).FillWidth().Height(34).
			OnKey(func(event gfx.KeyEvent) gfx.EventResult {
				if event.Release || event.Modifiers != 0 || event.Key != gfx.KeyUp && event.Key != gfx.KeyDown ||
					state.query.GetEditor().CompositionActive() || len(visible) == 0 {
					return gfx.EventResult{}
				}
				index := max(0, state.list.Selected())
				if event.Key == gfx.KeyUp {
					index--
				} else {
					index++
				}
				index = (index + len(visible)) % len(visible)
				state.list.Select(index)
				state.list.ScrollIntoView(index)
				return gfx.EventResult{Handled: true, Repaint: true}
			})
		if !state.focused {
			field.AutoFocus()
			state.focused = true
		}
		if field.Submitted() {
			c.After(func() { pick(state.list.Selected()) })
		}
		if len(visible) == 0 {
			label := "没有匹配项"
			if len(history) == 0 {
				label = "暂无打开记录"
			}
			ui.Text(c, uiText(label)).Pad(20).Muted()
		}
		state.list.Label = func(index int) string { return items[visible[index]].label }
		ui.List(c.Part("files"), &state.list, len(visible), func(row ui.ListRow) {
			index, shown := visible[row.Index], items[visible[row.Index]]
			item := history[index]
			place := row.C
			row.Element.Height(54).FillWidth().Items(ui.Center).Gap(8).Children(func() {
				file := ui.Row(place.Part("file")).Grow(1).MinWidth(0).Height(50).PadX(10).Gap(10).Items(ui.Center).Radius(8)
				file.HitWith(ui.ID(place.Part("open")), uiText("打开历史 ")+item.Path, gfx.HitOptions{Role: gfx.RoleButton}).
					Hover(ui.Look{}.Background(m.theme.Hover)).Tooltip(item.Path)
				if row.Selected() {
					file.Background(m.theme.Selection)
				}
				file.Children(func() {
					icon, color := m.fileAppearance(item.Path)
					if item.Directory {
						icon = folderIcon
					}
					ui.Icon(place, icon).Size(18, 18).Color(color)
					ui.Column(place).Grow(1).MinWidth(0).Children(func() {
						label := shown.label
						if folder := recentFolderLabel(items, index); folder != "" {
							label = folder + " · " + label
						}
						ui.Text(place, label).FontSize(14).Ellipsis().FillWidth()
						ui.Text(place, compactRecentPath(item.Path)).FontSize(11).Muted().Ellipsis().FillWidth()
					})
					ui.Text(place, item.OpenedAt.Format("01-02 15:04")).FontSize(11).Shrink(0).Muted()
				})
				if file.Clicked() || row.Element.Clicked() {
					c.After(func() { pick(row.Index) })
				}
				if !item.Directory {
					m.recentPinButton(place.Part("pin"), index, false)
				}
				if ui.Button(place.Part("remove"), uiText("移除历史 ")+item.Path).Icon(closeIcon).IconOnly().Ghost().Width(28).
					Tooltip(uiText("移除此记录")).Clicked() {
					c.After(func() { m.store.history = slices.Delete(m.store.history, index, index+1) })
				}
			})
		}).FillWidth().Height(324)
		if len(visible) > 0 && (query != state.last || state.list.Selected() < 0) {
			state.list.Select(0)
			state.list.ScrollIntoView(0)
		}
		state.last = query
		if index, submitted := state.list.Submitted(); submitted {
			c.After(func() { pick(index) })
		}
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
				if ui.Button(c.Part("new-file"), uiText("新建文件")).Icon(plusIcon).Ghost().
					Height(40).PadX(12).Radius(10).Disabled(blocked).Clicked() {
					c.After(m.newDocument)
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
					if menu.Item(uiText("工作区快照…")).Icon(folderIcon).Disabled(m.store == nil).Clicked() {
						c.After(m.openNamedWorkspaces)
					}
					if menu.Item(uiText("草稿与恢复记录…")).Icon(folderOpenIcon).Disabled(m.store == nil).Clicked() {
						c.After(m.openRecoveryCenter)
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
				if m.store != nil {
					ui.Row(c.Part("workspace-recovery")).FillWidth().PadX(8).Gap(8).Items(ui.Center).Children(func() {
						if ui.Button(c.Part("workspaces"), uiText("工作区快照")).Icon(folderIcon).Ghost().Height(28).Disabled(blocked).Clicked() {
							c.After(m.openNamedWorkspaces)
						}
						if ui.Button(c.Part("recovery"), uiText("草稿与恢复记录")).Icon(folderOpenIcon).Ghost().Height(28).Disabled(blocked).Clicked() {
							c.After(m.openRecoveryCenter)
						}
					})
					if m.recoverySummary != "" {
						ui.Wrap(c.Part("recovery-summary"), m.recoverySummary).FillWidth().Muted().FontSize(12)
					}
				}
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

func compactRecentPath(path string) string {
	if chars := []rune(path); len(chars) > 56 {
		return string(chars[:18]) + "…" + string(chars[len(chars)-37:])
	}
	return path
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
				dir := compactRecentPath(filepath.Dir(item.Path))
				ui.Text(place, dir).FontSize(11).Muted().Ellipsis().FillWidth()
			})
			m.recentPinButton(place.Part("pin"), index, blocked)
		})
		if row.Clicked() && !blocked {
			c.After(func() { m.load(item.Path) })
		}
	}
}
