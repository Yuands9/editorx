package editor

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type gotoLineState struct {
	open    bool
	field   ui.Field
	problem string
	lines   int
}

func (m *editorApp) openGotoLine() {
	tab := m.active
	if tab == nil || !tab.canFind() {
		return
	}
	if tab.largeText != nil && tab.largeText.openingEdit() {
		return
	}
	m.gotoLine = gotoLineState{open: true}
	if pane := tab.localSearchPane(); pane != nil && tab.largeText == nil {
		m.gotoLine.lines = text.LineCount(pane.text.String())
	}
}

func (m *editorApp) gotoLineDialog(c ui.C) {
	state := &m.gotoLine
	tab := m.active
	if !state.open || tab == nil {
		return
	}
	total, hint := 0, uiText("正在读取行号…")
	if large := tab.largeText; large == nil {
		total = state.lines
	} else if large.editing != nil {
		total = large.editing.revision.breaks + 1
	} else if len(large.lines.breaks) > 0 && sameTextFile(large.lines.file, large.file) {
		total = large.lines.total + 1
	} else if large.indexError != "" {
		hint = large.indexError
	}
	if total > 0 {
		hint = fmt.Sprintf(uiText("共 %d 行"), total)
	}
	submitted := false
	ui.ModalWith(c, &state.open, uiText("转到行"), ui.ModalSpec{Width: 340}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			placeholder := uiText("输入行号")
			if tab.largeText == nil {
				placeholder = uiText("行号，或 行号:列号")
			}
			field := ui.TextField(c, &state.field, uiText("行号"), placeholder).FillWidth().AutoFocus()
			submitted = field.Submitted()
			ui.Text(c, hint).Muted().FontSize(12)
			if state.problem != "" {
				ui.Text(c, state.problem).Color(m.theme.Danger).FontSize(12)
			}
		})
	}, func() {
		if ui.Button(c, uiText("取消")).Ghost().Clicked() {
			state.open = false
		}
		button := ui.Button(c, uiText("跳转")).Disabled(total == 0)
		if total == 0 || !(button.Clicked() || submitted) {
			return
		}
		value := strings.ReplaceAll(strings.TrimSpace(state.field.Text()), "：", ":")
		row, col, withColumn := strings.Cut(value, ":")
		line, err := strconv.Atoi(strings.TrimSpace(row))
		if err != nil || line < 1 || line > total {
			state.problem = uiText("请输入文件范围内的行号")
			return
		}
		column := 1
		if withColumn {
			if tab.largeText != nil {
				state.problem = uiText("大文件模式请只输入行号")
				return
			}
			column, err = strconv.Atoi(strings.TrimSpace(col))
			if err != nil || column < 1 {
				state.problem = uiText("请输入有效列号")
				return
			}
		}
		c.After(func() {
			if err := m.revealTextPosition(tab, line, column); err != nil {
				state.problem = err.Error()
				return
			}
			state.open = false
		})
	})
}

func (m *editorApp) revealTextLine(tab *editorTab, line int) error {
	return m.revealTextPosition(tab, line, 1)
}

func (m *editorApp) revealTextPosition(tab *editorTab, line, column int) error {
	pane := tab.source
	if tab.protection != nil {
		pane = tab.protection.pane
		if pane == nil {
			return errFileProtected
		}
	}
	offset := 0
	if state := tab.largeText; state != nil {
		if edit := state.editing; edit != nil {
			if state.busyEditing() {
				return fmt.Errorf("%s", uiText("请等待当前大文件操作完成"))
			}
			if _, composing := pane.text.Composition(); composing {
				return fmt.Errorf("%s", uiText("请先完成中文选词"))
			}
			if line < 1 || line > edit.revision.breaks+1 {
				return fmt.Errorf("%s", uiText("行号超出文件范围"))
			}
			caret, err := edit.revision.lineStart(line - 1)
			if err != nil {
				return err
			}
			state.found, state.search, state.selectedResult = -1, nil, -1
			tab.moveLargeEditCaret(caret, false)
			pane.focus = true
			m.status = fmt.Sprintf(uiText("已跳到第 %d 行"), line)
			return nil
		}
		page, position, err := state.lines.goToLine(tab.doc.path, tab.doc.encoding, line, state.page)
		if err != nil {
			return err
		}
		state.found, state.search, state.selectedResult = -1, nil, -1
		tab.applyLargeTextPage(page)
		offset = position
	} else {
		value := pane.text.String()
		if line < 1 || line > text.LineCount(value) {
			return fmt.Errorf("%s", uiText("行号超出文件范围"))
		}
		offset = text.OffsetAt(value, text.Position{Line: line - 1, Column: column - 1})
		if tab.format() == "Markdown" && tab.markdownMode == "预览" {
			tab.markdownMode = "分屏"
		}
		if tab.format() == "HTML" && tab.htmlMode == "预览" {
			tab.htmlMode = "分屏"
		}
	}
	if tab.format() == "JSON" && !tab.jsonCompare && tab.jsonPane == jsonResultOnly {
		tab.setJSONPaneView(jsonBothPanes)
	}
	pane.text.MoveTo(pane.text.RuneIndex(offset), false)
	pane.view.Code.Reveal(offset)
	pane.focus = true
	m.status = fmt.Sprintf(uiText("已跳到第 %d 行"), line)
	if column > 1 {
		position := text.PositionAt(pane.text.String(), offset)
		m.status = fmt.Sprintf(uiText("已跳到第 %d 行，第 %d 列"), line, position.Column+1)
	}
	return nil
}

type textRewrite uint8

const (
	textUppercase textRewrite = iota
	textLowercase
	textSortLines
	textRemoveBlankLines
)

func rewriteTextSelection(tab *editorTab, action textRewrite) bool {
	if !editableTextSource(tab) {
		return false
	}
	editor := tab.source.text
	if _, composing := editor.Composition(); composing {
		return false
	}
	source, selection := editor.String(), editor.Selection()
	start, end := editor.ByteOffset(selection.Start), editor.ByteOffset(selection.End)
	var replacement string
	switch action {
	case textUppercase, textLowercase:
		if start == end {
			return false
		}
		if action == textUppercase {
			replacement = strings.ToUpper(source[start:end])
		} else {
			replacement = strings.ToLower(source[start:end])
		}
	case textSortLines, textRemoveBlankLines:
		if start == end {
			start, end = 0, len(source)
		} else {
			start = strings.LastIndexByte(source[:start], '\n') + 1
			if end == 0 || source[end-1] != '\n' {
				if next := strings.IndexByte(source[end:], '\n'); next >= 0 {
					end += next + 1
				} else {
					end = len(source)
				}
			}
		}
		content, terminated := strings.CutSuffix(source[start:end], "\n")
		lines := strings.Split(content, "\n")
		if action == textSortLines {
			slices.Sort(lines)
		} else {
			lines = slices.DeleteFunc(lines, func(line string) bool { return strings.TrimSpace(line) == "" })
		}
		replacement = strings.Join(lines, "\n")
		if terminated && len(lines) > 0 {
			replacement += "\n"
		}
	}
	if replacement == source[start:end] {
		return false
	}
	first := editor.RuneIndex(start)
	editor.BreakUndoGroup()
	editor.ReplaceRange(text.Range{Start: first, End: editor.RuneIndex(end)}, replacement)
	editor.BreakUndoGroup()
	if selection.Start != selection.End {
		editor.SetSelection(text.Range{Start: first, End: editor.RuneIndex(start + len(replacement))})
	}
	tab.source.focus = true
	return true
}

func (m *editorApp) textActions(c ui.C, menu *ui.MenuItems, tab *editorTab) {
	if m.shortcutMenu(menu.Item(m.menuText("转到行…")).Disabled(!tab.canFind()), shortcutGotoLine).Clicked() {
		c.After(m.openGotoLine)
	}
	menu.Sub(m.menuText("行书签"), func(items *ui.MenuItems) {
		for _, entry := range []struct {
			label    string
			shortcut editorShortcut
		}{{"切换当前行书签", shortcutToggleBookmark}, {"下一个书签", shortcutNextBookmark}, {"上一个书签", shortcutPreviousBookmark}} {
			if m.shortcutMenu(items.Item(m.menuText(entry.label)), entry.shortcut).Disabled(!tab.canFind()).Clicked() {
				c.After(func() { m.runEditorShortcut(entry.shortcut) })
			}
		}
	})
	current := &tab.source.view.Snapshot
	if menu.Item(m.menuText("显示空白字符")).Checked(current.ShowWhitespace).Disabled(!tab.canFind()).Clicked() {
		current.ShowWhitespace = !current.ShowWhitespace
	}
	if menu.Item(m.menuText("显示换行符")).Checked(current.ShowEOL).Disabled(!tab.canFind()).Clicked() {
		current.ShowEOL = !current.ShowEOL
	}
	menu.Separator()
	editable := editableTextSource(tab)
	if pane := m.documentToolPane(); pane != nil {
		m.documentToolsMenu(c, menu, pane, pane.text.CompositionActive())
	}
	for _, item := range []struct {
		label    string
		command  components.CodeEditorCommand
		shortcut editorShortcut
	}{
		{"复制当前行", components.CodeEditorDuplicateLinesDown, shortcutDuplicateLine},
		{"上移选中行", components.CodeEditorMoveLinesUp, shortcutMoveLineUp},
		{"下移选中行", components.CodeEditorMoveLinesDown, shortcutMoveLineDown},
		{"删除选中行", components.CodeEditorDeleteLines, shortcutDeleteLine},
	} {
		largeEditable := tab.largeText != nil && tab.largeText.editing != nil && !tab.largeText.busyEditing()
		if m.shortcutMenu(menu.Item(m.menuText(item.label)).Disabled(!editable && !largeEditable), item.shortcut).Clicked() {
			c.After(func() {
				if largeEditable {
					tab.largeEditCodeCommand(item.command)
					return
				}
				if _, composing := tab.source.text.Composition(); !composing {
					item.command.Apply(tab.source.text)
					tab.source.focus = true
				}
			})
		}
	}
	for _, item := range []struct {
		label  string
		action textRewrite
	}{
		{"转大写", textUppercase}, {"转小写", textLowercase}, {"行排序（升序）", textSortLines}, {"删除空白行", textRemoveBlankLines},
	} {
		selection := tab.source.text.Selection()
		disabled := !editable || item.action <= textLowercase && selection.Start == selection.End
		if menu.Item(m.menuText(item.label)).Disabled(disabled).Clicked() {
			c.After(func() { rewriteTextSelection(tab, item.action) })
		}
	}
}
