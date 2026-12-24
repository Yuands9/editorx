package editor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

type pluginCenterPage uint8

const (
	pluginInstalled pluginCenterPage = iota
	pluginMarket
	pluginDeveloper
	pluginExternal
)

type pluginCenterList struct {
	search   ui.Field
	selected string
	focus    bool
	reveal   bool
	page     int
	query    string
}

type pluginCenterEntry struct {
	manifest plugins.Manifest
	record   *pluginRecord
	release  *plugins.Release
}

var pluginCenterIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(4, 8), gfx.LineTo(9, 8), gfx.LineTo(9, 6), gfx.CubicTo(9, 2.5, 15, 2.5, 15, 6),
	gfx.LineTo(15, 8), gfx.LineTo(20, 8), gfx.LineTo(20, 13), gfx.LineTo(18, 13),
	gfx.CubicTo(14.5, 13, 14.5, 18, 18, 18), gfx.LineTo(20, 18), gfx.LineTo(20, 21),
	gfx.LineTo(4, 21), gfx.LineTo(4, 17), gfx.LineTo(6, 17), gfx.CubicTo(9.5, 17, 9.5, 12, 6, 12),
	gfx.LineTo(4, 12), gfx.ClosePath(),
}}

const pluginRowHeight = 56
const pluginRowGap = 4

func (p *pluginCenter) installedPlugin(id string) *pluginRecord {
	for i := range p.records {
		if p.records[i].Active.Manifest.ID == id {
			return &p.records[i]
		}
	}
	return nil
}

func (p *pluginCenter) entries(builtinEnabled bool) []pluginCenterEntry {
	var entries []pluginCenterEntry
	if p.page == pluginMarket {
		for i := range p.catalog {
			release := &p.catalog[i]
			if len(entries) > 0 && entries[len(entries)-1].manifest.ID == release.Manifest.ID {
				previous := &entries[len(entries)-1]
				if previous.manifest.API != plugins.API && release.Manifest.API == plugins.API {
					previous.manifest, previous.release = release.Manifest, release
				}
				continue
			}
			entries = append(entries, pluginCenterEntry{release.Manifest, p.installedPlugin(release.Manifest.ID), release})
		}
	} else {
		for i := range p.records {
			record := &p.records[i]
			if p.page != pluginDeveloper || record.Active.Directory != "" {
				entries = append(entries, pluginCenterEntry{manifest: record.Active.Manifest, record: record})
			}
		}
	}
	slices.SortStableFunc(entries, func(a, b pluginCenterEntry) int {
		return strings.Compare(strings.ToLower(a.manifest.Name), strings.ToLower(b.manifest.Name))
	})
	if p.page == pluginInstalled {
		builtin := pluginCenterEntry{
			manifest: plugins.Manifest{ID: builtinDrawingID, Name: "Excalidraw", Description: uiText("离线白板，可绘制流程图、结构图和草图，并打开或另存 .excalidraw 文件。")},
			record:   &pluginRecord{Enabled: builtinEnabled},
		}
		ctool := pluginCenterEntry{
			manifest: plugins.Manifest{ID: builtinCtoolID, Name: "Ctool", Description: uiText("加解密、哈希、编解码和格式转换。首次打开时下载，之后可离线使用本地工具。")},
			record:   &pluginRecord{Enabled: true},
		}
		entries = append([]pluginCenterEntry{builtin, ctool}, entries...)
	}
	return entries
}

func (p *pluginCenter) pluginUpdate(item *pluginRecord) *plugins.Release {
	if item == nil || !item.Active.Market {
		return nil
	}
	installed := item.Active.Manifest
	for i := range p.catalog {
		release := &p.catalog[i]
		if release.Manifest.ID == installed.ID && release.Manifest.API == plugins.API &&
			plugins.CompareVersions(release.Manifest.Version, installed.Version) > 0 {
			return release
		}
	}
	return nil
}

func (entry pluginCenterEntry) matches(terms []string) bool {
	value := strings.ToLower(entry.manifest.Name + " " + entry.manifest.ID + " " + entry.manifest.Description)
	for _, term := range terms {
		if !strings.Contains(value, term) {
			return false
		}
	}
	return true
}

func (entry pluginCenterEntry) sourceLabel() string {
	if entry.manifest.ID == builtinDrawingID || entry.manifest.ID == builtinCtoolID {
		return uiText("内置")
	}
	if entry.release != nil {
		return uiText("社区市场")
	}
	return entry.record.Active.label()
}

func (entry pluginCenterEntry) developer() string {
	switch entry.manifest.ID {
	case builtinDrawingID:
		return "Excalidraw"
	case builtinCtoolID:
		return "baiy"
	}
	developer, _, _ := strings.Cut(entry.manifest.ID, ".")
	return developer
}

func (m *editorApp) showPluginCenterPage(page pluginCenterPage) {
	p := &m.plugins
	p.page, p.remove, p.moreOpen, p.developerMenuOpen = page, "", false, false
	p.problem, p.notice = "", ""
	p.guideOpen = false
	p.external.detail = nil
	if page == pluginMarket && !p.catalogAsked {
		m.startPluginCatalog()
	}
	if page == pluginExternal && !p.external.boop && !p.external.requested {
		m.searchExternalPlugins("", 0)
	}
}

func (m *editorApp) pluginCenterPage(c ui.C) {
	p := &m.plugins
	if !p.loaded {
		m.refreshPluginRegistry()
	}
	if p.page == pluginMarket && !p.catalogAsked {
		c.After(m.startPluginCatalog)
	}
	blocked := m.interactionBlocked()
	busy := blocked || p.load != nil || p.proposal != nil
	if !blocked && ui.Shortcut(c.Part("focus-search"), keymap.Primary, "f") {
		p.external.detail = nil
		p.pages[p.page].focus = true
	}
	if !blocked && ui.Shortcut(c, 0, "escape") {
		c.After(func() {
			switch {
			case p.moreOpen || p.developerMenuOpen:
				p.moreOpen, p.developerMenuOpen = false, false
			case p.load != nil:
				p.load, p.problem = nil, ""
			case p.remove != "":
				p.remove = ""
			case p.configuring != "":
				p.configuring, p.fields = "", nil
			case p.page == pluginExternal && p.external.detail != nil:
				p.external.detail = nil
			default:
				m.backFromSettings()
			}
		})
	}
	compact := c.Bounds().Width < 740
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Gap(9).Children(func() {
		ui.Row(c.Part("heading")).FillWidth().Height(36).Gap(8).Items(ui.Center).Children(func() {
			back := uiText("返回上一页")
			if ui.Button(c.Part("back"), back).Icon(settingsBackIcon).IconOnly().Ghost().Size(34, 34).Tooltip(back).Disabled(blocked).Clicked() {
				c.After(func() {
					if p.page == pluginExternal && p.external.detail != nil {
						p.external.detail = nil
						return
					}
					m.backFromSettings()
				})
			}
			ui.Text(c, uiText("插件中心")).FontSize(19).Bold().Grow(1).MinWidth(0).Ellipsis()
			if settingsAction(c.Part("install-file"), uiText("从文件安装…")).Icon(folderOpenIcon).
				Tooltip(uiText("也可拖入 .editorx-plugin 文件")).Disabled(busy).Clicked() {
				c.After(m.choosePluginPackage)
			}
		})
		m.workspaceReadingPanel(c.Part("body")).Grow(1).Basis(0).FillWidth().Pad(12).Gap(10).Children(func() {
			m.pluginCenterToolbar(c.Part("toolbar"), busy, blocked)
			if p.problem != "" {
				m.pluginFeedback(c.Part("problem"), p.problem, true, blocked, func() { p.problem, p.notice = "", "" })
			} else if p.load != nil {
				ui.Row(c.Part("loading")).FillWidth().Height(28).Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c.Part("message"), uiText("正在读取并检查插件…")).FontSize(13).Muted().Grow(1)
					if ui.Button(c.Part("cancel-load"), uiText("取消")).Ghost().Height(28).Disabled(blocked).Clicked() {
						c.After(func() { p.load, p.problem = nil, "" })
					}
				})
			} else if p.notice != "" {
				m.pluginFeedback(c.Part("notice"), p.notice, false, blocked, func() { p.notice = "" })
			}
			if p.page == pluginExternal {
				m.externalPluginContent(c.Part("external"), busy, blocked)
			} else {
				m.pluginCenterContent(c.Part("content").KeyInt(int(p.page)), compact, busy, blocked)
			}
		})
	})
	if p.reviewOpen && p.proposal != nil {
		m.pluginInstallPreview(c.Part("review"), p.proposal)
	}
	if p.guideOpen {
		m.pluginDeveloperGuide(c.Part("guide"))
	}
}

func (m *editorApp) pluginFeedback(c ui.C, message string, problem, blocked bool, dismiss func()) {
	icon, tint := infoIcon, m.theme.Ring
	if problem {
		icon, tint = diskWarningIcon, m.theme.Danger
	}
	ui.Row(c).FillWidth().MinHeight(34).PadX(9).PadY(3).Gap(8).Items(ui.Center).Radius(8).
		Background(tint.WithAlpha(.10)).Children(func() {
		ui.Icon(c.Part("icon"), icon).Size(16, 16).Shrink(0).Color(tint)
		ui.Wrap(c.Part("message"), message).Grow(1).MinWidth(0).FontSize(13)
		label := uiText("关闭提示")
		if ui.Button(c.Part("dismiss"), label).Icon(closeIcon).IconOnly().Ghost().Size(26, 26).Shrink(0).Tooltip(label).Disabled(blocked).Clicked() {
			c.After(dismiss)
		}
	})
}

func (m *editorApp) pluginCenterToolbar(c ui.C, busy, blocked bool) {
	p := &m.plugins
	ui.Row(c).FillWidth().Height(34).Gap(6).Items(ui.Center).Children(func() {
		for index, name := range []string{"已安装", "市场", "开发者", "扩展来源"} {
			page := pluginCenterPage(index)
			button := ui.Button(c.KeyInt(index), uiText(name)).Ghost().Height(34).PadX(14).Disabled(blocked)
			if p.page == page {
				button.Secondary()
			}
			if button.Clicked() && p.page != page {
				c.After(func() { m.showPluginCenterPage(page) })
			}
		}
		ui.Slot(c).Grow(1)
		switch p.page {
		case pluginInstalled:
			if slices.ContainsFunc(p.records, func(item pluginRecord) bool { return item.Active.Market }) {
				if ui.Button(c.Part("updates"), uiText("检查插件更新")).Icon(refreshIcon).Ghost().Height(34).Disabled(blocked || p.catalogJob != nil).Clicked() {
					c.After(func() { p.updatesChecked = true; m.startPluginCatalog() })
				}
			}
		case pluginMarket:
			if ui.Button(c.Part("refresh"), uiText("刷新市场")).Icon(refreshIcon).Ghost().Height(34).Disabled(blocked || p.catalogJob != nil).Clicked() {
				c.After(m.startPluginCatalog)
			}
		case pluginDeveloper:
			if ui.Button(c.Part("guide"), uiText("开发指南")).Icon(infoIcon).Ghost().Height(34).Disabled(busy).Clicked() {
				c.After(func() { p.guideOpen, p.guideNotice = true, "" })
			}
			if settingsAction(c.Part("directory"), uiText("加载插件目录…")).Disabled(busy).Clicked() {
				c.After(m.choosePluginDirectory)
			}
			m.pluginDeveloperMenu(c.Part("more"), busy)
		}
	})
}

func (m *editorApp) pluginCenterContent(c ui.C, compact, busy, blocked bool) {
	p := &m.plugins
	state := &p.pages[p.page]
	terms := strings.Fields(strings.ToLower(state.search.Text()))
	entries := p.entries(m.drawingPluginEnabled())
	entries = slices.DeleteFunc(entries, func(entry pluginCenterEntry) bool {
		if !entry.matches(terms) {
			return true
		}
		if p.page == pluginInstalled {
			switch p.installedFilter {
			case "updates":
				return p.pluginUpdate(entry.record) == nil
			case "disabled":
				return entry.record.Enabled
			}
		}
		return false
	})
	total := len(entries)
	if p.page == pluginMarket {
		query := strings.Join(terms, " ")
		if state.query != query {
			state.page, state.query, state.reveal = 0, query, true
		}
		state.page = min(state.page, max(0, (total-1)/pluginPageSize))
		start := state.page * pluginPageSize
		entries = entries[start:min(start+pluginPageSize, total)]
	}
	selected := slices.IndexFunc(entries, func(entry pluginCenterEntry) bool { return entry.manifest.ID == state.selected })
	if selected < 0 && len(entries) > 0 {
		selected = 0
	}
	detailKey := "empty"
	if selected >= 0 {
		detailKey = entries[selected].manifest.ID
	}
	layout := ui.Row
	if compact {
		layout = ui.Column
	}
	layout(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Gap(10).Children(func() {
		list := ui.Column(c.Part("list")).MinWidth(0).MinHeight(0).Pad(8).Gap(8).Radius(10).Background(m.theme.Card)
		if compact {
			list.FillWidth().Height(186)
		} else {
			list.Width(min(320, max(230, c.Bounds().Width*.30))).FillHeight().Shrink(0)
		}
		list.Children(func() {
			m.pluginSearchField(c.Part("search"), state, entries, selected, blocked)
			if p.page == pluginInstalled {
				m.pluginInstalledFilter(c.Part("filter"), blocked)
			}
			rows := ui.Scroll(c.Part("entries").KeyInt(state.page)).FillWidth().Grow(1).Basis(0).MinHeight(0).Scrollbars()
			if state.reveal && selected >= 0 {
				scroll := rows.ScrollState()
				top := float32(selected * (pluginRowHeight + pluginRowGap))
				if top < scroll.Offset {
					scroll.ScrollTo(top)
				} else if bottom := top + pluginRowHeight; bottom > scroll.Offset+scroll.Viewport {
					scroll.ScrollTo(bottom - scroll.Viewport)
				}
				state.reveal = false
			}
			rows.Children(func() {
				ui.Column(c.Part("entry-list")).FillWidth().Gap(pluginRowGap).Children(func() {
					for i, entry := range entries {
						m.pluginCenterRow(c.Part("entry").Key(entry.manifest.ID), entry, i == selected, blocked)
					}
				})
			})
			if p.page == pluginMarket && total > pluginPageSize {
				pluginPager(c.Part("pagination"), state.page, total, blocked, func(page int) {
					state.page, state.selected, state.reveal = page, "", true
					p.remove, p.moreOpen = "", false
				})
			}
		})
		detail := ui.Scroll(c.Part("detail").Key(detailKey)).Grow(1).Basis(0).MinHeight(0).MinWidth(0).Scrollbars()
		if compact {
			detail.FillWidth()
		} else {
			detail.FillHeight()
		}
		detail.Children(func() {
			ui.Column(c.Part("detail-content")).FillWidth().Pad(8).Gap(12).Children(func() {
				if p.page == pluginMarket || p.page == pluginInstalled && p.updatesChecked {
					m.pluginCatalogStatus(c.Part("catalog"), blocked)
				}
				if selected < 0 {
					m.pluginCenterEmpty(c.Part("empty"), len(terms) > 0, blocked)
					return
				}
				entry := entries[selected]
				m.pluginCenterDetail(c.Part("selected").Key(entry.manifest.ID), entry, busy)
			})
		})
	})
}

func (m *editorApp) pluginInstalledFilter(c ui.C, blocked bool) {
	p := &m.plugins
	ui.Row(c).FillWidth().Height(28).Gap(4).Items(ui.Center).Children(func() {
		for _, filter := range []struct{ key, label string }{{"", "全部"}, {"updates", "可更新"}, {"disabled", "已禁用"}} {
			button := ui.Button(c.Key(filter.key), uiText(filter.label)).Ghost().Height(27).PadX(7).FontSize(12).Disabled(blocked)
			if p.installedFilter == filter.key {
				button.Secondary()
			}
			if button.Clicked() && p.installedFilter != filter.key {
				c.After(func() {
					p.installedFilter, p.remove, p.moreOpen = filter.key, "", false
					p.pages[pluginInstalled].reveal = true
				})
			}
		}
	})
}

func (m *editorApp) pluginSearchField(c ui.C, state *pluginCenterList, entries []pluginCenterEntry, selected int, blocked bool) {
	ui.Row(c).FillWidth().Height(36).PadX(8).Gap(6).Items(ui.Center).Radius(8).Background(m.theme.Background).Children(func() {
		ui.Icon(c.Part("icon"), searchIcon).Size(15, 15).Color(m.theme.MutedForeground)
		input := ui.TextFieldBase(c.Part("input"), &state.search, uiText("搜索插件"), uiText("名称、ID 或功能")).
			Grow(1).MinWidth(0).Height(32).Disabled(blocked).OnKey(func(event gfx.KeyEvent) gfx.EventResult {
			if blocked || event.Release || event.Modifiers != 0 || selected < 0 || state.search.GetEditor().CompositionActive() {
				return gfx.EventResult{}
			}
			switch event.Key {
			case gfx.KeyUp:
				selected = max(0, selected-1)
			case gfx.KeyDown:
				selected = min(len(entries)-1, selected+1)
			default:
				return gfx.EventResult{}
			}
			state.selected, state.reveal = entries[selected].manifest.ID, true
			m.plugins.remove, m.plugins.moreOpen = "", false
			return gfx.EventResult{Handled: true, Repaint: true}
		})
		if state.focus && !blocked {
			input.AutoFocus()
			state.focus = false
		}
		if state.search.Text() != "" && ui.Button(c.Part("clear"), uiText("清空插件搜索")).Icon(closeIcon).IconOnly().Ghost().Size(25, 25).Disabled(blocked).Clicked() {
			c.After(func() { state.search.SetText(""); state.focus, state.reveal = true, true })
		}
	})
}

func (m *editorApp) pluginCenterRow(c ui.C, entry pluginCenterEntry, selected, blocked bool) {
	p := &m.plugins
	name := entry.manifest.Name
	row := ui.Row(c).FillWidth().Height(pluginRowHeight).PadX(8).Gap(8).Items(ui.Center).Radius(8)
	if selected {
		row.Background(m.theme.Secondary)
	}
	row.HitWith(ui.ID(c), name, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected, Disabled: blocked}).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover))
	row.Children(func() {
		whiteboard := entry.manifest.ID == builtinDrawingID
		icon, tint := pluginCenterIcon, m.theme.Ring
		if entry.record != nil && entry.record.Active.Directory != "" && entry.release == nil {
			icon = codeIcon
		}
		if entry.record != nil && !entry.record.Enabled {
			tint = m.theme.MutedForeground
		}
		ui.Row(c.Part("icon-tile")).Size(31, 31).Shrink(0).Radius(8).Background(tint.WithAlpha(.14)).Center().Children(func() {
			if whiteboard {
				ui.Image(c.Part("icon"), excalidrawLogo()).Size(21, 21)
				return
			}
			ui.Icon(c.Part("icon"), icon).Size(16, 16).Color(tint)
		})
		ui.Column(c.Part("text")).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c.Part("name"), name).Bold().FillWidth().Ellipsis().FontSize(13)
			meta := entry.sourceLabel()
			if whiteboard {
				meta += " · " + uiText("离线白板")
			} else if entry.release != nil {
				meta = entry.developer() + " · " + uiText("暂无评分")
			} else if entry.manifest.Version != "" {
				meta += " · " + entry.manifest.Version
			}
			ui.Text(c.Part("meta"), meta).FontSize(12).Muted().FillWidth().Ellipsis()
		})
		if p.pluginUpdate(entry.record) != nil {
			ui.Text(c.Part("update"), uiText("可更新")).FontSize(11).Color(m.theme.Ring).Shrink(0)
		} else if entry.record != nil && !entry.record.Enabled {
			ui.Text(c.Part("disabled"), uiText("已禁用")).FontSize(11).Muted().Shrink(0)
		} else if selected {
			ui.Icon(c.Part("indicator"), chevronRightIcon).Size(14, 14).Color(m.theme.MutedForeground)
		}
	})
	if !blocked && row.Clicked() {
		c.After(func() {
			p.pages[p.page].selected = entry.manifest.ID
			p.remove, p.moreOpen = "", false
		})
	}
}

func (m *editorApp) pluginCatalogStatus(c ui.C, blocked bool) {
	p := &m.plugins
	if p.catalogJob != nil {
		label := "正在加载市场…"
		if p.page == pluginInstalled {
			label = "正在检查插件更新…"
		}
		ui.Text(c, uiText(label)).FontSize(13).Muted()
	} else if p.catalogIssue != nil {
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			label := "暂时无法连接插件市场"
			switch {
			case errors.Is(p.catalogIssue, plugins.ErrCatalogNotPublished):
				label = "市场目录尚未发布"
			case errors.Is(p.catalogIssue, plugins.ErrCatalogInvalid):
				label = "市场目录未通过校验"
			case p.page == pluginInstalled:
				label = "暂时无法检查插件更新"
			}
			ui.Wrap(c.Part("status"), uiText(label)).Grow(1).MinWidth(0).FontSize(13).Muted()
			if ui.Button(c.Part("retry"), uiText("重试")).Ghost().Height(30).Disabled(blocked).Clicked() {
				c.After(m.startPluginCatalog)
			}
		})
		if len(p.catalog) > 0 {
			ui.Wrap(c.Part("previous-catalog"), uiText("正在显示上次成功加载的市场目录。")).FillWidth().FontSize(12).Muted()
		} else if p.page == pluginMarket {
			ui.Wrap(c.Part("offline"), uiText("可以使用右上角的「从文件安装」离线安装插件，也可以到「开发者」查看开发指南。")).FillWidth().FontSize(12).Muted()
		}
	} else if p.page == pluginInstalled && p.installedFilter != "updates" {
		updates := 0
		for i := range p.records {
			if p.pluginUpdate(&p.records[i]) != nil {
				updates++
			}
		}
		if updates == 0 {
			ui.Text(c, uiText("没有可用的插件更新")).FontSize(13).Muted()
		} else if ui.Button(c, fmt.Sprintf(uiText("查看 %d 个插件更新"), updates)).Ghost().Height(28).Disabled(blocked).Clicked() {
			c.After(func() { p.installedFilter = "updates" })
		}
	}
}

func (m *editorApp) pluginCenterEmpty(c ui.C, searching, blocked bool) {
	p := &m.plugins
	switch {
	case searching:
		ui.Text(c.Part("title"), uiText("没有匹配的插件")).Bold()
		if ui.Button(c.Part("reset"), uiText("清空搜索")).Ghost().Height(32).Disabled(blocked).Clicked() {
			c.After(func() {
				state := &p.pages[p.page]
				state.search.SetText("")
				state.focus, state.reveal = true, true
			})
		}
	case p.page == pluginInstalled && p.installedFilter == "updates":
		if p.catalogJob == nil && p.catalogIssue == nil {
			ui.Text(c.Part("title"), uiText("没有可用的插件更新")).Bold()
		}
	case p.page == pluginInstalled && p.installedFilter == "disabled":
		ui.Text(c.Part("title"), uiText("没有已禁用的插件")).Bold()
	case p.page == pluginDeveloper:
		ui.Text(c.Part("title"), uiText("还没有本地开发插件")).Bold()
		ui.Wrap(c.Part("hint"), uiText("先查看「开发指南」并复制示例，再用「加载插件目录」选择含 manifest.json 的目录。")).FillWidth().Muted()
	case p.catalogJob == nil && p.catalogIssue == nil:
		ui.Text(c.Part("title"), uiText("暂无社区插件")).Bold()
	}
}

func (m *editorApp) pluginCenterDetail(c ui.C, entry pluginCenterEntry, busy bool) {
	p := &m.plugins
	manifest := entry.manifest
	ui.Column(c.Part("header")).FillWidth().Pad(14).Gap(9).Radius(10).Background(m.theme.Card).Children(func() {
		ui.Row(c.Part("title")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			if manifest.ID == builtinDrawingID {
				ui.Image(c.Part("logo"), excalidrawLogo()).Size(22, 22).Shrink(0)
			}
			ui.Wrap(c.Part("name"), manifest.Name).Grow(1).MinWidth(0).FontSize(22).Bold()
		})
		meta := entry.sourceLabel()
		if manifest.Version != "" {
			meta += " · " + manifest.Version
		}
		if entry.record != nil {
			label := "已启用"
			if !entry.record.Enabled {
				label = "已禁用"
			}
			meta += " · " + uiText(label)
		}
		ui.Text(c.Part("metadata"), meta).Muted().FillWidth().Ellipsis()
		ui.Wrap(c.Part("developer"), fmt.Sprintf(uiText("开发者 %s"), entry.developer())).FillWidth().Muted()
		if entry.release != nil {
			ui.Text(c.Part("rating"), uiText("暂无评分")).Muted()
		}
		switch {
		case entry.record != nil && p.remove == manifest.ID:
			m.pluginRemovePreview(c.Part("remove"), manifest, busy)
		case manifest.ID == builtinDrawingID:
			m.pluginDrawingActions(c.Part("actions"), entry.record.Enabled, busy)
		case manifest.ID == builtinCtoolID:
			if settingsAction(c.Part("open"), uiText("打开 Ctool")).Disabled(busy).Clicked() {
				c.After(m.openCtool)
			}
		case entry.release != nil:
			m.pluginMarketActions(c.Part("actions"), entry, busy)
		default:
			m.pluginInstalledActions(c.Part("actions"), entry, busy)
		}
	})
	if entry.record != nil && p.remove == manifest.ID {
		return
	}
	if entry.release == nil && entry.record != nil && p.configuring == manifest.ID {
		ui.Column(c.Part("configuration")).FillWidth().Pad(12).Gap(8).Radius(10).Background(m.theme.Card).Children(func() {
			ui.Text(c.Part("settings-title"), uiText("插件设置")).Bold()
			m.pluginSettingFields(c.Part("settings"), *entry.record)
		})
	}
	if manifest.ID != builtinDrawingID && entry.release == nil && entry.record != nil {
		m.pluginRunActions(c.Part("run"), entry.record.Active, entry.record.Enabled, busy)
		m.pluginAppearanceActions(c.Part("appearance"), *entry.record, busy)
	}
	if manifest.Description != "" {
		ui.Wrap(c.Part("description"), manifest.Description).FillWidth()
	}
	if manifest.ID == builtinDrawingID {
		m.pluginRecentBoards(c.Part("recent-boards"), entry.record.Enabled, busy)
		return
	}
	ui.Text(c.Part("id"), manifest.ID).FillWidth().Ellipsis().FontSize(12).Muted()
	if entry.release != nil && entry.release.Notes != "" {
		ui.Text(c.Part("notes-title"), uiText("更新说明")).Bold()
		ui.Wrap(c.Part("notes"), entry.release.Notes).FillWidth()
	}
	if manifest.API == plugins.API {
		ui.Text(c.Part("permissions-label"), uiText("权限")).Bold()
		ui.Wrap(c.Part("permissions"), pluginPermissions(manifest)).FillWidth().Muted()
		if entry.release != nil {
			m.pluginCommandList(c.Part("commands"), manifest)
		}
	}
	if entry.release == nil && entry.record != nil {
		if directory := entry.record.Active.Directory; directory != "" {
			ui.Wrap(c.Part("path"), directory).FillWidth().FontSize(12).Muted()
			if p.page == pluginDeveloper && p.log != "" {
				ui.Wrap(c.Part("last-run"), p.log).FillWidth().FontSize(12).Muted()
			}
		}
	}
}

func (m *editorApp) pluginCommandList(c ui.C, manifest plugins.Manifest) {
	titles := make([]string, 0, len(manifest.Commands))
	for _, command := range manifest.Commands {
		titles = append(titles, command.Title)
	}
	if len(titles) > 0 {
		ui.Text(c.Part("label"), uiText("命令面板与选区右键")).Bold()
		ui.Wrap(c.Part("titles"), strings.Join(titles, " · ")).FillWidth().Muted()
	}
}

func (m *editorApp) pluginDrawingActions(c ui.C, enabled, busy bool) {
	if !enabled {
		if settingsAction(c.Part("enable"), uiText("启用白板")).Disabled(busy).Clicked() {
			c.After(func() { m.changeDrawingPluginState(true) })
		}
		return
	}
	board := m.pluginBoard
	ui.Row(c).FillWidth().Gap(8).Children(func() {
		label, path := "打开白板", ""
		if board != nil {
			label, path = "继续当前白板", board.path
		}
		if settingsAction(c.Part("open"), uiText(label)).Disabled(busy).Clicked() {
			c.After(func() { m.openPluginBoard(path) })
		}
		if settingsAction(c.Part("open-file"), uiText("打开白板文件…")).Disabled(busy).Clicked() {
			c.After(m.openPluginBoardFile)
		}
		if settingsAction(c.Part("disable"), uiText("禁用白板")).Disabled(busy).Clicked() {
			c.After(func() { m.changeDrawingPluginState(false) })
		}
	})
	if board != nil && !editorPathsEqual(board.path, m.defaultPluginBoardPath()) &&
		settingsAction(c.Part("default"), uiText("打开默认白板")).Disabled(busy).Clicked() {
		c.After(func() { m.openPluginBoard("") })
	}
}

func (m *editorApp) changeDrawingPluginState(enabled bool) {
	update := func() {
		p := &m.plugins
		p.problem, p.notice = "", ""
		if err := m.setDrawingPluginEnabled(enabled); err != nil {
			p.problem = err.Error()
		} else if enabled {
			p.notice = uiText("已启用 Excalidraw")
		} else {
			m.closePluginBoard()
			p.notice = uiText("已禁用 Excalidraw")
		}
	}
	if enabled {
		update()
	} else {
		m.flushPluginBoard(update)
	}
}

func (m *editorApp) pluginRecentBoards(c ui.C, enabled, busy bool) {
	if !enabled || m.store == nil {
		return
	}
	count := 0
	for _, item := range m.store.history {
		path := item.Path
		if item.Directory || !strings.EqualFold(filepath.Ext(path), ".excalidraw") ||
			editorPathsEqual(path, m.defaultPluginBoardPath()) {
			continue
		}
		if count == 0 {
			ui.Text(c.Part("heading"), uiText("最近打开的白板")).Bold()
		}
		count++
		part := c.Key(path)
		row := ui.Row(part).FillWidth().Height(48).PadX(10).Gap(9).Items(ui.Center).Radius(8).
			Background(m.theme.Card).Hover(ui.Look{}.Background(m.theme.Hover)).
			HitWith(ui.ID(part), filepath.Base(path), gfx.HitOptions{Role: gfx.RoleButton, Disabled: busy}).Tooltip(path)
		row.Children(func() {
			ui.Image(part.Part("icon"), excalidrawLogo()).Size(18, 18).Shrink(0)
			ui.Column(part.Part("name")).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(part.Part("title"), filepath.Base(path)).FillWidth().Ellipsis()
				ui.Text(part.Part("directory"), filepath.Dir(path)).FillWidth().Ellipsis().FontSize(11).Muted()
			})
			if board := m.pluginBoard; board != nil && editorPathsEqual(board.path, path) {
				ui.Text(part.Part("open"), uiText("当前白板")).FontSize(12).Color(m.theme.Ring)
			}
			ui.Icon(part.Part("arrow"), chevronRightIcon).Size(14, 14).Color(m.theme.MutedForeground)
		})
		if !busy && row.Clicked() {
			c.After(func() {
				info, err := os.Stat(path)
				if err != nil || info.IsDir() {
					m.plugins.problem = fmt.Sprintf(uiText("无法打开白板文件 %s"), filepath.Base(path))
					return
				}
				m.openPluginBoard(path)
			})
		}
		if count == 4 {
			break
		}
	}
}

func (m *editorApp) pluginMarketActions(c ui.C, entry pluginCenterEntry, busy bool) {
	if entry.manifest.API != plugins.API {
		ui.Wrap(c, uiText("此插件与当前 EditorX 版本不兼容")).FillWidth().Muted()
		return
	}
	installed := entry.record
	if installed != nil && installed.Active.Market && plugins.CompareVersions(installed.Active.Manifest.Version, entry.manifest.Version) >= 0 {
		if settingsAction(c, uiText("管理插件")).Disabled(busy).Clicked() {
			c.After(func() {
				m.plugins.pages[pluginInstalled].selected = entry.manifest.ID
				m.plugins.pages[pluginInstalled].search.SetText("")
				m.plugins.installedFilter = ""
				m.showPluginCenterPage(pluginInstalled)
			})
		}
		return
	}
	label := uiText("安装")
	if installed != nil {
		if installed.Active.Market {
			label = fmt.Sprintf(uiText("更新到 %s"), entry.manifest.Version)
		} else {
			label = uiText("从市场安装")
		}
	}
	if settingsAction(c, label).Disabled(busy).Clicked() {
		c.After(func() { m.startPluginDownload(*entry.release) })
	}
}

func (m *editorApp) pluginInstalledActions(c ui.C, entry pluginCenterEntry, busy bool) {
	p := &m.plugins
	item, id := entry.record, entry.manifest.ID
	edition := item.Active
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		if update := p.pluginUpdate(item); update != nil && settingsAction(c.Part("update"), fmt.Sprintf(uiText("更新到 %s"), update.Manifest.Version)).Disabled(busy).Clicked() {
			c.After(func() { m.startPluginDownload(*update) })
		}
		label, notice := "启用", "已启用 %s"
		if item.Enabled {
			label, notice = "禁用", "已禁用 %s"
		}
		toggle := ui.Button(c.Part("toggle"), uiText(label)).Ghost().Height(34).Disabled(busy)
		if !item.Enabled {
			toggle.Secondary()
		}
		if toggle.Clicked() {
			c.After(func() {
				m.mutateInstalledPlugin(id, func(r *pluginRecord) error { r.Enabled = !item.Enabled; return nil })
				if p.problem == "" {
					p.notice = fmt.Sprintf(uiText(notice), entry.manifest.Name)
				}
			})
		}
		if edition.Directory != "" && settingsAction(c.Part("reload"), uiText("重新加载")).Disabled(busy).Clicked() {
			c.After(func() { m.loadLocalPlugin(edition.Directory, true) })
		}
		if len(edition.Manifest.Settings) > 0 && ui.Button(c.Part("settings"), uiText("插件设置")).Ghost().Height(34).Disabled(busy).Clicked() {
			c.After(func() {
				if p.configuring == id {
					p.configuring, p.fields = "", nil
				} else {
					m.editPluginSettings(*item)
				}
			})
		}
		more := ui.Button(c.Part("more"), uiText("更多插件操作")).Icon(projectActionsIcon).IconOnly().Ghost().Size(34, 34).Tooltip(uiText("更多插件操作")).Disabled(busy)
		if more.Clicked() {
			p.moreOpen = !p.moreOpen
		}
		ui.Menu(c.Part("more-menu"), more, &p.moreOpen, func(menu *ui.MenuItems) {
			if edition.Directory != "" && menu.Item(uiText("打开开发目录")).Clicked() {
				c.After(func() {
					if err := app.OpenPath(edition.Directory); err != nil {
						p.problem = err.Error()
					}
				})
			}
			if previous := item.Previous; previous != nil {
				label := fmt.Sprintf(uiText("回退到 %s"), previous.Manifest.Version)
				if previous.Directory != "" && previous.Manifest.Version == edition.Manifest.Version {
					label = uiText("还原上次加载")
				}
				if menu.Item(label).Clicked() {
					c.After(func() { m.restorePluginVersion(id, edition, *previous) })
				}
			}
			if menu.Item(uiText("卸载…")).Clicked() {
				c.After(func() { p.remove = id })
			}
		})
	})
}

func (m *editorApp) pluginInstallPreview(c ui.C, edition *pluginEdition) {
	p := &m.plugins
	manifest := edition.Manifest
	action, confirm := "安装插件", "授权并安装"
	meta := edition.label() + " · " + manifest.ID + " · " + manifest.Version
	addsWrite := false
	if item := p.installedPlugin(manifest.ID); item != nil {
		action, confirm = "更新插件", "授权并更新"
		if edition.Directory != "" && edition.Directory == item.Active.Directory {
			action, confirm = "重新加载插件", "授权并重新加载"
		}
		meta = item.Active.label() + " · " + item.Active.Manifest.Version + "  →  " + edition.label() + " · " + manifest.Version
		addsWrite = slices.Contains(manifest.Permissions, "selection.write") && !slices.Contains(item.Active.Manifest.Permissions, "selection.write")
	}
	ui.ModalWith(c, &p.reviewOpen, uiText(action), ui.ModalSpec{Width: min(560, c.Bounds().Width-32)}, func() {
		ui.Scroll(c.Part("preview")).FillWidth().Height(min(275, max(140, c.Bounds().Height-190))).Scrollbars().Children(func() {
			ui.Column(c.Part("content")).FillWidth().Gap(9).Children(func() {
				ui.Wrap(c.Part("name"), manifest.Name).FontSize(20).Bold().FillWidth()
				ui.Wrap(c.Part("identity"), meta).FillWidth().Muted()
				if edition.Directory != "" {
					ui.Wrap(c.Part("directory"), edition.Directory).FillWidth().FontSize(12).Muted()
				}
				ui.Text(c.Part("permission-title"), uiText("此插件申请以下权限")).Bold()
				ui.Wrap(c.Part("permissions"), pluginPermissions(manifest)).FillWidth()
				if edition.Runtime {
					ui.Wrap(c.Part("runtime"), uiText("首次运行选区命令时下载扩展运行环境。仅支持部分 VS Code 扩展 API。")).FillWidth().Muted()
				} else if edition.Source == "Open VSX" {
					ui.Wrap(c.Part("resources"), openVSXCompatibilityMessage(openVSXCompatibility{edition: edition})).FillWidth().Muted()
				}
				if addsWrite {
					ui.Wrap(c.Part("new-permission"), uiText("新增权限：经确认替换当前选区")).FillWidth().Color(m.theme.Ring)
				}
				if manifest.Description != "" {
					ui.Wrap(c.Part("description"), manifest.Description).FillWidth().Muted()
				}
				m.pluginCommandList(c.Part("commands"), manifest)
				if p.problem != "" {
					ui.Wrap(c.Part("problem"), p.problem).FillWidth().Color(m.theme.Danger)
				}
			})
		})
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Height(34).Clicked() {
			p.reviewOpen = false
		}
		if settingsAction(c.Part("allow"), uiText(confirm)).Clicked() {
			c.After(m.confirmPluginInstall)
		}
	})
	if !p.reviewOpen && p.proposal == edition {
		p.proposal, p.problem = nil, ""
	}
}

func (m *editorApp) pluginRemovePreview(c ui.C, manifest plugins.Manifest, busy bool) {
	p := &m.plugins
	ui.Wrap(c.Part("label"), fmt.Sprintf(uiText("卸载 %s？"), manifest.Name)).FillWidth().Bold()
	ui.Row(c.Part("actions")).Gap(8).Children(func() {
		if settingsAction(c.Part("confirm"), uiText("确认卸载")).Disabled(busy).Clicked() {
			c.After(func() {
				p.remove = ""
				m.mutateInstalledPlugin(manifest.ID, func(item *pluginRecord) error { *item = pluginRecord{}; return nil })
				if p.problem == "" {
					p.notice = fmt.Sprintf(uiText("已卸载 %s"), manifest.Name)
					if p.configuring == manifest.ID {
						p.configuring, p.fields = "", nil
					}
				}
			})
		}
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Height(34).Disabled(busy).Clicked() {
			c.After(func() { p.remove = "" })
		}
	})
}

func (m *editorApp) pluginDeveloperMenu(c ui.C, busy bool) {
	p := &m.plugins
	more := ui.Button(c.Part("button"), uiText("更多")).Icon(projectActionsIcon).Ghost().Height(34).Disabled(busy)
	if more.Clicked() {
		p.developerMenuOpen = !p.developerMenuOpen
	}
	ui.Menu(c.Part("menu"), more, &p.developerMenuOpen, func(menu *ui.MenuItems) {
		if menu.Item(uiText("打包插件…")).Clicked() {
			c.After(m.packLocalPlugin)
		}
		if menu.Item(uiText("在 GitHub 提交插件")).Icon(externalLinkIcon).Clicked() {
			c.After(func() {
				if err := app.OpenURL(pluginIssueForm); err != nil {
					p.problem = err.Error()
				}
			})
		}
	})
}

func (m *editorApp) choosePluginDirectory() {
	path, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: uiText("选择包含 manifest.json 的插件目录")})
	if m.handlePluginPickerResult(err, path == "", "已取消加载插件目录", "无法打开文件夹选择窗口：%w") {
		return
	}
	m.loadLocalPlugin(path, true)
}

func (m *editorApp) choosePluginPackage() {
	paths, err := app.OpenFiles(app.OpenFileOptions{Title: uiText("安装本地插件"), Filters: []app.FileFilter{{Name: "EditorX", Pattern: "*.editorx-plugin;*.zip"}}})
	if m.handlePluginPickerResult(err, len(paths) == 0, "已取消安装插件", "无法打开文件选择窗口：%w") {
		return
	}
	m.loadLocalPlugin(paths[0], false)
}
