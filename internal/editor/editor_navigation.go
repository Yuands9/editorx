package editor

import (
	"slices"
	"strings"

	"github.com/vivaui/viva/text"
)

type editorLocation struct {
	tabID  int
	path   string
	caret  int
	method editorMethodJump
}

type editorMethodJump struct {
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
	return editorLocation{tabID: tab.id, path: tab.doc.path, caret: tab.source.text.Caret()}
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
		revision := editor.TrackEdits()
		if n.editTab == tab.id && n.editEditor == editor && revision != n.editRevision {
			if edits, _, ok := editor.EditsSince(n.editRevision, nil); ok && len(edits) > 0 {
				edit := edits[len(edits)-1]
				n.lastEdit = next
				n.lastEdit.caret = editor.RuneIndex(min(edit.Start+edit.Inserted, len(editor.CommittedString())))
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
	if !jump && n.points[n.index].tabID == next.tabID && n.points[n.index].method.name != "" {
		return
	}
	if !jump && next.caret != n.last.caret {
		editor := m.active.source.text
		from, to := min(next.caret, n.last.caret), min(max(next.caret, n.last.caret), editor.RuneCount())
		if from <= to {
			jump = strings.Count(editor.String()[editor.ByteOffset(from):editor.ByteOffset(to)], "\n") >= 8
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
		from.method = n.points[n.index].method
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
		m.activate(tab)
		caret := min(point.caret, tab.source.text.RuneCount())
		tab.source.text.MoveTo(caret, false)
		clear(tab.source.collapsed)
		tab.source.view.Code.Reveal(tab.source.text.ByteOffset(caret))
		tab.source.focus = true
		next := m.currentLocation()
		if origin.tabID != 0 && next != origin {
			m.navigation.addJump(origin, next)
			m.navigation.last = next
		}
	})
	return true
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
			current.method = n.points[n.index].method
		}
		n.points[n.index] = current
	}
	point := n.points[index]
	apply := func(tab *editorTab) {
		if !aiTextTab(tab) {
			return
		}
		n.index = index
		if point.tabID != tab.id {
			point.tabID = tab.id
			if point.method.name != "" {
				point.method.revision = tab.source.text.TrackEdits()
			}
		}
		n.points[index] = point
		m.activate(tab)
		tab.source.text.MoveTo(min(point.caret, tab.source.text.RuneCount()), false)
		clear(tab.source.collapsed)
		tab.source.view.Code.Reveal(tab.source.text.ByteOffset(tab.source.text.Caret()))
		tab.source.focus = true
		n.last = m.currentLocation()
	}
	m.visitEditorLocation(point, apply)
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
