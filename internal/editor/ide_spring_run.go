package editor

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

const springBootGoal = "spring-boot:run"

type springRunConfig struct {
	Name      string `json:"name"`
	Module    string `json:"module"`
	Profiles  string `json:"profiles,omitempty"`
	Directory string `json:"directory,omitempty"`
	JVMArgs   string `json:"jvmArgs,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

func springRunProjectKey(root string) string { return strings.ToLower(filepath.Clean(root)) }

func (config springRunConfig) target(root string) (ideBuildTarget, error) {
	if config.Name == "" || len(config.Name) > 80 {
		return ideBuildTarget{}, errors.New(uiText("请输入 80 字节以内的配置名称"))
	}
	module := config.Module
	if module == "" {
		module = "."
	}
	if !filepath.IsLocal(module) || len(module) > 1024 {
		return ideBuildTarget{}, errors.New(uiText("启动模块应使用项目内的相对路径"))
	}
	path := filepath.Join(root, module)
	if info, err := os.Stat(filepath.Join(path, "pom.xml")); err != nil || !info.Mode().IsRegular() {
		return ideBuildTarget{}, fmt.Errorf(uiText("启动模块找不到 pom.xml · %s"), path)
	}
	if directory := config.workingDirectory(path); directory != "" {
		if info, err := os.Stat(directory); err != nil || !info.IsDir() {
			return ideBuildTarget{}, fmt.Errorf(uiText("应用工作目录不存在 · %s"), directory)
		}
	}
	if len(config.Profiles)+len(config.Directory)+len(config.JVMArgs)+len(config.Arguments) > 8<<10 ||
		strings.ContainsAny(config.Profiles+config.Directory+config.JVMArgs+config.Arguments, "\r\n\x00") {
		return ideBuildTarget{}, errors.New(uiText("运行参数需保持单行，合计最多 8 KiB"))
	}
	return ideBuildTarget{path, "Maven"}, nil
}

func (config springRunConfig) workingDirectory(module string) string {
	if config.Directory == "" || filepath.IsAbs(config.Directory) {
		return config.Directory
	}
	return filepath.Join(module, config.Directory)
}

func (config springRunConfig) mavenArguments(module string) []string {
	var values []string
	for _, option := range []struct{ property, value string }{
		{"profiles", config.Profiles}, {"workingDirectory", config.workingDirectory(module)},
		{"jvmArguments", config.JVMArgs}, {"arguments", config.Arguments},
	} {
		if option.value != "" {
			values = append(values, "-Dspring-boot.run."+option.property+"="+option.value)
		}
	}
	return values
}

type springRunDialog struct {
	root, original, problem string
	opts                    []springRunConfig
	name, module, profiles  ui.Field
	directory, jvm, args    ui.Field
	open                    bool
}

func (m *editorApp) openSpringRuns() {
	root := m.currentToolbarProject()
	if root == "" {
		return
	}
	prefs, err := m.javaSettings()
	if err != nil {
		m.fail(err)
		return
	}
	dialog := &springRunDialog{root: root, open: true, opts: prefs.SpringRuns[springRunProjectKey(root)]}
	if len(dialog.opts) != 0 {
		dialog.load(dialog.opts[0])
	} else {
		config := springRunConfig{Module: "."}
		if m.active != nil && gitPathWithin(root, m.active.doc.path) {
			if target := nearestMavenModule(m.active.doc.path, root); target.directory != "" {
				config.Module, _ = filepath.Rel(root, target.directory)
			}
		}
		dialog.load(config)
	}
	m.ide.springRun = dialog
	m.invalidator.Invalidate()
}

func (dialog *springRunDialog) load(config springRunConfig) {
	dialog.original, dialog.problem = config.Name, ""
	dialog.name.SetText(config.Name)
	dialog.module.SetText(config.Module)
	dialog.profiles.SetText(config.Profiles)
	dialog.directory.SetText(config.Directory)
	dialog.jvm.SetText(config.JVMArgs)
	dialog.args.SetText(config.Arguments)
}

func (m *editorApp) saveSpringRun(dialog *springRunDialog, remove bool) {
	config := springRunConfig{
		Name: strings.TrimSpace(dialog.name.Text()), Module: strings.TrimSpace(dialog.module.Text()),
		Profiles: strings.TrimSpace(dialog.profiles.Text()), Directory: strings.TrimSpace(dialog.directory.Text()),
		JVMArgs: strings.TrimSpace(dialog.jvm.Text()), Arguments: strings.TrimSpace(dialog.args.Text()),
	}
	if !remove {
		if _, err := config.target(dialog.root); err != nil {
			dialog.problem = err.Error()
			return
		}
	}
	prefs, err := readIDEJavaSettings(m.dataDirectory)
	if err != nil {
		dialog.problem = err.Error()
		return
	}
	key := springRunProjectKey(dialog.root)
	configs := slices.Clone(prefs.SpringRuns[key])
	if !remove && slices.ContainsFunc(configs, func(prior springRunConfig) bool {
		return prior.Name != dialog.original && strings.EqualFold(prior.Name, config.Name)
	}) {
		dialog.problem = uiText("此项目已有同名运行配置")
		return
	}
	if len(configs) >= 24 && dialog.original == "" && !remove {
		dialog.problem = uiText("每个项目最多保存 24 套运行配置")
		return
	}
	index := slices.IndexFunc(configs, func(prior springRunConfig) bool { return prior.Name == dialog.original })
	if remove && index >= 0 {
		configs = slices.Delete(configs, index, index+1)
	} else if !remove && index >= 0 {
		configs[index] = config
	} else if !remove {
		configs = append(configs, config)
	}
	prefs.SpringRuns = maps.Clone(prefs.SpringRuns)
	if prefs.SpringRuns == nil {
		prefs.SpringRuns = make(map[string][]springRunConfig)
	}
	if len(configs) == 0 {
		delete(prefs.SpringRuns, key)
	} else {
		prefs.SpringRuns[key] = configs
	}
	if dialog.original != "" && (remove || dialog.original != config.Name) {
		groups := slices.Clone(prefs.SpringGroups[key])
		for i := range groups {
			member := slices.Index(groups[i].Members, dialog.original)
			if member < 0 {
				continue
			}
			groups[i].Members = slices.Clone(groups[i].Members)
			if remove {
				groups[i].Members = slices.Delete(groups[i].Members, member, member+1)
			} else {
				groups[i].Members[member] = config.Name
			}
		}
		if len(groups) != 0 {
			prefs.SpringGroups = maps.Clone(prefs.SpringGroups)
			prefs.SpringGroups[key] = groups
		}
	}
	if err := m.saveIDEToolPreferences(&prefs, nil); err != nil {
		dialog.problem = err.Error()
		return
	}
	dialog.opts = configs
	if remove {
		dialog.load(springRunConfig{Module: "."})
	} else {
		m.ide.springRun = nil
	}
}

func (m *editorApp) runSpringBoot(root string, config springRunConfig) {
	target, err := config.target(root)
	if err != nil {
		m.fail(err)
		return
	}
	if m.workspaceToolbar.springRuns == nil {
		m.workspaceToolbar.springRuns = make(map[string]string)
	}
	m.workspaceToolbar.springRuns[springRunProjectKey(root)] = config.Name
	m.runMavenInvocations([]mavenTask{{target, springBootGoal}}, ideBuildOptions{spring: config})
}

func (m *editorApp) springRunConfigDialog(c ui.C) {
	dialog := m.ide.springRun
	if dialog == nil {
		return
	}
	dismissed := ui.ModalWith(c, &dialog.open, uiText("Spring Boot 运行配置"), ui.ModalSpec{Width: 620}, func() {
		ui.Text(c, dialog.root).Muted().FillWidth().Ellipsis()
		if len(dialog.opts) != 0 {
			ui.Row(c.Part("profiles")).Items(ui.Center).FillWidth().Gap(6).Children(func() {
				selected := dialog.original
				names := make([]string, len(dialog.opts))
				for i, config := range dialog.opts {
					names[i] = config.Name
				}
				ui.Select(c.Part("saved"), &selected, names, func(name string) string { return name }).Grow(1).Label(uiText("已保存的运行配置"))
				if selected != dialog.original {
					for _, config := range dialog.opts {
						if config.Name == selected {
							dialog.load(config)
							break
						}
					}
				}
				if ui.Button(c.Part("new"), uiText("新建配置")).Ghost().Clicked() {
					c.After(func() { dialog.load(springRunConfig{Module: "."}) })
				}
			})
		}
		for _, input := range []struct {
			label, hint string
			field       *ui.Field
		}{
			{"配置名称", "例如 本地开发", &dialog.name}, {"Maven 启动模块", "项目相对路径，根模块填 .", &dialog.module},
			{"Spring Profiles", "例如 dev,local", &dialog.profiles}, {"应用工作目录", "默认使用模块目录", &dialog.directory},
			{"JVM 参数", "例如 -Xmx512m", &dialog.jvm}, {"应用参数", "例如 --server.port=8081", &dialog.args},
		} {
			ui.Row(c.Key(input.label)).FillWidth().Items(ui.Center).Gap(7).PadTop(5).Children(func() {
				ui.Text(c, uiText(input.label)).Width(139).Shrink(0).FontSize(12)
				ui.TextField(c.Part("value"), input.field, uiText(input.label), uiText(input.hint)).Grow(1).MinWidth(0).Height(29)
			})
		}
		if dialog.problem != "" {
			ui.Wrap(c, dialog.problem).FillWidth().FontSize(12).Muted()
		}
	}, func() {
		if dialog.original != "" && ui.Button(c.Part("delete"), uiText("删除配置")).Ghost().Clicked() {
			c.After(func() { m.saveSpringRun(dialog, true) })
		}
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			c.After(func() { m.ide.springRun = nil })
		}
		if ui.Button(c.Part("save"), uiText("保存配置")).Clicked() {
			c.After(func() { m.saveSpringRun(dialog, false) })
		}
	})
	if dismissed || !dialog.open {
		m.ide.springRun = nil
	}
}
