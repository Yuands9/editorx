package editor

import (
	"slices"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func (m *editorApp) ideModifierTap(event gfx.ModifierTapEvent) gfx.EventResult {
	if m.ide == nil || m.appSettings.open || m.interactionBlocked() ||
		m.ideToolVisible(ideTerminal) && m.tools.terminalOpen && (m.active == nil || !m.active.source.focused) ||
		m.active != nil && m.active.source.text.CompositionActive() {
		return gfx.EventResult{}
	}
	if event.Key != gfx.KeyShiftLeft && event.Key != gfx.KeyShiftRight {
		m.ide.lastShiftTap = time.Time{}
		return gfx.EventResult{}
	}
	now := time.Now()
	if now.Sub(m.ide.lastShiftTap) > 350*time.Millisecond {
		m.ide.lastShiftTap = now
		return gfx.EventResult{}
	}
	m.ide.lastShiftTap = time.Time{}
	m.openIDESearchEverywhere()
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (m *editorApp) openIDESearchEverywhere() {
	m.openNavigationPalette(false)
	state := m.palette
	state.all = true
	if root := m.javaSymbolRoot(); root != "" {
		state.java = &javaSymbolSearch{root: root}
	}
	state.items = state.items[:state.baseItems]
	m.addNavigationCommands(state)
	state.baseItems = len(state.items)
	state.rebuildProjectItems()
}

func (m *editorApp) ideDevelopmentKey(event gfx.KeyEvent) bool {
	if m.ide == nil || event.Release || m.appSettings.open || m.interactionBlocked() ||
		m.active != nil && m.active.source.text.CompositionActive() {
		return false
	}
	chord, _ := keymap.FromEvent(event)
	if event.Key == gfx.KeyBackspace && event.Modifiers == gfx.ModifierControl|gfx.ModifierShift {
		return m.goToLastEdit()
	}
	if event.Key == gfx.KeyF2 && event.Modifiers&^gfx.ModifierShift == 0 {
		binding := m.keyBindings.actionFor(chord)
		if binding == shortcutNone || binding == shortcutNextBookmark || binding == shortcutPreviousBookmark {
			return m.stepIDEDiagnostic(event.Modifiers == 0)
		}
		return false
	}
	if !m.javaTab(m.active) || m.editorSplit != nil {
		return false
	}
	binding := m.keyBindings.actionFor(chord)
	if binding != shortcutNone && binding != shortcutQuickOpen {
		return false
	}
	switch chord {
	case keymap.Chord{Key: gfx.KeyF5}:
		m.continueOrShowDebug()
	case keymap.Chord{Key: gfx.KeyF9}:
		m.toggleJavaBreakpoint()
	case keymap.Chord{Modifiers: gfx.ModifierAlt, Key: gfx.KeyEnter}:
		m.requestJava("quick-fix")
	case keymap.Chord{Modifiers: gfx.ModifierControl, Char: 'p'}:
		return m.requestJavaParameters()
	case keymap.Chord{Modifiers: gfx.ModifierControl, Char: 'q'}:
		m.requestJava("documentation")
	case keymap.Chord{Modifiers: gfx.ModifierControl, Char: 'u'}:
		m.requestJava("super")
	case keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt, Char: 'h'}:
		m.requestJava("hierarchy")
	case keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt, Char: 'o'}:
		m.optimizeJavaImports()
	case keymap.Chord{Modifiers: gfx.ModifierShift, Key: gfx.KeyF6}:
		m.openJavaRefactor("rename")
	case keymap.Chord{Modifiers: gfx.ModifierControl, Key: gfx.KeyF6}:
		m.openJavaRefactor("signature")
	case keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt, Char: 'm'}:
		m.openJavaRefactor("extract")
	default:
		return false
	}
	return true
}

func (m *editorApp) requestJavaParameters() bool {
	if m.ide == nil || m.editorSplit != nil || !m.javaTab(m.active) || m.interactionBlocked() {
		return false
	}
	editor := m.active.source.text
	if editor.CompositionActive() || !javaNearParameters(editor.CommittedString(), editor.ByteOffset(editor.Caret())) {
		return false
	}
	m.requestJava("parameters")
	return true
}

func (m *editorApp) stepIDEDiagnostic(forward bool) bool {
	tab := m.active
	if tab == nil {
		return false
	}
	var locations []lspLocation
	for _, problem := range m.ide.java.inspection.result.byFile[tab.doc.path] {
		locations = append(locations, problem.location)
	}
	if check := tab.frontendProblems; check.current(tab) && !m.editorPrefs.DisableFrontendDiagnostics {
		for _, group := range [][]frontendDiagnostic{check.types, check.lint} {
			for _, problem := range group {
				locations = append(locations, problem.location)
			}
		}
	}
	if len(locations) == 0 {
		return false
	}
	slices.SortStableFunc(locations, func(a, b lspLocation) int {
		if a.Range.Start.Line != b.Range.Start.Line {
			return a.Range.Start.Line - b.Range.Start.Line
		}
		return a.Range.Start.Character - b.Range.Start.Character
	})
	editor := tab.source.text
	current := lspPositionAt(editor.CommittedString(), editor.ByteOffset(editor.Caret()))
	selected := len(locations) - 1
	if forward {
		selected = 0
		for index, location := range locations {
			at := location.Range.Start
			if at.Line > current.Line || at.Line == current.Line && at.Character > current.Character {
				selected = index
				break
			}
		}
	} else {
		for index := len(locations) - 1; index >= 0; index-- {
			at := locations[index].Range.Start
			if at.Line < current.Line || at.Line == current.Line && at.Character < current.Character {
				selected = index
				break
			}
		}
	}
	m.openIDELocation(locations[selected], tab.doc.path)
	return true
}
