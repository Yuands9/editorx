package editor

import (
	"maps"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

type shortcutEditState struct {
	action  editorShortcut
	todoX   todoXShortcut
	id      gfx.ID
	input   ui.Handlers
	focus   bool
	focused bool
	problem string
}

func (edit shortcutEditState) recording() bool {
	return edit.action != shortcutNone || edit.todoX != todoXShortcutNone
}

var shortcutSearchKey = strings.NewReplacer(" ", "", "\t", "", "control", "ctrl", "↑", "up", "↓", "down", "←", "left", "→", "right")

func (m *editorApp) shortcutMatches(action editorShortcut, query string) bool {
	if m.ide == nil {
		switch action {
		case shortcutJavaSymbols, shortcutJavaImplementation, shortcutGitFetch, shortcutGitUpdate, shortcutGitOperations, shortcutGitPush, shortcutGitNewBranch:
			return false
		}
	}
	if query == "" {
		return true
	}
	spec := editorShortcutSpecs[action]
	return shortcutSearchMatches(query, spec.label+" "+menuEnglish.text(spec.label)+" "+spec.id, m.keyBindings.chord(action).Label())
}

func shortcutSearchMatches(query, caption, binding string) bool {
	if strings.Contains(strings.ToLower(caption), query) {
		return true
	}
	binding = shortcutSearchKey.Replace(strings.ToLower(binding))
	key := shortcutSearchKey.Replace(query)
	if !strings.ContainsRune(key, '+') {
		binding = strings.ReplaceAll(binding, "+", "")
	}
	return key != "" && strings.Contains(binding, key)
}

func (m *editorApp) hasMatchingShortcut(query string) bool {
	for action := shortcutNewFile; action < editorShortcutCount; action++ {
		if m.shortcutMatches(action, query) {
			return true
		}
	}
	return false
}

func (m *editorApp) shortcutSettings(c ui.C, query string) {
	edit := &m.appSettings.shortcutEdit
	editorMatches := m.hasMatchingShortcut(query)
	if editorMatches {
		current := shortcutPresetName(m.keyBindings, m.keyPreset)
		ui.Row(c.Part("presets")).FillWidth().Gap(12).Items(ui.Center).Children(func() {
			label := m.menuText("快捷键预设")
			ui.Text(c, label).Bold().Grow(1)
			choices := shortcutPresetNames[:]
			if current == "自定义" {
				choices = append(choices, current)
			}
			selected := current
			ui.Select(c, &selected, choices, m.menuText).Label(label).Width(170).Height(32)
			if selected != current && selected != "自定义" {
				c.After(func() { m.applyShortcutPreset(selected) })
			}
		})
		ui.Wrap(c, m.menuText("切换预设会替换当前快捷键，之后仍可逐项修改。补全使用独立按键，避开输入法的 Ctrl+Space。")).FillWidth().FontSize(12).Muted()
	}
	ui.Row(c.Part("help")).FillWidth().Gap(12).Items(ui.Center).Children(func() {
		ui.Wrap(c, m.menuText("点击快捷键后，按下新的组合键。")).Grow(1).FontSize(12).Muted()
		if editorMatches && ui.Button(c.Part("reset-all"), m.menuText("恢复默认快捷键")).Ghost().Height(30).
			Disabled(len(m.keyBindings) == 0).Clicked() {
			c.After(m.resetEditorShortcuts)
		}
	})
	found := false
	for _, group := range []struct {
		title       string
		first, last editorShortcut
	}{
		{"文件与标签", shortcutNewFile, shortcutRecentFiles},
		{"查找与编辑", shortcutDirectorySearch, shortcutDirectoryReplace},
		{"工作区", shortcutFiles, shortcutOpenSettings},
		{"分屏、补全与导航", shortcutComplete, shortcutOrdinarySplit},
	} {
		var actions []editorShortcut
		for action := group.first; action <= group.last; action++ {
			if m.shortcutMatches(action, query) {
				actions = append(actions, action)
			}
		}
		if len(actions) == 0 {
			continue
		}
		found = true
		ui.Text(c, m.menuText(group.title)).Bold().FontSize(14).Height(22)
		m.workbenchFrame(ui.Column(c.Key(group.title)).FillWidth(), 11).Clip().Children(func() {
			for index, action := range actions {
				if index != 0 && m.workbenchStyle != flushWorkbench {
					ui.Slot(c).FillWidth().Height(1).Background(m.theme.Border)
				}
				spec := editorShortcutSpecs[action]
				m.shortcutBindingRow(c.Key(spec.id), spec.label, m.keyBindings.chord(action).Label(), edit.action == action, false,
					func() { m.startShortcutRecording(action, todoXShortcutNone) },
					func() { m.changeEditorShortcut(action, keymap.Chord{}) },
					func() { m.changeEditorShortcut(action, spec.chord) })
			}
		})
	}
	if !found {
		ui.Text(c, uiText("没有匹配的快捷键")).Muted().FontSize(13)
	}
}

func (m *editorApp) shortcutEditing() *shortcutEditState {
	if form := m.activeTodoXSettings(); form != nil {
		return &form.shortcutEdit
	}
	return &m.appSettings.shortcutEdit
}

func (m *editorApp) shortcutCaptureFocused(c ui.C) bool {
	edit := m.shortcutEditing()
	return edit.recording() && (edit.focus || !edit.id.IsZero() && c.Canvas().Focused() == edit.id)
}

func (m *editorApp) startShortcutRecording(action editorShortcut, todoX todoXShortcut) {
	*m.shortcutEditing() = shortcutEditState{
		action: action, todoX: todoX, focus: true,
		input: ui.Handlers{Role: gfx.RoleButton, Key: m.recordShortcut},
	}
}

func (m *editorApp) shortcutBindingRow(c ui.C, label, binding string, recording, busy bool, start, clear, reset func()) {
	label = m.menuText(label)
	if form := m.activeTodoXSettings(); recording && form != nil && !form.wide {
		ui.Column(c).FillWidth().Pad(8).Gap(5).Children(func() {
			ui.Text(c.Part("label"), label).FontSize(13)
			ui.Flow(c.Part("actions")).FillWidth().Gap(4).LineGap(4).Items(ui.Center).Children(func() {
				m.shortcutRecordingRow(c.Part("controls"), busy, clear, reset)
			})
			if form.shortcutEdit.problem != "" {
				ui.Wrap(c.Part("problem"), form.shortcutEdit.problem).Color(m.theme.Danger).FillWidth().FontSize(12)
			}
		})
		return
	}
	ui.Row(c).FillWidth().Height(38).PadX(12).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, label).Grow(1).MinWidth(0).Ellipsis()
		if recording {
			m.shortcutRecordingRow(c, busy, clear, reset)
			return
		}
		if binding == "" {
			binding = m.menuText("未绑定")
		}
		if ui.Button(c.Part("change"), binding).Ghost().Height(28).MinWidth(88).FontSize(12).
			Radius(7).Background(m.theme.Card).Border(1, m.theme.Border).
			Hover(ui.Look{}.Background(m.theme.Hover)).Tooltip(m.menuText("修改快捷键") + " · " + label).
			Disabled(busy).Clicked() {
			start()
		}
	})
	if edit := m.shortcutEditing(); recording && edit.problem != "" {
		ui.Wrap(c.Part("problem"), edit.problem).Color(m.theme.Danger).FillWidth().PadX(12).PadBottom(8).FontSize(12)
	}
}

func (m *editorApp) shortcutRecordingRow(c ui.C, busy bool, clear, reset func()) {
	edit := m.shortcutEditing()
	label := m.menuText("按下新快捷键")
	input := ui.Control(c.Part("capture"), label, &edit.input).MinWidth(122).Height(28).Radius(7).
		Background(m.theme.Secondary).Focus(ui.Look{}.Border(m.theme.Ring)).Disabled(busy).Draw(func(d *ui.DrawContext) {
		if focused := d.Canvas.Focused() == d.Node.ID; focused != edit.focused {
			edit.focused = focused
			d.Canvas.RequestFrame()
		}
		d.Canvas.Label(label, d.Rect.Inset(gfx.Insets{Left: 8, Right: 8}), gfx.TextStyle{Size: 12, Color: m.theme.Foreground})
	})
	edit.id = input.N().ID
	if edit.focus {
		input.AutoFocus()
		edit.focus = false
	}
	if ui.Button(c.Part("clear"), m.menuText("清除")).Ghost().Height(28).FontSize(12).Disabled(busy).Clicked() {
		c.After(clear)
	}
	if ui.Button(c.Part("reset"), m.menuText("恢复默认")).Ghost().Height(28).FontSize(12).Disabled(busy).Clicked() {
		c.After(reset)
	}
	if ui.Button(c.Part("cancel"), m.menuText("取消录入快捷键")).Icon(closeIcon).IconOnly().Ghost().Size(26, 28).Clicked() {
		*edit = shortcutEditState{}
	}
}

func (m *editorApp) recordShortcut(event gfx.KeyEvent) gfx.EventResult {
	edit := m.shortcutEditing()
	if !edit.recording() || event.Target != edit.id || event.Release {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyTab && event.Modifiers&^ui.Shift == 0 {
		return gfx.EventResult{}
	}
	if event.Repeat {
		return gfx.EventResult{Handled: true}
	}
	if edit.todoX != todoXShortcutNone && event.Key == gfx.KeyEscape && event.Modifiers == 0 {
		*edit = shortcutEditState{}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	chord, ok := keymap.FromEvent(event)
	if edit.todoX != todoXShortcutNone {
		if ok && assignableTodoXShortcut(chord) {
			m.changeTodoXShortcut(edit.todoX, chord.Label())
		} else {
			edit.problem = uiText("请输入受支持的全局组合键，例如 Ctrl+Alt+T。")
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if !ok || !assignableEditorShortcut(edit.action, chord) {
		edit.problem = uiText("请使用 Ctrl 或 Alt 组合键，或使用 F1–F12。系统和常用编辑键保留原用途。")
	} else {
		m.changeEditorShortcut(edit.action, chord)
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (m *editorApp) changeEditorShortcut(action editorShortcut, chord keymap.Chord) {
	edit := &m.appSettings.shortcutEdit
	preferences, err := m.applicationPreferences()
	if err != nil {
		edit.problem = uiText("无法读取快捷键：") + err.Error()
		return
	}
	if current := preferences.Shortcuts.actionFor(chord); current != shortcutNone && current != action {
		edit.problem = chord.Label() + uiText(" 已用于「") + editorShortcutSpecs[current].label + "」。"
		edit.focus = true
		return
	}
	spec := editorShortcutSpecs[action]
	preferences.Shortcuts = maps.Clone(preferences.Shortcuts)
	if chord == spec.chord {
		delete(preferences.Shortcuts, spec.id)
	} else {
		if preferences.Shortcuts == nil {
			preferences.Shortcuts = make(shortcutOverrides)
		}
		preferences.Shortcuts[spec.id] = chord
	}
	if m.persistApplicationSettings(preferences) {
		*edit = shortcutEditState{}
	}
}

func (m *editorApp) resetEditorShortcuts() {
	preferences, err := m.applicationPreferences()
	if err != nil {
		m.appSettings.problem = uiText("无法读取快捷键：") + err.Error()
		return
	}
	preferences.Shortcuts = nil
	preferences.ShortcutPreset = ""
	if m.persistApplicationSettings(preferences) {
		m.appSettings.shortcutEdit = shortcutEditState{}
	}
}
