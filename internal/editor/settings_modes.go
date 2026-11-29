package editor

import (
	"errors"
	"maps"
)

type modePreferences struct {
	Theme                string              `json:"theme,omitempty"`
	MenuLanguage         menuLanguage        `json:"menuLanguage,omitempty"`
	Editor               editorPreferences   `json:"editor"`
	Sidebar              sidebarPreferences  `json:"sidebar"`
	Shortcuts            shortcutOverrides   `json:"shortcuts,omitempty"`
	ShortcutPreset       string              `json:"shortcutPreset,omitempty"`
	SkipSaveConfirmation bool                `json:"skipSaveConfirmation,omitempty"`
	TranslationEnabled   bool                `json:"translationEnabled,omitempty"`
	ProjectWindow        string              `json:"projectWindow,omitempty"`
	Tools                *ideToolPreferences `json:"tools,omitempty"`
}

type ideToolPreferences struct {
	Java   *ideJavaSettings             `json:"java,omitempty"`
	Python map[string]idePythonSettings `json:"python"`
}

func (preferences applicationPreferences) ideTools() *ideToolPreferences {
	if preferences.IDE != nil {
		return preferences.IDE.Tools
	}
	return nil
}

func (m *editorApp) saveIDEToolPreferences(java *ideJavaSettings, python map[string]idePythonSettings) error {
	preferences, err := m.allApplicationPreferences()
	if err != nil {
		return err
	}
	mode := preferences.forMode(true).modeSettings()
	tools := ideToolPreferences{}
	if current := preferences.ideTools(); current != nil {
		tools = *current
	}
	if java != nil {
		tools.Java = java
	}
	if python != nil {
		tools.Python = python
	}
	mode.Tools = &tools
	preferences.IDE = &mode
	if !m.persistAllApplicationSettings(preferences) {
		return errors.New(m.appSettings.problem)
	}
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

func defaultIDEModePreferences() modePreferences {
	return modePreferences{
		Theme: themeSystem, MenuLanguage: menuChinese, Editor: defaultEditorPreferences(),
		Sidebar: sidebarPreferences{Position: "right"},
	}
}

func (mode modePreferences) normalized() modePreferences {
	if mode.Theme != themeDark && mode.Theme != themeLight {
		mode.Theme = themeSystem
	}
	if mode.MenuLanguage != menuEnglish {
		mode.MenuLanguage = menuChinese
	}
	mode.Editor = mode.Editor.normalized()
	mode.Sidebar = mode.Sidebar.normalized()
	if mode.ProjectWindow != "current" && mode.ProjectWindow != "new" {
		mode.ProjectWindow = ""
	}
	return mode
}

func (preferences applicationPreferences) modeSettings() modePreferences {
	return modePreferences{
		Theme: preferences.Theme, MenuLanguage: preferences.MenuLanguage, Editor: preferences.Editor,
		Sidebar: preferences.Sidebar, Shortcuts: preferences.Shortcuts, ShortcutPreset: preferences.ShortcutPreset,
		SkipSaveConfirmation: preferences.SkipSaveConfirmation, TranslationEnabled: preferences.TranslationEnabled,
		ProjectWindow: preferences.ProjectWindow,
	}
}

func (preferences *applicationPreferences) applyModeSettings(mode modePreferences) {
	preferences.Theme, preferences.MenuLanguage, preferences.Editor = mode.Theme, mode.MenuLanguage, mode.Editor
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
