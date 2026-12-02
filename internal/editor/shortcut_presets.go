package editor

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

const (
	ideaShortcutPreset    = "IntelliJ IDEA"
	pycharmShortcutPreset = "PyCharm"
	vsCodeShortcutPreset  = "VS Code"
)

var shortcutPresetNames = [...]string{"EditorX", "Notepad++", "Sublime Text", "EditPlus", ideaShortcutPreset, pycharmShortcutPreset, vsCodeShortcutPreset}

// Presets adapt supported commands; they do not emulate another editor's engine.
func shortcutPreset(name string) shortcutOverrides {
	bindings := shortcutOverrides{}
	set := func(action editorShortcut, mods gfx.Modifiers, char byte) {
		bindings[editorShortcutSpecs[action].id] = keymap.Chord{Modifiers: mods, Char: char}
	}
	switch name {
	case "Notepad++":
		set(shortcutReplace, keymap.Primary, 'h')
		set(shortcutSaveAll, keymap.Primary|ui.Shift, 's')
		set(shortcutSaveAs, keymap.Primary|ui.Alt, 's')
	case "Sublime Text":
		set(shortcutSelectNext, keymap.Primary, 'd')
		set(shortcutSplitSelection, keymap.Primary|ui.Shift, 'l')
		set(shortcutOpenLink, keymap.Primary|ui.Alt, 'l')
		set(shortcutReplace, keymap.Primary, 'h')
		set(shortcutDuplicateLine, keymap.Primary|ui.Shift, 'd')
		set(shortcutDeleteLine, keymap.Primary|ui.Shift, 'k')
	case "EditPlus":
		set(shortcutReplace, keymap.Primary, 'h')
		set(shortcutDuplicateLine, keymap.Primary, 'j')
		set(shortcutSaveAll, keymap.Primary|ui.Shift, 's')
		set(shortcutSaveAs, keymap.Primary|ui.Alt, 's')
	case vsCodeShortcutPreset:
		set(shortcutReplace, keymap.Primary, 'h')
		set(shortcutDirectoryReplace, keymap.Primary|ui.Shift, 'h')
		set(shortcutSelectNext, keymap.Primary, 'd')
		set(shortcutSelectAllMatches, keymap.Primary|ui.Shift, 'l')
		set(shortcutOpenLink, keymap.Primary|ui.Alt, 'l')
		set(shortcutDeleteLine, keymap.Primary|ui.Shift, 'k')
		set(shortcutTerminal, keymap.Primary, '`')
		bindings[editorShortcutSpecs[shortcutDuplicateLine].id] = keymap.Chord{Modifiers: ui.Alt | ui.Shift, Key: gfx.KeyDown}
		bindings[editorShortcutSpecs[shortcutDuplicateLineAbove].id] = keymap.Chord{Modifiers: ui.Alt | ui.Shift, Key: gfx.KeyUp}
	case ideaShortcutPreset, pycharmShortcutPreset:
		setKey := func(action editorShortcut, mods gfx.Modifiers, key gfx.Key) {
			bindings[editorShortcutSpecs[action].id] = keymap.Chord{Modifiers: mods, Key: key}
		}
		set(shortcutQuickOpen, keymap.Primary|ui.Shift, 'n')
		set(shortcutCommandPalette, keymap.Primary|ui.Shift, 'a')
		set(shortcutRecentFiles, keymap.Primary, 'e')
		set(shortcutSaveAll, keymap.Primary, 's')
		setKey(shortcutCloseTab, keymap.Primary, gfx.KeyF4)
		// Keep Control+Tab and Control+Shift+Tab on macOS. Option+arrows move by word.
		if keymap.Primary != gfx.ModifierMeta {
			setKey(shortcutNextTab, ui.Alt, gfx.KeyRight)
			setKey(shortcutPreviousTab, ui.Alt, gfx.KeyLeft)
		}
		setKey(shortcutNavigateBack, keymap.Primary|ui.Alt, gfx.KeyLeft)
		setKey(shortcutNavigateForward, keymap.Primary|ui.Alt, gfx.KeyRight)
		set(shortcutComplete, keymap.Primary|ui.Alt, ' ')
		set(shortcutDirectoryReplace, keymap.Primary|ui.Shift, 'r')
		bindings[editorShortcutSpecs[shortcutDeleteLine].id] = controlY
		set(shortcutSelectNext, ui.Alt, 'j')
		set(shortcutSelectAllMatches, keymap.Primary|ui.Alt|ui.Shift, 'j')
		set(shortcutSplitSelection, ui.Alt|ui.Shift, 'g')
		setKey(shortcutToggleBookmark, 0, gfx.KeyF11)
		set(shortcutFiles, ui.Alt, '1')
		setKey(shortcutRevealProjectFile, ui.Alt, gfx.KeyF1)
		set(shortcutGit, ui.Alt, '9')
		set(shortcutGitCommit, keymap.Primary, 'k')
		set(shortcutGitNewBranch, keymap.Primary|ui.Alt, 'n')
		set(shortcutJavaSymbols, keymap.Primary|ui.Alt|ui.Shift, 'n')
		setKey(shortcutTerminal, ui.Alt, gfx.KeyF12)
		set(shortcutOpenSettings, keymap.Primary|ui.Alt, 's')
	}
	return bindings
}

func shortcutPresetName(bindings shortcutOverrides, preferred string) string {
	matches := func(name string) bool {
		preset := shortcutPreset(name)
		for action := shortcutNewFile; action < editorShortcutCount; action++ {
			if preset.chord(action) != bindings.chord(action) {
				return false
			}
		}
		return true
	}
	for _, name := range shortcutPresetNames {
		if preferred == name && matches(name) {
			return name
		}
	}
	for _, name := range shortcutPresetNames {
		if matches(name) {
			return name
		}
	}
	return "自定义"
}

func (m *editorApp) applyShortcutPreset(name string) {
	preferences, err := m.applicationPreferences()
	if err != nil {
		m.appSettings.problem = uiText("无法读取快捷键：") + err.Error()
		return
	}
	preferences.Shortcuts = shortcutPreset(name)
	preferences.ShortcutPreset = name
	if m.persistApplicationSettings(preferences) {
		m.appSettings.shortcutEdit = shortcutEditState{}
	}
}
