package editor

import (
	"context"
	"slices"

	"github.com/vivaui/viva/ui"
)

type mavenPathInput struct {
	installation, settings string
}

type mavenPathDetection struct {
	target   ideBuildTarget
	defaults ideJavaDefaults
}

type ideMavenConfig struct {
	open                            bool
	problem                         string
	maven, mavenSettings, mavenRepo ideAutomaticPath
	context                         ideRuntimeContext
	targets                         []ideBuildTarget
	target                          ideBuildTarget
	input                           mavenPathInput
	request                         *ui.EffectState[mavenPathDetection, int]
	picker                          ideRuntimePicker
}

func (m *editorApp) openIDEMavenSettings() {
	prefs, err := m.javaSettings()
	runtime := m.runtimeContext()
	if selected := m.ide.maven.selected; selected.directory != "" && gitPathWithin(runtime.root, selected.directory) {
		runtime.selected = selected
	}
	d := &ideMavenConfig{
		open: true, context: runtime, targets: slices.Clone(m.ide.maven.tree.modules),
		picker: newIDERuntimePicker("Maven", firstRuntimePath(runtime.selected.directory, runtime.root)),
	}
	d.maven.load(mavenInstallPath(prefs.Maven))
	d.mavenSettings.load(prefs.MavenSettings)
	d.mavenRepo.load(prefs.MavenRepo)
	d.detectPaths(d.pathInput())
	if err != nil {
		d.problem = err.Error()
	}
	m.ide.mavenConfig = d
	m.invalidator.Invalidate()
}

func (d *ideMavenConfig) pathInput() mavenPathInput {
	return mavenPathInput{installation: d.maven.override(), settings: d.mavenSettings.override()}
}

func (d *ideMavenConfig) detectPaths(input mavenPathInput) {
	d.input = input
	target, runtime, targets := d.target, d.context, d.targets
	d.request = ui.NewEffect[mavenPathDetection, int](func(ctx context.Context) (mavenPathDetection, error) {
		if target.tool == "" {
			target = runtime.mavenSettingsTarget(ctx, targets)
		}
		program, _ := runtimePathSelection("Maven 安装目录", input.installation)
		settings, _ := runtimePathSelection("Maven settings.xml", input.settings)
		return mavenPathDetection{target, resolveIDEJavaDefaults(target, program, settings)}, ctx.Err()
	})
}

func (m *editorApp) ideMavenSettingsDialog(c ui.C) {
	d := m.ide.mavenConfig
	if d == nil {
		return
	}
	d.picker.update(c.Part("detect"), nil)
	if input := d.pathInput(); input != d.input {
		d.detectPaths(input)
	}
	if d.request != nil {
		ui.Effect(c.Part("defaults"), d.request, 0)
		if detection, _, done := d.request.Take(); done {
			d.target, d.request = detection.target, nil
			d.maven.setDefault(mavenInstallPath(detection.defaults.maven))
			d.mavenSettings.setDefault(detection.defaults.settings)
			d.mavenRepo.setDefault(detection.defaults.repository)
		}
	}
	hint := "自动检测"
	if d.request != nil {
		hint = "正在检测运行环境…"
	}
	dismiss := func() { m.ide.mavenConfig = nil }
	if ui.ModalWith(c, &d.open, uiText("Maven 设置"), ui.ModalSpec{Width: 600}, func() {
		ui.Column(c.Part("paths")).FillWidth().Gap(6).Children(func() {
			m.ideToolPathRow(c.Part("maven"), "Maven 安装目录", hint, &d.maven.Field, true, &d.problem, &d.maven, &d.picker)
			m.ideToolPath(c.Part("settings"), "Maven settings.xml", hint, &d.mavenSettings.Field, false, &d.problem)
			m.ideToolPath(c.Part("repository"), "Maven 本地仓库", hint, &d.mavenRepo.Field, true, &d.problem)
			ui.Wrap(c.Part("settings-hint"), uiText("自动显示安装目录的 settings.xml。仓库路径来自 Maven 生效的配置，清空手动路径可恢复自动检测。")).FontSize(12).Muted().FillWidth()
		})
		if d.problem != "" {
			ui.Wrap(c, d.problem).FontSize(12).Color(m.theme.Danger).FillWidth()
		}
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			c.After(dismiss)
		}
		if ui.Button(c.Part("save"), uiText("保存配置")).Disabled(d.request != nil).Clicked() {
			c.After(func() {
				prefs, err := m.javaSettings()
				if err != nil {
					d.problem = err.Error()
					return
				}
				program, err := runtimePathSelection("Maven 安装目录", d.maven.override())
				if err != nil {
					d.problem = err.Error()
					return
				}
				settings, err := runtimePathSelection("Maven settings.xml", d.mavenSettings.override())
				if err != nil {
					d.problem = err.Error()
					return
				}
				repository, err := runtimePathSelection("Maven 本地仓库", d.mavenRepo.override())
				if err != nil {
					d.problem = err.Error()
					return
				}
				changed := prefs.Maven != program || prefs.MavenSettings != settings || prefs.MavenRepo != repository
				prefs.Maven, prefs.MavenSettings, prefs.MavenRepo = program, settings, repository
				if err := m.saveIDEToolPreferences(&prefs, nil); err != nil {
					d.problem = err.Error()
					return
				}
				dismiss()
				if changed {
					m.refreshMavenSettings()
				}
			})
		}
	}) {
		dismiss()
	}
}
