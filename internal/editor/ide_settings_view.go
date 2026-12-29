package editor

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (m *editorApp) ideProjectSettings(c ui.C) {
	draft := &m.appSettings.draft
	label := m.menuText("打开项目")
	m.applicationSetting(c.Part("open-policy"), label, m.menuText("已有项目时，选择在哪里打开新项目。"), func() {
		if ui.Select(c.Part("policy"), &draft.ProjectWindow, []string{"", "current", "new"}, func(policy string) string {
			switch policy {
			case "current":
				return m.menuText("在当前窗口添加")
			case "new":
				return m.menuText("在新窗口打开")
			default:
				return m.menuText("每次询问")
			}
		}).Label(label).Width(165).Height(32).Changed() {
			c.After(m.saveApplicationSettings)
		}
	})
	label = uiText("多项目显示位置")
	m.applicationSetting(c.Part("project-placement"), label, uiText("在顶栏切换项目，或在右侧项目面板中同时查看全部项目。"), func() {
		if ui.Select(c.Part("placement"), &draft.Sidebar.ProjectsOnRight, []bool{false, true}, func(right bool) string {
			if right {
				return uiText("右侧项目面板")
			}
			return uiText("顶栏")
		}).Label(label).Width(165).Height(32).Changed() {
			c.After(m.saveApplicationSettings)
		}
	})
	label = uiText("构建任务执行方式")
	m.applicationSetting(c.Part("build-action"), label, uiText("用于 Maven 目标、构建任务和运行脚本。"), func() {
		if ui.Select(c.Part("action"), &draft.Sidebar.BuildAction, []string{"", "single", "double"}, func(value string) string {
			switch value {
			case "single":
				return uiText("单击执行")
			case "double":
				return uiText("双击执行")
			default:
				return uiText("默认")
			}
		}).Label(label).Width(165).Height(32).Changed() {
			c.After(m.saveApplicationSettings)
		}
	})
	m.applicationSetting(c.Part("jdk"), uiText("JDK 设置"), uiText("选择编译、测试和打包使用的 JDK。"), func() {
		if ui.Button(c.Part("configure"), uiText("配置 JDK")).Secondary().Height(32).Clicked() {
			c.After(m.openIDEJavaSettings)
		}
	})
	m.applicationSetting(c.Part("maven"), uiText("Maven 设置"), uiText("选择 Maven 安装目录，并查看或修改 settings.xml 和本地仓库。"), func() {
		if ui.Button(c.Part("configure"), uiText("配置 Maven")).Secondary().Height(32).Clicked() {
			c.After(m.openIDEMavenSettings)
		}
	})
	m.applicationSetting(c.Part("runtime-environment"), uiText("运行环境"), uiText("查看和修改项目使用的运行工具路径。"), func() {
		if settingsAction(c.Part("view"), uiText("配置运行环境")).Icon(settingsIcon).Clicked() {
			c.After(m.openIDERuntimeEnvironment)
		}
	})
	root, _ := m.pythonContext()
	m.applicationSetting(c.Part("python"), m.menuText("Python 解释器"), m.menuText("为当前项目选择解释器和运行配置。"), func() {
		if ui.Button(c.Part("configure"), m.menuText("运行配置")).Secondary().Height(32).Disabled(root == "").Clicked() {
			c.After(func() { m.openIDEPythonConfig(root) })
		}
	})
}

var ideRailIconTransform = gfx.IconTransform{Scale: 1.15}

func (m *editorApp) ideSidebarTools(c ui.C, edge string, lower, blocked bool) {
	p := m.sidebarPrefs
	for _, item := range []struct {
		edge, label              string
		icon                     gfx.Icon
		hidden, active, disabled bool
		run                      func()
	}{
		{m.projectPanelEdge(), "项目工具窗口", folderIcon, p.HideProject, m.projectPanelVisible() && !m.appSettings.open, false, m.toggleFiles},
		{"left", "Commit", gitCommitIcon, p.HideCommit, m.tools.gitOpen && m.ide.gitCommitRail && m.tools.git.stashPage == "", false, func() {
			if m.tools.gitOpen && m.ide.gitCommitRail && m.tools.git.stashPage == "" && !m.vaultActive() {
				m.useTool("Git")
				return
			}
			m.openGitCommitPanel()
		}},
		{"left", "在文件中查找", searchIcon, p.HideSearch, false, false, func() { m.openDirectorySearch(m.currentToolbarProject()) }},
		{"left", "版本控制", gitBranchIcon, p.HideGit, m.tools.gitOpen && (!m.ide.gitCommitRail || m.tools.git.stashPage != ""), false, func() {
			if m.tools.gitOpen && m.ide.gitCommitRail && !m.vaultActive() {
				m.ide.gitCommitRail = false
				return
			}
			m.useTool("Git")
		}},
		{"right", "结构", codeIcon, p.HideStructure, m.ide.java.structureOpen && m.javaTab(m.active), !m.javaTab(m.active) || m.editorSplit != nil, m.toggleJavaStructure},
	} {
		if item.hidden || item.edge != edge || lower != (item.label == "版本控制") {
			continue
		}
		label := m.menuText(item.label)
		button := ui.Button(c.Key(item.label), label).Icon(item.icon).IconTransform(ideRailIconTransform).IconOnly().Ghost().Size(32, 34).
			Tooltip(label).Disabled(item.disabled || blocked)
		if item.active {
			button.Secondary()
		}
		if button.Clicked() {
			c.After(func() {
				wasSettings := m.appSettings.open
				m.closeSettings()
				if wasSettings && item.label == "项目工具窗口" && m.showFiles {
					return
				}
				item.run()
			})
		}
	}
}
