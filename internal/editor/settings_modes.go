package editor

import (
	"fmt"
	"maps"
	"reflect"
	"strings"

	"github.com/vivaui/viva/ui"
)

type modePreferences struct {
	Theme                string                         `json:"theme,omitempty"`
	WorkbenchPalette     string                         `json:"workbenchPalette,omitempty"`
	WorkbenchBackground  workbenchBackgroundPreferences `json:"workbenchBackground,omitzero"`
	MenuLanguage         menuLanguage                   `json:"menuLanguage,omitempty"`
	Editor               editorPreferences              `json:"editor"`
	Sidebar              sidebarPreferences             `json:"sidebar"`
	Shortcuts            shortcutOverrides              `json:"shortcuts,omitempty"`
	ShortcutPreset       string                         `json:"shortcutPreset,omitempty"`
	SkipSaveConfirmation bool                           `json:"skipSaveConfirmation,omitempty"`
	TranslationEnabled   bool                           `json:"translationEnabled"`
	ProjectWindow        string                         `json:"projectWindow,omitempty"`
	Tools                *ideToolPreferences            `json:"tools,omitempty"`
}

type ideToolPreferences struct {
	Java    *ideJavaSettings               `json:"java,omitempty"`
	Python  map[string]idePythonSettings   `json:"python"`
	Runtime map[string]ideRuntimeToolPaths `json:"runtime,omitempty"`
}

func (preferences applicationPreferences) ideTools() *ideToolPreferences {
	if preferences.IDE != nil {
		return preferences.IDE.Tools
	}
	return nil
}

func (m *editorApp) saveIDEToolPreferences(java *ideJavaSettings, python map[string]idePythonSettings, runtime ...map[string]ideRuntimeToolPaths) error {
	preferences, err := m.allApplicationPreferences()
	if err != nil {
		return err
	}
	mode := preferences.forMode(true).modeSettings()
	previous := preferences.ideTools()
	tools := ideToolPreferences{}
	if previous != nil {
		tools = *previous
	}
	javaChanged := java != nil && (tools.Java == nil || !reflect.DeepEqual(*tools.Java, *java))
	pythonChanged := python != nil && !maps.Equal(tools.Python, python)
	runtimeChanged := len(runtime) != 0 && !reflect.DeepEqual(tools.Runtime, runtime[0])
	if !javaChanged && !pythonChanged && !runtimeChanged {
		return nil
	}
	if javaChanged {
		tools.Java = java
	}
	if pythonChanged {
		tools.Python = python
	}
	if runtimeChanged {
		tools.Runtime = runtime[0]
	}
	mode.Tools = &tools
	preferences.IDE = &mode
	if err := preferences.save(m.dataDirectory); err != nil {
		return fmt.Errorf(uiText("无法保存设置：%w"), err)
	}
	windows := []*editorApp{m}
	if m.desktop != nil {
		m.desktop.preferences = preferences
		windows = m.desktop.store.windows
	}
	for _, window := range windows {
		if window.ide == nil || window.windowClosed {
			continue
		}
		if javaChanged {
			window.ide.java.settings, window.ide.java.settingsRead = *java, true
		}
		if pythonChanged && window.ide.python.root != "" {
			key := strings.ToLower(window.ide.python.root)
			if previous == nil || previous.Python == nil || previous.Python[key].Interpreter != python[key].Interpreter {
				window.ide.python.stopLanguage()
			}
		}
		if runtimeChanged {
			window.ide.python.stopLanguage()
			window.ide.frontend.stop()
			for _, tab := range window.tabs {
				tab.frontendProblems = nil
			}
		}
		window.invalidator.Invalidate()
	}
	m.status = m.menuText("设置已保存")
	return nil
}

func pythonToolsChanged(previous, current *ideToolPreferences) bool {
	var oldSettings, newSettings map[string]idePythonSettings
	if previous != nil {
		oldSettings = previous.Python
	}
	if current != nil {
		newSettings = current.Python
	}
	return (oldSettings == nil) != (newSettings == nil) || !maps.Equal(oldSettings, newSettings)
}

func (m *editorApp) refreshIDEToolPreferences(pythonChanged bool) {
	if m.ide == nil || m.windowClosed {
		return
	}
	m.ide.java.settingsRead = false
	if pythonChanged {
		m.ide.python.stopLanguage()
	}
}

func (preferences applicationPreferences) modeEnabled(ide bool) bool {
	if ide {
		return preferences.DisabledMode != ideOpenMode
	}
	return preferences.DisabledMode != editorMode
}

func (preferences applicationPreferences) effectiveOpenMode() string {
	if !preferences.modeEnabled(false) || preferences.modeEnabled(true) && preferences.OpenMode == ideOpenMode {
		return ideOpenMode
	}
	return textOpenMode
}

func (m *editorApp) modeEnabled(ide bool) bool {
	return m.desktop == nil || m.desktop.preferences.modeEnabled(ide)
}

func (m *editorApp) companionModeVisible() bool {
	return m.desktop != nil && m.modeEnabled(m.ide == nil)
}

func (m *editorApp) companionModeSettings(c ui.C) {
	draft := &m.appSettings.draft
	companionIDE := m.ide == nil
	mode, title := editorMode, "启用编辑器模式"
	if companionIDE {
		mode, title = ideOpenMode, "启用 IDE 模式"
	}
	enabled := draft.modeEnabled(companionIDE)
	label, icon, open := m.windowModeAction()
	m.applicationSetting(c, m.menuText(title), m.menuText("关闭后隐藏打开入口，启动时使用已启用的模式。"), func() {
		if ui.Button(c.Part("open"), label).Icon(icon).Secondary().Height(32).Shrink(0).
			Disabled(!enabled || m.desktop == nil).Clicked() {
			c.After(open)
		}
		if ui.Switch(c.Part("enabled"), &enabled, "").Label(m.menuText(title)).Shrink(0).Changed() {
			if enabled {
				draft.DisabledMode = ""
			} else {
				draft.DisabledMode = mode
			}
			c.After(m.saveApplicationSettings)
		}
	})
}

func defaultIDEModePreferences() modePreferences {
	return modePreferences{
		Theme: themeSystem, MenuLanguage: menuChinese, Editor: defaultEditorPreferences(),
		Sidebar: defaultSidebarPreferences(), TranslationEnabled: true,
	}
}

func (mode modePreferences) normalized() modePreferences {
	if preset := findWorkbenchPalette(mode.Theme); preset != nil {
		if mode.WorkbenchPalette == "" {
			mode.WorkbenchPalette = preset.id
		}
		mode.Theme = preset.legacyTone
	}
	if mode.Theme != themeDark && mode.Theme != themeLight {
		mode.Theme = themeSystem
	}
	if findWorkbenchPalette(mode.WorkbenchPalette) == nil {
		mode.WorkbenchPalette = ""
	}
	mode.WorkbenchBackground = mode.WorkbenchBackground.normalized()
	if mode.MenuLanguage != menuEnglish {
		mode.MenuLanguage = menuChinese
	}
	mode.Editor = mode.Editor.normalized()
	mode.Sidebar = mode.Sidebar.normalized()
	mode.Shortcuts = addNewPresetBindings(mode.Shortcuts, mode.ShortcutPreset)
	if mode.ProjectWindow != "current" && mode.ProjectWindow != "new" {
		mode.ProjectWindow = ""
	}
	return mode
}

func (preferences applicationPreferences) modeSettings() modePreferences {
	return modePreferences{
		Theme: preferences.Theme, WorkbenchPalette: preferences.WorkbenchPalette, WorkbenchBackground: preferences.WorkbenchBackground,
		MenuLanguage: preferences.MenuLanguage, Editor: preferences.Editor,
		Sidebar: preferences.Sidebar, Shortcuts: preferences.Shortcuts, ShortcutPreset: preferences.ShortcutPreset,
		SkipSaveConfirmation: preferences.SkipSaveConfirmation, TranslationEnabled: preferences.TranslationEnabled,
		ProjectWindow: preferences.ProjectWindow,
	}
}

func (preferences *applicationPreferences) applyModeSettings(mode modePreferences) {
	preferences.Theme, preferences.MenuLanguage, preferences.Editor = mode.Theme, mode.MenuLanguage, mode.Editor
	preferences.WorkbenchPalette = mode.WorkbenchPalette
	preferences.WorkbenchBackground = mode.WorkbenchBackground
	preferences.Sidebar, preferences.Shortcuts, preferences.ShortcutPreset = mode.Sidebar, mode.Shortcuts, mode.ShortcutPreset
	preferences.SkipSaveConfirmation, preferences.TranslationEnabled = mode.SkipSaveConfirmation, mode.TranslationEnabled
	preferences.ProjectWindow = mode.ProjectWindow
}

func (preferences applicationPreferences) forMode(ide bool) applicationPreferences {
	if ide {
		mode := defaultIDEModePreferences()
		if preferences.IDE != nil {
			mode = *preferences.IDE
		}
		preferences.applyModeSettings(mode.normalized())
	} else {
		preferences.applyModeSettings(preferences.modeSettings().normalized())
	}
	return preferences
}
