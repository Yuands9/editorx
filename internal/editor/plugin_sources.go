package editor

import (
	"context"
	"strings"

	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type externalPluginMarket struct {
	openVSX  bool
	searched bool
	results  []plugins.VSXEntry
	search   *ui.EffectState[[]plugins.VSXEntry, int]
}

func (m *editorApp) searchExternalPlugins(query string) {
	state := &m.plugins.external
	if state.search != nil {
		return
	}
	m.plugins.problem, m.plugins.notice = "", ""
	state.searched = true
	state.search = ui.NewEffect[[]plugins.VSXEntry, int](func(ctx context.Context) ([]plugins.VSXEntry, error) {
		return plugins.SearchOpenVSX(ctx, query)
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) updateExternalPluginSearch(c ui.C) {
	p := &m.plugins
	state := &p.external
	if state.search == nil {
		return
	}
	ui.Effect(c, state.search, 0)
	if results, err, done := state.search.Take(); done {
		state.search = nil
		state.results = results
		if err != nil {
			p.problem = err.Error()
		}
	}
}

func (m *editorApp) downloadExternalPlugin(source string, load func(context.Context) (plugins.Package, *plugins.VSXResources, bool, error)) {
	p := &m.plugins
	if p.load != nil || p.proposal != nil {
		return
	}
	p.problem, p.notice = "", ""
	p.load = ui.NewEffect[pluginLoadResult, int](func(ctx context.Context) (pluginLoadResult, error) {
		pkg, resources, runtime, err := load(ctx)
		if err != nil {
			return pluginLoadResult{}, err
		}
		edition := &pluginEdition{Manifest: pkg.Manifest, Source: source, Resources: resources, Runtime: runtime}
		if len(pkg.Manifest.Commands) != 0 {
			edition.Package, err = pkg.Archive()
		}
		return pluginLoadResult{Proposal: edition}, err
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) externalPluginContent(c ui.C, busy, blocked bool) {
	p := &m.plugins
	state := &p.external
	list := &p.pages[pluginExternal]
	ui.Column(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Gap(8).Children(func() {
		ui.Row(c.Part("sources")).FillWidth().Height(32).Gap(6).Items(ui.Center).Children(func() {
			for index, source := range []string{"Boop", "Open VSX"} {
				openVSX := index == 1
				button := ui.Button(c.Key(source), source).Ghost().Height(31).Disabled(busy)
				if openVSX == state.openVSX {
					button.Secondary()
				}
				if button.Clicked() {
					c.After(func() { state.openVSX = openVSX; p.problem = "" })
				}
			}
		})
		if state.openVSX {
			ui.Wrap(c.Part("help"), uiText("支持主题、文件图标、代码片段及部分选区命令。兼容性在下载后检查。")).FillWidth().FontSize(12).Muted()
			search := func() { m.searchExternalPlugins(strings.TrimSpace(list.search.Text())) }
			ui.Row(c.Part("search")).FillWidth().Height(34).Gap(8).Items(ui.Center).Children(func() {
				field := ui.TextFieldBase(c.Part("query"), &list.search, uiText("搜索插件"), uiText("名称、ID 或功能")).Grow(1).MinWidth(0).Height(32).Disabled(blocked).OnKey(func(event gfx.KeyEvent) gfx.EventResult {
					if !busy && !event.Release && event.Modifiers == 0 && event.Key == gfx.KeyEnter && !list.search.GetEditor().CompositionActive() {
						search()
						return gfx.EventResult{Handled: true, Repaint: true}
					}
					return gfx.EventResult{}
				})
				if list.focus {
					field.AutoFocus()
					list.focus = false
				}
				if ui.Button(c.Part("submit"), uiText("搜索插件")).Secondary().Height(32).Disabled(busy || state.search != nil).Clicked() {
					c.After(search)
				}
			})
			if state.search != nil {
				ui.Text(c.Part("searching"), uiText("正在搜索 Open VSX…")).Muted()
				return
			}
			if state.searched && len(state.results) == 0 && p.problem == "" {
				ui.Text(c.Part("empty"), uiText("未找到匹配的插件")).Muted()
			}
		}
		ui.Scroll(c.Part("entries")).FillWidth().Grow(1).Basis(0).MinHeight(0).Scrollbars().Children(func() {
			ui.Column(c.Part("rows")).FillWidth().Gap(5).Children(func() {
				if !state.openVSX {
					for _, script := range plugins.BoopScripts {
						m.externalPluginRow(c.Key(script.ID), script.Name, script.Author+" · MIT", "boop."+script.ID, "1.0.0", busy, func() {
							m.downloadExternalPlugin("Boop", func(ctx context.Context) (plugins.Package, *plugins.VSXResources, bool, error) {
								pkg, err := script.Download(ctx)
								return pkg, nil, false, err
							})
						})
					}
					return
				}
				for _, entry := range state.results {
					name := entry.DisplayName
					if name == "" {
						name = entry.Name
					}
					meta := entry.ID() + " · " + entry.Version
					if entry.Description != "" {
						meta += " · " + entry.Description
					}
					m.externalPluginRow(c.Key(entry.ID()), name, meta, entry.ID(), entry.Version, busy, func() {
						m.downloadExternalPlugin("Open VSX", func(ctx context.Context) (plugins.Package, *plugins.VSXResources, bool, error) {
							data, err := plugins.DownloadOpenVSX(ctx, entry)
							if err != nil {
								return plugins.Package{}, nil, false, err
							}
							pkg, resources, runtime, err := plugins.ReadVSIX(data, entry, cleanWorkspaceJSON)
							return pkg, &resources, runtime, err
						})
					})
				}
			})
		})
	})
}

func (m *editorApp) externalPluginRow(c ui.C, title, meta, id, version string, busy bool, install func()) {
	item := m.plugins.installedPlugin(id)
	installed := item != nil && plugins.CompareVersions(item.Active.Manifest.Version, version) >= 0
	label := "安装"
	if installed {
		label = "已安装"
	} else if item != nil {
		label = "更新"
	}
	ui.Row(c).FillWidth().Height(52).PadX(10).Gap(8).Items(ui.Center).Radius(8).Background(m.theme.Card).Children(func() {
		ui.Column(c.Part("details")).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c.Part("name"), title).FillWidth().Ellipsis().Bold()
			ui.Text(c.Part("meta"), meta).FillWidth().Ellipsis().Muted().FontSize(12)
		})
		if ui.Button(c.Part("install"), uiText(label)).Secondary().Height(30).Disabled(busy || installed).Clicked() {
			c.After(install)
		}
	})
}
