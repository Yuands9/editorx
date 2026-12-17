package editor

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const pluginPageSize = 12

type externalPluginMarket struct {
	boop         bool
	requested    bool
	query        string
	page         int
	result       plugins.VSXPage
	searchFailed bool
	search       *ui.EffectState[plugins.VSXPage, int]
	icons        map[string]gfx.Bitmap
	iconJob      *ui.EffectState[map[string]gfx.Bitmap, int]
	detail       *externalPluginDetails
}

type externalPluginDetails struct {
	entry  plugins.VSXEntry
	script *plugins.BoopScript
	info   plugins.VSXDetails
	job    *ui.EffectState[plugins.VSXDetails, int]
	failed bool
}

func (m *editorApp) searchExternalPlugins(query string, page int) {
	state := &m.plugins.external
	if state.search != nil {
		return
	}
	state.requested, state.searchFailed = true, false
	state.query, state.page = strings.TrimSpace(query), page
	state.detail, state.icons, state.iconJob = nil, nil, nil
	query = state.query
	state.search = ui.NewEffect[plugins.VSXPage, int](func(ctx context.Context) (plugins.VSXPage, error) {
		return plugins.SearchOpenVSX(ctx, query, page*pluginPageSize, pluginPageSize)
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) updateExternalPluginSearch(c ui.C) {
	state := &m.plugins.external
	if job := state.search; job != nil {
		ui.Effect(c.Part("list"), job, 0)
		if result, err, done := job.Take(); done {
			state.search, state.searchFailed = nil, err != nil
			if err == nil {
				state.result = result
				state.iconJob = ui.NewEffect[map[string]gfx.Bitmap, int](func(ctx context.Context) (map[string]gfx.Bitmap, error) {
					return fetchPluginPageIcons(ctx, result.Extensions), nil
				})
			}
		}
	}
	if job := state.iconJob; job != nil {
		ui.Effect(c.Part("icons"), job, 0)
		if icons, _, done := job.Take(); done {
			state.iconJob, state.icons = nil, icons
		}
	}
	if detail := state.detail; detail != nil && detail.job != nil {
		ui.Effect(c.Part("detail"), detail.job, 0)
		if info, err, done := detail.job.Take(); done {
			detail.job, detail.info, detail.failed = nil, info, err != nil
		}
	}
}

func fetchPluginPageIcons(ctx context.Context, entries []plugins.VSXEntry) map[string]gfx.Bitmap {
	bitmaps := make([]gfx.Bitmap, len(entries))
	slots := make(chan struct{}, 4)
	var workers sync.WaitGroup
	for index, entry := range entries {
		if entry.Files["icon"] == "" {
			continue
		}
		workers.Go(func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return
			}
			request, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			data, err := plugins.OpenVSXIcon(request, entry)
			if err != nil {
				return
			}
			source := bytes.NewReader(data)
			config, _, err := image.DecodeConfig(source)
			if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 1024 || config.Height > 1024 {
				return
			}
			source.Reset(data)
			if decoded, _, err := image.Decode(source); err == nil {
				bitmaps[index] = imageToVivaBitmap(orientAndResizeImage(decoded, 1, image.Pt(128, 128)))
			}
		})
	}
	workers.Wait()
	icons := make(map[string]gfx.Bitmap)
	for index, bitmap := range bitmaps {
		if bitmap.Width > 0 {
			icons[entries[index].ID()] = bitmap
		}
	}
	return icons
}

func (m *editorApp) openExternalPluginDetails(entry plugins.VSXEntry, script *plugins.BoopScript) {
	detail := &externalPluginDetails{entry: entry, script: script}
	if script == nil {
		detail.job = ui.NewEffect[plugins.VSXDetails, int](func(ctx context.Context) (plugins.VSXDetails, error) {
			return plugins.OpenVSXDetails(ctx, entry)
		})
	}
	m.plugins.external.detail = detail
	m.invalidator.Invalidate()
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
	if detail := state.detail; detail != nil {
		m.externalPluginDetailsPage(c.Part("detail").Key(detail.entry.ID()), detail, busy, blocked)
		return
	}
	ui.Column(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Gap(8).Children(func() {
		ui.Row(c.Part("sources")).FillWidth().Height(32).Gap(6).Items(ui.Center).Children(func() {
			for _, source := range []string{"Open VSX", "Boop"} {
				boop := source == "Boop"
				button := ui.Button(c.Key(source), source).Ghost().Height(31).Disabled(blocked)
				if boop == state.boop {
					button.Secondary()
				}
				if button.Clicked() {
					c.After(func() {
						state.boop, p.problem = boop, ""
						if !boop && !state.requested {
							m.searchExternalPlugins("", 0)
						}
					})
				}
			}
		})
		if !state.boop {
			searching := state.search != nil
			search := func() { m.searchExternalPlugins(list.search.Text(), 0) }
			ui.Row(c.Part("search")).FillWidth().Height(36).PadX(8).Gap(8).Items(ui.Center).Radius(8).Background(m.theme.Card).Children(func() {
				ui.Icon(c.Part("icon"), searchIcon).Size(15, 15).Color(m.theme.MutedForeground).Shrink(0)
				field := ui.TextFieldBase(c.Part("query"), &list.search, uiText("搜索插件"), uiText("名称、ID 或功能")).
					Grow(1).MinWidth(0).Height(32).Disabled(blocked).OnKey(func(event gfx.KeyEvent) gfx.EventResult {
					if busy || searching || event.Release || event.Modifiers != 0 || event.Key != gfx.KeyEnter || list.search.GetEditor().CompositionActive() {
						return gfx.EventResult{}
					}
					search()
					return gfx.EventResult{Handled: true, Repaint: true}
				})
				if list.focus {
					field.AutoFocus()
					list.focus = false
				}
				if ui.Button(c.Part("submit"), uiText("搜索插件")).Secondary().Height(32).Disabled(busy || searching).Clicked() {
					c.After(search)
				}
			})
			switch {
			case searching || !state.requested:
				ui.Text(c.Part("searching"), uiText("正在加载 Open VSX 插件…")).Muted()
				return
			case state.searchFailed:
				ui.Wrap(c.Part("error"), uiText("无法加载 Open VSX 插件，请检查网络后重试。")).FillWidth()
				ui.Row(c.Part("retry-row")).Gap(8).Children(func() {
					if ui.Button(c.Part("retry"), uiText("重试")).Outline().Height(30).Disabled(busy).Clicked() {
						c.After(func() { m.searchExternalPlugins(state.query, state.page) })
					}
					if state.page > 0 && ui.Button(c.Part("previous"), uiText("上一页")).Ghost().Height(30).Disabled(busy).Clicked() {
						c.After(func() { m.searchExternalPlugins(state.query, state.page-1) })
					}
				})
				return
			case len(state.result.Extensions) == 0:
				ui.Text(c.Part("empty"), uiText("未找到匹配的插件")).Muted()
			}
		}
		ui.Scroll(c.Part("entries").KeyInt(state.page)).FillWidth().Grow(1).Basis(0).MinHeight(0).Scrollbars().Children(func() {
			ui.Column(c.Part("rows")).FillWidth().Gap(5).Children(func() {
				if state.boop {
					for _, script := range plugins.BoopScripts {
						entry := plugins.VSXEntry{Namespace: "boop", Name: script.ID, DisplayName: script.Name, Version: "1.0.0", Description: uiText(script.Description)}
						m.externalPluginRow(c.Key(entry.ID()), entry, &script, busy, blocked)
					}
					return
				}
				for _, entry := range state.result.Extensions {
					m.externalPluginRow(c.Key(entry.ID()), entry, nil, busy, blocked)
				}
			})
		})
		if !state.boop && (state.page > 0 || state.result.Total > pluginPageSize) {
			pluginPager(c.Part("pagination"), state.page, state.result.Total, busy, func(page int) {
				m.searchExternalPlugins(state.query, page)
			})
		}
	})
}

func pluginPager(c ui.C, page, total int, blocked bool, selectPage func(int)) {
	pages := max(1, (total-1)/pluginPageSize+1)
	ui.Row(c).FillWidth().Height(32).Gap(6).Items(ui.Center).Children(func() {
		if ui.Button(c.Part("previous"), uiText("上一页")).Ghost().Height(28).PadX(6).Disabled(blocked || page == 0).Clicked() {
			c.After(func() { selectPage(page - 1) })
		}
		ui.Text(c.Part("page"), fmt.Sprintf(uiText("第 %d 页 / 共 %d 页"), page+1, pages)).
			Grow(1).MinWidth(0).Ellipsis().Muted().FontSize(12)
		if ui.Button(c.Part("next"), uiText("下一页")).Ghost().Height(28).PadX(6).Disabled(blocked || page+1 >= pages).Clicked() {
			c.After(func() { selectPage(page + 1) })
		}
	})
}

func externalPluginName(entry plugins.VSXEntry) string {
	if entry.DisplayName != "" {
		return entry.DisplayName
	}
	return entry.Name
}

func pluginRating(entry plugins.VSXEntry, detail bool) string {
	if entry.AverageRating == nil || entry.ReviewCount < 1 || *entry.AverageRating < 0 || *entry.AverageRating > 5 {
		return uiText("暂无评分")
	}
	if detail {
		return fmt.Sprintf(uiText("★ %.1f / 5（%d 条评价）"), *entry.AverageRating, entry.ReviewCount)
	}
	return fmt.Sprintf("★ %.1f", *entry.AverageRating)
}

func (m *editorApp) externalPluginIcon(c ui.C, entry plugins.VSXEntry, size float32) {
	ui.Row(c).Size(size, size).Shrink(0).Radius(8).Background(m.theme.Ring.WithAlpha(.10)).Center().Children(func() {
		if icon := m.plugins.external.icons[entry.ID()]; entry.Files["icon"] != "" && icon.Width > 0 {
			factor := (size - 8) / float32(max(icon.Width, icon.Height))
			ui.Image(c.Part("image"), icon).Size(float32(icon.Width)*factor, float32(icon.Height)*factor)
			return
		}
		ui.Icon(c.Part("fallback"), pluginCenterIcon).Size(size*.49, size*.49).Color(m.theme.Ring)
	})
}

func (m *editorApp) externalPluginRow(c ui.C, entry plugins.VSXEntry, script *plugins.BoopScript, busy, blocked bool) {
	title := externalPluginName(entry)
	row := ui.Row(c).FillWidth().Height(68).PadX(9).Gap(9).Items(ui.Center).Radius(8).Background(m.theme.Card)
	row.HitWith(ui.ID(c), title, gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked}).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover))
	row.Children(func() {
		m.externalPluginIcon(c.Part("icon"), entry, 42)
		ui.Column(c.Part("information")).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c.Part("title"), title).Bold().FillWidth().Ellipsis().FontSize(14)
			if entry.Description != "" {
				ui.Text(c.Part("summary"), entry.Description).FillWidth().Ellipsis().Muted().FontSize(12)
			}
			publisher := entry.Namespace
			if script != nil {
				publisher = script.Author
			}
			ui.Text(c.Part("metadata"), publisher+" · "+pluginRating(entry, false)).FillWidth().Ellipsis().Muted().FontSize(12)
		})
		m.externalPluginInstallButton(c.Part("install"), entry, script, busy)
		ui.Icon(c.Part("arrow"), chevronRightIcon).Size(13, 13).Shrink(0).Color(m.theme.MutedForeground)
	})
	if row.Clicked() && !blocked {
		c.After(func() { m.openExternalPluginDetails(entry, script) })
	}
}

func (m *editorApp) externalPluginDetailsPage(c ui.C, detail *externalPluginDetails, busy, blocked bool) {
	entry, script := detail.entry, detail.script
	title := externalPluginName(entry)
	source, author, license := "Open VSX", entry.Namespace, detail.info.License
	if detail.info.PublishedBy.FullName != "" {
		author = detail.info.PublishedBy.FullName
	} else if detail.info.PublishedBy.LoginName != "" {
		author = detail.info.PublishedBy.LoginName
	}
	score := entry
	if detail.info.Version != "" {
		score = detail.info.VSXEntry
	}
	description := detail.info.Description
	if description == "" {
		description = entry.Description
	}
	if script != nil {
		source, author, license = "Boop", script.Author, "MIT"
	}
	ui.Column(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Gap(8).Children(func() {
		if ui.Button(c.Part("back"), uiText("返回插件列表")).Icon(settingsBackIcon).Ghost().Height(32).Disabled(blocked).Clicked() {
			c.After(func() { m.plugins.external.detail = nil })
		}
		ui.Scroll(c.Part("content")).FillWidth().Grow(1).Basis(0).MinHeight(0).Scrollbars().Children(func() {
			ui.Column(c.Part("details")).FillWidth().Gap(12).PadRight(8).Children(func() {
				ui.Row(c.Part("header")).FillWidth().Pad(12).Gap(10).Items(ui.Center).Radius(10).Background(m.theme.Card).Children(func() {
					m.externalPluginIcon(c.Part("icon"), entry, 64)
					ui.Column(c.Part("title")).Grow(1).MinWidth(0).Gap(4).Children(func() {
						ui.Wrap(c.Part("name"), title).FillWidth().FontSize(21).Bold()
						ui.Wrap(c.Part("author"), fmt.Sprintf(uiText("开发者 %s"), author)).FillWidth().Muted()
						ui.Text(c.Part("source"), source+" · "+entry.Version).FillWidth().Ellipsis().Muted().FontSize(12)
					})
					m.externalPluginInstallButton(c.Part("install"), entry, script, busy)
				})
				ui.Flow(c.Part("stats")).FillWidth().Gap(16).LineGap(6).Children(func() {
					ui.Text(c.Part("rating"), pluginRating(score, true)).Bold()
					if script == nil {
						ui.Text(c.Part("downloads"), fmt.Sprintf(uiText("下载次数 %d"), score.DownloadCount)).Muted()
					}
				})
				if description != "" {
					ui.Wrap(c.Part("description"), description).FillWidth()
				}
				ui.Flow(c.Part("identifiers")).FillWidth().Gap(16).LineGap(6).Children(func() {
					ui.Text(c.Part("identity"), entry.ID()).Muted()
					if license != "" {
						ui.Text(c.Part("license"), fmt.Sprintf(uiText("许可证 %s"), license)).Muted()
					}
				})
				if len(detail.info.Categories) != 0 {
					ui.Wrap(c.Part("categories"), strings.Join(detail.info.Categories, " · ")).FillWidth().Muted()
				}
				if script == nil {
					ui.Wrap(c.Part("compatibility"), uiText("支持主题、文件图标、代码片段及部分选区命令。兼容性在下载后检查。")).FillWidth().Muted().FontSize(12)
				}
				if detail.job != nil {
					ui.Text(c.Part("loading"), uiText("正在加载插件详情…")).Muted().FontSize(12)
				} else if detail.failed {
					ui.Row(c.Part("error")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
						ui.Text(c.Part("message"), uiText("无法加载完整插件详情")).Muted()
						if ui.Button(c.Part("retry"), uiText("重试")).Ghost().Height(28).Disabled(blocked).Clicked() {
							c.After(func() { m.openExternalPluginDetails(entry, nil) })
						}
					})
				}
				if script == nil && ui.Button(c.Part("upstream"), uiText("在 Open VSX 查看完整说明")).Outline().Height(32).Disabled(blocked).Clicked() {
					c.After(func() {
						address := "https://open-vsx.org/extension/" + url.PathEscape(entry.Namespace) + "/" + url.PathEscape(entry.Name)
						if err := app.OpenURL(address); err != nil {
							m.plugins.problem = err.Error()
						}
					})
				}
			})
		})
	})
}

func (m *editorApp) externalPluginInstallButton(c ui.C, entry plugins.VSXEntry, script *plugins.BoopScript, busy bool) {
	item := m.plugins.installedPlugin(entry.ID())
	installed := item != nil && plugins.CompareVersions(item.Active.Manifest.Version, entry.Version) >= 0
	label := "安装"
	if installed {
		label = "已安装"
	} else if item != nil {
		label = "更新"
	}
	if !ui.Button(c, uiText(label)).Secondary().Height(30).Shrink(0).Disabled(busy || installed).Clicked() {
		return
	}
	c.After(func() {
		if script != nil {
			m.downloadExternalPlugin("Boop", func(ctx context.Context) (plugins.Package, *plugins.VSXResources, bool, error) {
				pkg, err := script.Download(ctx)
				return pkg, nil, false, err
			})
			return
		}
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
