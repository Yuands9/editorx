package editor

import (
	"bytes"
	"context"
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

const pluginIssueForm = "https://github.com/Yuands9/editorx/issues/new?template=editorx-plugin.yml"
const pluginCatalogURL = "https://raw.githubusercontent.com/Yuands9/editorx/refs/heads/plugin-market/catalog.signed.json"
const pluginCatalogContentsURL = "https://api.github.com/repos/Yuands9/editorx/contents/catalog.signed.json?ref=plugin-market"

//go:embed plugin-market-public-key.txt
var pluginMarketPublicKey string

type pluginLoadResult struct {
	Proposal *pluginEdition
}
type pluginCenter struct {
	page                        pluginCenterPage
	pages                       [4]pluginCenterList
	external                    externalPluginMarket
	appearance                  pluginAppearance
	installedFilter             string
	moreOpen, developerMenuOpen bool
	guideOpen                   bool
	guideNotice                 string
	records                     []pluginRecord
	loaded                      bool
	catalogAsked                bool
	catalog                     []plugins.Release
	catalogJob                  *ui.EffectState[[]plugins.Release, int]
	catalogIssue                error
	updatesChecked              bool
	load                        *ui.EffectState[pluginLoadResult, int]
	proposal                    *pluginEdition
	reviewOpen                  bool
	remove                      string
	notice, problem             string
	log                         string
	run                         *ui.EffectState[string, int]
	preview                     *pluginPreview
	configuring                 string
	fields                      map[string]*ui.Field
}

func (m *editorApp) openPluginCenter() {
	m.openSettingsLink(settingsPlugins, "")
	m.refreshPluginRegistry()
}

func (m *editorApp) pluginCenterOpen() bool {
	return m.appSettings.open && m.appSettings.section == settingsPlugins
}

func (m *editorApp) refreshPluginRegistry() {
	p := &m.plugins
	records, err := m.readPluginRegistry()
	p.records, p.loaded = records, true
	if err != nil {
		p.problem = err.Error()
	}
	m.refreshPluginAppearance()
}

func (m *editorApp) refreshAllPluginRegistries() {
	m.refreshPluginRegistry()
	m.invalidator.Invalidate()
	if m.desktop != nil {
		for _, window := range m.desktop.store.windows {
			if window != m && !window.windowClosed {
				window.refreshPluginRegistry()
				window.invalidator.Invalidate()
			}
		}
	}
}

func (m *editorApp) startPluginCatalog() {
	p := &m.plugins
	if p.catalogJob != nil {
		return
	}
	p.catalogAsked, p.catalogIssue = true, nil
	p.catalogJob = ui.NewEffect[[]plugins.Release, int](func(ctx context.Context) ([]plugins.Release, error) {
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pluginMarketPublicKey))
		if err != nil {
			return nil, err
		}
		catalog, err := plugins.FetchCatalog(ctx, pluginCatalogURL, pluginCatalogContentsURL, ed25519.PublicKey(key))
		if err != nil {
			return nil, err
		}
		slices.SortFunc(catalog.Releases, func(a, b plugins.Release) int {
			if id := strings.Compare(a.Manifest.ID, b.Manifest.ID); id != 0 {
				return id
			}
			return plugins.CompareVersions(b.Manifest.Version, a.Manifest.Version)
		})
		return catalog.Releases, nil
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) startPluginDownload(release plugins.Release) {
	p := &m.plugins
	if p.load != nil || p.proposal != nil {
		return
	}
	p.problem, p.notice = "", ""
	p.load = ui.NewEffect[pluginLoadResult, int](func(ctx context.Context) (pluginLoadResult, error) {
		data, err := plugins.Fetch(ctx, release.URL, release.Bytes)
		if err != nil {
			return pluginLoadResult{}, err
		}
		pkg, err := release.Verify(data)
		if err != nil {
			return pluginLoadResult{}, err
		}
		return pluginLoadResult{Proposal: &pluginEdition{Manifest: pkg.Manifest, Package: data, Market: true}}, nil
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) loadLocalPlugin(path string, directory bool) {
	p := &m.plugins
	if p.load != nil || p.proposal != nil || path == "" {
		return
	}
	p.problem, p.notice = "", ""
	p.load = ui.NewEffect[pluginLoadResult, int](func(context.Context) (pluginLoadResult, error) {
		var edition pluginEdition
		var pkg plugins.Package
		var err error
		if directory {
			pkg, err = plugins.ReadDirectory(path)
			if err == nil {
				edition.Package, err = pkg.Archive()
			}
			edition.Directory = path
		} else {
			edition.Package, err = plugins.ReadFile(path, plugins.MaxPackageBytes)
			if err == nil {
				pkg, err = plugins.ReadPackage(edition.Package)
			}
		}
		if err != nil {
			return pluginLoadResult{}, err
		}
		edition.Manifest = pkg.Manifest
		return pluginLoadResult{Proposal: &edition}, nil
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) updatePluginCenter(c ui.C) {
	p := &m.plugins
	m.updateExternalPluginSearch(c.Part("external-search"))
	if job := p.catalogJob; job != nil {
		ui.Effect(c.Part("catalog"), job, 0)
		if result, err, done := job.Take(); done {
			p.catalogJob = nil
			if err != nil {
				p.catalogIssue = err
				m.recordDiagnostic("plugins.catalog", err)
			} else {
				p.catalog = result
			}
		}
	}
	if p.load != nil {
		ui.Effect(c.Part("load"), p.load, 0)
		if result, err, done := p.load.Take(); done {
			p.load = nil
			if err != nil {
				p.problem = err.Error()
			} else {
				p.proposal = result.Proposal
				p.reviewOpen = p.proposal != nil
			}
		}
	}
	m.updatePluginRun(c.Part("run"))
}

func (m *editorApp) confirmPluginInstall() {
	p := &m.plugins
	edition := p.proposal
	if edition == nil {
		return
	}
	id := edition.Manifest.ID
	notice := "已安装 %s"
	err := m.changePluginRecord(id, func(item *pluginRecord) error {
		if item.Active.Manifest.ID != "" && item.Active.Source != edition.Source {
			return errors.New(uiText("已安装其他来源的同名插件，请先卸载"))
		}
		if (edition.Source != "" || edition.Market && item.Active.Market) && plugins.CompareVersions(item.Active.Manifest.Version, edition.Manifest.Version) >= 0 {
			return errors.New(uiText("该插件已安装相同或更新的版本"))
		}
		if item.Active.Manifest.ID != "" {
			notice = "已更新 %s"
			if edition.Directory != "" && editorPathsEqual(edition.Directory, item.Active.Directory) {
				notice = "已重新加载 %s"
			}
			if !samePluginManifest(item.Active.Manifest, edition.Manifest) || !bytes.Equal(item.Active.Package, edition.Package) ||
				!reflect.DeepEqual(item.Active.Resources, edition.Resources) {
				prior := item.Active
				item.Previous = &prior
			}
		}
		item.Enabled = item.Active.Manifest.ID == "" || item.Enabled
		item.Active = *edition
		return nil
	})
	if err != nil {
		p.problem = err.Error()
		return
	}
	p.proposal, p.reviewOpen = nil, false
	if p.configuring == id {
		p.configuring, p.fields = "", nil
	}
	if p.page != pluginDeveloper || edition.Directory == "" {
		p.page = pluginInstalled
		p.installedFilter = ""
	}
	p.pages[p.page].selected = id
	p.pages[p.page].search.SetText("")
	p.notice = fmt.Sprintf(uiText(notice), edition.Manifest.Name)
	m.status = p.notice
	m.refreshAllPluginRegistries()
}

func (m *editorApp) mutateInstalledPlugin(id string, update func(*pluginRecord) error) {
	p := &m.plugins
	p.problem, p.notice = "", ""
	if err := m.changePluginRecord(id, func(item *pluginRecord) error {
		if item.Active.Manifest.ID == "" {
			return errors.New(uiText("插件已卸载"))
		}
		return update(item)
	}); err != nil {
		p.problem = err.Error()
	}
	m.refreshAllPluginRegistries()
}

func (m *editorApp) restorePluginVersion(id string, active, previous pluginEdition) {
	p := &m.plugins
	m.mutateInstalledPlugin(id, func(item *pluginRecord) error {
		if item.Previous == nil || !samePluginManifest(item.Active.Manifest, active.Manifest) ||
			!samePluginManifest(item.Previous.Manifest, previous.Manifest) {
			return errors.New(uiText("插件版本已变化，请重新选择回退版本"))
		}
		prior := item.Active
		item.Active, item.Previous = *item.Previous, &prior
		return nil
	})
	if p.problem != "" {
		return
	}
	if p.configuring == id {
		p.configuring, p.fields = "", nil
	}
	p.notice = fmt.Sprintf(uiText("已回退 %s 到 %s"), active.Manifest.Name, previous.Manifest.Version)
	if previous.Directory != "" && previous.Manifest.Version == active.Manifest.Version {
		p.notice = fmt.Sprintf(uiText("已还原 %s 的上次加载版本"), active.Manifest.Name)
	}
}

func (m *editorApp) editPluginSettings(item pluginRecord) {
	p := &m.plugins
	p.configuring = item.Active.Manifest.ID
	p.fields = make(map[string]*ui.Field)
	for _, field := range item.Active.Manifest.Settings {
		value, ok := item.Settings[field.ID]
		if !ok {
			value = field.Default
		}
		input := &ui.Field{}
		input.SetText(value)
		p.fields[field.ID] = input
	}
}

func (m *editorApp) pluginSettingFields(c ui.C, item pluginRecord) {
	p := &m.plugins
	for _, field := range item.Active.Manifest.Settings {
		input := p.fields[field.ID]
		if input == nil {
			continue
		}
		ui.TextField(c.Key(field.ID), input, field.Label, field.Label).FillWidth().Height(32)
	}
	saved := false
	ui.Row(c.Part("actions")).Gap(8).Children(func() {
		saved = settingsAction(c.Part("save"), uiText("保存插件设置")).Clicked()
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Height(34).Clicked() {
			c.After(func() { p.configuring, p.fields = "", nil })
		}
	})
	if saved {
		c.After(func() {
			id := item.Active.Manifest.ID
			m.mutateInstalledPlugin(id, func(r *pluginRecord) error {
				values := make(map[string]string)
				for _, field := range r.Active.Manifest.Settings {
					if input := p.fields[field.ID]; input != nil {
						if len(input.Text()) > 512 {
							return errors.New(uiText("插件设置值过长"))
						}
						values[field.ID] = input.Text()
					}
				}
				r.Settings = values
				return nil
			})
			if p.problem == "" {
				p.configuring, p.fields = "", nil
				p.notice = uiText("插件设置已保存")
			}
		})
	}
}

func (m *editorApp) handlePluginPickerResult(err error, empty bool, cancelLabel, failureLabel string) bool {
	if err == nil && !empty {
		return false
	}
	if errors.Is(err, app.ErrCanceled) || err == nil {
		message := uiText(cancelLabel)
		if m.pluginCenterOpen() {
			m.plugins.problem, m.plugins.notice = "", message
		} else if board := m.pluginBoard; board != nil {
			board.notice = message
		}
		return true
	}
	problem := fmt.Errorf(uiText(failureLabel), err)
	if m.pluginCenterOpen() {
		m.plugins.problem, m.plugins.notice = problem.Error(), ""
	} else {
		m.fail(problem)
	}
	return true
}

func (m *editorApp) packLocalPlugin() {
	p := &m.plugins
	path, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: uiText("选择要打包的插件目录")})
	if m.handlePluginPickerResult(err, path == "", "已取消打包插件", "无法打开文件夹选择窗口：%w") {
		return
	}
	p.problem, p.notice = "", ""
	pkg, err := plugins.ReadDirectory(path)
	if err != nil {
		p.problem = err.Error()
		return
	}
	data, err := pkg.Archive()
	if err != nil {
		p.problem = err.Error()
		return
	}
	suggested := pkg.Manifest.ID + "-" + pkg.Manifest.Version + ".editorx-plugin"
	target, err := app.SaveFile(app.SaveFileOptions{Title: uiText("保存插件包"), SuggestedName: suggested, DefaultExtension: "editorx-plugin", Filters: []app.FileFilter{{Name: "EditorX", Pattern: "*.editorx-plugin"}, {Name: "ZIP", Pattern: "*.zip"}}})
	if m.handlePluginPickerResult(err, target == "", "已取消保存插件包", "无法打开保存窗口：%w") {
		return
	}
	if err = writeFileAtomically(target, func(w io.Writer) error { _, err := w.Write(data); return err }); err != nil {
		p.problem = err.Error()
		return
	}
	p.notice = fmt.Sprintf(uiText("已生成 %s"), filepath.Base(target))
}
