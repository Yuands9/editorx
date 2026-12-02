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

func (m *editorApp) showTodoXShortcutSettings() {
	m.openSettingsLink(settingsShortcuts, "TodoX")
}

func (m *editorApp) matchingTodoXShortcuts(query string) []todoXShortcut {
	settings := todo.DefaultSettings()
	if data := m.todoWorkbench().current; data != nil {
		settings = data.settings
	}
	var matches []todoXShortcut
	for _, action := range []todoXShortcut{todoXShortcutOpen, todoXShortcutCapture} {
		label := todoXShortcutLabels[action]
		if shortcutSearchMatches(query, "TodoX "+label+" "+menuEnglish.text(label), action.binding(settings)) {
			matches = append(matches, action)
		}
	}
	return matches
}

func (m *editorApp) todoXShortcutSettings(c ui.C, query string) bool {
	if !m.todoXEnabled {
		return false
	}
	service := m.todoWorkbench()
	if m.desktop == nil || m.desktop.application == nil {
		service.poll()
	}
	actions := m.matchingTodoXShortcuts(query)
	if len(actions) == 0 {
		return false
	}
	ui.Text(c, m.menuText(todoXBuiltInLabel)).Bold().FontSize(14).Height(22)
	if service.current == nil {
		if service.problem != nil {
			ui.Wrap(c, service.problem.Error()).Color(m.theme.Danger).FillWidth().FontSize(12)
			if ui.Button(c.Part("retry"), uiText("重试")).Ghost().Clicked() {
				c.After(func() { m.submitTodoX(nil, nil) })
			}
		} else {
			ui.Text(c, uiText("正在打开待办…")).Muted().FontSize(12)
		}
		return true
	}
	config, defaults := service.current.settings, todo.DefaultSettings()
	ui.Column(c.Part("bindings")).FillWidth().Radius(11).Border(1, m.theme.Border).Clip().Children(func() {
		for index, action := range actions {
			if index != 0 {
				ui.Slot(c).FillWidth().Height(1).Background(m.theme.Border)
			}
			m.shortcutBindingRow(c.Key(todoXShortcutLabels[action]), todoXShortcutLabels[action], action.binding(config),
				m.appSettings.shortcutEdit.todoX == action, service.pending != nil,
				func() { m.startShortcutRecording(shortcutNone, action) },
				func() { m.changeTodoXShortcut(action, "") },
				func() { m.changeTodoXShortcut(action, action.binding(defaults)) })
		}
	})
	return true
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
	service, edit := m.todoWorkbench(), &m.appSettings.shortcutEdit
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
