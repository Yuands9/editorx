package editor

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/vivaui/viva/app"
)

const (
	applicationSettingsFile = "application-settings.json"
	themeSystem             = "system"
	themeDark               = "dark"
	themeLight              = "light"
	ideOpenMode             = "ide"
	textOpenMode            = ""
)

type applicationPreferences struct {
	TodoXEnabled             bool                    `json:"todoxEnabled"`
	TodoXExecutable          string                  `json:"todoxExecutable,omitempty"`
	TodoXBackground          bool                    `json:"todoxBackground"`
	TodoXFloatingBall        bool                    `json:"todoxFloatingBall"`
	ShowTrayIcon             bool                    `json:"showTrayIcon"`
	ExitOnClose              bool                    `json:"exitOnClose"`
	OpenMode                 string                  `json:"openMode,omitempty"`
	SkipSaveConfirmation     bool                    `json:"skipSaveConfirmation,omitempty"`
	SkipExitSaveConfirmation bool                    `json:"skipExitSaveConfirmation,omitempty"`
	TranslationEnabled       bool                    `json:"translationEnabled"`
	DisableAutoUpdate        bool                    `json:"disableAutoUpdate,omitempty"`
	UpdateSource             string                  `json:"updateSource,omitempty"`
	CNBRepository            string                  `json:"cnbRepository,omitempty"`
	Theme                    string                  `json:"theme,omitempty"`
	MenuLanguage             menuLanguage            `json:"menuLanguage,omitempty"`
	Editor                   editorPreferences       `json:"editor"`
	Sidebar                  sidebarPreferences      `json:"sidebar"`
	Shortcuts                shortcutOverrides       `json:"shortcuts,omitempty"`
	ShortcutPreset           string                  `json:"shortcutPreset,omitempty"`
	LocalHistory             localHistoryPreferences `json:"localHistory,omitzero"`
	IDE                      *modePreferences        `json:"ide,omitempty"`
	ProjectWindow            string                  `json:"-"`
}

func defaultApplicationPreferences() applicationPreferences {
	return applicationPreferences{
		TodoXBackground: true, TodoXFloatingBall: true, ShowTrayIcon: true, ExitOnClose: true,
		Theme: themeSystem, MenuLanguage: menuChinese, Editor: defaultEditorPreferences(),
		Sidebar: defaultSidebarPreferences(), TranslationEnabled: true,
	}
}

func readApplicationPreferences(directory string) (applicationPreferences, error) {
	defaults := defaultApplicationPreferences()
	data, err := os.ReadFile(filepath.Join(directory, applicationSettingsFile))
	if errors.Is(err, os.ErrNotExist) {
		ide := defaultIDEModePreferences()
		defaults.IDE = &ide
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	return decodeApplicationPreferences(data)
}

func decodeApplicationPreferences(data []byte) (applicationPreferences, error) {
	defaults := defaultApplicationPreferences()
	preferences := defaults
	// 缺少新字段时，让旧版折行选项参与迁移。
	preferences.Editor.WrapFileTypes = nil
	type preferenceFields applicationPreferences
	stored := struct {
		*preferenceFields
		TodoXEnabled *bool            `json:"todoxEnabled"`
		IDE          *json.RawMessage `json:"ide"`
	}{preferenceFields: (*preferenceFields)(&preferences)}
	if err := json.Unmarshal(data, &stored); err != nil {
		return defaults, err
	}
	if stored.TodoXEnabled != nil {
		preferences.TodoXEnabled = *stored.TodoXEnabled
	} else {
		// Only an explicitly visible TodoX in a pre-master-switch file meant enabled.
		type legacySidebar struct {
			Sidebar struct {
				ShowTodoX bool `json:"showTodoX"`
			} `json:"sidebar"`
		}
		var legacy struct {
			legacySidebar
			IDE legacySidebar `json:"ide"`
		}
		if err := json.Unmarshal(data, &legacy); err != nil {
			return defaults, err
		}
		preferences.TodoXEnabled = legacy.Sidebar.ShowTodoX || legacy.IDE.Sidebar.ShowTodoX
	}
	if stored.IDE != nil {
		ide := modePreferences{Sidebar: defaultSidebarPreferences(), TranslationEnabled: true}
		if err := json.Unmarshal(*stored.IDE, &ide); err != nil {
			return defaults, err
		}
		preferences.IDE = &ide
	}
	if preferences.Theme != themeSystem && preferences.Theme != themeDark && preferences.Theme != themeLight {
		preferences.Theme = themeSystem
	}
	if preferences.OpenMode != ideOpenMode {
		preferences.OpenMode = textOpenMode
	}
	if preferences.MenuLanguage != menuEnglish {
		preferences.MenuLanguage = menuChinese
	}
	repository, err := normalizeCNBRepository(preferences.CNBRepository)
	if err != nil {
		return defaults, err
	}
	preferences.CNBRepository = repository
	preferences.applyModeSettings(preferences.modeSettings().normalized())
	if preferences.IDE == nil {
		legacy := preferences.modeSettings()
		preferences.IDE = &legacy
	} else {
		ide := preferences.IDE.normalized()
		preferences.IDE = &ide
	}
	return preferences, nil
}

func (preferences applicationPreferences) save(directory string) error {
	data, err := json.MarshalIndent(preferences, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	return writeFile(filepath.Join(directory, applicationSettingsFile), data)
}

func (m *editorApp) allApplicationPreferences() (applicationPreferences, error) {
	if m.desktop != nil {
		return m.desktop.preferences, nil
	}
	return readApplicationPreferences(m.dataDirectory)
}

func (m *editorApp) applicationPreferences() (applicationPreferences, error) {
	preferences, err := m.allApplicationPreferences()
	return preferences.forMode(m.ide != nil), err
}

func (m *editorApp) saveApplicationSettings() {
	settings := &m.appSettings
	if settings.draft.ShowTrayIcon == settings.original.ShowTrayIcon && settings.draft.ExitOnClose == settings.original.ExitOnClose &&
		settings.draft.OpenMode == settings.original.OpenMode &&
		settings.draft.SkipSaveConfirmation == settings.original.SkipSaveConfirmation &&
		settings.draft.SkipExitSaveConfirmation == settings.original.SkipExitSaveConfirmation &&
		settings.draft.TranslationEnabled == settings.original.TranslationEnabled &&
		settings.draft.TodoXEnabled == settings.original.TodoXEnabled &&
		settings.draft.TodoXBackground == settings.original.TodoXBackground &&
		settings.draft.TodoXFloatingBall == settings.original.TodoXFloatingBall &&
		settings.draft.DisableAutoUpdate == settings.original.DisableAutoUpdate &&
		settings.draft.LocalHistory == settings.original.LocalHistory &&
		settings.draft.Sidebar == settings.original.Sidebar &&
		settings.draft.Theme == settings.original.Theme && settings.draft.MenuLanguage == settings.original.MenuLanguage &&
		settings.draft.ProjectWindow == settings.original.ProjectWindow &&
		settings.draft.Editor.equal(settings.original.Editor) {
		return
	}
	preferences, err := m.applicationPreferences()
	if err != nil {
		settings.problem = uiText("无法读取设置：") + err.Error()
		settings.draft = settings.original
		return
	}
	// 一个窗口只写入它修改的选项，保留其他窗口刚刚保存的设置。
	trayChanged := settings.draft.ShowTrayIcon != settings.original.ShowTrayIcon
	if trayChanged {
		preferences.ShowTrayIcon = settings.draft.ShowTrayIcon
	}
	if settings.draft.ExitOnClose != settings.original.ExitOnClose {
		preferences.ExitOnClose = settings.draft.ExitOnClose
	}
	if settings.draft.OpenMode != settings.original.OpenMode {
		preferences.OpenMode = settings.draft.OpenMode
	}
	if settings.draft.SkipSaveConfirmation != settings.original.SkipSaveConfirmation {
		preferences.SkipSaveConfirmation = settings.draft.SkipSaveConfirmation
	}
	if settings.draft.SkipExitSaveConfirmation != settings.original.SkipExitSaveConfirmation {
		preferences.SkipExitSaveConfirmation = settings.draft.SkipExitSaveConfirmation
	}
	if settings.draft.Theme != settings.original.Theme {
		preferences.Theme = settings.draft.Theme
	}
	if settings.draft.MenuLanguage != settings.original.MenuLanguage {
		preferences.MenuLanguage = settings.draft.MenuLanguage
	}
	if settings.draft.TranslationEnabled != settings.original.TranslationEnabled {
		preferences.TranslationEnabled = settings.draft.TranslationEnabled
	}
	if settings.draft.TodoXEnabled != settings.original.TodoXEnabled {
		preferences.TodoXEnabled = settings.draft.TodoXEnabled
	}
	if settings.draft.TodoXBackground != settings.original.TodoXBackground {
		preferences.TodoXBackground = settings.draft.TodoXBackground
	}
	if settings.draft.TodoXFloatingBall != settings.original.TodoXFloatingBall {
		preferences.TodoXFloatingBall = settings.draft.TodoXFloatingBall
	}
	if settings.draft.DisableAutoUpdate != settings.original.DisableAutoUpdate {
		preferences.DisableAutoUpdate = settings.draft.DisableAutoUpdate
	}
	if settings.draft.LocalHistory.Disabled != settings.original.LocalHistory.Disabled {
		preferences.LocalHistory.Disabled = settings.draft.LocalHistory.Disabled
	}
	if settings.draft.LocalHistory.Days != settings.original.LocalHistory.Days {
		preferences.LocalHistory.Days = settings.draft.LocalHistory.Days
	}
	if settings.draft.LocalHistory.Versions != settings.original.LocalHistory.Versions {
		preferences.LocalHistory.Versions = settings.draft.LocalHistory.Versions
	}
	if settings.draft.ProjectWindow != settings.original.ProjectWindow {
		preferences.ProjectWindow = settings.draft.ProjectWindow
	}
	preferences.Editor = preferences.Editor.withChanges(settings.original.Editor, settings.draft.Editor)
	preferences.Sidebar = preferences.Sidebar.withChanges(settings.original.Sidebar, settings.draft.Sidebar)
	m.persistApplicationSettings(preferences)
}

func (m *editorApp) persistApplicationSettings(preferences applicationPreferences) bool {
	if m.ide != nil {
		mode := preferences.modeSettings()
		mode.Tools = preferences.ideTools()
		current, err := m.allApplicationPreferences()
		if err != nil {
			m.appSettings.problem = m.menuText("无法读取设置：") + err.Error()
			return false
		}
		preferences.applyModeSettings(current.modeSettings())
		preferences.IDE = &mode
	}
	return m.persistAllApplicationSettings(preferences)
}

func (m *editorApp) persistAllApplicationSettings(preferences applicationPreferences) bool {
	settings := &m.appSettings
	previous, _ := m.allApplicationPreferences()
	if err := preferences.save(m.dataDirectory); err != nil {
		m.debug.record("settings.save", err)
		settings.problem = uiText("无法保存设置：") + err.Error()
		settings.draft = settings.original
		return false
	}
	mode := preferences.forMode(m.ide != nil)
	settings.original, settings.draft, settings.problem = mode, mode, ""
	if err := m.applyApplicationPreferences(preferences); err != nil {
		settings.problem = fmt.Sprintf(uiText("设置已保存，无法更新系统托盘图标：%v"), err)
	}
	if previous.ideTools() != preferences.ideTools() {
		pythonChanged := pythonToolsChanged(previous.ideTools(), preferences.ideTools())
		if m.desktop == nil {
			m.refreshIDEToolPreferences(pythonChanged)
		} else {
			for _, window := range m.desktop.store.windows {
				window.refreshIDEToolPreferences(pythonChanged)
			}
		}
	}
	m.status = m.menuText("设置已保存")
	return true
}

func (m *editorApp) rememberSkippingSaveConfirmation() error {
	if m.dataDirectory == "" {
		directory, err := editorDataDirectory()
		if err != nil {
			return err
		}
		m.dataDirectory = directory
	}
	preferences, err := m.applicationPreferences()
	if err != nil {
		return err
	}
	if !preferences.SkipSaveConfirmation {
		preferences.SkipSaveConfirmation = true
		if !m.persistApplicationSettings(preferences) {
			return errors.New(m.appSettings.problem)
		}
	}
	return nil
}

func (m *editorApp) cycleTheme() {
	if m.dataDirectory == "" {
		directory, err := editorDataDirectory()
		if err != nil {
			m.fail(fmt.Errorf(uiText("无法读取设置目录：%w"), err))
			return
		}
		m.dataDirectory = directory
	}
	preferences, err := m.applicationPreferences()
	if err != nil {
		m.fail(fmt.Errorf(uiText("无法读取设置：%w"), err))
		return
	}
	next, label := themeLight, "浅色"
	if editorThemeIsLight(preferences.Theme) {
		next, label = themeDark, "深色"
	}
	preferences.Theme = next
	if m.persistApplicationSettings(preferences) {
		m.status = m.menuText("颜色主题 · ") + m.menuText(label)
	}
}

func (m *editorApp) applyApplicationPreferences(preferences applicationPreferences) error {
	nativeTheme := preferences.forMode(m.ide != nil).Theme
	if m.desktop != nil && m.desktop.lastActive != nil {
		nativeTheme = preferences.forMode(m.desktop.lastActive.ide != nil).Theme
	}
	app.SetNativeAppearance(themeAppearance(nativeTheme))
	if m.desktop != nil {
		desktop := m.desktop
		trayChanged := desktop.preferences.ShowTrayIcon != preferences.ShowTrayIcon ||
			desktop.tray != nil && desktop.preferences.Theme != preferences.Theme
		if desktop.history != nil && desktop.preferences.LocalHistory != preferences.LocalHistory {
			desktop.history.setPolicy(preferences.LocalHistory)
			desktop.nextHistoryCleanup = time.Time{}
		}
		todoXChanged := desktop.preferences.TodoXEnabled != preferences.TodoXEnabled ||
			desktop.preferences.TodoXBackground != preferences.TodoXBackground ||
			desktop.preferences.TodoXFloatingBall != preferences.TodoXFloatingBall
		desktop.preferences = preferences
		if preferences.DisableAutoUpdate && desktop.update.check != nil && !desktop.update.manual {
			desktop.update.check.cancel()
			desktop.update.check = nil
		}
		for _, window := range desktop.store.windows {
			if !window.windowClosed {
				mode := preferences.forMode(window.ide != nil)
				window.applyModePreferences(mode)
				if window.appSettings.open {
					window.appSettings.original, window.appSettings.draft = mode, mode
				}
				window.invalidator.Invalidate()
			}
		}
		if desktop.lastActive != nil {
			setUILanguage(desktop.lastActive.displayLanguage())
		}
		if todoXChanged {
			desktop.syncTodoXDesktop()
			if preferences.TodoXEnabled && desktop.todoWorkbench.current == nil && desktop.application != nil {
				m.submitTodoX(nil, nil)
			}
		}
		desktop.refreshTodoXBallTheme()
		if trayChanged {
			return desktop.syncTray()
		}
		return nil
	}
	if m.localHistory != nil {
		m.localHistory.setPolicy(preferences.LocalHistory)
	}
	m.applyModePreferences(preferences.forMode(m.ide != nil))
	m.invalidator.Invalidate()
	return nil
}

func (m *editorApp) applyModePreferences(preferences applicationPreferences) {
	m.applyThemePreference(preferences.Theme)
	m.applyEditorPreferences(preferences.Editor)
	m.applyShortcutBindings(preferences.Shortcuts, preferences.ShortcutPreset)
	m.applyLanguagePreference(preferences.MenuLanguage)
	m.applySidebarPreferences(preferences.Sidebar)
	m.todoXEnabled = preferences.TodoXEnabled
	if !m.todoXEnabled {
		m.todoPanel = nil
		if m.appSettings.shortcutEdit.todoX != todoXShortcutNone {
			m.appSettings.shortcutEdit = shortcutEditState{}
		}
		if m.desktop == nil && m.localTodoWorkbench.pending == nil {
			m.localTodoWorkbench.close()
		}
	}
	if m.translationEnabled && !preferences.TranslationEnabled {
		m.translation = nil
	}
	m.translationEnabled = preferences.TranslationEnabled
}
