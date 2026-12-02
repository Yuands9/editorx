package editor

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

type springRunGroup struct {
	Name    string   `json:"name"`
	Members []string `json:"members"`
}

type springGroupDialog struct {
	root, original, problem string
	name                    ui.Field
	configs                 []springRunConfig
	groups                  []springRunGroup
	members                 map[string]bool
	open                    bool
}

type springGroupRun struct {
	name string
	tabs map[*mavenRunTab]*ideBuildRun
}

func (m *editorApp) openSpringGroups() {
	root := m.currentToolbarProject()
	if root == "" {
		return
	}
	settings, err := m.javaSettings()
	if err != nil {
		m.fail(err)
		return
	}
	key := springRunProjectKey(root)
	dialog := &springGroupDialog{root: root, configs: settings.SpringRuns[key], groups: settings.SpringGroups[key], open: true}
	if len(dialog.groups) > 0 {
		dialog.load(dialog.groups[0])
	} else {
		dialog.load(springRunGroup{})
	}
	m.ide.springGroup = dialog
	m.invalidator.Invalidate()
}

func (dialog *springGroupDialog) load(group springRunGroup) {
	dialog.name.SetText(group.Name)
	dialog.original, dialog.problem = group.Name, ""
	dialog.members = make(map[string]bool, len(group.Members))
	for _, member := range group.Members {
		dialog.members[member] = true
	}
}

func resolveSpringGroup(root string, group springRunGroup, configurations []springRunConfig) ([]mavenTask, []springRunConfig, error) {
	if group.Name == "" || len(group.Name) > 80 {
		return nil, nil, errors.New(uiText("请输入 80 字节以内的配置名称"))
	}
	if len(group.Members) < 2 || len(group.Members) > 8 {
		return nil, nil, errors.New(uiText("组合运行请选择 2 至 8 个配置"))
	}
	var tasks []mavenTask
	var selected []springRunConfig
	for _, name := range group.Members {
		index := slices.IndexFunc(configurations, func(config springRunConfig) bool { return config.Name == name })
		if index < 0 {
			return nil, nil, fmt.Errorf(uiText("找不到运行配置 · %s"), name)
		}
		config := configurations[index]
		target, err := config.target(root)
		if err != nil {
			return nil, nil, fmt.Errorf("%s · %w", name, err)
		}
		for _, prior := range tasks {
			if gitPathWithin(prior.target.directory, target.directory) || gitPathWithin(target.directory, prior.target.directory) {
				return nil, nil, errors.New(uiText("组合运行的 Maven 模块目录不能重叠"))
			}
		}
		tasks = append(tasks, mavenTask{target, springBootGoal})
		selected = append(selected, config)
	}
	return tasks, selected, nil
}

func (m *editorApp) saveSpringGroup(dialog *springGroupDialog, remove bool) {
	settings, err := readIDEJavaSettings(m.dataDirectory)
	if err != nil {
		dialog.problem = err.Error()
		return
	}
	key := springRunProjectKey(dialog.root)
	groups := slices.Clone(settings.SpringGroups[key])
	index := slices.IndexFunc(groups, func(group springRunGroup) bool { return group.Name == dialog.original })
	if remove {
		if index >= 0 {
			groups = slices.Delete(groups, index, index+1)
		}
	} else {
		group := springRunGroup{Name: strings.TrimSpace(dialog.name.Text())}
		for _, config := range settings.SpringRuns[key] {
			if dialog.members[config.Name] {
				group.Members = append(group.Members, config.Name)
			}
		}
		if _, _, err := resolveSpringGroup(dialog.root, group, settings.SpringRuns[key]); err != nil {
			dialog.problem = err.Error()
			return
		}
		if slices.ContainsFunc(groups, func(prior springRunGroup) bool {
			return prior.Name != dialog.original && strings.EqualFold(prior.Name, group.Name)
		}) {
			dialog.problem = uiText("此项目已有同名组合")
			return
		}
		if index >= 0 {
			groups[index] = group
		} else if len(groups) < 12 {
			groups = append(groups, group)
		} else {
			dialog.problem = uiText("每个项目最多保存 12 个运行组合")
			return
		}
	}
	settings.SpringGroups = maps.Clone(settings.SpringGroups)
	if settings.SpringGroups == nil {
		settings.SpringGroups = make(map[string][]springRunGroup)
	}
	if len(groups) == 0 {
		delete(settings.SpringGroups, key)
	} else {
		settings.SpringGroups[key] = groups
	}
	if err = m.saveIDEToolPreferences(&settings, nil); err != nil {
		dialog.problem = err.Error()
		return
	}
	m.ide.springGroup = nil
}

func (m *editorApp) runSpringGroup(root string, group springRunGroup) {
	if m.ide.activeSpringGroup != nil {
		m.fail(errors.New(uiText("请先停止当前运行组合")))
		return
	}
	settings, err := m.javaSettings()
	if err != nil {
		m.fail(err)
		return
	}
	tasks, configs, err := resolveSpringGroup(root, group, settings.SpringRuns[springRunProjectKey(root)])
	if err != nil {
		m.fail(err)
		return
	}
	if _, _, directory := m.activeMavenConflict(tasks); directory != "" {
		m.fail(fmt.Errorf(uiText("%s 的 Maven 构建仍在运行"), directory))
		return
	}
	if title := m.unsavedBuildFile(tasks); title != "" {
		m.fail(errors.New(uiText("请先保存构建目录中有改动的文件") + " · " + title))
		return
	}
	run := &springGroupRun{name: group.Name, tabs: make(map[*mavenRunTab]*ideBuildRun, len(tasks))}
	var first *mavenRunTab
	for i, task := range tasks {
		tab := m.runMavenInvocations([]mavenTask{task}, ideBuildOptions{spring: configs[i]})
		if tab == nil || tab.run == nil {
			for _, started := range run.tabs {
				started.cancel()
			}
			if tab != nil && tab.status != "" {
				m.fail(errors.New(tab.status))
			} else {
				m.fail(errors.New(uiText("无法启动运行组合")))
			}
			return
		}
		run.tabs[tab] = tab.run
		if first == nil {
			first = tab
		}
	}
	m.ide.activeSpringGroup = run
	m.showMavenRun(first)
}

func (m *editorApp) stopSpringGroup() {
	if group := m.ide.activeSpringGroup; group != nil {
		for tab, run := range group.tabs {
			if tab.run == run {
				run.cancel()
			}
		}
	}
}

func (m *editorApp) springGroupConfigDialog(c ui.C) {
	dialog := m.ide.springGroup
	if dialog == nil {
		return
	}
	ui.ModalWith(c, &dialog.open, uiText("组合运行配置"), ui.ModalSpec{Width: 500}, func() {
		if len(dialog.groups) != 0 {
			ui.Row(c.Part("saved")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				names := make([]string, 0, len(dialog.groups))
				for _, group := range dialog.groups {
					names = append(names, group.Name)
				}
				selected := dialog.original
				ui.Select(c.Part("group"), &selected, names, func(name string) string { return name }).
					Grow(1).Label(uiText("已保存的运行组合"))
				if selected != dialog.original {
					for _, group := range dialog.groups {
						if group.Name == selected {
							dialog.load(group)
							break
						}
					}
				}
				if ui.Button(c.Part("new"), uiText("新建配置")).Ghost().Clicked() {
					c.After(func() { dialog.load(springRunGroup{}) })
				}
			})
		}
		ui.TextField(c.Part("name"), &dialog.name, uiText("组合名称"), uiText("输入组合名称")).FillWidth()
		if len(dialog.configs) < 2 {
			ui.Wrap(c, uiText("先保存至少两个 Spring Boot 运行配置。")).Muted()
		}
		ui.Scroll(c.Part("members")).FillWidth().Height(float32(min(8, len(dialog.configs))) * 30).Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				for _, config := range dialog.configs {
					checked := dialog.members[config.Name]
					if ui.Checkbox(c.Key(config.Name), &checked, config.Name).Height(29).Changed() {
						dialog.members[config.Name] = checked
					}
				}
			})
		})
		if dialog.problem != "" {
			ui.Wrap(c, dialog.problem).Muted().FillWidth()
		}
	}, func() {
		if dialog.original != "" && ui.Button(c.Part("remove"), uiText("删除配置")).Ghost().Clicked() {
			c.After(func() { m.saveSpringGroup(dialog, true) })
		}
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			dialog.open = false
		}
		if ui.Button(c.Part("save"), uiText("保存配置")).Disabled(len(dialog.configs) < 2).Clicked() {
			c.After(func() { m.saveSpringGroup(dialog, false) })
		}
	})
	if !dialog.open {
		m.ide.springGroup = nil
	}
}
