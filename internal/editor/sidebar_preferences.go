package editor

import (
	"fmt"

	"github.com/vivaui/viva/ui"
)

type sidebarPreferences struct {
	Hidden                 bool   `json:"hidden,omitempty"`
	ShowHiddenProjectFiles bool   `json:"showHiddenProjectFiles,omitempty"`
	ProjectOpenAction      string `json:"projectOpenAction,omitempty"`
	BuildAction            string `json:"buildAction,omitempty"`
	Transparent            bool   `json:"transparent,omitempty"`
	Transparency           int    `json:"transparency,omitempty"`
	Position               string `json:"position,omitempty"`
	HideSave               bool   `json:"hideSave,omitempty"`
	HideSearch             bool   `json:"hideSearch,omitempty"`
	HideWrap               bool   `json:"hideWrap,omitempty"`
	ShowTodoX              bool   `json:"showTodoX"`
	HideAI                 bool   `json:"hideAI,omitempty"`
	HideProject            bool   `json:"hideProject,omitempty"`
	ProjectsOnRight        bool   `json:"projectsOnRight,omitempty"`
	HideStructure          bool   `json:"hideStructure,omitempty"`
	HideGit                bool   `json:"hideGit,omitempty"`
	HideCommit             bool   `json:"hideCommit,omitempty"`
	HiddenIDETools         uint16 `json:"hiddenIdeTools,omitempty"`
	HideTerminal           bool   `json:"hideTerminal,omitempty"`
	HideTheme              bool   `json:"hideTheme,omitempty"`
	HideSettings           bool   `json:"hideSettings,omitempty"`
	Templates              bool   `json:"templates"`
	PasswordVault          bool   `json:"passwordVault"`
}

func defaultSidebarPreferences() sidebarPreferences {
	return sidebarPreferences{Position: "right", ShowTodoX: true, Templates: true, PasswordVault: true}
}

func (preferences sidebarPreferences) normalized() sidebarPreferences {
	switch preferences.Position {
	case "left", "right", "top", "bottom":
	default:
		preferences.Position = "right"
	}
	if preferences.ProjectOpenAction != "single" && preferences.ProjectOpenAction != "double" {
		preferences.ProjectOpenAction = ""
	}
	if preferences.BuildAction != "single" && preferences.BuildAction != "double" {
		preferences.BuildAction = ""
	}
	return preferences
}

func (preferences sidebarPreferences) transparencyPercent() int {
	if preferences.Transparency == 0 {
		return 100
	}
	return min(100, max(1, preferences.Transparency))
}

func (preferences sidebarPreferences) projectDoubleClick(ide bool) bool {
	return preferences.ProjectOpenAction == "double" || preferences.ProjectOpenAction == "" && ide
}

func (preferences sidebarPreferences) horizontal() bool {
	return preferences.Position == "top" || preferences.Position == "bottom"
}

func (preferences sidebarPreferences) withChanges(before, after sidebarPreferences) sidebarPreferences {
	if before.Hidden != after.Hidden {
		preferences.Hidden = after.Hidden
	}
	if before.ShowHiddenProjectFiles != after.ShowHiddenProjectFiles {
		preferences.ShowHiddenProjectFiles = after.ShowHiddenProjectFiles
	}
	if before.ProjectOpenAction != after.ProjectOpenAction {
		preferences.ProjectOpenAction = after.ProjectOpenAction
	}
	if before.BuildAction != after.BuildAction {
		preferences.BuildAction = after.BuildAction
	}
	if before.Transparent != after.Transparent {
		preferences.Transparent = after.Transparent
	}
	if before.Transparency != after.Transparency {
		preferences.Transparency = after.Transparency
	}
	if before.Position != after.Position {
		preferences.Position = after.Position
	}
	if before.HideSave != after.HideSave {
		preferences.HideSave = after.HideSave
	}
	if before.HideSearch != after.HideSearch {
		preferences.HideSearch = after.HideSearch
	}
	if before.HideWrap != after.HideWrap {
		preferences.HideWrap = after.HideWrap
	}
	if before.ShowTodoX != after.ShowTodoX {
		preferences.ShowTodoX = after.ShowTodoX
	}
	if before.HideAI != after.HideAI {
		preferences.HideAI = after.HideAI
	}
	if before.HideProject != after.HideProject {
		preferences.HideProject = after.HideProject
	}
	if before.ProjectsOnRight != after.ProjectsOnRight {
		preferences.ProjectsOnRight = after.ProjectsOnRight
	}
	if before.HideStructure != after.HideStructure {
		preferences.HideStructure = after.HideStructure
	}
	if before.HideGit != after.HideGit {
		preferences.HideGit = after.HideGit
	}
	if before.HideCommit != after.HideCommit {
		preferences.HideCommit = after.HideCommit
	}
	changedTools := before.HiddenIDETools ^ after.HiddenIDETools
	preferences.HiddenIDETools = preferences.HiddenIDETools&^changedTools | after.HiddenIDETools&changedTools
	if before.HideTerminal != after.HideTerminal {
		preferences.HideTerminal = after.HideTerminal
	}
	if before.HideTheme != after.HideTheme {
		preferences.HideTheme = after.HideTheme
	}
	if before.HideSettings != after.HideSettings {
		preferences.HideSettings = after.HideSettings
	}
	if before.Templates != after.Templates {
		preferences.Templates = after.Templates
	}
	if before.PasswordVault != after.PasswordVault {
		preferences.PasswordVault = after.PasswordVault
	}
	return preferences.normalized()
}

func (m *editorApp) applySidebarPreferences(preferences sidebarPreferences) {
	preferences = preferences.normalized()
	if m.ide != nil {
		preferences.Position = "right"
	}
	if preferences.horizontal() && m.sidebarPrefs.Position != preferences.Position {
		ratio := float32(.64)
		if preferences.Position == "top" {
			ratio = .36
		}
		m.toolDockSplit = ui.SplitterState{Ratio: ratio}
	}
	if !preferences.horizontal() && m.sidebarSplitOnLeft != (preferences.Position == "left") {
		m.sidebarSplitOnLeft = preferences.Position == "left"
		splits := []*ui.SplitterState{&m.aiEditorSplit}
		if m.ide == nil {
			splits = append(splits, &m.tools.gitSplit)
		}
		if m.passwordVault != nil {
			splits = append(splits, &m.passwordVault.split)
		}
		if m.translation != nil {
			splits = append(splits, &m.translation.split)
		}
		if m.templatePanel != nil {
			splits = append(splits, &m.templatePanel.split)
		}
		if m.todoPanel != nil && m.ide == nil {
			splits = append(splits, &m.todoPanel.split)
		}
		for _, split := range splits {
			if split.Ratio != 0 {
				split.Ratio = 1 - split.Ratio
				split.Pos = 0
			}
		}
	}
	if m.sidebarPrefs.Templates && !preferences.Templates {
		m.templatePanel = nil
	}
	if m.sidebarPrefs.Transparency != preferences.Transparency {
		m.appSettings.sidebarTransparency.Value = float32(preferences.transparencyPercent())
	}
	m.sidebarPrefs = preferences
	m.syncProjectTreeScope()
	if tree := m.workspace; tree != nil && tree.showHidden != preferences.ShowHiddenProjectFiles {
		m.stopProjectExpansion()
		tree.showHidden = preferences.ShowHiddenProjectFiles
		tree.selectedPath = ""
		for _, root := range tree.roots {
			folders := append(expandedProjectFolders(root), root.pendingExpanded...)
			tree.queueDirectory(root, folders, "")
		}
	}
}

func (m *editorApp) activeAssetSplit() *ui.SplitterState {
	if m.vaultActive() {
		return &m.passwordVault.split
	}
	if m.tools.gitOpen {
		return &m.tools.gitSplit
	}
	if m.translation != nil {
		return &m.translation.split
	}
	if m.templatePanel != nil {
		return &m.templatePanel.split
	}
	if m.todoPanel != nil {
		if m.todoPanel.preferences != nil && m.ide == nil && m.sidebarPrefs.Position != "right" {
			return &m.todoPanel.settingsSplit
		}
		return &m.todoPanel.split
	}
	return nil
}

func (m *editorApp) newAssetSplit() ui.SplitterState {
	ratio := float32(.64)
	if m.sidebarSplitOnLeft {
		ratio = 1 - ratio
	}
	return ui.SplitterState{Ratio: ratio}
}

func (m *editorApp) toggleToolRailVisibility() {
	if m.dataDirectory == "" {
		m.dataDirectory, _ = editorDataDirectory()
		if m.dataDirectory == "" {
			return
		}
	}
	preferences, err := m.applicationPreferences()
	if err != nil {
		m.fail(err)
		return
	}
	preferences.Sidebar.Hidden = !preferences.Sidebar.Hidden
	m.persistApplicationSettings(preferences)
}

func (m *editorApp) ideSidebarButtonSettings(c ui.C) {
	draft := &m.appSettings.draft
	p := &draft.Sidebar
	ui.Row(c).FillWidth().Gap(12).Children(func() {
		for _, edge := range []string{"left", "right"} {
			scope := c.Key(edge)
			ui.Column(scope).Grow(1).Basis(0).MinWidth(0).Pad(12).Gap(5).Radius(12).
				Border(1, m.theme.Border).Children(func() {
				toggle := func(label string, flag *bool, inverted bool) {
					visible := *flag != inverted
					if settingsSwitchRow(scope.Key(label), label, &visible) {
						*flag = visible != inverted
						c.After(m.saveApplicationSettings)
					}
				}
				title := "左侧侧栏"
				if edge == "right" {
					title = "右侧侧栏"
				}
				ui.Text(scope, uiText(title)).Bold().FontSize(13)
				if edge == "left" {
					toggle("项目工具窗口", &p.HideProject, true)
					toggle("Commit", &p.HideCommit, true)
					toggle("在文件中查找", &p.HideSearch, true)
					toggle("版本控制", &p.HideGit, true)
				} else {
					toggle("结构", &p.HideStructure, true)
				}
				for _, entry := range ideToolEntries {
					if ideToolButtonEdge(entry.tool) != edge {
						continue
					}
					if entry.tool == ideTerminal {
						toggle(entry.label, &p.HideTerminal, true)
						continue
					}
					mask := uint16(1) << entry.tool
					visible := p.HiddenIDETools&mask == 0
					if settingsSwitchRow(scope.Key(entry.label), entry.label, &visible) {
						p.HiddenIDETools ^= mask
						c.After(m.saveApplicationSettings)
					}
				}
				if edge == "right" {
					toggle("AI 助手", &p.HideAI, true)
					toggle("翻译", &draft.TranslationEnabled, false)
					toggle("密码本", &p.PasswordVault, false)
					toggle("模板库", &p.Templates, false)
					m.todoXSidebarSwitch(scope.Key(todoXBuiltInLabel))
					toggle("颜色主题", &p.HideTheme, true)
					toggle("设置", &p.HideSettings, true)
				}
			})
		}
	})
}

func (m *editorApp) sidebarSettings(c ui.C) {
	draft := &m.appSettings.draft
	if m.ide == nil {
		m.applicationSetting(c.Part("position"), uiText("侧栏位置"), uiText("工具栏与 AI、Git 等面板放在选定的边缘。"), func() {
			ui.Row(c).Gap(5).Children(func() {
				for _, option := range []struct{ value, label string }{{"left", "左侧"}, {"right", "右侧"}, {"top", "顶部"}, {"bottom", "底部"}} {
					button := ui.Button(c.Key(option.value), uiText(option.label)).Ghost()
					if draft.Sidebar.Position == option.value {
						button.Secondary()
					}
					if button.Clicked() {
						draft.Sidebar.Position = option.value
						c.After(m.saveApplicationSettings)
					}
				}
			})
		})
	}
	ui.Text(c, uiText("显示的按钮")).Bold().FontSize(14)
	if m.ide != nil {
		m.ideSidebarButtonSettings(c.Part("ide-toolbar"))
	} else {
		type sidebarToggle struct {
			label    string
			value    *bool
			inverted bool
		}
		options := []sidebarToggle{
			{"保存文件", &draft.Sidebar.HideSave, true}, {"查找内容", &draft.Sidebar.HideSearch, true},
			{"自动折行", &draft.Sidebar.HideWrap, true}, {"AI 助手", &draft.Sidebar.HideAI, true},
			{"Git", &draft.Sidebar.HideGit, true}, {"终端", &draft.Sidebar.HideTerminal, true},
		}
		options = append(options,
			sidebarToggle{"翻译", &draft.TranslationEnabled, false},
			sidebarToggle{"密码本", &draft.Sidebar.PasswordVault, false},
			sidebarToggle{"模板库", &draft.Sidebar.Templates, false},
			sidebarToggle{label: todoXBuiltInLabel},
			sidebarToggle{"颜色主题", &draft.Sidebar.HideTheme, true},
			sidebarToggle{"设置", &draft.Sidebar.HideSettings, true},
		)
		ui.Column(c).FillWidth().Pad(12).Gap(8).Radius(12).Border(1, m.theme.Border).Children(func() {
			for row := 0; row < len(options); row += 2 {
				ui.Row(c.KeyInt(row)).FillWidth().Gap(16).Children(func() {
					for _, item := range options[row:min(row+2, len(options))] {
						ui.Column(c.Key(item.label)).Grow(1).Basis(0).MinWidth(0).Children(func() {
							if item.label == todoXBuiltInLabel {
								m.todoXSidebarSwitch(c)
								return
							}
							visible := *item.value != item.inverted
							if settingsSwitchRow(c, item.label, &visible) {
								*item.value = visible != item.inverted
								c.After(m.saveApplicationSettings)
							}
						})
					}
					if row+1 == len(options) {
						ui.Slot(c).Grow(1).Basis(0)
					}
				})
			}
		})
	}
	if m.applicationSettingSwitch(c.Part("hidden"), uiText("隐藏工具栏"),
		uiText("工具栏平时隐藏，鼠标移到窗口边缘时显示。"), &draft.Sidebar.Hidden) {
		c.After(m.saveApplicationSettings)
	}
	if m.applicationSettingSwitch(c.Part("transparent"), uiText("透明工具栏"),
		uiText("调节工具栏背景的透明度，按钮保持清晰。"), &draft.Sidebar.Transparent) {
		c.After(m.saveApplicationSettings)
	}
	if draft.Sidebar.Transparent {
		m.applicationSetting(c.Part("opacity"), uiText("工具栏透明度"), uiText("100% 时背景完全透明。"), func() {
			slider := &m.appSettings.sidebarTransparency
			if slider.ID.IsZero() {
				slider.Value = float32(draft.Sidebar.transparencyPercent())
			}
			changed := ui.Slider(c.Part("percent"), slider).Range(1, 100).Step(1).Width(138).Height(25).
				Label(uiText("工具栏透明度")).Changed()
			if changed {
				draft.Sidebar.Transparency = int(slider.Value)
			}
			ui.Text(c, fmt.Sprintf("%d%%", draft.Sidebar.transparencyPercent())).FontSize(12).Width(43)
			if slider.Dragging() || draft.Sidebar.Transparency == m.appSettings.original.Sidebar.Transparency {
				return
			}
			if !changed {
				c.After(m.saveApplicationSettings) // Release after a drag.
			} else if m.post != nil {
				m.post(m.saveApplicationSettings) // Keyboard changes arrive in a normal paint.
			} else {
				m.saveApplicationSettings()
			}
		})
	}
	ui.Wrap(c, uiText("模板库、翻译和密码本默认隐藏。隐藏设置按钮后，可从主菜单打开设置。")).FillWidth().Muted().FontSize(12)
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
	m.applicationSetting(c.Part("show-hidden-files"), uiText("显示隐藏文件"), uiText("在项目树中显示点号开头或标记为隐藏的项。"), func() {
		if ui.Switch(c.Part("toggle"), &draft.Sidebar.ShowHiddenProjectFiles, "").Label(uiText("显示隐藏文件")).Changed() {
			c.After(m.saveApplicationSettings)
		}
	})
}
