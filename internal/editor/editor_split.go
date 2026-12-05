package editor

import (
	"slices"

	"github.com/vivaui/viva/ui"
)

type editorSplitState struct {
	left, right  *editorTab
	mirror       *editorPane
	divider      ui.SplitterState
	rightFocused bool
}

func (m *editorApp) openEditorSplit(tab *editorTab) {
	if !historyEditableTab(tab) {
		return
	}
	m.activate(tab)
	state := &editorSplitState{left: tab, right: tab}
	for _, other := range m.tabs {
		if other != tab && historyEditableTab(other) {
			m.loadRestoredTextTab(other)
			if historyEditableTab(other) {
				state.right = other
				break
			}
		}
	}
	m.editorSplit = state
	for _, item := range []*editorTab{state.left, state.right} {
		if item.format() == "JSON" {
			item.updateResult()
			item.result.focused = false
		}
	}
}

func (s *editorSplitState) rightPane() *editorPane {
	if s.right != s.left {
		return s.right.source
	}
	document := s.right.source.text
	if s.mirror == nil || s.mirror.text != document {
		s.mirror = newEditorPane("", false)
		s.mirror.text = document
		s.mirror.input.Editor = document
		s.mirror.view.Document = document
	}
	return s.mirror
}

func (m *editorApp) splitEditingPane() *editorPane {
	if s := m.editorSplit; s != nil && s.rightFocused && s.right == m.active && m.active != nil {
		return s.rightPane()
	}
	if m.active == nil {
		return nil
	}
	if m.active.protection != nil {
		return m.active.protection.pane
	}
	if m.active.format() == "JSON" && !m.active.jsonCompare && m.editorSplit == nil &&
		(m.active.jsonPane == jsonResultOnly || m.active.jsonPane == jsonBothPanes && m.active.result.focused) {
		return m.active.result
	}
	return m.active.source
}

func (m *editorApp) splitDocumentView(c ui.C, tab *editorTab, blocked bool) {
	s := m.editorSplit
	if s == nil {
		m.documentView(c, tab, blocked)
		return
	}
	if !historyEditableTab(s.left) || !historyEditableTab(s.right) || !slices.Contains(m.tabs, s.left) || !slices.Contains(m.tabs, s.right) {
		m.editorSplit = nil
		m.documentView(c, tab, blocked)
		return
	}
	if s.divider.Pos == 0 {
		s.divider.Pos = c.Bounds().Width / 2
	}
	var choices []*editorTab
	for _, candidate := range m.tabs {
		if historyEditableTab(candidate) {
			choices = append(choices, candidate)
		}
	}
	ui.Row(c.Part("ordinary-split")).FillWidth().Grow(1).MinHeight(0).Children(func() {
		for _, right := range []bool{false, true} {
			if right {
				workspaceSplitter(ui.Splitter(c.Part("divider"), &s.divider).Mins(140, 140).SplitterThickness(6).
					Label(uiText("调整分屏宽度")), m.theme.Background)
			}
			part := c.Key("left")
			target := s.left
			if right {
				part = c.Key("right")
				target = s.right
			}
			column := ui.Column(part).FillHeight().MinWidth(0)
			if right {
				column.Grow(1)
			} else {
				column.Width(s.divider.Pos)
			}
			column.Children(func() {
				ui.Row(part.Part("header")).FillWidth().Height(32).Gap(4).Items(ui.Center).Children(func() {
					selected := target
					label := "左侧文件"
					if right {
						label = "右侧文件"
					}
					if ui.Select(part, &selected, choices, func(item *editorTab) string { return item.tabTitle() }).Label(label).Grow(1).MinWidth(0).Height(28).Disabled(blocked).Changed() {
						c.After(func() {
							if right {
								s.right = selected
								s.mirror = nil
							} else {
								s.left = selected
							}
							s.rightFocused = right
							m.activate(selected)
						})
					}
					if right && ui.Button(part, uiText("关闭分屏")).Icon(closeIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
						c.After(func() { m.editorSplit = nil; m.focusActiveSource() })
					}
				})
				pane := target.source
				if right {
					pane = s.rightPane()
				}
				pane.applyEditorPreferences(m.editorPrefs)
				pane.view.Snapshot.Wrap = target.source.view.Snapshot.Wrap
				pane.view.Snapshot.Language = target.format()
				pane.light = m.light
				pane.onControlClick = nil
				if !blocked && m.ide != nil {
					pane.onControlClick = func(offset int, pastLine bool) bool {
						s.rightFocused = right
						if m.active != target {
							m.activate(target)
						}
						return m.controlClickSource(target, offset, pastLine)
					}
				}
				pane.onFocused = func() {
					if !blocked && (m.active != target || s.rightFocused != right) {
						c.After(func() { s.rightFocused = right; m.activate(target); target.source.focus = false; pane.focus = true })
					}
				}
				box := pane.declare(part.Part("editor"), labelForSplit(right), !blocked).FillWidth().Grow(1).MinHeight(0)
				if !blocked {
					m.editorContextMenu(part.Part("menu"), box, target, pane)
				}

			})
		}
	})
}

func labelForSplit(right bool) string {
	if right {
		return "右侧编辑区"
	}
	return "左侧编辑区"
}
