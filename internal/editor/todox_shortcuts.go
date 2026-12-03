package editor

import (
	"context"
	"strings"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

type todoXShortcut uint8

const (
	todoXShortcutNone todoXShortcut = iota
	todoXShortcutOpen
	todoXShortcutCapture
)

var todoXShortcutLabels = [...]string{
	todoXShortcutOpen:    "全局打开待办",
	todoXShortcutCapture: "全局快速添加",
}

func (action todoXShortcut) binding(settings todo.Settings) string {
	if action == todoXShortcutCapture {
		return settings.CaptureHotkey
	}
	return settings.Hotkey
}

func (m *editorApp) todoXShortcutSettings(c ui.C, form *todoXPreferencesForm, config todo.Settings, blocked bool) {
	background := form.background
	if m.applicationSettingSwitch(c.Part("enabled"), uiText("全局待办快捷键"),
		uiText("在其他应用中也能打开待办或快速添加任务。"), &background) {
		c.After(func() { m.saveTodoXDesktopOptions(form, nil, &background) })
	}
	if m.desktop != nil && m.desktop.todoDesktop.problem != "" {
		ui.Wrap(c.Part("status"), m.desktop.todoDesktop.problem).FillWidth().Color(m.theme.Danger).FontSize(12)
	}
	ui.Wrap(c.Part("hint"), uiText("点击快捷键后，按下新的组合键。")).FillWidth().Muted().FontSize(12)
	defaults := todo.DefaultSettings()
	ui.Column(c.Part("bindings")).FillWidth().Radius(11).Border(1, m.theme.Border).Clip().Children(func() {
		for index, action := range []todoXShortcut{todoXShortcutOpen, todoXShortcutCapture} {
			if index != 0 {
				ui.Slot(c).FillWidth().Height(1).Background(m.theme.Border)
			}
			m.shortcutBindingRow(c.Key(todoXShortcutLabels[action]), todoXShortcutLabels[action], action.binding(config),
				form.shortcutEdit.todoX == action, blocked,
				func() { m.startShortcutRecording(shortcutNone, action) },
				func() { m.changeTodoXShortcut(action, "") },
				func() { m.changeTodoXShortcut(action, action.binding(defaults)) })
		}
	})
	if ui.Button(c.Part("reset-todox"), uiText("恢复默认待办快捷键")).Ghost().Small().
		Disabled(blocked || config.Hotkey == defaults.Hotkey && config.CaptureHotkey == defaults.CaptureHotkey).Clicked() {
		c.After(func() {
			config.Hotkey, config.CaptureHotkey = defaults.Hotkey, defaults.CaptureHotkey
			m.submitTodoX(func(_ context.Context, store *todo.Store) error { return store.SaveSettings(config) }, func(err error) {
				if err == nil {
					form.shortcutEdit = shortcutEditState{}
					if m.desktop != nil {
						m.desktop.syncTodoXDesktop()
					}
				}
			})
		})
	}
}

func reservedTodoXShortcut(chord keymap.Chord) bool {
	return (chord.Modifiers == gfx.ModifierControl || chord.Modifiers == keymap.Primary) && strings.ContainsRune("acvx", rune(chord.Char))
}

func assignableTodoXShortcut(chord keymap.Chord) bool {
	if !chord.Valid() || chord.Modifiers == 0 || chord.Modifiers&gfx.ModifierMeta != 0 && keymap.Primary != gfx.ModifierMeta || reservedTodoXShortcut(chord) {
		return false
	}
	if key := chord.Char; key != 0 {
		return key == ' ' || key >= 'a' && key <= 'z' || key >= '0' && key <= '9'
	}
	return chord.Key == gfx.KeyEnter || chord.Key == gfx.KeyTab || chord.Key == gfx.KeyEscape ||
		chord.Key >= gfx.KeyF1 && chord.Key <= gfx.KeyF12
}

func (m *editorApp) changeTodoXShortcut(action todoXShortcut, binding string) {
	service, edit := m.todoWorkbench(), m.shortcutEditing()
	if !m.todoXEnabled || service.current == nil || service.pending != nil || edit.todoX != action {
		return
	}
	config := service.current.settings
	other := todoXShortcutCapture
	if action == todoXShortcutCapture {
		other = todoXShortcutOpen
	}
	chord, _ := parseTodoXShortcut(binding)
	otherChord, _ := parseTodoXShortcut(other.binding(config))
	if binding != "" && chord == otherChord {
		edit.problem = binding + uiText(" 已用于「") + m.menuText(todoXShortcutLabels[other]) + "」。"
		edit.focus = true
		return
	}
	if action == todoXShortcutCapture {
		config.CaptureHotkey = binding
	} else {
		config.Hotkey = binding
	}
	edit.problem = ""
	m.submitTodoX(func(_ context.Context, store *todo.Store) error { return store.SaveSettings(config) }, func(err error) {
		if edit.todoX == action {
			if err != nil {
				edit.problem = uiText("无法保存设置：") + err.Error()
				edit.focus = true
			} else {
				*edit = shortcutEditState{}
			}
		}
		if err == nil && m.desktop != nil {
			m.desktop.syncTodoXDesktop()
		}
	})
}
