package editor

import (
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

type editorShortcut uint8

const (
	shortcutNone editorShortcut = iota
	shortcutNewFile
	shortcutNewWindow
	shortcutOpenFile
	shortcutOpenLink
	shortcutOpenProject
	shortcutSave
	shortcutSaveAs
	shortcutCloseTab
	shortcutNextTab
	shortcutPreviousTab
	shortcutQuickOpen
	shortcutCommandPalette
	shortcutReopenTab
	shortcutSaveAll
	shortcutRecentFiles
	shortcutDirectorySearch
	shortcutFind
	shortcutReplace
	shortcutFindNext
	shortcutFindPrevious
	shortcutSearchNewline
	shortcutWrap
	shortcutGotoLine
	shortcutToggleBookmark
	shortcutNextBookmark
	shortcutPreviousBookmark
	shortcutDuplicateLine
	shortcutDuplicateLineAbove
	shortcutSelectNext
	shortcutSelectAllMatches
	shortcutSplitSelection
	shortcutCaretAbove
	shortcutCaretBelow
	shortcutDeleteLine
	shortcutMoveLineUp
	shortcutMoveLineDown
	shortcutColumnUp
	shortcutColumnDown
	shortcutColumnLeft
	shortcutColumnRight
	shortcutFindSelection
	shortcutDirectoryReplace
	shortcutFiles
	shortcutRevealProjectFile
	shortcutOutline
	shortcutGit
	shortcutGitCommit
	shortcutTerminal
	shortcutOpenSettings
	shortcutComplete
	shortcutFoldAll
	shortcutUnfoldAll
	shortcutNavigateBack
	shortcutNavigateForward
	shortcutOrdinarySplit
	shortcutJavaSymbols
	shortcutGitPush
	shortcutGitNewBranch
	shortcutNamingFormat
	shortcutRenameProjectEntry
	shortcutCalculateSelection
	shortcutInsertDate
	shortcutConvertDate
	shortcutGitUpdate
	shortcutGitFetch
	shortcutGitOperations
	shortcutJavaImplementation
	shortcutOpenTabs
	editorShortcutCount
)

func locationNavigationChord(key gfx.Key) keymap.Chord {
	modifiers := ui.Alt
	if keymap.Primary == gfx.ModifierMeta {
		modifiers |= gfx.ModifierMeta
	}
	return keymap.Chord{Modifiers: modifiers, Key: key}
}

var controlY = keymap.Chord{Modifiers: keymap.Primary, Char: 'y'}

// Keep Option+Shift+arrows available for native word selection on macOS.
const columnModifiers = ui.Alt | ui.Shift | (keymap.Primary & gfx.ModifierMeta)

func gitOperationsChord() keymap.Chord {
	if keymap.Primary == gfx.ModifierMeta {
		return keymap.Chord{Modifiers: ui.Ctrl, Char: 'v'}
	}
	return keymap.Chord{Modifiers: ui.Alt, Char: '`'}
}

var editorShortcutSpecs = [editorShortcutCount]struct {
	id, label string
	chord     keymap.Chord
}{
	shortcutComplete:           {"complete", "补全文档词 / 关键字", keymap.Chord{Modifiers: ui.Alt, Char: '/'}},
	shortcutFoldAll:            {"foldAll", "折叠全部", keymap.Chord{Modifiers: keymap.Primary | ui.Shift, Char: '['}},
	shortcutUnfoldAll:          {"unfoldAll", "展开全部", keymap.Chord{Modifiers: keymap.Primary | ui.Shift, Char: ']'}},
	shortcutNavigateBack:       {"navigateBack", "返回上一个位置", locationNavigationChord(gfx.KeyLeft)},
	shortcutNavigateForward:    {"navigateForward", "前进到下一个位置", locationNavigationChord(gfx.KeyRight)},
	shortcutOrdinarySplit:      {"ordinarySplit", "打开 / 关闭普通分屏", keymap.Chord{Modifiers: keymap.Primary, Char: '\\'}},
	shortcutNewFile:            {"newFile", "新建文件", keymap.Chord{Modifiers: keymap.Primary, Char: 'n'}},
	shortcutNewWindow:          {"newWindow", "新建窗口", keymap.Chord{Modifiers: keymap.Primary | ui.Shift, Char: 'n'}},
	shortcutOpenFile:           {"openFile", "打开文件", keymap.Chord{Modifiers: keymap.Primary, Char: 'o'}},
	shortcutOpenLink:           {"openLink", "打开链接文件", keymap.Chord{Modifiers: keymap.Primary | ui.Shift, Char: 'l'}},
	shortcutOpenProject:        {"openProject", "添加项目", keymap.Chord{Modifiers: keymap.Primary | ui.Shift, Char: 'o'}},
	shortcutSave:               {"save", "保存", keymap.Chord{Modifiers: keymap.Primary, Char: 's'}},
	shortcutSaveAs:             {"saveAs", "另存为", keymap.Chord{Modifiers: keymap.Primary | ui.Shift, Char: 's'}},
	shortcutCloseTab:           {"closeTab", "关闭当前标签", keymap.Chord{Modifiers: keymap.Primary, Char: 'w'}},
	shortcutNextTab:            {"nextTab", "下一个标签", keymap.Chord{Modifiers: ui.Ctrl, Key: gfx.KeyTab}},
	shortcutPreviousTab:        {"previousTab", "上一个标签", keymap.Chord{Modifiers: ui.Ctrl | ui.Shift, Key: gfx.KeyTab}},
	shortcutQuickOpen:          {"quickOpen", "快速打开文件", keymap.Chord{Modifiers: keymap.Primary, Char: 'p'}},
	shortcutOpenTabs:           {"openTabs", "已打开文件", keymap.Chord{Modifiers: keymap.Primary | ui.Alt, Char: 'p'}},
	shortcutCommandPalette:     {"commandPalette", "命令面板", keymap.Chord{Modifiers: keymap.Primary | ui.Shift, Char: 'p'}},
	shortcutReopenTab:          {"reopenTab", "恢复关闭标签", keymap.Chord{Modifiers: keymap.Primary | ui.Shift, Char: 't'}},
	shortcutSaveAll:            {"saveAll", "全部保存", keymap.Chord{Modifiers: keymap.Primary | ui.Alt, Char: 's'}},
	shortcutRecentFiles:        {"recentFiles", "最近打开", keymap.Chord{Modifiers: keymap.Primary, Char: 'e'}},
	shortcutDirectorySearch:    {"directorySearch", "在目录中查找", keymap.Chord{Modifiers: keymap.Primary | ui.Shift, Char: 'f'}},
	shortcutDirectoryReplace:   {"directoryReplace", "在目录中替换", keymap.Chord{Modifiers: keymap.Primary | ui.Shift, Char: 'h'}},
	shortcutSelectNext:         {"selectNext", "选择下一个相同内容", keymap.Chord{Modifiers: keymap.Primary | ui.Alt, Char: 'd'}},
	shortcutSelectAllMatches:   {"selectAllMatches", "选择全部相同内容", keymap.Chord{Modifiers: keymap.Primary | ui.Alt | ui.Shift, Char: 'd'}},
	shortcutSplitSelection:     {"splitSelection", "拆分为多行选区", keymap.Chord{Modifiers: keymap.Primary | ui.Alt | ui.Shift, Char: 'l'}},
	shortcutCaretAbove:         {"caretAbove", "向上添加光标", keymap.Chord{Modifiers: keymap.Primary | ui.Alt, Key: gfx.KeyUp}},
	shortcutCaretBelow:         {"caretBelow", "向下添加光标", keymap.Chord{Modifiers: keymap.Primary | ui.Alt, Key: gfx.KeyDown}},
	shortcutFind:               {"find", "查找", keymap.Chord{Modifiers: keymap.Primary, Char: 'f'}},
	shortcutReplace:            {"replace", "替换", keymap.Chord{Modifiers: keymap.Primary, Char: 'r'}},
	shortcutFindNext:           {"findNext", "下一个匹配", keymap.Chord{Key: gfx.KeyF3}},
	shortcutFindPrevious:       {"findPrevious", "上一个匹配", keymap.Chord{Modifiers: ui.Shift, Key: gfx.KeyF3}},
	shortcutSearchNewline:      {"searchNewline", "查找框内输入换行", keymap.Chord{Modifiers: keymap.Primary, Key: gfx.KeyEnter}},
	shortcutWrap:               {"wrap", "自动折行", keymap.Chord{Modifiers: ui.Alt, Char: 'z'}},
	shortcutGotoLine:           {"gotoLine", "转到行", keymap.Chord{Modifiers: keymap.Primary, Char: 'g'}},
	shortcutToggleBookmark:     {"toggleBookmark", "切换行书签", keymap.Chord{Modifiers: keymap.Primary, Key: gfx.KeyF2}},
	shortcutNextBookmark:       {"nextBookmark", "下一个书签", keymap.Chord{Key: gfx.KeyF2}},
	shortcutPreviousBookmark:   {"previousBookmark", "上一个书签", keymap.Chord{Modifiers: ui.Shift, Key: gfx.KeyF2}},
	shortcutDuplicateLine:      {"duplicateLine", "复制当前行", keymap.Chord{Modifiers: keymap.Primary, Char: 'd'}},
	shortcutDuplicateLineAbove: {"duplicateLineAbove", "向上复制行", keymap.Chord{Modifiers: keymap.Primary | ui.Shift, Char: 'd'}},
	shortcutDeleteLine:         {"deleteLine", "删除选中行", keymap.Chord{Modifiers: keymap.Primary, Char: 'l'}},
	shortcutMoveLineUp:         {"moveLineUp", "上移选中行", keymap.Chord{Modifiers: ui.Alt, Key: gfx.KeyUp}},
	shortcutMoveLineDown:       {"moveLineDown", "下移选中行", keymap.Chord{Modifiers: ui.Alt, Key: gfx.KeyDown}},
	shortcutColumnUp:           {"columnUp", "向上扩展列选择", keymap.Chord{Modifiers: columnModifiers, Key: gfx.KeyUp}},
	shortcutColumnDown:         {"columnDown", "向下扩展列选择", keymap.Chord{Modifiers: columnModifiers, Key: gfx.KeyDown}},
	shortcutColumnLeft:         {"columnLeft", "向左扩展列选择", keymap.Chord{Modifiers: columnModifiers, Key: gfx.KeyLeft}},
	shortcutColumnRight:        {"columnRight", "向右扩展列选择", keymap.Chord{Modifiers: columnModifiers, Key: gfx.KeyRight}},
	shortcutFindSelection:      {"findSelection", "仅在选区内查找", keymap.Chord{Modifiers: ui.Alt, Char: 'l'}},
	shortcutFiles:              {"files", "文件栏", keymap.Chord{Modifiers: keymap.Primary, Char: 'b'}},
	shortcutRevealProjectFile:  {"revealProjectFile", "在项目中定位当前文件", keymap.Chord{Modifiers: keymap.Primary | ui.Shift, Char: 'e'}},
	shortcutJavaSymbols:        {"javaSymbols", "搜索 Java 类和方法", keymap.Chord{Modifiers: keymap.Primary | ui.Alt, Char: 'n'}},
	shortcutOutline:            {"outline", "文档大纲 / 文件结构", keymap.Chord{Modifiers: keymap.Primary | ui.Alt, Char: 'b'}},
	shortcutGit:                {"git", "Git", keymap.Chord{Modifiers: keymap.Primary | ui.Shift, Char: 'g'}},
	shortcutGitUpdate:          {"gitUpdate", "Git 更新项目 / 拉取", keymap.Chord{Modifiers: keymap.Primary, Char: 't'}},
	shortcutGitFetch:           {"gitFetch", "获取远程更新", keymap.Chord{Modifiers: keymap.Primary | ui.Alt | ui.Shift, Char: 'f'}},
	shortcutGitOperations:      {"gitOperations", "Git 操作", gitOperationsChord()},
	shortcutJavaImplementation: {"javaImplementation", "跳转到 Java 实现", keymap.Chord{Modifiers: keymap.Primary | ui.Alt, Char: 'i'}},
	shortcutGitPush:            {"gitPush", "推送 Git 分支", keymap.Chord{Modifiers: keymap.Primary | ui.Shift, Char: 'k'}},
	shortcutGitNewBranch:       {"gitNewBranch", "新建 Git 分支", keymap.Chord{Modifiers: keymap.Primary | ui.Alt | ui.Shift, Char: 'n'}},
	shortcutGitCommit:          {"gitCommit", "打开 Git 提交面板", keymap.Chord{Modifiers: keymap.Primary, Char: 'k'}},
	shortcutTerminal:           {"terminal", "终端", keymap.Chord{Modifiers: keymap.Primary | ui.Alt, Char: 't'}},
	shortcutOpenSettings:       {"settings", "设置", keymap.Chord{Modifiers: keymap.Primary, Char: ','}},
	shortcutNamingFormat:       {"namingFormat", "大小写与命名格式", keymap.Chord{Modifiers: ui.Alt | ui.Shift, Char: 'u'}},
	shortcutRenameProjectEntry: {"renameProjectEntry", "重命名项目文件或文件夹", keymap.Chord{Modifiers: ui.Alt | ui.Shift, Char: 'r'}},
	shortcutCalculateSelection: {"calculateSelection", "计算四则表达式", keymap.Chord{Modifiers: ui.Alt | ui.Shift, Char: 'c'}},
	shortcutInsertDate:         {"insertDate", "插入当前时间", keymap.Chord{Modifiers: ui.Alt | ui.Shift, Char: 'd'}},
	shortcutConvertDate:        {"convertDate", "日期与时间戳转换", keymap.Chord{Modifiers: ui.Alt | ui.Shift, Char: 't'}},
}

// An absent action uses its default. A zero override explicitly removes its binding.
type shortcutOverrides map[string]keymap.Chord

func (bindings shortcutOverrides) chord(action editorShortcut) keymap.Chord {
	spec := editorShortcutSpecs[action]
	if len(bindings) == 0 {
		return spec.chord
	}
	if chord, found := bindings[spec.id]; found && (chord == (keymap.Chord{}) || assignableEditorShortcut(action, chord)) {
		return chord
	}
	// Existing custom bindings take precedence when a new default is introduced.
	for other := shortcutNewFile; other < editorShortcutCount; other++ {
		if other != action && spec.chord.Valid() && bindings[editorShortcutSpecs[other].id] == spec.chord {
			return keymap.Chord{}
		}
	}
	return spec.chord
}

func (bindings shortcutOverrides) actionFor(chord keymap.Chord) editorShortcut {
	if chord.Valid() {
		for action := shortcutNewFile; action < editorShortcutCount; action++ {
			if bindings.chord(action) == chord {
				return action
			}
		}
	}
	return shortcutNone
}

func assignableEditorShortcut(action editorShortcut, chord keymap.Chord) bool {
	if !chord.Valid() || (keymap.Primary != gfx.ModifierMeta && chord.Modifiers&gfx.ModifierMeta != 0) {
		return false
	}
	if chord == controlY {
		return action == shortcutDeleteLine
	}
	if chord.Modifiers&(keymap.Primary|ui.Ctrl|ui.Alt) == 0 {
		return chord.Key >= gfx.KeyF1 && chord.Key <= gfx.KeyF12
	}
	// Windows owns window switching/closing. Focused text fields own standard editing chords.
	if chord.Modifiers&ui.Alt != 0 {
		switch chord.Key {
		case gfx.KeyTab, gfx.KeyF4, gfx.KeyEscape:
			return false
		}
		return chord.Char != ' ' || chord.Modifiers&keymap.Primary != 0
	}
	switch chord.Key {
	case gfx.KeyEscape, gfx.KeyBackspace, gfx.KeyDelete, gfx.KeyLeft, gfx.KeyRight, gfx.KeyHome, gfx.KeyEnd:
		return false
	case gfx.KeyInsert:
		return chord.Modifiers != keymap.Primary
	}
	if chord.Modifiers == keymap.Primary {
		return !strings.ContainsRune("acvxyz", rune(chord.Char))
	}
	return chord.Char != 'z'
}

func (m *editorApp) projectContentSearchShortcut() keymap.Chord {
	chord := keymap.Chord{Modifiers: ui.Ctrl, Char: 'h'}
	action := m.keyBindings.actionFor(chord)
	if m.ide != nil && (action == shortcutNone || action == shortcutReplace) {
		return chord
	}
	return keymap.Chord{}
}

func (m *editorApp) editorShortcutBinding(action editorShortcut) keymap.Chord {
	chord := m.keyBindings.chord(action)
	macIDEHide := m.ide != nil && keymap.Primary == gfx.ModifierMeta && chord == (keymap.Chord{Modifiers: keymap.Primary, Char: 'h'})
	if action == shortcutReplace && chord.Valid() && (chord == m.projectContentSearchShortcut() || macIDEHide) {
		local := editorShortcutSpecs[shortcutReplace].chord
		if m.keyBindings.actionFor(local) == shortcutNone {
			return local
		}
		return keymap.Chord{}
	}
	return chord
}

func (m *editorApp) shortcutPressed(c ui.C, action editorShortcut) bool {
	chord := m.editorShortcutBinding(action)
	return chord.Valid() && ui.Shortcut(c.Part(editorShortcutSpecs[action].id), chord.Modifiers, chord.Name())
}

func (m *editorApp) applyShortcutBindings(bindings shortcutOverrides, preset string) {
	m.keyBindings = bindings
	m.keyPreset = preset
	for _, shell := range m.tools.terminals {
		shell.setToggleShortcut(bindings.chord(shortcutTerminal))
	}
}

func (m *editorApp) shortcutHint(label string, action editorShortcut) string {
	label = m.menuText(label)
	if binding := m.editorShortcutBinding(action).Label(); binding != "" {
		if alternate := m.alternateSearchShortcut(action); alternate.Valid() {
			binding += " / " + alternate.Label()
		}
		return label + " · " + binding
	}
	return label
}

func (m *editorApp) shortcutMenu(item ui.MenuItem, action editorShortcut) ui.MenuItem {
	if chord := m.editorShortcutBinding(action); chord.Valid() {
		return item.Keys(chord.Modifiers, chord.Name())
	}
	return item
}

func (m *editorApp) alternateSearchShortcut(action editorShortcut) keymap.Chord {
	chord := keymap.Chord{Modifiers: keymap.Primary, Char: 'h'}
	switch action {
	case shortcutReplace:
		if m.ide != nil {
			return keymap.Chord{}
		}
	case shortcutDirectoryReplace:
		chord.Modifiers |= ui.Shift
	default:
		return keymap.Chord{}
	}
	if !m.keyBindings.chord(action).Valid() || m.keyBindings.actionFor(chord) != shortcutNone {
		return keymap.Chord{}
	}
	return chord
}

func (m *editorApp) editorShortcuts(c ui.C) {
	if chord := m.projectContentSearchShortcut(); chord.Valid() && ui.Shortcut(c.Part("project-content"), chord.Modifiers, chord.Name()) {
		c.After(func() { m.openProjectContentSearch(true) })
	}
	for _, action := range []editorShortcut{shortcutReplace, shortcutDirectoryReplace} {
		chord := m.alternateSearchShortcut(action)
		if chord.Valid() && ui.Shortcut(c.Key(editorShortcutSpecs[action].id), chord.Modifiers, chord.Name()) {
			c.After(func() { m.runEditorShortcut(action) })
		}
	}
	for action := shortcutNewFile; action < editorShortcutCount; action++ {
		if action == shortcutOpenSettings || action == shortcutSearchNewline ||
			action >= shortcutNamingFormat && action <= shortcutConvertDate || action == shortcutDeleteLine && m.keyBindings.chord(action) == controlY {
			continue
		}
		if chord := m.keyBindings.chord(action); chord.Key != gfx.KeyUnknown &&
			(action >= shortcutMoveLineUp && action <= shortcutColumnRight ||
				action == shortcutDuplicateLine || action == shortcutDuplicateLineAbove || action == shortcutDeleteLine) {
			continue
		}
		if m.shortcutPressed(c, action) {
			c.After(func() {
				if action == shortcutQuickOpen && m.keyBindings.chord(action) == (keymap.Chord{Modifiers: keymap.Primary, Char: 'p'}) &&
					m.javaTab(m.active) && m.active.source.focused && m.requestJavaParameters() {
					return
				}
				m.runEditorShortcut(action)
			})
		}
	}
}

func (m *editorApp) functionShortcut(event gfx.KeyEvent) gfx.EventResult {
	defer m.useWindowLanguage()()
	if result := m.recordShortcut(event); result.Handled {
		return result
	}
	if m.ide != nil && m.ide.java.structureOpen && !event.Release && !m.appSettings.open {
		if result := m.ide.structureSplit.Key(event); result.Handled {
			return result
		}
	}
	if m.ide != nil && m.ide.dock.expanded && !event.Release && !m.appSettings.open {
		if result := m.ide.dock.split(m.ide.dock.position(m.ide.dock.active)).Key(event); result.Handled {
			return result
		}
	}
	if m.ideDevelopmentKey(event) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Release || event.Key < gfx.KeyF1 || event.Key > gfx.KeyF12 {
		return gfx.EventResult{}
	}
	if !m.appSettings.open && !m.interactionBlocked() && m.gitInlineKey(event) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	chord, _ := keymap.FromEvent(event)
	action := m.keyBindings.actionFor(chord)
	if m.ide != nil && !m.appSettings.open && !m.interactionBlocked() {
		if m.frontendIDEKey(event) || m.idePythonKey(event) || m.ideJavaKey(event) {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if action == shortcutNone && event.Key == gfx.KeyF12 && event.Modifiers == gfx.ModifierAlt {
			m.useTool("终端")
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if action == shortcutNone && event.Key == gfx.KeyF10 && event.Modifiers == gfx.ModifierShift {
			if root, script := m.pythonContext(); script != "" {
				build := &m.ide.build
				if build.run == nil {
					build.open, build.python, build.mavenConsole = true, true, false
					m.showIDETool(ideBuild)
					m.startIDETask(ideBuildTarget{root, "Python"}, "script", script)
				}
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
	}
	if action >= shortcutNamingFormat && action <= shortcutConvertDate {
		handled := m.runFocusedDocumentShortcut(action, event)
		return gfx.EventResult{Handled: handled, Repaint: handled}
	}
	handled := m.runEditorShortcut(action)
	return gfx.EventResult{Handled: handled, Repaint: handled}
}

func (m *editorApp) runEditorShortcut(action editorShortcut) (handled bool) {
	if action != shortcutNone && m.diagnosticLog().enabled {
		defer func() {
			event := "shortcut." + editorShortcutSpecs[action].id
			if !handled {
				m.recordDiagnostic(event, errDiagnosticUnavailable)
			} else {
				m.recordDiagnostic(event, nil)
			}
		}()
	}
	if action == shortcutNone || m.interactionBlocked() {
		return false
	}
	if action == shortcutOpenSettings {
		if m.appSettings.shortcutEdit.recording() {
			return false
		}
		m.toggleApplicationSettings()
		return true
	}
	if m.appSettings.open {
		return false
	}
	if m.vaultActive() && m.active == nil && action == shortcutCloseTab {
		m.closePasswordVault()
		return true
	}
	if v := m.passwordVault; m.vaultActive() && v.store != nil && action == shortcutFind && m.active == nil {
		v.detailOpen, v.focusSearch = false, true
		return true
	}
	switch action {
	case shortcutNamingFormat, shortcutCalculateSelection, shortcutInsertDate, shortcutConvertDate:
		return m.openDocumentTool(action, m.documentToolPane(), nil)
	case shortcutRenameProjectEntry:
		node := m.projectEntryToRename(gfx.ID{})
		if node == nil {
			return false
		}
		m.openProjectRename(node.path, node.directory)
	case shortcutDirectorySearch, shortcutDirectoryReplace:
		m.openDirectorySearch("")
		m.directorySearch.replaceMode = action == shortcutDirectoryReplace
	case shortcutNavigateBack:
		m.navigateLocation(-1)
	case shortcutNavigateForward:
		m.navigateLocation(1)
	case shortcutOrdinarySplit:
		if m.editorSplit != nil {
			m.editorSplit = nil
		} else {
			m.openEditorSplit(m.active)
		}
	case shortcutJavaSymbols:
		if m.javaSymbolRoot() == "" {
			return false
		}
		m.openJavaSymbols()
	case shortcutOpenTabs:
		m.openTabPalette()
	case shortcutQuickOpen, shortcutCommandPalette:
		m.openNavigationPalette(action == shortcutCommandPalette)
	case shortcutRecentFiles:
		if m.store == nil {
			return false
		}
		m.showHistory = true
	case shortcutReopenTab:
		m.reopenClosedTab()
	case shortcutSaveAll:
		m.saveAllTabs()
	case shortcutNewFile:
		m.newDocument()
	case shortcutNewWindow:
		if m.newWindow == nil || !m.modeEnabled(false) {
			return false
		}
		m.newWindow()
	case shortcutOpenFile:
		m.open()
	case shortcutOpenLink:
		m.openLinkedFileDialog()
	case shortcutOpenProject:
		m.openFolder()
	case shortcutFiles:
		m.toggleFiles()
	case shortcutGit:
		m.useTool("Git")
	case shortcutGitCommit:
		m.openGitCommitPanel()
	case shortcutJavaImplementation:
		if m.ide == nil || !m.javaTab(m.active) {
			return false
		}
		m.requestJava("implementation")
	case shortcutGitOperations:
		if m.ide == nil || m.currentToolbarProject() == "" {
			return false
		}
		m.toggleGitWorkspaceOperations()
	case shortcutGitFetch, shortcutGitUpdate:
		if m.ide == nil {
			return false
		}
		state := &m.workspaceToolbar.git
		repo := state.repository(state.root)
		gitAction := gitPull
		if action == shortcutGitFetch {
			gitAction = gitFetch
		}
		if !repo.canSync(gitAction) {
			if !state.open && m.currentToolbarProject() != "" {
				m.toggleGitWorkspaceOperations()
				return true
			}
			return false
		}
		if !m.bindToolbarGit(repo) {
			return false
		}
		if gitAction == gitPull && m.gitActivity.preferences.Rebase {
			gitAction = gitPullRebase
		}
		m.startGit(gitAction, "", nil)
	case shortcutGitPush, shortcutGitNewBranch:
		state := &m.workspaceToolbar.git
		repo := state.repository(state.root)
		if m.ide == nil || repo.head == "" || m.tools.git.request != nil {
			return false
		}
		if action == shortcutGitPush {
			m.openToolbarGitPush(repo)
		} else if repo.operation == "" {
			m.openCreateToolbarBranch(repo, "")
		}
	case shortcutTerminal:
		m.useTool("终端")
	default:
		tab := m.active
		if tab == nil {
			return false
		}
		protectedPane := tab.protection != nil && tab.protection.pane != nil
		switch action {
		case shortcutRevealProjectFile:
			m.revealProjectFile(tab.doc.path)
		case shortcutComplete, shortcutFoldAll, shortcutUnfoldAll:
			if m.editorSplit == nil && !editableTextSource(tab) {
				return false
			}
			pane := m.splitEditingPane()
			if pane == nil || pane.readOnly {
				return false
			}
			if action == shortcutComplete {
				if m.ide != nil && pane == tab.source && m.frontendTab(tab) {
					m.requestFrontend("completion")
					return true
				}
				if m.ide != nil && pane == tab.source && m.javaTab(tab) {
					m.requestJava("completion")
					return true
				}
				if m.ide != nil && pane == tab.source && m.pythonTab(tab) {
					m.requestPython("completion")
					return true
				}
				pane.openCompletion()
			} else {
				pane.foldAll(action == shortcutFoldAll)
			}
		case shortcutSelectNext, shortcutSelectAllMatches, shortcutSplitSelection, shortcutCaretAbove, shortcutCaretBelow:
			if !editableTextSource(tab) && !protectedPane || tab.largeText != nil {
				return false
			}
			pane := m.splitEditingPane()
			if _, composing := pane.text.Composition(); composing {
				return false
			}
			switch action {
			case shortcutSelectNext, shortcutSelectAllMatches:
				pane.selectNextOccurrence(action == shortcutSelectAllMatches)
			case shortcutSplitSelection:
				pane.splitSelectionLines()
			case shortcutCaretAbove:
				pane.addVerticalCaret(-1)
			case shortcutCaretBelow:
				pane.addVerticalCaret(1)
			}
			pane.focus = true
		case shortcutFind:
			m.maximizedPanel = panelNone
			m.leavePasswordVault()
			tab.openSearch()
		case shortcutReplace:
			m.maximizedPanel = panelNone
			m.leavePasswordVault()
			tab.openReplace()
		case shortcutFindNext, shortcutFindPrevious:
			if !tab.canFind() {
				return false
			}
			direction := 1
			if action == shortcutFindPrevious {
				direction = -1
			}
			m.stepSearch(tab, direction)
		case shortcutSave, shortcutSaveAs:
			if m.leavePasswordVault() {
				m.focusActiveSource()
			}
			m.saveTab(tab, action == shortcutSaveAs)
		case shortcutCloseTab:
			m.closeTab(tab)
		case shortcutNextTab:
			m.stepTab(1)
		case shortcutPreviousTab:
			m.stepTab(-1)
		case shortcutOutline:
			if m.ide != nil && m.javaTab(tab) {
				m.toggleJavaStructure()
			} else {
				m.toggleMarkdownOutline()
			}
		case shortcutGotoLine:
			m.openGotoLine()
		case shortcutToggleBookmark:
			m.toggleTextBookmark(tab)
		case shortcutNextBookmark, shortcutPreviousBookmark:
			m.stepTextBookmark(tab, action == shortcutNextBookmark)
		case shortcutFindSelection:
			return m.toggleSearchSelection(tab)
		case shortcutColumnUp, shortcutColumnDown, shortcutColumnLeft, shortcutColumnRight:
			return m.runPaneEditingShortcut(tab, m.splitEditingPane(), action)
		case shortcutDuplicateLine, shortcutDuplicateLineAbove, shortcutDeleteLine, shortcutMoveLineUp, shortcutMoveLineDown:
			if m.editorSplit == nil && !editableTextSource(tab) && !protectedPane && (tab.largeText == nil || tab.largeText.editing == nil) {
				return false
			}
			command := components.CodeEditorDuplicateLinesDown
			switch action {
			case shortcutDuplicateLineAbove:
				command = components.CodeEditorDuplicateLinesUp
			case shortcutDeleteLine:
				command = components.CodeEditorDeleteLines
			case shortcutMoveLineUp:
				command = components.CodeEditorMoveLinesUp
			case shortcutMoveLineDown:
				command = components.CodeEditorMoveLinesDown
			}
			return m.runLineCommand(tab, m.splitEditingPane(), command)
		case shortcutWrap:
			if tab.localSearchPane() == nil && (tab.largeText == nil || tab.largeText.editing == nil) {
				return false
			}
			if m.leavePasswordVault() {
				m.focusActiveSource()
			}
			tab.toggleWrap()
		default:
			return false
		}
	}
	return true
}

func (m *editorApp) runPaneEditingShortcut(tab *editorTab, pane *editorPane, action editorShortcut) bool {
	if pane == nil || pane.readOnly {
		return false
	}
	switch action {
	case shortcutMoveLineUp:
		return m.runLineCommand(tab, pane, components.CodeEditorMoveLinesUp)
	case shortcutMoveLineDown:
		return m.runLineCommand(tab, pane, components.CodeEditorMoveLinesDown)
	case shortcutDuplicateLine:
		return m.runLineCommand(tab, pane, components.CodeEditorDuplicateLinesDown)
	case shortcutDuplicateLineAbove:
		return m.runLineCommand(tab, pane, components.CodeEditorDuplicateLinesUp)
	case shortcutDeleteLine:
		return m.runLineCommand(tab, pane, components.CodeEditorDeleteLines)
	case shortcutColumnUp, shortcutColumnDown, shortcutColumnLeft, shortcutColumnRight:
		if tab.largeText != nil {
			return false
		}
		directions := [...]gfx.Key{gfx.KeyUp, gfx.KeyDown, gfx.KeyLeft, gfx.KeyRight}
		return pane.extendColumnSelection(directions[action-shortcutColumnUp])
	}
	return false
}

func (m *editorApp) runLineCommand(tab *editorTab, pane *editorPane, command components.CodeEditorCommand) bool {
	if tab.largeText != nil && tab.largeText.editing != nil {
		tab.largeEditCodeCommand(command)
		return true
	}
	if pane == nil || pane.readOnly || pane.text.CompositionActive() {
		return false
	}
	command.Apply(pane.text)
	if pane.recording != nil {
		pane.recording.append(macroStep{Code: command})
	}
	pane.focus = true
	return true
}
