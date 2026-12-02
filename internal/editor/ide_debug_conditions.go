package editor

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

type ideDebugConditionDialog struct {
	open      bool
	tab       *editorTab
	path      string
	line      int
	revision  uint64
	condition ui.Field
}

func cloneIDEBreakpointConditions(source map[string]map[int]string) map[string]map[int]string {
	var result map[string]map[int]string
	for path, conditions := range source {
		if len(conditions) != 0 {
			if result == nil {
				result = make(map[string]map[int]string)
			}
			result[path] = maps.Clone(conditions)
		}
	}
	return result
}

func (m *editorApp) openDebugBreakpointCondition() {
	if m.ide == nil || !m.javaTab(m.active) || m.active.source.text.CompositionActive() {
		return
	}
	d := &m.ide.java.debug
	tab := m.active
	m.syncIDEBreakpointLines(tab, d)
	editor := tab.source.text
	line := lspPositionAt(editor.CommittedString(), editor.ByteOffset(editor.Caret())).Line + 1
	dialog := &ideDebugConditionDialog{open: true, tab: tab, path: tab.doc.path, line: line, revision: editor.TrackEdits()}
	dialog.condition.SetText(d.breakpointConditions[breakpointFilePath(d.breakpoints, dialog.path)][line])
	d.conditionDialog = dialog
}

func (m *editorApp) debugBreakpointConditionModal(c ui.C) {
	d := &m.ide.java.debug
	dialog := d.conditionDialog
	if dialog == nil {
		return
	}
	closeDialog := func() { d.conditionDialog = nil }
	description := fmt.Sprintf(uiText("%s · 第 %d 行。留空时每次命中都会暂停。"), filepath.Base(dialog.path), dialog.line)
	if ui.ModalWith(c, &dialog.open, uiText("条件断点"), ui.ModalSpec{Width: 460, Description: description}, func() {
		ui.TextField(c.Part("condition"), &dialog.condition, uiText("断点条件"), "count > 10").FillWidth().AutoFocus()
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			c.After(closeDialog)
		}
		condition := strings.TrimSpace(dialog.condition.Text())
		if ui.Button(c.Part("save"), uiText("保存")).Disabled(len(condition) > 4096).Clicked() {
			c.After(func() {
				closeDialog()
				if dialog.tab.doc.path != dialog.path || dialog.tab.source.text.TrackEdits() != dialog.revision {
					d.status = uiText("源码已变化，请重新设置断点条件")
					return
				}
				path := breakpointFilePath(d.breakpoints, dialog.path)
				if condition == "" {
					delete(d.breakpointConditions[path], dialog.line)
				} else {
					if d.breakpoints == nil {
						d.breakpoints = make(map[string][]int)
					}
					index, exists := slices.BinarySearch(d.breakpoints[path], dialog.line)
					if !exists {
						d.breakpoints[path] = slices.Insert(d.breakpoints[path], index, dialog.line)
					}
					if d.breakpointConditions == nil {
						d.breakpointConditions = make(map[string]map[int]string)
					}
					if d.breakpointConditions[path] == nil {
						d.breakpointConditions[path] = make(map[int]string)
					}
					d.breakpointConditions[path][dialog.line] = condition
				}
				d.queueBreakpoint(path)
			})
		}
	}) {
		closeDialog()
	}
}
