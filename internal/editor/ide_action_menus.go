package editor

import (
	"slices"

	"github.com/vivaui/viva/ui"
)

func (m *editorApp) ideCodeActions(c ui.C, menu *ui.MenuItems) {
	kind := m.activeIDEProjectType()
	if kind&ideProjectJava != 0 {
		menu.Sub("Java", func(items *ui.MenuItems) { m.javaCodeMenu(c, items) })
	}
	if m.mybatisXMLTab(m.active) && m.projectRoot(m.active.doc.path) != "" {
		if menu.Item(uiText("跳到 Java Mapper 方法")).Keys(0, "f12").Clicked() {
			c.After(func() { m.requestJavaSource("mapper-definition") })
		}
	}
	if kind&ideProjectPython != 0 || m.ide.python.debug.state.session != nil {
		menu.Sub("Python", func(items *ui.MenuItems) { m.pythonCodeMenu(c, items) })
	}
	if kind&ideProjectFrontend != 0 || m.frontendTab(m.active) {
		menu.Sub(uiText("前端"), func(items *ui.MenuItems) { m.frontendCodeMenu(c, items) })
	}
	if kind&(ideProjectJava|ideProjectPython|ideProjectFrontend) == 0 &&
		m.ide.python.debug.state.session == nil && !m.frontendTab(m.active) {
		menu.Item(uiText("打开源码文件以使用语言功能")).Disabled(true)
	}
}

func (m *editorApp) ideBuildActions(c ui.C, menu *ui.MenuItems) {
	if m.ideToolAvailable(ideMaven) && menu.Item("Maven").Icon(mavenToolIcon).Clicked() {
		c.After(func() { m.showIDETool(ideMaven) })
	}
	if menu.Item(uiText("构建任务…")).Icon(ideBuildIcon).Disabled(m.ide.build.run != nil && m.ide.build.run.python).Clicked() {
		c.After(func() {
			m.ide.build.mavenConsole = false
			m.ide.build.open, m.ide.build.python, m.ide.build.refresh, m.ide.build.preferNode = true, false, true, false
			m.showIDETool(ideBuild)
		})
	}
}

func (m *editorApp) ideRunButton(c ui.C, blocked bool) {
	kind := m.activeIDEProjectType()
	root := m.currentToolbarProject()
	java := root != "" && kind&ideProjectJava != 0
	python := kind&ideProjectPython != 0 || m.ide.python.debug.state.session != nil
	frontend := kind&ideProjectFrontend != 0 || m.frontendTab(m.active)
	state := &m.workspaceToolbar
	if java || python || frontend || m.ide.activeSpringGroup != nil {
		var configured []springRunConfig
		var groups []springRunGroup
		if java {
			settings := m.ide.java.settings
			if m.desktop != nil {
				if tools := m.desktop.preferences.ideTools(); tools != nil && tools.Java != nil {
					settings = *tools.Java
				}
			}
			key := springRunProjectKey(root)
			configured, groups = settings.SpringRuns[key], settings.SpringGroups[key]
		}
		icon := runTaskIcon
		if len(configured) != 0 {
			selected := state.springRuns[springRunProjectKey(root)]
			index := slices.IndexFunc(configured, func(config springRunConfig) bool { return config.Name == selected })
			config := configured[max(0, index)]
			if ui.Button(c.Part("run-selected"), config.Name).Icon(runTaskIcon).Secondary().Height(27).MaxWidth(166).
				Radius(5).Tooltip(uiText("运行") + " · " + config.Name).Disabled(blocked).Clicked() {
				c.After(func() { m.runSpringBoot(root, config) })
			}
			icon = chevronDownIcon
		}
		run := ui.Button(c.Part("run-actions"), uiText("运行")).Icon(icon).Ghost().Height(27).Radius(5).Shrink(0).Disabled(blocked)
		if len(configured) != 0 {
			run.IconOnly().Size(27, 27).Tooltip(uiText("选择运行配置"))
		}
		if run.Clicked() {
			state.runMenu = !state.runMenu
		}
		ui.Menu(c, run, &state.runMenu, func(menu *ui.MenuItems) {
			if group := m.ide.activeSpringGroup; group != nil {
				if menu.Item(uiText("停止运行组合") + " · " + group.name).Icon(stopExpandingIcon).Clicked() {
					c.After(m.stopSpringGroup)
				}
				menu.Separator()
			}
			if java {
				for _, config := range configured {
					if menu.Item(config.Name).Icon(runTaskIcon).Clicked() {
						c.After(func() { m.runSpringBoot(root, config) })
					}
				}
				if len(configured) > 0 {
					selected := state.springRuns[springRunProjectKey(root)]
					index := slices.IndexFunc(configured, func(config springRunConfig) bool { return config.Name == selected })
					config := configured[max(0, index)]
					if menu.Item(uiText("调试 Spring Boot") + " · " + config.Name).Icon(ideDebugIcon).Clicked() {
						c.After(func() { m.debugSpringBoot(root, config) })
					}
				}
				if menu.Item(uiText("Java 调试…")).Icon(ideDebugIcon).Clicked() {
					c.After(m.showJavaDebug)
				}
				if menu.Item(uiText("Spring Boot 运行配置…")).Icon(settingsIcon).Clicked() {
					c.After(m.openSpringRuns)
				}
				for _, group := range groups {
					if menu.Item(uiText("运行组合") + " · " + group.Name).Icon(runTaskIcon).
						Disabled(m.ide.activeSpringGroup != nil).Clicked() {
						c.After(func() { m.runSpringGroup(root, group) })
					}
				}
				if menu.Item(uiText("组合运行配置…")).Icon(settingsIcon).Clicked() {
					c.After(m.openSpringGroups)
				}
				if python || frontend {
					menu.Separator()
				}
			}
			if python {
				if menu.Item(uiText("Python 运行")).Icon(runTaskIcon).Clicked() {
					c.After(m.togglePythonRun)
				}
				if menu.Item(uiText("Python 调试")).Icon(ideDebugIcon).Clicked() {
					c.After(m.showPythonDebug)
				}
			}
			if frontend {
				if menu.Item(uiText("运行项目脚本…")).Icon(runTaskIcon).
					Disabled(m.ide.build.run != nil && m.ide.build.run.python).Clicked() {
					c.After(m.openIDEFrontend)
				}
				if menu.Item(uiText("浏览器调试")).Icon(ideDebugIcon).Keys(0, "f5").Clicked() {
					c.After(m.showBrowserDebug)
				}
				if menu.Item(uiText("切换浏览器断点")).Keys(0, "f9").Disabled(!m.frontendTab(m.active)).Clicked() {
					c.After(func() { m.toggleIDEBreakpoint(m.active, &m.ide.browser.state) })
				}
			}
			if menu.Item(uiText("运行环境…")).Icon(settingsIcon).Clicked() {
				c.After(m.openIDERuntimeEnvironment)
			}
		})
	}
}
