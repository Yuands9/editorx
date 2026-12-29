package editor

import (
	"runtime"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/window"
)

func (m *editorApp) sourceEditor(c ui.C, tab *editorTab, blocked bool) ui.Box {
	tab.source.onFocused, tab.source.onControlClick = nil, nil
	tab.source.wikiProject = markdownWikiProject{}
	tab.source.wikiBuffers = nil
	if !blocked && tab.format() == "Markdown" && tab.protection == nil && tab.source.automaticCompletion {
		root := m.projectRoot(tab.doc.path)
		tab.source.wikiProject = markdownWikiProject{root: root, source: tab.doc.path, catalog: m.watchedProjectCatalog(root)}
		tab.source.wikiBuffers = m.markdownOpenBuffers
	}
	if m.ide != nil && !blocked {
		tab.source.onControlClick = func(offset int, pastLine bool) bool { return m.controlClickSource(tab, offset, pastLine) }
	}
	view := tab.source.view
	snapshot := &view.Snapshot
	live := &tab.markdownInput.live
	if live.ownsComposition() {
		view.Document = nil
		snapshot.Value = tab.source.text.CommittedString()
		snapshot.Caret = live.markedSource.Start
		snapshot.SelectionStart, snapshot.SelectionEnd = live.markedSource.Start, live.markedSource.End
		snapshot.CompositionStart, snapshot.CompositionEnd = 0, 0
	} else if view.Document == nil {
		view.Document = tab.source.text
		snapshot.Value = ""
	}
	snapshot.LineAnnotations = nil
	if !blocked {
		snapshot.LineAnnotations = m.gitBlameLines(tab)
	}
	box := tab.source.declare(c, "代码编辑区", !blocked)
	if !blocked {
		m.editorContextMenu(c, box, tab, tab.source)
	}
	return box
}

func (m *editorApp) editorContextMenu(c ui.C, box ui.Box, tab *editorTab, pane *editorPane) {
	pane.codeShortcut = func(event gfx.KeyEvent) bool {
		if m.interactionBlocked() || event.Key == gfx.KeyUnknown || event.Modifiers == 0 && (event.Key < gfx.KeyF1 || event.Key > gfx.KeyF12) {
			return false
		}
		chord, ok := keymap.FromEvent(event)
		return ok && m.runPaneEditingShortcut(tab, pane, m.keyBindings.actionFor(chord))
	}
	redoModifiers, redoKey := keymap.Primary, "y"
	if runtime.GOOS == "darwin" {
		redoModifiers, redoKey = keymap.Primary|ui.Shift, "z"
	}
	if !pane.readOnly && m.keyBindings.chord(shortcutDeleteLine) == controlY {
		redoModifiers, redoKey = keymap.Primary|ui.Shift, "z"
		if box.Shortcut(controlY.Modifiers, controlY.Name()) {
			c.After(func() { m.runLineCommand(tab, pane, components.CodeEditorDeleteLines) })
		}
	}
	ui.ContextMenu(c, box, func(menu *ui.MenuItems) {
		editor := pane.text
		source := pane == tab.source
		selected := false
		for _, selection := range editor.Selections() {
			if selection.Start != selection.End {
				selected = true
				break
			}
		}
		hasText, canUndo, canRedo := editor.RuneCount() != 0, editor.CanUndo(), editor.CanRedo()
		selectAll := "全选"
		if source && tab.largeText != nil {
			if edit := tab.largeText.editing; edit != nil {
				start, end := edit.position.rangeOffsets()
				selected, hasText = start != end, edit.revision.size != 0
				canUndo, canRedo = len(edit.undo) != 0, len(edit.redo) != 0
			} else {
				selectAll = "全选当前页"
			}
		}
		_, composing := editor.Composition()
		line := m.canCopyEditorLine(tab, pane)
		// An empty paste removes only the selected ranges and forms its own undo unit.
		removeSelection := window.TextEvent{Kind: window.TextPaste}
		menu.RowHeight(28)
		if !pane.readOnly {
			if menu.Item(m.menuText("撤销")).Icon(blankMenuIcon).Keys(keymap.Primary, "z").Disabled(composing || !canUndo).Clicked() {
				c.After(func() {
					m.applyEditorMenuEvent(tab, pane, window.TextEvent{Kind: window.TextCommandEvent, Command: window.TextUndo})
				})
			}
			if menu.Item(m.menuText("重做")).Icon(blankMenuIcon).Keys(redoModifiers, redoKey).Disabled(composing || !canRedo).Clicked() {
				c.After(func() {
					m.applyEditorMenuEvent(tab, pane, window.TextEvent{Kind: window.TextCommandEvent, Command: window.TextRedo})
				})
			}
			menu.Separator()
			if menu.Item(m.menuText("剪切")).Icon(blankMenuIcon).Keys(keymap.Primary, "x").Disabled(composing || !selected && !line).Clicked() {
				c.After(func() {
					if line {
						m.copyEditorLine(tab, pane, true)
					} else if m.copyEditorSelection(tab, pane) {
						m.applyEditorMenuEvent(tab, pane, removeSelection)
					}
				})
			}
		}
		if menu.Item(m.menuText("复制")).Icon(copyIcon).Keys(keymap.Primary, "c").Disabled(composing || !selected && !line).Clicked() {
			c.After(func() {
				if line {
					m.copyEditorLine(tab, pane, false)
				} else if m.copyEditorSelection(tab, pane) {
					pane.focus = true
				}
			})
		}
		if source && tab.format() == "Markdown" && tab.protection == nil && editor.SelectionCount() == 1 {
			label := "复制整篇为富文本"
			if selected {
				label = "复制选区为富文本"
			}
			if menu.Item(uiText(label)).Disabled(composing || !hasText).Clicked() {
				value := editor.CommittedString()
				if selected {
					range_ := editor.Selection()
					value = value[editor.ByteOffset(range_.Start):editor.ByteOffset(range_.End)]
				}
				c.After(func() { m.copyMarkdownRich(tab, value, value) })
			}
		}
		if !pane.readOnly {
			if menu.Item(m.menuText("粘贴")).Icon(blankMenuIcon).Keys(keymap.Primary, "v").Disabled(composing).Clicked() {
				c.After(func() { m.pasteEditorClipboard(tab, pane) })
			}
			if menu.Item(m.menuText("删除选区")).Icon(aiDeleteIcon).Disabled(composing || !selected).Clicked() {
				c.After(func() { m.applyEditorMenuEvent(tab, pane, removeSelection) })
			}
		}
		if menu.Item(m.menuText(selectAll)).Icon(blankMenuIcon).Keys(keymap.Primary, "a").Disabled(composing || !hasText).Clicked() {
			c.After(func() {
				m.applyEditorMenuEvent(tab, pane, window.TextEvent{Kind: window.TextCommandEvent, Command: window.TextSelectAll})
			})
		}

		if (source && tab.canFind()) || tab.searchPaneVisible(pane) {
			menu.Separator()
			if m.shortcutMenu(menu.Item(m.menuText("查找…")).Icon(searchIcon), shortcutFind).Clicked() {
				c.After(func() { tab.openSearchIn(pane) })
			}
			if source && !pane.readOnly && tab.canReplace() &&
				m.shortcutMenu(menu.Item(m.menuText("替换…")).Icon(blankMenuIcon), shortcutReplace).Clicked() {
				c.After(tab.openReplace)
			}
			if source && m.shortcutMenu(menu.Item(m.menuText("转到行…")).Icon(blankMenuIcon), shortcutGotoLine).Clicked() {
				c.After(m.openGotoLine)
			}
		}
		if !pane.readOnly && tab.largeText == nil {
			menu.Separator()
			m.documentToolsMenu(c, menu, pane, composing)
			if m.shortcutMenu(menu.Item(m.menuText("补全文档词 / 关键字")).Icon(blankMenuIcon), shortcutComplete).Clicked() {
				c.After(pane.openCompletion)
			}
			if foldableLanguage(tab.format()) {
				if m.shortcutMenu(menu.Item(m.menuText("折叠全部")).Icon(collapseIcon), shortcutFoldAll).Clicked() {
					c.After(func() { pane.foldAll(true) })
				}
				if m.shortcutMenu(menu.Item(m.menuText("展开全部")).Icon(expandIcon), shortcutUnfoldAll).Clicked() {
					c.After(func() { pane.foldAll(false) })
				}
			}
			menu.Sub(m.menuText("多光标与列编辑"), func(items *ui.MenuItems) {
				if m.shortcutMenu(items.Item(m.menuText("选择下一个相同内容")).Icon(blankMenuIcon), shortcutSelectNext).Clicked() {
					c.After(func() { pane.selectNextOccurrence(false); pane.focus = true })
				}
				if m.shortcutMenu(items.Item(m.menuText("选择全部相同内容")).Icon(blankMenuIcon), shortcutSelectAllMatches).Clicked() {
					c.After(func() { pane.selectNextOccurrence(true); pane.focus = true })
				}
				if m.shortcutMenu(items.Item(m.menuText("拆分为多行选区")).Icon(blankMenuIcon), shortcutSplitSelection).Clicked() {
					c.After(func() { pane.splitSelectionLines(); pane.focus = true })
				}
				items.Separator()
				items.Label(m.menuText("Alt+单击添加光标 · Alt 或 Alt+Shift 拖动列选择"))
			}).Icon(blankMenuIcon)
		}
		if !source {
			return
		}
		m.pluginSelectionMenu(c, menu, tab)
		if source && tab.doc.path != "" && tab.protection == nil && tab.largeText == nil && editor.SelectionCount() == 1 {
			menu.Sub("Git", func(items *ui.MenuItems) {
				if items.Item(uiText("按行提交") + "…").Disabled(tab.modified() || composing).Clicked() {
					c.After(func() { m.openGitPartial(tab.doc.path, 0, 0) })
				}
				submit := items.Item(uiText("提交选中行") + "…").Disabled(tab.modified() || composing || !selected).Clicked()
				history := items.Item(uiText("选区历史")).Disabled(tab.modified() || composing).Clicked()
				if submit || history {
					sel := editor.Selection()
					value := editor.CommittedString()
					start, end := editor.ByteOffset(min(sel.Start, sel.End)), editor.ByteOffset(max(sel.Start, sel.End))
					first := 1 + strings.Count(value[:start], "\n")
					last := first + strings.Count(strings.TrimSuffix(value[start:end], "\n"), "\n")
					if submit {
						c.After(func() { m.openGitPartial(tab.doc.path, first, last) })
					} else {
						c.After(func() { m.openGitLineHistory(tab.doc.path, first, last) })
					}
				}
				if lines := m.gitBlameLines(tab); len(lines) > 0 {
					line := strings.Count(editor.CommittedString()[:editor.ByteOffset(editor.Selection().End)], "\n")
					if line < len(lines) && lines[line] != "" && items.Item(uiText("查看此行提交和差异")).Clicked() {
						c.After(func() { m.openGitBlameCommit(tab, line) })
					}
				}
			})
		}
		if m.todoXEnabled && tab.doc.path != "" && tab.protection == nil && tab.largeText == nil &&
			menu.Item(m.menuText("新建关联待办…")).Icon(plusIcon).Clicked() {
			c.After(func() { m.todoXTaskFromFile(tab) })
		}
		if canProtectFile(tab) {
			menu.Separator()
			m.protectedFileMenu(c, menu, tab)
		}
		if historyEditableTab(tab) && menu.Item(m.menuText("与其他文本对比…")).Icon(historyCompareIcon).Clicked() {
			c.After(m.openTextComparePicker)
		}
		if tab.doc.path != "" && menu.Item(m.menuText("比对历史…")).Icon(historyCompareIcon).Clicked() {
			c.After(func() { m.openHistoryComparison(tab.doc.path, localHistoryVersion{}) })
		}
		if source && aiTextTab(tab) && selected && !composing && editor.SelectionCount() == 1 {
			menu.Separator()
			if menu.Item(uiText("将选区添加到 AI")).Icon(aiAskIcon).Clicked() {
				selection := editor.Selection()
				first, last := editor.ByteOffset(min(selection.Start, selection.End)), editor.ByteOffset(max(selection.Start, selection.End))
				value := editor.CommittedString()
				c.After(func() { m.addAISelection(tab, value, first, last) })
			}
		}
		translateSelection := !composing && tab.hasTranslationSelection()
		translateDocument := tab.canTranslateDocument() && !tab.showingDocumentTranslation()
		importSelection := translateSelection && editor.SelectionCount() == 1 && editableTextSource(tab)
		if translateSelection || translateDocument {
			menu.Separator()
			if translateSelection {
				m.translationSelectionItem(c, menu)
			}
			if translateDocument && menu.Item(m.menuText("整篇翻译")).Icon(translationIcon).Clicked() {
				c.After(func() { m.openDocumentTranslation(tab) })
			}
			if importSelection && menu.Item(m.menuText("识别到密码本…")).Icon(passwordVaultIcon).Clicked() {
				c.After(func() { m.openPasswordSelection(tab) })
			}
		}
	})
}

func (m *editorApp) applyEditorMenuEvent(tab *editorTab, pane *editorPane, event window.TextEvent) {
	// Full large-file editing applies the event to the file revision beyond the viewport.
	if pane.input.Editor == nil && pane.input.OnEvent != nil {
		if _, err := pane.input.OnEvent(event); err != nil {
			m.editorMenuError(tab, err)
			return
		}
	} else {
		event.Apply(pane.text)
	}
	pane.focus = true
}

func (m *editorApp) editorLineClipboardShortcut(event gfx.KeyEvent) bool {
	tab := m.active
	if tab == nil || m.appSettings.open || m.interactionBlocked() || event.Release || event.Target.IsZero() ||
		event.Modifiers != keymap.Primary || event.Text != "c" && event.Text != "x" {
		return false
	}
	if event.Text == "c" && tab.format() == "JSON" && !tab.jsonCompare && tab.jsonPane != jsonSourceOnly &&
		event.Target == tab.result.id && m.canCopyEditorLine(tab, tab.result) {
		if tab.jsonPreview == nil && tab.resultError == "" {
			m.copyResult(tab)
		}
		return true
	}
	for _, pane := range []*editorPane{m.splitEditingPane(), tab.source, tab.result, tab.comparison} {
		if pane != nil && event.Target == pane.id && m.canCopyEditorLine(tab, pane) {
			m.copyEditorLine(tab, pane, event.Text == "x")
			return true
		}
	}
	return false
}

func (m *editorApp) canCopyEditorLine(tab *editorTab, pane *editorPane) bool {
	if tab.protection != nil || pane.readOnly || pane.text.CompositionActive() {
		return false
	}
	if tab.hasLargeEdit() && pane == tab.source {
		start, end := tab.largeText.editing.position.rangeOffsets()
		return start == end && tab.largeText.editing.revision.size > 0 && !tab.largeText.busyEditing()
	}
	selection := pane.text.Selection()
	return pane.text.RuneCount() != 0 && pane.text.SelectionCount() == 1 && selection.Start == selection.End
}

func (m *editorApp) copyEditorLine(tab *editorTab, pane *editorPane, cut bool) {
	eol := "\n"
	if tab.doc.eol == "CRLF" {
		eol = "\r\n"
	} else if tab.doc.eol == "CR" {
		eol = "\r"
	}
	editor := pane.text
	var value string
	if tab.hasLargeEdit() && pane == tab.source {
		edit := tab.largeText.editing
		offset, _ := edit.position.rangeOffsets()
		line, err := edit.revision.lineAt(offset)
		if err != nil {
			m.fail(err)
			return
		}
		start, err := edit.revision.lineStart(line)
		if err != nil {
			m.fail(err)
			return
		}
		end, err := edit.revision.lineStart(line + 1)
		if err != nil {
			m.fail(err)
			return
		}
		if !tab.allowLargeEditCopy(start, end) {
			return
		}
		value, err = edit.revision.read(start, end)
		if err != nil {
			m.fail(err)
			return
		}
	} else {
		source, caret := editor.CommittedString(), editor.ByteOffset(editor.Caret())
		start := strings.LastIndexByte(source[:caret], '\n') + 1
		end := len(source)
		if newline := strings.IndexByte(source[caret:], '\n'); newline >= 0 {
			end = caret + newline + 1
		}
		value = source[start:end]
		if strings.HasSuffix(value, "\n") && !strings.HasSuffix(value, "\r\n") && eol != "\n" {
			value = strings.TrimSuffix(value, "\n") + eol
		}
	}
	if !strings.HasSuffix(value, "\n") && !strings.HasSuffix(value, "\r") {
		value += eol
	}
	if err := app.SetClipboardText(value); err != nil {
		m.fail(err)
		return
	}
	if cut {
		m.runLineCommand(tab, pane, components.CodeEditorDeleteLines)
	}
	pane.focus = true
}

func (m *editorApp) copyEditorSelection(tab *editorTab, pane *editorPane) bool {
	var value string
	if pane.input.CopyOverride {
		if pane.input.CopyText == nil {
			return false
		}
		value = pane.input.CopyText()
	} else {
		editor := pane.text
		source := editor.String()
		parts := make([]string, 0, editor.SelectionCount())
		for _, selection := range editor.Selections() {
			if selection.Start != selection.End {
				parts = append(parts, source[editor.ByteOffset(selection.Start):editor.ByteOffset(selection.End)])
			}
		}
		value = strings.Join(parts, "\n")
	}
	if value == "" {
		return false
	}
	writeClipboard := app.SetClipboardText
	if pane.input.CopyRectangular {
		writeClipboard = app.SetRectangularClipboardText
	}
	if err := writeClipboard(value); err != nil {
		m.editorMenuError(tab, err)
		return false
	}
	return true
}

func (m *editorApp) pasteEditorClipboard(tab *editorTab, pane *editorPane) {
	value, rectangular, err := app.ClipboardTextWithFormat()
	if err != nil {
		m.editorMenuError(tab, err)
		return
	}
	if value == "" {
		if pane == tab.source {
			m.pasteMarkdownImage(tab, false)
		}
		return
	}
	if transform := pane.input.TransformPaste; transform != nil && !rectangular {
		value = transform(value)
	}
	m.applyEditorMenuEvent(tab, pane, window.TextEvent{Kind: window.TextPaste, Text: value, Rectangular: rectangular})
}

func (m *editorApp) editorMenuError(tab *editorTab, err error) {
	if tab.largeText != nil {
		tab.largeText.problem = err.Error()
		return
	}
	m.fail(err)
}
