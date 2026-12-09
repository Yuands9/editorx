package editor

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/text/find"
	"github.com/vivaui/viva/ui"
)

func (m *editorApp) windowShortcut(event gfx.KeyEvent) gfx.EventResult {
	defer m.useWindowLanguage()()
	if m.diagnosticLog().enabled && !event.Release {
		if chord, ok := keymap.FromEvent(event); ok {
			if action := m.keyBindings.actionFor(chord); action != shortcutNone {
				m.recordDiagnostic("key."+editorShortcutSpecs[action].id, nil)
			}
		}
	}
	if result := m.recordShortcut(event); result.Handled {
		return result
	}
	if result := m.passwordClipboardShortcut(event); result.Handled {
		return result
	}
	if m.editorLineClipboardShortcut(event) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if m.todoXPasteShortcut(event) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if !event.Release && !m.appSettings.open && event.Modifiers&(ui.Alt|ui.Ctrl|keymap.Primary) != 0 {
		chord, _ := keymap.FromEvent(event)
		if m.runFocusedDocumentShortcut(m.keyBindings.actionFor(chord), event) {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if !m.interactionBlocked() && !m.appSettings.open && !event.Release {
		if m.ide != nil && event.Modifiers == gfx.ModifierAlt {
			chord, _ := keymap.FromEvent(event)
			if m.keyBindings.actionFor(chord) == shortcutNone {
				switch chord.Char {
				case '1':
					m.toggleFiles()
					return gfx.EventResult{Handled: true, Repaint: true}
				case '3':
					m.activateIDETool(ideFind)
					return gfx.EventResult{Handled: true, Repaint: true}
				case '6':
					m.activateIDETool(ideProblems)
					return gfx.EventResult{Handled: true, Repaint: true}
				}
			}
		}
		if pane := m.splitEditingPane(); pane != nil && pane.focused && !pane.text.CompositionActive() {
			if m.ideDevelopmentKey(event) {
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			if m.ide != nil && (event.Modifiers == keymap.Primary || event.Modifiers == gfx.ModifierControl) {
				chord, _ := keymap.FromEvent(event)
				if event.Modifiers == gfx.ModifierControl && (chord.Char == ' ' || chord.Key == gfx.KeySpace) {
					switch {
					case m.frontendTab(m.active):
						m.requestFrontend("completion")
						return gfx.EventResult{Handled: true, Repaint: true}
					case m.javaTab(m.active):
						m.requestJava("completion")
						return gfx.EventResult{Handled: true, Repaint: true}
					case m.pythonTab(m.active):
						m.requestPython("completion")
						return gfx.EventResult{Handled: true, Repaint: true}
					}
				}
			}
			if result := pane.completionKey(event); result.Handled {
				return result
			}
		}
	}
	if result := m.searchFieldShortcut(event); result.Handled {
		return result
	}
	return m.aiPromptShortcut(event)
}

func (m *editorApp) searchFieldShortcut(event gfx.KeyEvent) gfx.EventResult {
	if m.active == nil || m.appSettings.open || m.interactionBlocked() || event.Release || event.Target.IsZero() {
		return gfx.EventResult{}
	}
	s := &m.active.search
	queryFocused := event.Target == s.field.ID
	replacementFocused := s.replacing && event.Target == s.replaceField.ID
	if !s.open || !queryFocused && !replacementFocused || s.composing() {
		return gfx.EventResult{}
	}
	if chord, ok := keymap.FromEvent(event); ok && chord == m.keyBindings.chord(shortcutSearchNewline) {
		editor := s.query
		if replacementFocused {
			editor = s.replacement
		}
		editor.Insert("\n")
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if replacementFocused && m.active.usesMarkdownPreviewSearch() && event.Key == gfx.KeyEnter && event.Modifiers == 0 {
		m.replaceMarkdownPreview(m.active, false)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if queryFocused && event.Key == gfx.KeyEnter && event.Modifiers&^gfx.ModifierShift == 0 {
		direction := 1
		if event.Modifiers == gfx.ModifierShift {
			direction = -1
		}
		m.stepSearch(m.active, direction)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

func (s *documentSearch) composing() bool {
	_, query := s.query.Composition()
	_, replacement := s.replacement.Composition()
	return query || s.replacing && replacement
}

func (s *documentSearch) replacementText() string {
	return s.replacementTextFor(s.compiled)
}

func (s *documentSearch) replacementTextFor(query *find.Query) string {
	value := strings.ReplaceAll(s.replacement.String(), "\r\n", "\n")
	if s.options.mode != searchText {
		value = searchEscapeCharacters.Replace(value)
	}
	// The literal multiline query uses an internal regexp for CRLF matching.
	if s.options.mode != searchRegexp && query.Options().Regexp {
		value = strings.ReplaceAll(value, "$", "$$")
	}
	return value
}

func (s *documentSearch) replaceCurrent() {
	if s.composing() || s.target.readOnly {
		return
	}
	editor := s.target.text
	if _, composing := editor.Composition(); composing {
		return
	}
	s.refresh()
	if s.compiled == nil || s.current < 0 {
		return
	}
	selection := editor.Selection()
	current := find.Index(s.matches, editor.ByteOffset(selection.Start), editor.ByteOffset(selection.End))
	if current < 0 {
		s.reveal()
		return
	}
	match := s.matches[current]
	source := editor.String()
	bounds, valid := s.searchRange(editor, len(source))
	if !valid {
		return
	}
	local := text.Span{Start: match.Start - bounds.Start, End: match.End - bounds.Start}
	value := s.compiled.Replacement(source[bounds.Start:bounds.End], local, s.replacementText())
	if source[match.Start:match.End] == value {
		s.step(1)
		return
	}
	editor.ReplaceRange(selection, value)
	caret := editor.ByteOffset(editor.Caret())
	s.refresh()
	if s.current >= 0 {
		if s.wrap || s.matches[s.current].Start >= caret {
			s.reveal()
		} else {
			s.current = -1
			s.target.view.Snapshot.CurrentMark = text.Span{}
		}
	}
	s.message = uiText("已替换 1 处")
}

func (m *editorApp) replaceAll(t *editorTab, allOpen bool) {
	s := &t.search
	if allOpen && s.selectionOnly {
		return
	}
	if t.protection != nil && (allOpen || t.protection.pane == nil) {
		return
	}
	if t.hasLargeEdit() && !allOpen {
		t.replaceInLargeEdit(true)
		return
	}
	if m.startLargeDocumentSearch(t, allOpen, true) {
		return
	}
	if s.composing() {
		return
	}
	s.refresh()
	if s.compiled == nil || s.compiled.Empty() {
		return
	}
	template := s.replacementText()
	tabs := []*editorTab{t}
	if allOpen {
		tabs = m.tabs
	}
	type fileReplacement struct {
		editor *text.Editor
		edits  []text.Replacement
	}
	var files []fileReplacement
	var count int
	var matches []find.Edit
	for _, tab := range tabs {
		if allOpen && tab.protection != nil {
			continue
		}
		pane := tab.localSearchPane()
		if !allOpen {
			pane = s.target
		}
		if pane == nil || pane.readOnly {
			continue
		}
		editor := pane.text
		if _, composing := editor.Composition(); composing {
			s.message = uiText("请先完成中文输入，再替换")
			return
		}
		source := editor.String()
		bounds, valid := s.searchRange(editor, len(source))
		if !valid {
			return
		}
		matches = s.compiled.Replacements(matches[:0], source[bounds.Start:bounds.End], template)
		for i := range matches {
			matches[i].Start += bounds.Start
			matches[i].End += bounds.Start
		}
		if len(matches) == 0 {
			continue
		}
		edits := searchReplacementRanges(editor, matches)
		if len(edits) == 0 {
			continue
		}
		if err := editor.ValidateReplaceRanges(edits, text.ReplaceRangesOptions{}); err != nil {
			m.fail(fmt.Errorf(uiText("无法替换 %s：%w"), tab.title(), err))
			return
		}
		files = append(files, fileReplacement{editor: editor, edits: edits})
		count += len(edits)
	}
	for _, file := range files {
		// Each editor stays on the UI thread between validation and application.
		length := len(file.editor.CommittedString())
		if err := file.editor.ReplaceRanges(file.edits); err != nil {
			m.fail(err)
			return
		}
		if s.selectionOnly {
			s.scope.span.End += len(file.editor.CommittedString()) - length
			s.scope.revision = file.editor.TrackEdits()
		}
	}
	if count == 0 {
		s.message = uiText("没有需要替换的内容")
		return
	}
	s.refresh()
	s.message = fmt.Sprintf(uiText("已替换 %d 处 · %d 个文件"), count, len(files))
}

func searchReplacementRanges(editor *text.Editor, matches []find.Edit) []text.Replacement {
	source := editor.String()
	edits := make([]text.Replacement, 0, len(matches))
	for _, match := range matches {
		if source[match.Start:match.End] == match.Text {
			continue
		}
		edits = append(edits, text.Replacement{
			Range: text.Range{Start: editor.RuneIndex(match.Start), End: editor.RuneIndex(match.End)},
			Text:  match.Text,
		})
	}
	return edits
}
