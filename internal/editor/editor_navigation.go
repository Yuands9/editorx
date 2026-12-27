package editor

import (
	"slices"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

type editorLocation struct {
	tabID    int
	path     string
	offset   int // UTF-8 byte offset, as used by the edit journal.
	revision uint64
	split    bool
	right    bool
	symbol   navigationSymbol
}

type navigationSymbol struct {
	name     string
	span     text.Span
	revision uint64
}
type editorNavigation struct {
	points       []editorLocation
	index        int
	last         editorLocation
	lastEdit     editorLocation
	editTab      int
	editEditor   *text.Editor
	editRevision uint64
}

func (m *editorApp) currentLocation() editorLocation {
	tab := m.active
	if !historyEditableTab(tab) && !(m.ide != nil && aiTextTab(tab) && tab.linked) {
		return editorLocation{}
	}
	editor := tab.source.text
	point := editorLocation{tabID: tab.id, path: tab.doc.path, offset: editor.ByteOffset(editor.Caret())}
	if m.ide != nil {
		point.revision = editor.TrackEdits()
	}
	if split := m.editorSplit; split != nil {
		point.split, point.right = true, split.rightFocused
	}
	return point
}

func (m *editorApp) observeNavigation() {
	n := &m.navigation
	next := m.currentLocation()
	if next.tabID == 0 {
		n.editTab, n.editEditor = 0, nil
		return
	}
	if tab := m.active; m.ide != nil && historyEditableTab(tab) {
		editor := tab.source.text
		revision := next.revision
		if n.editTab == tab.id && n.editEditor == editor && revision != n.editRevision {
			if edits, _, ok := editor.EditsSince(n.editRevision, nil); ok && len(edits) > 0 {
				edit := edits[len(edits)-1]
				n.lastEdit = next
				n.lastEdit.offset = min(edit.Start+edit.Inserted, len(editor.CommittedString()))
			}
		}
		n.editTab, n.editEditor, n.editRevision = tab.id, editor, revision
	}
	defer func() { n.last = next }()
	if n.last.tabID == 0 {
		n.points = []editorLocation{next}
		n.index = 0
		return
	}
	jump := next.tabID != n.last.tabID
	if !jump && n.points[n.index].tabID == next.tabID && n.points[n.index].symbol.name != "" {
		return
	}
	if !jump && (next.offset-n.last.offset >= 8 || n.last.offset-next.offset >= 8) {
		value := m.active.source.text.CommittedString()
		from, to := min(next.offset, n.last.offset), min(max(next.offset, n.last.offset), len(value))
		if from <= to {
			jump = strings.Count(value[from:to], "\n") >= 8
		}
	}
	if !jump {
		return
	}
	n.addJump(n.last, next)
}

func (n *editorNavigation) addJump(from, next editorLocation) {
	if len(n.points) == 0 {
		n.points, n.index = []editorLocation{from}, 0
	}
	if n.points[n.index].tabID == from.tabID {
		from.symbol = n.points[n.index].symbol
	}
	n.points = slices.Clone(n.points[:n.index+1])
	n.points[n.index] = from
	n.points = append(n.points, next)
	if len(n.points) > 100 {
		n.points = slices.Delete(n.points, 0, len(n.points)-100)
	}
	n.index = len(n.points) - 1
}

func (m *editorApp) goToLastEdit() bool {
	m.observeNavigation()
	point := m.navigation.lastEdit
	if point.tabID == 0 {
		return false
	}
	origin := m.currentLocation()
	m.visitEditorLocation(point, func(tab *editorTab) {
		m.restoreNavigationCaret(tab, point)
		next := m.currentLocation()
		if origin.tabID != 0 && next != origin {
			m.navigation.addJump(origin, next)
			m.navigation.last = next
		}
	})
	return true
}

func (m *editorApp) withLocationNavigation(config app.Config) app.Config {
	pointer := config.OnPointer
	config.OnPointer = func(event gfx.PointerEvent) gfx.EventResult {
		var action editorShortcut
		switch event.Button {
		case gfx.PointerButtonBack:
			action = shortcutNavigateBack
		case gfx.PointerButtonForward:
			action = shortcutNavigateForward
		default:
			return pointer(event)
		}
		switch event.Kind {
		case gfx.PointerDown:
			return gfx.EventResult{Handled: true, Repaint: m.runEditorShortcut(action)}
		case gfx.PointerUp:
			return gfx.EventResult{Handled: true}
		}
		return pointer(event)
	}
	return config
}

func (m *editorApp) navigateLocation(delta int) {
	m.observeNavigation()
	n := &m.navigation
	index := n.index + delta
	if index < 0 || index >= len(n.points) {
		return
	}
	current := m.currentLocation()
	if current.tabID != 0 {
		if n.points[n.index].tabID == current.tabID {
			current.symbol = n.points[n.index].symbol
		}
		n.points[n.index] = current
	}
	point := n.points[index]
	apply := func(tab *editorTab) {
		if !aiTextTab(tab) || index >= len(n.points) || n.points[index] != point {
			return
		}
		n.index = index
		m.restoreNavigationCaret(tab, point)
		n.last = m.currentLocation()
		if point.tabID != tab.id && point.symbol.name != "" {
			point.symbol.revision = tab.source.text.TrackEdits()
		}
		n.points[index] = n.last
		n.points[index].symbol = point.symbol
	}
	m.visitEditorLocation(point, apply)
}

func (m *editorApp) restoreNavigationCaret(tab *editorTab, point editorLocation) {
	if split := m.editorSplit; split != nil && point.split {
		split.rightFocused = point.right
		if point.right {
			split.right = tab
		} else {
			split.left = tab
		}
	}
	m.activate(tab)
	editor := tab.source.text
	offset := point.offset
	if m.ide != nil && point.tabID == tab.id {
		edits, _, _ := editor.EditsSince(point.revision, nil)
		for _, edit := range edits {
			if edit.Start <= offset {
				offset = max(edit.Start, offset-edit.Removed) + edit.Inserted
			}
		}
	}
	offset = min(offset, len(editor.CommittedString()))
	editor.MoveTo(editor.RuneIndex(offset), false)
	pane := m.focusNavigationSource(tab)
	clear(pane.collapsed)
	pane.view.Code.Reveal(offset)
}

func (m *editorApp) focusNavigationSource(tab *editorTab) *editorPane {
	pane := tab.source
	if split := m.editorSplit; split != nil && split.rightFocused && split.right == tab {
		pane.focus = false
		pane = split.rightPane()
	}
	pane.focus = true
	return pane
}

func (m *editorApp) visitEditorLocation(point editorLocation, apply func(*editorTab)) {
	for _, tab := range m.tabs {
		if tab.id == point.tabID {
			apply(tab)
			return
		}
	}
	if point.path != "" {
		m.loadTextFile(point.path, "", apply)
	}
}
