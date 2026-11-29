package editor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

const settingsExportFormat = "EditorX settings"
const maxSettingsExportBytes = 4 << 20

type settingsScope string

const (
	settingsBothModes settingsScope = "both"
	settingsTextMode  settingsScope = "editor"
	settingsIDEMode   settingsScope = "ide"
)

func (m *editorApp) settingsScopeLabel(scope settingsScope) string {
	switch scope {
	case settingsTextMode:
		return applicationName
	case settingsIDEMode:
		return applicationIDEName
	default:
		return m.menuText("EditorX 和 EditorX IDE")
	}
}

type settingsExport struct {
	Format      string          `json:"format"`
	Version     int             `json:"version"`
	Scope       settingsScope   `json:"scope,omitempty"`
	Preferences json.RawMessage `json:"preferences"`
}

func encodeSettingsExport(preferences applicationPreferences, scope settingsScope) ([]byte, error) {
	var payload []byte
	var err error
	switch scope {
	case settingsTextMode:
		payload, err = json.Marshal(preferences.modeSettings())
	case settingsIDEMode:
		payload, err = json.Marshal(preferences.IDE)
	default:
		scope = settingsBothModes
		payload, err = json.Marshal(preferences)
	}
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(settingsExport{Format: settingsExportFormat, Version: 2, Scope: scope, Preferences: payload}, "", "  ")
}

func decodeSettingsExport(data []byte) (applicationPreferences, settingsScope, error) {
	var backup settingsExport
	var preferences applicationPreferences
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &backup); err != nil {
		return preferences, "", err
	}
	if backup.Version == 1 && backup.Scope == "" {
		backup.Scope = settingsBothModes
	}
	payload := bytes.TrimSpace(backup.Preferences)
	if backup.Format != settingsExportFormat || (backup.Version != 1 && backup.Version != 2) ||
		(backup.Version == 1 && backup.Scope != settingsBothModes) || len(payload) == 0 || payload[0] != '{' {
		return preferences, "", errors.New(uiText("请选择受支持的 EditorX 配置备份。"))
	}
	switch backup.Scope {
	case settingsBothModes:
		preferences, err := decodeApplicationPreferences(payload)
		return preferences, backup.Scope, err
	case settingsTextMode, settingsIDEMode:
		mode := defaultApplicationPreferences().modeSettings()
		if backup.Scope == settingsIDEMode {
			mode = defaultIDEModePreferences()
		}
		if err := json.Unmarshal(payload, &mode); err != nil {
			return preferences, "", err
		}
		mode = mode.normalized()
		if backup.Scope == settingsIDEMode {
			preferences.IDE = &mode
		} else {
			preferences.applyModeSettings(mode)
		}
		return preferences, backup.Scope, nil
	default:
		return preferences, "", errors.New(uiText("请选择受支持的 EditorX 配置备份。"))
	}
}

func mergeSettingsExport(current, backup applicationPreferences, scope settingsScope) applicationPreferences {
	switch scope {
	case settingsTextMode:
		current.applyModeSettings(backup.modeSettings())
	case settingsIDEMode:
		ide := *backup.IDE
		if ide.Tools == nil {
			ide.Tools = current.ideTools()
		}
		current.IDE = &ide
	default:
		if backup.IDE != nil && backup.ideTools() == nil {
			ide := *backup.IDE
			ide.Tools = current.ideTools()
			backup.IDE = &ide
		}
		return backup
	}
	return current
}

func (m *editorApp) configurationTransferSettings(c ui.C) {
	settings := &m.appSettings
	ui.Column(c).FillWidth().Pad(14).Gap(8).Radius(12).Border(1, m.theme.Border).
		Background(m.theme.Background).Children(func() {
		ui.Text(c, uiText("应用配置")).FontSize(14).Bold()
		ui.Wrap(c, uiText("JSON 备份包含所选模式的设置。选择两种模式时也包含应用通用设置。")).
			FillWidth().FontSize(12).Muted()
		ui.Wrap(c, uiText("EditorX IDE 备份包含本机工具路径和项目运行参数。")).FillWidth().FontSize(12).Muted()
		ui.Row(c.Part("transfer-actions")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Select(c.Part("scope"), &settings.transferScope, []settingsScope{settingsBothModes, settingsTextMode, settingsIDEMode}, m.settingsScopeLabel).
				Label(uiText("导入与导出范围")).Width(156).Height(32).Shrink(0)
			ui.Slot(c).Grow(1)
			if ui.Button(c.Part("export"), uiText("导出配置")).Secondary().Height(32).Shrink(0).Clicked() {
				c.After(m.exportConfiguration)
			}
			if ui.Button(c.Part("import"), uiText("导入配置")).Secondary().Height(32).Shrink(0).Clicked() {
				c.After(m.chooseConfiguration)
			}
		})
		ui.Row(c.Part("reset-actions")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c.Part("notice"), settings.transferNotice).Grow(1).MinWidth(0).Ellipsis().FontSize(12).Color(m.theme.Success)
			if ui.Button(c.Part("defaults"), uiText("恢复默认配置")).Icon(refreshIcon).Secondary().Height(32).Shrink(0).
				Tooltip(uiText("恢复当前模式的默认设置")).Clicked() {
				c.After(func() {
					defaults := defaultApplicationPreferences()
					settings.importScope = settingsTextMode
					if m.ide != nil {
						ide := defaultIDEModePreferences()
						ide.Tools = &ideToolPreferences{Java: &ideJavaSettings{}, Python: map[string]idePythonSettings{}}
						defaults.IDE = &ide
						settings.importScope = settingsIDEMode
					}
					settings.importPreferences, settings.restoreDefaults = &defaults, true
					settings.problem, settings.transferNotice = "", ""
				})
			}
		})
	})
}

func (m *editorApp) exportConfiguration() {
	defer m.useWindowLanguage()()
	path, err := app.SaveFile(app.SaveFileOptions{
		Title: uiText("导出配置"), SuggestedName: "EditorX-settings.json", DefaultExtension: "json",
		Filters: []app.FileFilter{{Name: "JSON", Pattern: "*.json"}},
	})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err == nil {
		err = m.writeConfiguration(path)
	}
	m.configurationTransferResult("settings.export", "配置已导出。", "无法导出配置：%v", err)
}

func (m *editorApp) writeConfiguration(path string) error {
	if strings.EqualFold(filepath.Base(path), applicationSettingsFile) {
		return errors.New(uiText("请使用其他文件名保存配置备份。"))
	}
	preferences, err := m.allApplicationPreferences()
	if err != nil {
		return err
	}
	scope := m.appSettings.transferScope
	if scope != settingsTextMode {
		java, err := readIDEJavaSettings(m.dataDirectory)
		if err != nil {
			return err
		}
		python, err := readIDEPythonSettings(m.dataDirectory)
		if err != nil {
			return err
		}
		ide := preferences.forMode(true).modeSettings()
		ide.Tools = &ideToolPreferences{Java: &java, Python: python}
		preferences.IDE = &ide
	}
	data, err := encodeSettingsExport(preferences, scope)
	if err != nil {
		return err
	}
	if len(data)+1 > maxSettingsExportBytes {
		return errors.New(uiText("配置文件超过 4 MiB。"))
	}
	return writeFile(path, append(data, '\n'))
}

func (m *editorApp) chooseConfiguration() {
	defer m.useWindowLanguage()()
	paths, err := app.OpenFiles(app.OpenFileOptions{
		Title: uiText("导入配置"), Filters: []app.FileFilter{{Name: "JSON", Pattern: "*.json"}},
	})
	if errors.Is(err, app.ErrCanceled) || err == nil && len(paths) == 0 {
		return
	}
	if err != nil {
		m.configurationTransferResult("settings.import", "", "无法导入配置：%v", err)
		return
	}
	data, err := readTextAsset(paths[0], maxSettingsExportBytes)
	if err != nil {
		m.configurationTransferResult("settings.import", "", "无法导入配置：%v", err)
		return
	}
	preferences, backupScope, err := decodeSettingsExport(data)
	if err != nil {
		m.configurationTransferResult("settings.import", "", "无法导入配置：%v", err)
		return
	}
	scope := m.appSettings.transferScope
	if scope == settingsBothModes || scope == "" {
		scope = backupScope
	} else if backupScope != settingsBothModes && scope != backupScope {
		m.configurationTransferResult("settings.import", "", "无法导入配置：%v", errors.New(uiText("备份没有包含所选模式。")))
		return
	}
	m.appSettings.problem, m.appSettings.transferNotice = "", ""
	m.appSettings.importScope = scope
	m.appSettings.importPreferences, m.appSettings.restoreDefaults = &preferences, false
}

func (m *editorApp) configurationImportDialog(c ui.C) {
	settings := &m.appSettings
	preferences := settings.importPreferences
	if preferences == nil {
		return
	}
	scope := settings.importScope
	mode := m.settingsScopeLabel(scope)
	title, description := "导入配置？", fmt.Sprintf(uiText("将备份应用到 %s。"), mode)
	if scope == settingsBothModes {
		description = uiText("将备份应用到两种模式及应用通用设置。")
	}
	confirm, notice, event := "确认导入", "配置已导入。", "settings.import"
	if settings.restoreDefaults {
		title, description = "恢复默认配置？", fmt.Sprintf(uiText("将 %s 的设置恢复为默认值。"), mode)
		confirm, notice, event = "确认恢复", "已恢复默认配置。", "settings.reset"
	}
	dismiss := func() {
		settings.importPreferences, settings.restoreDefaults = nil, false
	}
	open := true
	ui.ModalWith(c, &open, uiText(title), ui.ModalSpec{
		Description: description, Width: 460,
	}, nil, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Outline().AutoFocus().Clicked() {
			c.After(dismiss)
		}
		if ui.Button(c.Part("accept"), uiText(confirm)).Clicked() {
			c.After(func() {
				dismiss()
				current, err := m.allApplicationPreferences()
				if err != nil {
					m.configurationTransferResult(event, "", "无法读取设置：%v", err)
					return
				}
				if m.persistAllApplicationSettings(mergeSettingsExport(current, *preferences, scope)) {
					settings.transferNotice = m.menuText(notice)
					m.debug.record(event, nil)
				}
			})
		}
	})
	if !open {
		dismiss()
	}
}

func (m *editorApp) configurationTransferResult(event, success, failure string, err error) {
	m.debug.record(event, err)
	settings := &m.appSettings
	settings.problem, settings.transferNotice = "", ""
	if err != nil {
		settings.problem = fmt.Sprintf(uiText(failure), err)
		return
	}
	settings.transferNotice = uiText(success)
}
