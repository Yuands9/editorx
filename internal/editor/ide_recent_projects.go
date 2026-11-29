package editor

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const ideRecentProjectLimit = 40

type ideRecentProject struct {
	Path   string
	Pinned bool
}

func migrateIDERecentProjects(saved savedSession) []ideRecentProject {
	items := make([]ideRecentProject, 0)
	add := func(path string) {
		if path == "" || len(items) >= ideRecentProjectLimit {
			return
		}
		path = filepath.Clean(path)
		if !slices.ContainsFunc(items, func(item ideRecentProject) bool { return strings.EqualFold(item.Path, path) }) {
			items = append(items, ideRecentProject{Path: path})
		}
	}
	for _, item := range saved.History {
		if item.Directory {
			add(item.Path)
		}
	}
	for _, window := range saved.Windows {
		for _, project := range window.Projects {
			add(project.Path)
		}
		add(window.Workspace)
	}
	return items
}

func (m *editorApp) rememberIDEProject(path string) {
	if m.ide == nil || m.store == nil {
		return
	}
	items := m.store.recentProjects
	item := ideRecentProject{Path: path}
	if i := slices.IndexFunc(items, func(item ideRecentProject) bool { return strings.EqualFold(item.Path, path) }); i >= 0 {
		item.Pinned = items[i].Pinned
		items = slices.Delete(items, i, i+1)
	}
	items = slices.Insert(items, 0, item)
	unpinned := 0
	m.store.recentProjects = slices.DeleteFunc(items, func(item ideRecentProject) bool {
		if item.Pinned {
			return false
		}
		unpinned++
		return unpinned > ideRecentProjectLimit
	})
}

func orderedIDERecentProjects(items []ideRecentProject) []ideRecentProject {
	items = slices.Clone(items)
	slices.SortStableFunc(items, func(a, b ideRecentProject) int {
		if a.Pinned == b.Pinned {
			return 0
		}
		if a.Pinned {
			return -1
		}
		return 1
	})
	return items
}

func (m *editorApp) openIDERecentProjects() {
	m.ide.recentQuery = ui.Field{}
	m.ide.recentOpen = true
}

func (m *editorApp) ideRecentProjectsWelcome(c ui.C, blocked bool) {
	ui.Column(c).FillWidth().MarginTop(8).Gap(4).Children(func() {
		ui.Row(c.Part("heading")).FillWidth().Items(ui.Center).Children(func() {
			ui.Text(c, uiText("最近项目")).Bold().Grow(1)
			if ui.Button(c, uiText("管理最近项目…")).Ghost().Height(29).Disabled(blocked).Clicked() {
				c.After(m.openIDERecentProjects)
			}
		})
		items := orderedIDERecentProjects(m.store.recentProjects)
		for _, item := range items[:min(5, len(items))] {
			m.ideRecentProjectRow(c.Key(item.Path), item, false, blocked)
		}
	})
}

func (m *editorApp) ideRecentProjectsDialog(c ui.C) {
	if !m.ide.recentOpen || m.store == nil {
		return
	}
	ui.ModalWith(c, &m.ide.recentOpen, uiText("最近项目"), ui.ModalSpec{Width: 760}, func() {
		ui.TextField(c.Part("filter"), &m.ide.recentQuery, uiText("筛选项目"), uiText("按项目名或路径筛选")).FillWidth().Height(32)
		query := strings.ToLower(strings.TrimSpace(m.ide.recentQuery.Text()))
		ui.Scroll(c.Part("items")).FillWidth().Height(310).Children(func() {
			ui.Column(c).FillWidth().Gap(5).Children(func() {
				shown := 0
				for _, item := range orderedIDERecentProjects(m.store.recentProjects) {
					if strings.Contains(strings.ToLower(item.Path), query) {
						m.ideRecentProjectRow(c.Key(item.Path), item, true, false)
						shown++
					}
				}
				if shown == 0 {
					ui.Text(c, uiText("没有匹配的最近项目")).Muted().Pad(12)
				}
			})
		})
	}, func() {
		if ui.Button(c.Part("clear"), uiText("清空未置顶项目")).Outline().Disabled(!slices.ContainsFunc(m.store.recentProjects, func(item ideRecentProject) bool { return !item.Pinned })).Clicked() {
			m.store.recentProjects = slices.DeleteFunc(m.store.recentProjects, func(item ideRecentProject) bool { return !item.Pinned })
		}
		if ui.Button(c.Part("close"), uiText("关闭")).Clicked() {
			m.ide.recentOpen = false
		}
	})
}

func (m *editorApp) ideRecentProjectRow(c ui.C, item ideRecentProject, manage, blocked bool) {
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		icon := folderIcon
		if item.Pinned {
			icon = pinIcon
		}
		name := filepath.Base(item.Path)
		place := c.Part("open")
		entry := ui.Row(place).Grow(1).MinWidth(0).Height(44).PadX(10).Gap(10).Radius(8).Items(ui.Center).
			HitWith(ui.ID(place), name, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, Disabled: blocked}).
			Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover))
		entry.Children(func() {
			ui.Icon(place, icon).Size(16, 16).Color(m.theme.Ring).Shrink(0)
			ui.Column(place).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(place, name).FontSize(13).FillWidth().Ellipsis()
				ui.Text(place, item.Path).Muted().FontSize(11).FillWidth().Ellipsis()
			})
			if !manage {
				ui.Icon(place, chevronRightIcon).Size(13, 13).Color(m.theme.MutedForeground).Shrink(0)
			}
		})
		if entry.Clicked() {
			c.After(func() {
				m.ide.recentOpen = false
				m.chooseProjectWindow(item.Path)
			})
		}
		if !manage {
			return
		}
		label := "置顶项目"
		if item.Pinned {
			label = "取消置顶"
		}
		if ui.Button(c.Part("pin"), uiText(label)).Icon(pinIcon).Ghost().Height(29).Clicked() {
			c.After(func() {
				for i := range m.store.recentProjects {
					if m.store.recentProjects[i].Path == item.Path {
						m.store.recentProjects[i].Pinned = !item.Pinned
						break
					}
				}
			})
		}
		if ui.Button(c.Part("remove"), uiText("移除项目记录")).Icon(closeIcon).IconOnly().Ghost().
			Size(29, 29).Tooltip(uiText("移除项目记录")).Clicked() {
			c.After(func() {
				m.store.recentProjects = slices.DeleteFunc(m.store.recentProjects, func(candidate ideRecentProject) bool { return candidate.Path == item.Path })
			})
		}
	})
}
