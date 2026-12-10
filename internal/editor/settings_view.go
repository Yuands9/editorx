package editor

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	settingsAppearance      = "外观"
	settingsGeneral         = "通用"
	settingsEditor          = "编辑器"
	settingsSidebar         = "侧栏"
	settingsStorage         = "存储管理"
	settingsShortcuts       = "快捷键"
	settingsAI              = "AI"
	settingsAIExternalTools = "外部工具"
	settingsPlugins         = "插件中心"
	settingsUpdate          = "更新"
	settingsOther           = "其他"
	settingsTodoX           = "TodoX 设置"
	settingsTodoXBall       = "浮球设置"
	settingsAbout           = "关于"
	settingsProject         = "项目与构建"
)

type settingSection struct {
	label, topics string
	icon          gfx.Icon
}

var settingSections = []settingSection{
	{settingsAppearance, "界面语言、简体中文、English、界面布局、界面风格、整窗配色、默认主题、颜色主题、星夜蓝、松林绿、暖砂白、薄雾紫、深浅模式、跟随系统、强调色、主题色、磨砂玻璃、高对比网格、悬浮面板、极简无边框、经典方角、背景图、背景图片、背景图透明度、壁纸、background image、wallpaper、transparency", themeIcon},
	{settingsGeneral, "默认打开模式、启动、EditorX、EditorX IDE、启用 IDE 模式、启用编辑器模式、托盘、关闭窗口、退出程序、询问保存、关闭标签时询问保存、退出时询问保存、项目树、项目树打开方式、显示隐藏文件、单击打开、双击打开、startup、tray、save confirmation、project tree open action、show hidden files", settingsIcon},
	{settingsEditor, "字体、字号、代码配色、语法高亮、Darcula、IntelliJ Classic、Monokai、Tab 缩进、自动折行、自动保存、JSON、输入时自动补全、前端实时检查、ESLint、Prettier、保存格式化、多行文件标签、标签换行、打开文件上限、自动关闭标签", codeIcon},
	{settingsSidebar, "左侧、右侧、顶部、底部、透明、显示按钮、设置按钮、模板库、本地词库、AI 翻译、密码本", leftPanelIcon},
	{settingsTodoXBall, "桌面浮球、找回浮球、浮球外观、浮球透明度、贴边自动隐藏、浮球动画", todoXBallIcon},
	{settingsStorage, "应用数据、数据目录、存储位置、文件夹、迁移、本地历史、历史版本、保存天数、版本数、占用空间、项目索引、Java 索引、缓存、清理", folderIcon},
	{settingsShortcuts, "文件、切换标签、查找替换、Ctrl、F3、自动折行、IntelliJ IDEA、VS Code、补全", keyboardIcon},
	{settingsAI, "服务商、模型配置、对话字号、AI 助手、外部工具、MCP、stdio、Streamable HTTP", aiIcon},
	{settingsPlugins, "插件、市场、Excalidraw、白板、本地开发、安装、GitHub 投稿", pluginCenterIcon},
	{settingsUpdate, "检查更新、自动检查更新、更新日志、版本历史、下载源、GitHub、CNB", updateAvailableIcon},
	{settingsAbout, "EditorX、版本、构建、运行平台、运行时、导入配置、导出配置、恢复默认配置、JSON、调试日志、Windows 打开方式、GitHub", infoIcon},
	{settingsOther, "TodoX、待办、提醒、专注、全局待办快捷键、下载", externalLinkIcon},
}

func (m *editorApp) settingsSections() []settingSection {
	sections := make([]settingSection, 0, len(settingSections)+1)
	for _, section := range settingSections {
		if supportsWindowBackdrop && section.label == settingsAppearance {
			section.topics += "、半透明窗口边框、窗口边框透明度、标题栏、translucent window frame、window frame transparency、title bar"
		}
		if m.ide != nil && section.label == settingsTodoXBall {
			sections = append(sections, settingSection{settingsProject, "项目窗口、多项目显示位置、顶栏、右侧项目面板、Java、Maven、Python、构建任务执行方式、单击执行、双击执行、运行、构建、解释器、JDK", ideBuildIcon})
		}
		if m.ide == nil && section.label == settingsStorage {
			section.topics = "应用数据、数据目录、存储位置、文件夹、迁移、本地历史、历史版本、保存天数、版本数、占用空间、缓存、清理"
		}
		sections = append(sections, section)
	}
	return sections
}

func (m *editorApp) settingsLabel(label string) string {
	if m.ide != nil && m.displayLanguage() == menuEnglish {
		switch label {
		case settingsAppearance:
			return "Appearance & Behavior"
		case settingsShortcuts:
			return "Keymap"
		case settingsSidebar:
			return "Tool Windows"
		case settingsProject:
			return "Build, Execution, Deployment"
		}
	}
	return m.menuText(label)
}

type settingsLocation struct {
	section, query string
}

type settingsPageState struct {
	open, openedLink                bool
	returnLabel                     string
	resume                          func()
	previousPages                   []settingsLocation
	aboutCopied, openWithRegistered bool
	section, problem                string
	transferNotice                  string
	transferScope, importScope      settingsScope
	importPreferences               *applicationPreferences
	restoreDefaults                 bool
	mirrorField                     ui.Field
	mirrorSaved                     string
	mirrorEdit                      bool
	debugNotice                     string
	releases                        editorReleaseHistory
	original, draft                 applicationPreferences
	customAccent                    bool
	accentField                     ui.Field
	accentSaved                     string
	query                           ui.Field
	editorPreview                   *editorPane
	fonts                           []string
	fontRequest                     *ui.EffectState[[]string, int]
	wrapTypesOpen                   bool
	tabLimitField                   ui.Field
	tabLimitSaved                   string
	shortcutEdit                    shortcutEditState
	sidebarTransparency             ui.SliderState
	backgroundTransparency          ui.SliderState
	windowFrameTransparency         ui.SliderState
	history                         localHistoryPage
	todoX                           *todoXPreferencesForm
	floatingBall                    todoXBallSettingsState
	mcp                             mcpConfigurationState
}

func (m *editorApp) openApplicationSettings() {
	m.showSettings(settingsAppearance)
}

func (m *editorApp) toggleApplicationSettings() {
	if m.appSettings.open {
		m.closeSettings()
		return
	}
	m.openApplicationSettings()
}

func (m *editorApp) showSettings(section string) {
	settings := &m.appSettings
	if settings.open && settings.section == section {
		return
	}
	if !settings.open {
		if form := m.activeTodoXSettings(); form != nil {
			form.shortcutEdit = shortcutEditState{}
		}
		vault := m.passwordVault
		returnToVault := m.leavePasswordVault()
		if m.dataDirectory == "" {
			m.dataDirectory, _ = editorDataDirectory()
		}
		preferences, err := m.applicationPreferences()
		*settings = settingsPageState{open: true, transferScope: settingsBothModes, original: preferences, draft: preferences}
		if returnToVault {
			settings.returnLabel = "返回密码本"
			settings.resume = func() {
				if m.passwordVault == vault && m.sidebarPrefs.PasswordVault {
					vault.active = true
				}
			}
		}
		if err != nil {
			settings.problem = uiText("无法读取设置：") + err.Error()
		}
		m.fileMenu, m.languageMenu = false, false
	}
	if settings.section == settingsAI {
		m.pauseAISettings()
	}
	if settings.section == settingsAIExternalTools {
		settings.mcp = mcpConfigurationState{}
	}
	if settings.section == settingsTodoX {
		settings.todoX = nil
	}
	m.leaveFloatingBallSettings()
	settings.shortcutEdit = shortcutEditState{}
	settings.aboutCopied = false
	settings.section = section
	if section == settingsAIExternalTools {
		m.loadMCPSettings()
	}
	if section == settingsAI && !m.ai.settingsEditing {
		m.reloadAISettingsPage()
	}
	if section == settingsEditor && settings.fonts == nil && settings.fontRequest == nil {
		settings.loadEditorFonts()
	}
	if section == settingsTodoX && m.todoXEnabled {
		service := m.todoWorkbench()
		if service.current == nil && service.pending == nil {
			m.submitTodoX(nil, nil)
		}
	}
	m.invalidator.Invalidate()
}

func (m *editorApp) openSettingsLink(section, query string) {
	settings := &m.appSettings
	wasOpen := settings.open
	if wasOpen && (settings.section != section || settings.query.Text() != query) {
		settings.previousPages = append(settings.previousPages, settingsLocation{settings.section, settings.query.Text()})
	}
	m.showSettings(section)
	if !wasOpen {
		settings.openedLink = true
	}
	settings.query.SetText(query)
}

func (m *editorApp) backFromSettings() {
	settings := &m.appSettings
	last := len(settings.previousPages) - 1
	if last < 0 {
		m.closeSettings()
		return
	}
	previous := settings.previousPages[last]
	settings.previousPages = settings.previousPages[:last]
	m.showSettings(previous.section)
	settings.query.SetText(previous.query)
}

func (m *editorApp) closeSettings() {
	m.leaveFloatingBallSettings()
	resume := m.appSettings.resume
	m.update.open = false
	m.plugins.guideOpen = false
	m.pauseAISettings()
	if !m.ai.settingsEditing || !m.ai.settings.dirty() {
		m.ai.settings, m.ai.settingsEditing = aiSettingsEditor{}, false
	}
	m.appSettings = settingsPageState{}
	if resume != nil {
		resume()
	} else if shell := m.tools.terminal; shell != nil && m.shellClipboardActive(shell) {
		shell.wantFocus = true
	} else if m.active != nil && m.active.search.open {
		m.active.search.focus = true
	} else {
		m.focusActiveSource()
	}
	m.invalidator.Invalidate()
}

func (m *editorApp) settingsPage(c ui.C) {
	settings, ai, editor := &m.appSettings, &m.ai, &m.ai.settings
	plugins := settings.section == settingsPlugins
	pluginDialog := plugins && m.interactionBlocked()
	todoXDetail := settings.section == settingsTodoX
	title, category := settings.section, settings.section
	if todoXDetail {
		category = settingsOther
	}
	externalTools := settings.section == settingsAIExternalTools
	if externalTools {
		category = settingsAI
	}
	aiDetail := settings.section == settingsAI && (ai.settingsEditing || editor.removePending)
	history := &settings.history
	indexes := &history.overview
	historyDetail := settings.section == settingsStorage && history.manage
	indexDetail := settings.section == settingsStorage && !historyDetail && indexes.manageIndexes
	showSearch := !aiDetail && !externalTools && !historyDetail && !indexDetail
	query := strings.ToLower(strings.TrimSpace(settings.query.Text()))
	searchSettings := query != "" && showSearch && settings.section != settingsShortcuts
	var backToParent func()
	backDisabled := false
	switch {
	case aiDetail:
		editor.updateProbe(c.Part("model-probe"))
		title = "编辑模型配置"
		if editor.original.ID == 0 {
			title = "新增模型配置"
		}
		if editor.removePending {
			title = "删除模型配置？"
		}
		backToParent = m.backToAIProfiles
	case externalTools:
		backToParent = func() { m.showSettings(settingsAI) }
	case historyDetail:
		title = "历史版本"
		backDisabled = history.action != nil
		backToParent = func() {
			history.manage = false
			history.overview = storageOverview{}
		}
	case indexDetail:
		title = "Java 项目索引"
		backDisabled = indexes.cleaning
		backToParent = func() { indexes.manageIndexes = false }
	case searchSettings:
		title = "搜索结果"
		backToParent = func() { settings.query.SetText("") }
	case settings.openedLink || len(settings.previousPages) > 0:
		backToParent = m.backFromSettings
	}
	if !plugins && !todoXDetail && !m.interactionBlocked() && !settings.history.confirm && settings.importPreferences == nil && ui.Shortcut(c, 0, "escape") {
		if settings.shortcutEdit.recording() {
			settings.shortcutEdit = shortcutEditState{}
		} else {
			c.After(m.closeSettings)
		}
	}
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Pad(10).Gap(6).Children(func() {
		ui.Row(c.Part("heading")).FillWidth().Height(36).PadX(4).Gap(7).Items(ui.Center).Children(func() {
			if !plugins && !todoXDetail && backToParent == nil {
				back := uiText("返回上一页")
				if settings.returnLabel != "" {
					back = uiText(settings.returnLabel)
				}
				if ui.Button(c.Part("settings-back"), back).Icon(settingsBackIcon).IconOnly().Ghost().Size(34, 34).Tooltip(back).Clicked() {
					c.After(m.backFromSettings)
				}
			}
			ui.Text(c, m.menuText("设置")).FontSize(18).Weight(gfx.WeightSemibold).Grow(1)
			if ui.Button(c.Part("close-settings-page"), m.menuText("关闭设置页")).Icon(closeIcon).
				IconTransform(gfx.IconTransform{Scale: 1.12}).IconOnly().Ghost().Size(34, 34).Disabled(pluginDialog).
				Tooltip(m.menuText("关闭设置") + " · Esc").Clicked() {
				c.After(m.closeSettings)
			}
		})
		ui.Row(c.Part("layout")).Grow(1).Basis(0).FillWidth().MinHeight(0).Gap(8).Children(func() {
			width := float32(164)
			if m.ide != nil {
				width = 230
			}
			m.workspacePanel(c.Part("navigation")).Width(width).Shrink(0).Pad(8).Gap(4).Children(func() {
				for _, section := range m.settingsSections() {
					label := m.settingsLabel(section.label)
					row := ui.Row(c.Part("category").Key(section.label)).FillWidth().Height(38).
						PadX(12).Gap(9).Items(ui.Center).Radius(10)
					selected := section.label == category
					if selected {
						row.Background(m.theme.Secondary)
					}
					row.HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected, Disabled: pluginDialog}).
						Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover))
					row.Children(func() {
						iconColor, textColor := m.theme.MutedForeground, m.theme.Foreground
						if selected {
							iconColor, textColor = m.theme.Ring, m.theme.SecondaryForeground
						}
						ui.Icon(c, section.icon).Size(16, 16).Color(iconColor)
						text := ui.Text(c, label).FontSize(14).Color(textColor).Grow(1).MinWidth(0).Ellipsis()
						if selected {
							text.Weight(gfx.WeightSemibold)
						}
					})
					if row.Clicked() {
						c.After(func() {
							if todoXDetail && len(settings.previousPages) > 0 {
								settings.previousPages = settings.previousPages[:len(settings.previousPages)-1]
							}
							settings.openedLink = false
							settings.query.SetText("")
							if section.label == settingsPlugins {
								m.openPluginCenter()
							} else {
								m.showSettings(section.label)
							}
						})
					}
				}
			})
			if plugins {
				m.pluginCenterPage(c.Part("plugin-center"))
				return
			}
			m.workspaceReadingPanel(c.Part("content")).Grow(1).Pad(16).Gap(10).Children(func() {
				if todoXDetail {
					wide := c.Bounds().Width-width-2*toolRailWidth >= 660
					m.todoXPreferences(c.Part("todox"), &settings.todoX, false, wide)
					return
				}
				if showSearch {
					ui.Row(c.Part("search-bar")).FillWidth().MaxWidth(1020).Height(36).PadX(10).Gap(5).
						Items(ui.Center).Radius(10).Background(m.theme.Card.WithAlpha(.78)).Children(func() {
						ui.Icon(c, searchIcon).Size(16, 16).Color(m.theme.MutedForeground)
						label := m.menuText("搜索设置")
						if settings.section == settingsShortcuts {
							label = uiText("搜索快捷键")
						}
						ui.TextFieldBase(c.Part("search"), &settings.query, label, label).Grow(1).Height(32)
					})
				}
				if backToParent != nil {
					ui.Row(c.Part("detail-heading")).FillWidth().MaxWidth(1020).PadRight(8).Height(38).Gap(8).Items(ui.Center).Children(func() {
						if settingsBackButton(c.Part("back"), backDisabled).Clicked() {
							c.After(backToParent)
						}
						ui.Text(c, m.settingsLabel(title)).FontSize(m.theme.Metrics.FontSizeL).Bold().Grow(1).MinWidth(0).Ellipsis()
						if aiDetail {
							m.aiSettingsActions(c.Part("profile-actions"))
						}
						if indexDetail && indexes.ready {
							ui.Text(c.Part("index-size"), historySize(indexes.usage.indexes)).FontSize(14).Bold().Shrink(0)
						}
					})
				} else {
					ui.Text(c, m.settingsLabel(title)).FontSize(m.theme.Metrics.FontSizeL).Bold().Height(32)
				}
				body := ui.Scroll(c.Part("options").Key(title)).FillWidth().Grow(1).Basis(0).MinHeight(0).Scrollbars()
				if settings.section == settingsAI && editor.scrollTop {
					body.ScrollState().ScrollTo(0)
					editor.scrollTop = false
				}
				submitted := false
				body.Children(func() {
					ui.Column(c.Part("settings-options")).FillWidth().MaxWidth(1020).PadRight(8).Gap(12).Children(func() {
						if searchSettings {
							m.settingsSearchResults(c, query)
							return
						}
						switch settings.section {
						case settingsAppearance:
							m.appearanceSettings(c)
						case settingsGeneral:
							m.generalSettings(c)
						case settingsEditor:
							m.editorSettings(c)
						case settingsSidebar:
							m.sidebarSettings(c)
						case settingsStorage:
							m.localHistorySettings(c)
						case settingsProject:
							m.ideProjectSettings(c)
						case settingsShortcuts:
							m.shortcutSettings(c, query)
						case settingsAI:
							m.aiSettingsContent(c, &submitted)
						case settingsAIExternalTools:
							m.mcpSettings(c.Part("external-tools"))
						case settingsUpdate:
							m.updateSettings(c)
						case settingsOther:
							m.todoXSettings(c.Part("todox"))
						case settingsTodoXBall:
							m.floatingBallSettings(c.Part("floating-ball"))
						case settingsAbout:
							m.aboutSettings(c)
						}
					})
				})
				if settings.problem != "" {
					ui.Wrap(c, settings.problem).FillWidth().FontSize(12).Color(m.theme.Danger)
				}
				if submitted {
					c.After(m.finishAIProfile)
				}
			})
		})
	})
	m.configurationImportDialog(c.Part("configuration-import"))
}

func (m *editorApp) settingsSearchResults(c ui.C, query string) {
	found := false
	for _, section := range m.settingsSections() {
		label := m.settingsLabel(section.label)
		topics := m.menuText(section.topics)
		shortcutSearch := section.label == settingsShortcuts && m.hasMatchingShortcut(query)
		if !shortcutSearch && !strings.Contains(strings.ToLower(label+" "+topics+" "+section.label+" "+section.topics), query) {
			continue
		}
		found = true
		m.applicationSetting(c.Key(section.label), label, topics, func() {
			if ui.Button(c, m.menuText("打开 ")+label).Ghost().Clicked() {
				c.After(func() {
					nextQuery := ""
					if shortcutSearch {
						nextQuery = m.appSettings.query.Text()
					}
					m.openSettingsLink(section.label, nextQuery)
				})
			}
		})
	}
	if !found {
		ui.Text(c, m.menuText("没有匹配的设置")).Muted().FontSize(13)
	}
}

func (m *editorApp) generalSettings(c ui.C) {
	draft := &m.appSettings.draft
	m.companionModeSettings(c.Part("companion-mode"))
	modeLabel := m.menuText("默认打开模式")
	modeOptions := []string{draft.effectiveOpenMode()}
	if draft.modeEnabled(false) && draft.modeEnabled(true) {
		modeOptions = []string{textOpenMode, ideOpenMode}
	}
	m.applicationSetting(c.Part("file-open-mode"), modeLabel,
		m.menuText("启动 EditorX 或用它打开文件时使用。"), func() {
			if ui.Select(c.Part("mode"), &draft.OpenMode, modeOptions, func(value string) string {
				if value == ideOpenMode {
					return applicationIDEName
				}
				return applicationName
			}).Label(modeLabel).Width(160).Height(34).Shrink(0).Disabled(len(modeOptions) == 1).Changed() {
				c.After(m.saveApplicationSettings)
			}
		})
	if m.applicationSettingSwitch(c.Part("show-tray"), m.menuText("显示系统托盘图标"),
		m.menuText("点击托盘图标恢复窗口，右键可打开设置或退出。"), &draft.ShowTrayIcon) {
		c.After(m.saveApplicationSettings)
	}
	if m.applicationSettingSwitch(c.Part("close-action"), m.menuText("关闭最后一个窗口时退出程序"),
		m.menuText("关闭此项后，关闭最后一个窗口会隐藏到后台。再次打开 EditorX 可以唤回窗口。"), &draft.ExitOnClose) {
		c.After(m.saveApplicationSettings)
	}
	ask := !draft.SkipSaveConfirmation
	if m.applicationSettingSwitch(c.Part("save-confirmation"), m.menuText("关闭标签时询问保存"),
		m.menuText("关闭询问后，关闭有修改的标签会自动保存。未命名文件会先选择保存位置。"), &ask) {
		draft.SkipSaveConfirmation = !ask
		c.After(m.saveApplicationSettings)
	}
	askOnExit := !draft.SkipExitSaveConfirmation
	if m.applicationSettingSwitch(c.Part("exit-save-confirmation"), m.menuText("退出时询问保存"),
		m.menuText("关闭询问后，退出时会保留未保存的草稿，下次打开时可恢复。"), &askOnExit) {
		draft.SkipExitSaveConfirmation = !askOnExit
		c.After(m.saveApplicationSettings)
	}

	ui.Text(c, uiText("项目树")).Bold().FontSize(14)
	m.applicationSetting(c.Part("project-open-action"), uiText("项目树打开方式"), uiText("双击模式下，单击选中项目树中的文件或目录。"), func() {
		double := draft.Sidebar.projectDoubleClick(m.ide != nil)
		if ui.Select(c.Part("open-action"), &double, []bool{false, true}, func(value bool) string {
			if value {
				return uiText("双击打开")
			}
			return uiText("单击打开")
		}).Label(uiText("项目树打开方式")).Width(136).Height(32).Changed() {
			draft.Sidebar.ProjectOpenAction = "single"
			if double {
				draft.Sidebar.ProjectOpenAction = "double"
			}
			c.After(m.saveApplicationSettings)
		}
	})
	if m.applicationSettingSwitch(c.Part("show-hidden-files"), uiText("显示隐藏文件"),
		uiText("在项目树中显示点号开头或标记为隐藏的项。"), &draft.Sidebar.ShowHiddenProjectFiles) {
		c.After(m.saveApplicationSettings)
	}
}

func (m *editorApp) appearanceSettings(c ui.C) {
	draft := &m.appSettings.draft
	language := draft.MenuLanguage
	label := uiText("界面语言")
	m.applicationSetting(c.Part("interface-language"), label, uiText("修改当前模式的显示语言。"), func() {
		ui.Select(c, &language, menuLanguages[:], menuLanguage.name).Label(label).Width(142).Height(32)
	})
	if language != draft.MenuLanguage {
		c.After(func() {
			draft.MenuLanguage = language
			m.saveApplicationSettings()
		})
	}
	m.workbenchAppearanceSettings(c.Part("workbench"))
	m.workbenchBackgroundSettings(c.Part("background"))
}

func (m *editorApp) workbenchAppearanceSettings(c ui.C) {
	settings := &m.appSettings
	draft := &settings.draft

	layout := uiText("界面布局")
	m.applicationSetting(c.Part("layout"), layout, uiText("调整面板、标签和工具栏的样式，适用于编辑器和 IDE。"), func() {
		if ui.Select(c.Part("layout-picker"), &draft.WorkbenchStyle, workbenchStyles, workbenchStyleLabel).
			Label(layout).Width(160).Height(34).Shrink(0).Changed() {
			c.After(m.saveApplicationSettings)
		}
	})
	if supportsWindowBackdrop {
		title := uiText("半透明窗口边框")
		description := uiText("调节标题栏、窗口边缘、面板间隙和状态栏的透明度。0% 为实色，100% 显示完整磨砂效果。")
		if usesMacGlass {
			description = uiText("调节标题栏、侧栏和窗口边缘等区域的磨砂透明度。0% 为实色，100% 为完整磨砂效果。")
		}
		m.applicationSetting(c.Part("translucent-frame"), title,
			description, func() {
				label := uiText("窗口边框透明度")
				slider := &settings.windowFrameTransparency
				if slider.ID.IsZero() {
					slider.Value = float32(draft.WindowFrameTransparency)
				}
				disabled := !draft.TranslucentWindowFrame || !m.backdropActive
				changed := ui.Slider(c.Part("percent"), slider).Range(0, 100).Step(1).Width(138).Height(25).
					Label(label).Disabled(disabled).Changed()
				if changed {
					draft.WindowFrameTransparency = int(slider.Value)
				}
				value := ui.Text(c.Part("value"), fmt.Sprintf("%d%%", draft.WindowFrameTransparency)).FontSize(12).Width(36)
				if disabled {
					value.Color(m.theme.MutedForeground)
				}
				toggle := ui.Switch(c.Part("enable"), &draft.TranslucentWindowFrame, "").Label(title)
				if draft.TranslucentWindowFrame && !m.backdropActive {
					hint := "Windows 当前未提供透明效果。请检查系统的透明效果和节能设置。"
					if runtime.GOOS == "darwin" {
						hint = "请在系统设置的“辅助功能 → 显示”中检查“减少透明度”。"
					}
					toggle.Tooltip(uiText(hint))
				}
				if toggle.Changed() {
					c.After(m.saveApplicationSettings)
				}
				if slider.Dragging() || draft.WindowFrameTransparency == settings.original.WindowFrameTransparency {
					return
				}
				if !changed {
					c.After(m.saveApplicationSettings)
				} else if m.post != nil {
					m.post(m.saveApplicationSettings)
				} else {
					m.saveApplicationSettings()
				}
			})
	}

	palette := uiText("整窗配色")
	m.applicationSetting(c.Part("palette"), palette, uiText("更换当前模式的编辑区和面板配色，随深浅模式切换。"), func() {
		if ui.Select(c.Part("palette-picker"), &draft.WorkbenchPalette, workbenchPaletteIDs, workbenchPaletteLabel).
			Label(palette).Width(160).Height(34).Shrink(0).Changed() {
			c.After(m.saveApplicationSettings)
		}
	})

	m.applicationSetting(c.Part("tone"), uiText("深浅模式"), uiText("设置当前模式使用深色、浅色或跟随系统。"), func() {
		ui.Row(c.Part("tone-options")).Gap(5).Items(ui.Center).Shrink(0).Children(func() {
			for _, option := range themeOptions {
				button := ui.Button(c.Part("tone").Key(option.id), m.menuText(option.label)).
					Ghost().MinWidth(50).PadX(9).Height(34).Shrink(0)
				if option.id == draft.Theme {
					button.Secondary()
				}
				if button.Clicked() {
					draft.Theme = option.id
					c.After(m.saveApplicationSettings)
				}
			}
		})
	})

	if settings.accentSaved != draft.WorkbenchAccent {
		settings.accentField.SetText(draft.WorkbenchAccent)
		settings.accentField.Invalid = false
		settings.accentSaved = draft.WorkbenchAccent
	}
	m.applicationSetting(c.Part("accent"), uiText("强调色"), uiText("用于选中标签、主按钮和焦点描边。"), func() {
		ui.Row(c.Part("accent-controls")).Gap(6).Items(ui.Center).Shrink(0).Children(func() {
			followPalette := ui.Button(c.Part("use-palette"), uiText("默认配色")).Ghost().Height(34).Shrink(0)
			if draft.WorkbenchAccent == "" {
				followPalette.Secondary()
			}
			if followPalette.Clicked() {
				settings.customAccent = false
				draft.WorkbenchAccent = ""
				c.After(m.saveApplicationSettings)
			}
			for _, accent := range workbenchAccents {
				label := workbenchAccentLabel(accent)
				swatch := ui.ColorSwatch(c.Part("swatch").Key(accent), workbenchAccentColor(accent), draft.WorkbenchAccent == accent, label).
					Size(23, 23).Flush().Tooltip(label + " " + accent)
				if swatch.Clicked() {
					settings.customAccent = false
					draft.WorkbenchAccent = accent
					c.After(m.saveApplicationSettings)
				}
			}
			customSelected := draft.WorkbenchAccent != "" && !slices.Contains(workbenchAccents[:], draft.WorkbenchAccent)
			if customSelected {
				ui.Slot(c.Part("custom-swatch")).Size(14, 14).Radius(4).Border(1, m.theme.Border).
					Background(workbenchAccentColor(draft.WorkbenchAccent))
			}
			custom := ui.Button(c.Part("toggle-custom"), uiText("自定义")).Ghost().Height(34).Shrink(0)
			if settings.customAccent || customSelected {
				custom.Secondary()
			}
			if custom.Clicked() {
				settings.customAccent = !settings.customAccent
				settings.accentField.SetText(draft.WorkbenchAccent)
				settings.accentField.Invalid = false
			}
		})
	})
	if settings.customAccent {
		label := uiText("自定义强调色")
		m.applicationSetting(c.Part("custom"), label, uiText("输入六位十六进制颜色，例如 #3578E5。"), func() {
			ui.Row(c.Part("custom-controls")).Gap(6).Items(ui.Center).Children(func() {
				field := &settings.accentField
				input := ui.TextField(c.Part("hex"), field, label, "#RRGGBB").Width(105).Height(34)
				if input.Changed() {
					field.Invalid = false
				}
				apply := ui.Button(c.Part("apply"), uiText("应用强调色")).Secondary().Height(34)
				if input.Submitted() || apply.Clicked() {
					color := normalizeWorkbenchAccent(field.Text())
					field.Invalid = color == ""
					if !field.Invalid {
						field.SetText(color)
						draft.WorkbenchAccent = color
						c.After(m.saveApplicationSettings)
					}
				}
			})
		})
	}
}

func (m *editorApp) applicationSetting(c ui.C, title, description string, control func()) {
	row := ui.Row(c).FillWidth().PadX(14).PadY(8).Gap(16).Items(ui.Center)
	if m.workbenchStyle != flushWorkbench {
		m.workbenchFrame(row, min(12, m.theme.Metrics.RadiusSurface)).Background(m.theme.Card.WithAlpha(.36))
	}
	row.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, title).FontSize(14).Bold()
			ui.Wrap(c, description).FillWidth().FontSize(12).Color(m.theme.MutedForeground)
		})
		control()
	})
}

func (m *editorApp) applicationSettingSwitch(c ui.C, title, description string, enabled *bool) bool {
	var changed bool
	m.applicationSetting(c, title, description, func() {
		changed = ui.Switch(c, enabled, "").Label(title).Changed()
	})
	return changed
}

func settingsSwitchRow(c ui.C, title string, enabled *bool) bool {
	title = uiText(title)
	var changed bool
	ui.Row(c).FillWidth().Height(30).PadX(4).Gap(8).Items(ui.Center).Children(func() {
		label := ui.Text(c, title).Grow(1).MinWidth(0).Ellipsis().FontSize(13)
		control := ui.Switch(c, enabled, "").Label(title).Shrink(0)
		label.LabelFor(control.N().ID)
		changed = control.Changed()
	})
	return changed
}
