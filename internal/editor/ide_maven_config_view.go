package editor

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/ui"
)

type ideMavenConfig struct {
	open                            bool
	problem                         string
	profiles                        ui.Field
	maven, mavenSettings, mavenRepo ideAutomaticPath
	moduleDirectory, globalSettings ui.Field
	context                         ideRuntimeContext
	defaults                        ideJavaDefaults
	programHint, settingsHint       string
	ready                           bool
	request                         *ui.EffectState[ideJavaDefaults, int]
	offline, skipTests              bool
}

func (m *editorApp) openIDEMavenSettings() {
	prefs, err := m.javaSettings()
	d := &ideMavenConfig{open: true, offline: prefs.MavenOffline, skipTests: prefs.SkipTests, context: m.runtimeContext()}
	if selected := m.ide.maven.selected; selected.directory != "" && gitPathWithin(d.context.root, selected.directory) {
		d.context.selected = selected
	}
	d.maven.load(prefs.Maven)
	d.mavenSettings.load(prefs.MavenSettings)
	d.mavenRepo.load(prefs.MavenRepo)
	d.profiles.SetText(prefs.MavenProfiles)
	if err != nil {
		d.problem = err.Error()
	}
	m.ide.mavenConfig = d
}

func (m *editorApp) ideMavenSettingsDialog(c ui.C) {
	d := m.ide.mavenConfig
	if d == nil {
		return
	}
	program, settings := d.maven.override(), d.mavenSettings.override()
	if program != d.programHint || settings != d.settingsHint || d.request == nil && !d.ready {
		d.programHint, d.settingsHint = program, settings
		runtime := d.context
		d.request = ui.NewEffect[ideJavaDefaults, int](func(ctx context.Context) (ideJavaDefaults, error) {
			target := runtime.selected
			if target.tool != "Maven" || target.directory == "" || !gitPathWithin(runtime.root, target.directory) {
				target = runtime.target(runtime.buildTargets(ctx), "Maven")
			}
			return resolveIDEJavaDefaults(target, program, settings), ctx.Err()
		})
	}
	if d.request != nil {
		ui.Effect(c.Part("defaults"), d.request, 0)
		if defaults, _, done := d.request.Take(); done {
			d.defaults, d.ready, d.request = defaults, true, nil
			d.maven.setDefault(defaults.maven)
			d.mavenSettings.setDefault(defaults.settings)
			d.mavenRepo.setDefault(defaults.repository)
			d.moduleDirectory.SetText(defaults.directory)
			d.globalSettings.SetText(defaults.globalSettings)
		}
	}
	hint := "未找到可用路径"
	if !d.ready {
		hint = "正在检测运行环境…"
	}
	dismissed := ui.ModalWith(c, &d.open, uiText("Maven 设置"), ui.ModalSpec{Width: 660}, func() {
		ui.Scroll(c.Part("form")).FillWidth().Height(min(416, max(160, c.Bounds().Height-145))).Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Gap(6).PadRight(8).Children(func() {
				for _, row := range []struct {
					label     string
					field     *ideAutomaticPath
					directory bool
				}{
					{"Maven 程序", &d.maven, false},
					{"Maven settings.xml", &d.mavenSettings, false},
					{"本地仓库（localRepository）", &d.mavenRepo, true},
				} {
					m.ideToolPath(c.Key(row.label), row.label, hint, &row.field.Field, row.directory, &d.problem)
				}
				if d.defaults.globalSettings != "" {
					ideResolvedPath(c.Part("global-settings"), "Maven 全局设置", &d.globalSettings)
				}
				if d.defaults.directory != "" {
					ideResolvedPath(c.Part("module-directory"), "当前 Maven 模块", &d.moduleDirectory)
				}
				ui.Text(c, uiText("构建 Profiles")).FontSize(12).Bold()
				ui.TextField(c.Part("profiles"), &d.profiles, uiText("构建 Profiles"), uiText("逗号分隔，如 dev,local")).FillWidth().Height(31)
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					ui.Checkbox(c.Part("offline"), &d.offline, uiText("Maven 离线")).Height(28)
					ui.Checkbox(c.Part("skip"), &d.skipTests, uiText("跳过测试")).Height(28)
				})
			})
		})
		if d.problem != "" {
			ui.Wrap(c, d.problem).FontSize(12).Color(m.theme.Danger).FillWidth()
		}
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Outline().Clicked() {
			c.After(func() { m.ide.mavenConfig = nil })
		}
		if ui.Button(c.Part("save"), uiText("保存配置")).Clicked() {
			c.After(func() {
				p, err := m.javaSettings()
				if err != nil {
					d.problem = err.Error()
					return
				}
				p.Maven, p.MavenSettings, p.MavenRepo = d.maven.override(), d.mavenSettings.override(), d.mavenRepo.override()
				p.MavenProfiles, p.MavenOffline, p.SkipTests = strings.TrimSpace(d.profiles.Text()), d.offline, d.skipTests
				for _, path := range []string{p.Maven, p.MavenSettings, p.MavenRepo} {
					if path != "" && !filepath.IsAbs(path) {
						d.problem = uiText("工具和配置文件请使用绝对路径")
						return
					}
				}
				if err := m.saveIDEToolPreferences(&p, nil); err != nil {
					d.problem = err.Error()
					return
				}
				m.ide.mavenConfig = nil
				m.refreshMavenSettings()
			})
		}
	})
	if dismissed {
		m.ide.mavenConfig = nil
	}
}
