package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestQuickOpenAfterEmptyResults(t *testing.T) {
	m := newEditorApp()
	target := m.addTab(document{path: "alpha.txt", eol: "LF"}, "alpha.txt")
	m.addTab(document{path: "beta.txt", eol: "LF"}, "beta.txt")
	s := openTestSession(t, m)
	if err := s.Keys(testPrimaryKeys("Ctrl+P")); err != nil {
		t.Fatal(err)
	}
	if err := s.Type("alphaq"); err != nil || len(m.palette.matches) != 0 {
		t.Fatal(err)
	}
	if err := s.Driver().Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.Keys("Enter"); err != nil || m.active != target {
		t.Fatal("enter failed after correcting query", err)
	}
}

func TestOpenTabsSearchThroughUI(t *testing.T) {
	m := newEditorApp()
	for index := 0; index < 104; index++ {
		m.addTab(document{path: filepath.Join("project", fmt.Sprint(index), "config.txt")}, "config.txt")
	}
	want := m.tabs[102]
	want.source.replace("draft")
	want.group = &tabGroup{Name: "配置", ID: 1, Collapsed: true}
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Frame()) // The crowded tab bar folds its trailing actions after layout.
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "tabs-before.png")))
	}
	check(s.ClickLabel("button:104"))
	if m.palette == nil {
		t.Fatal("open tabs button did not open the palette")
	}
	if len(m.palette.matches) != 104 || m.palette.scan != nil {
		t.Fatalf("opened tabs: %d items, %d matches, scanning=%t", len(m.palette.items), len(m.palette.matches), m.palette.scan != nil)
	}
	check(s.ClickLabel("仅看未保存"))
	if len(m.palette.matches) != 1 || m.palette.matches[0].tabID != want.id {
		t.Fatal("wrong draft")
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "open-tabs.png")))
	}
	check(s.Keys("Enter"))
	if m.active != want || want.group.Collapsed || m.palette != nil {
		t.Fatal("did not reveal collapsed tab")
	}
	check(s.Keys(testPrimaryKeys("Ctrl+Alt+P")))
	check(s.Type("配置"))
	if m.palette == nil || len(m.palette.matches) != 1 {
		t.Fatal("group search failed")
	}
	check(s.Keys("Escape"))
}

func TestOpenTabsKeyboardAndLongDraft(t *testing.T) {
	m := newEditorApp()
	for i := range 15 {
		m.newDocument()
		m.active.source.replace(strings.Repeat("季度业务报表", 12) + fmt.Sprintf("TC%03d", i))
	}
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Keys(testPrimaryKeys("Ctrl+Alt+P")))
	check(s.Frame())
	if m.palette.list.Selected() != 0 || m.palette.matches[0].tabID != m.active.id {
		t.Fatal("current tab was not selected")
	}
	check(s.Keys("Down"))
	check(s.Keys("Enter"))
	if m.active != m.tabs[13] {
		t.Fatal("previously active tab was not next in the list")
	}
	check(s.Keys(testPrimaryKeys("Ctrl+Alt+P")))
	check(s.Type("TC006"))
	if len(m.palette.matches) != 1 || !strings.Contains(draftExcerpt(m.palette.matches[0].draft, "tc006"), "TC006") {
		t.Fatal("missing draft identifier")
	}
	check(s.Keys("Enter"))
	if m.active != m.tabs[6] {
		t.Fatal("wrong draft")
	}
}

func TestOpenTabsDistinguishesFoldersAndDrafts(t *testing.T) {
	m := newEditorApp()
	for _, env := range []string{"本地", "预发", "生产"} {
		m.addTab(document{path: filepath.Join("项目", env, "配置", "app.yml")}, "app.yml")
	}
	m.newDocument()
	m.active.source.replace("\n  报表草稿\n正文不参与检索")
	draft := m.active
	m.newDocument()
	s := openTestSession(t, m)
	if err := s.Keys(testPrimaryKeys("Ctrl+Alt+P")); err != nil {
		t.Fatal(err)
	}
	if m.palette.items[2].folder != filepath.Join("生产", "配置") {
		t.Fatal("missing distinct parent", m.palette.items[2])
	}
	if err := s.Type("报表"); err != nil {
		t.Fatal(err)
	}
	if len(m.palette.matches) != 1 || m.palette.matches[0].tabID != draft.id || draft.format() != "纯文本" {
		t.Fatal("wrong draft search result")
	}
	if err := s.Keys("Enter"); err != nil || m.active != draft {
		t.Fatal("could not open the matching draft", err)
	}
}

func TestEfficiencyPresetUIAndPersistence(t *testing.T) {
	store, err := openSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := readApplicationPreferences(store.directory)
	if err != nil {
		t.Fatal(err)
	}
	desktop := &editorDesktop{store: store, preferences: prefs}
	m, other := newEditorApp(), newEditorApp()
	for _, window := range []*editorApp{m, other} {
		window.desktop = desktop
		store.attach(window)
	}
	tab := m.addTab(document{saved: "one\ntwo\nthree"}, "plain.txt")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.ClickLabel("button:设置"))
	check(s.ClickLabel("button:快捷键"))
	check(s.ClickLabel("快捷键预设"))
	check(s.ClickLabel("Sublime Text"))
	saved, err := readApplicationPreferences(store.directory)
	check(err)
	if shortcutPresetName(saved.Shortcuts, saved.ShortcutPreset) != "Sublime Text" || shortcutPresetName(other.keyBindings, other.keyPreset) != "Sublime Text" {
		t.Fatal("preset was not saved and broadcast")
	}
	check(s.ClickLabel("button:关闭设置"))
	_, err = s.Driver().ShortcutChord(testPrimary, 'd')
	check(err)
	if tab.source.text.String() != "one\ntwo\nthree" {
		t.Fatal("Sublime Ctrl+D duplicated text")
	}
	_, err = s.Driver().ShortcutChord(testPrimary|gfx.ModifierShift, 'd')
	check(err)
	if tab.source.text.String() != "one\none\ntwo\nthree" {
		t.Fatal("Sublime duplicate did not execute exactly once")
	}
	_, err = s.Driver().ShortcutChord(testPrimary|gfx.ModifierShift, 'k')
	check(err)
	if tab.source.text.String() != "one\ntwo\nthree" {
		t.Fatalf("delete key applied twice: %q", tab.source.text.String())
	}
}

func TestIdeaShortcutPreset(t *testing.T) {
	store, err := openSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := readApplicationPreferences(store.directory)
	if err != nil {
		t.Fatal(err)
	}
	desktop := &editorDesktop{store: store, preferences: prefs}
	m := newEditorApp()
	m.desktop = desktop
	store.attach(m)
	left := m.addTab(document{saved: "longerName\nlonger"}, "left.txt")
	right := m.addTab(document{saved: "other file"}, "right.txt")
	m.activate(left)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	chord := func(mods gfx.Modifiers, key rune) {
		t.Helper()
		_, err := s.Driver().ShortcutChord(mods, key)
		check(err)
	}
	check(s.ClickLabel("button:设置"))
	check(s.ClickLabel("button:快捷键"))
	check(s.ClickLabel("快捷键预设"))
	check(s.ClickLabel("option:" + ideaShortcutPreset))
	saved, err := readApplicationPreferences(store.directory)
	check(err)
	if shortcutPresetName(saved.Shortcuts, saved.ShortcutPreset) != ideaShortcutPreset {
		t.Fatal("IDEA preset did not persist")
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "idea-shortcuts.png")))
	}
	check(s.ClickLabel("button:关闭设置"))
	check(s.ClickLabel("代码编辑区"))

	chord(testPrimary|gfx.ModifierShift, 'n')
	if m.palette == nil || m.palette.commands {
		t.Fatal("Ctrl+Shift+N did not open quick file search")
	}
	check(s.Driver().Key(gfx.KeyEscape, 0))
	chord(testPrimary|gfx.ModifierShift, 'a')
	if m.palette == nil || !m.palette.commands {
		t.Fatal("Ctrl+Shift+A did not open the command palette")
	}
	check(s.Driver().Key(gfx.KeyEscape, 0))
	chord(testPrimary|gfx.ModifierShift, 'r')
	if m.directorySearch == nil || !m.directorySearch.open || !m.directorySearch.replaceMode {
		t.Fatal("Ctrl+Shift+R did not open directory replacement")
	}
	check(s.Driver().Key(gfx.KeyEscape, 0))

	if testPrimary == gfx.ModifierMeta {
		left.source.text.MoveTo(1, false)
		check(s.Frame())
		check(s.Driver().Key(gfx.KeyRight, gfx.ModifierAlt))
		if m.active != left || left.source.text.Caret() <= 1 {
			t.Fatal("Option+Right should navigate words in the IDEA preset")
		}
		check(s.Driver().Key(gfx.KeyTab, gfx.ModifierControl))
	} else {
		check(s.Driver().Key(gfx.KeyRight, gfx.ModifierAlt))
	}
	if m.active != right {
		t.Fatal("the next-tab shortcut did not switch tabs")
	}
	check(s.Driver().Key(gfx.KeyLeft, testPrimary|gfx.ModifierAlt))
	if m.active != left {
		t.Fatal("Ctrl+Alt+Left did not return to the previous location")
	}
	left.source.text.MoveTo(left.source.text.RuneCount(), false)
	check(s.Frame())
	check(s.Driver().Key(gfx.KeySpace, testPrimary|gfx.ModifierAlt))
	if left.source.completion == nil || len(left.source.completion.items) == 0 {
		t.Fatal("Ctrl+Alt+Space did not open completion")
	}
	check(s.Driver().Key(gfx.KeyEnter, 0))
	if left.source.text.String() != "longerName\nlongerName" {
		t.Fatal("IDEA completion did not change the editor")
	}
	chord(testPrimary, 'y')
	if left.source.text.String() != "longerName" {
		t.Fatalf("Ctrl+Y did not delete exactly one line: %q", left.source.text.String())
	}
	chord(testPrimary, 'z')
	chord(testPrimary|gfx.ModifierShift, 'z')
	if left.source.text.String() != "longerName" {
		t.Fatal("Ctrl+Shift+Z did not redo the line deletion")
	}
	left.source.replace("first\nsecond")
	left.source.text.MoveTo(7, false)
	check(s.Frame())
	check(s.Driver().Key(gfx.KeyUp, gfx.ModifierAlt|gfx.ModifierShift))
	if left.source.text.String() != "second\nfirst" || left.source.text.SelectionCount() != 1 {
		t.Fatal("IDEA's Alt+Shift+Up did not move the line")
	}
	chord(testPrimary, 'z')
	left.source.replace("longerName")
	check(s.Frame())
	chord(testPrimary, 'f')
	check(s.Type("query"))
	chord(testPrimary, 'z')
	chord(testPrimary, 'y')
	if left.search.query.String() != "query" || left.source.text.String() != "longerName" {
		t.Fatal("Ctrl+Y did not remain redo in the search field")
	}
}

func TestShortcutSearchAndPyCharmPreset(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.ClickLabel("button:设置"))
	check(s.ClickLabel("textfield:搜索设置"))
	check(s.Type("gitCommit"))
	check(s.ClickLabel("button:打开 快捷键"))
	if !s.HasText("打开 Git 提交面板") || s.HasText("新建文件") {
		t.Fatal("global settings search did not open the matching shortcut", s.Texts())
	}
	check(s.ClickLabel("textfield:搜索快捷键"))
	check(s.Keys("cmd+a"))
	check(s.Type(testPrimaryKeys("Ctrl + K")))
	if !s.HasText("打开 Git 提交面板") || s.HasText("新建文件") {
		t.Fatal("search by chord did not filter the shortcut list", s.Texts())
	}
	check(s.ClickLabel("combobox:快捷键预设"))
	check(s.ClickLabel("option:PyCharm"))
	saved, err := readApplicationPreferences(m.dataDirectory)
	check(err)
	if saved.ShortcutPreset != pycharmShortcutPreset || m.keyBindings.chord(shortcutComplete).Label() != testPrimaryKeys("Ctrl+Alt+Space") ||
		m.keyBindings.chord(shortcutCommandPalette).Label() != testPrimaryKeys("Ctrl+Shift+A") {
		t.Fatal("PyCharm keymap could not be selected and saved")
	}
}

func TestVSCodeShortcutPreset(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	tab := m.addTab(document{saved: "word one\nword two\nword three"}, "vscode.txt")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	chord := func(mods gfx.Modifiers, key rune) {
		t.Helper()
		_, err := s.Driver().ShortcutChord(mods, key)
		check(err)
	}
	check(s.ClickLabel("button:设置"))
	check(s.ClickLabel("button:快捷键"))
	check(s.ClickLabel("combobox:快捷键预设"))
	check(s.ClickLabel("option:VS Code"))
	saved, err := readApplicationPreferences(m.dataDirectory)
	check(err)
	if shortcutPresetName(saved.Shortcuts, saved.ShortcutPreset) != vsCodeShortcutPreset || m.keyBindings.chord(shortcutComplete).Label() != "Alt+/" {
		t.Fatal("VS Code preset or input-method-friendly completion key was not applied")
	}
	check(s.ClickLabel("button:关闭设置页"))
	check(s.ClickLabel("textfield:代码编辑区"))
	chord(testPrimary, 'h')
	if !tab.search.open || !tab.search.replacing {
		t.Fatal("Ctrl+H did not open Replace")
	}
	check(s.Driver().Key(gfx.KeyEscape, 0))
	chord(testPrimary|gfx.ModifierShift, 'h')
	if m.directorySearch == nil || !m.directorySearch.open || !m.directorySearch.replaceMode {
		t.Fatal("Ctrl+Shift+H did not open Replace in Files")
	}
	check(s.Driver().Key(gfx.KeyEscape, 0))
	const original = "word one\nword two\nword three"
	tab.source.text.MoveTo(1, false)
	check(s.Frame())
	chord(testPrimary, 'd')
	if tab.source.text.Selection() != (text.Range{Start: 0, End: 4}) || tab.source.text.String() != original {
		t.Fatal("Ctrl+D did not select the word without duplicating the line")
	}
	chord(testPrimary|gfx.ModifierShift, 'l')
	if tab.source.text.SelectionCount() != 3 {
		t.Fatal("Ctrl+Shift+L did not select all occurrences")
	}
	check(s.Driver().Key(gfx.KeyEscape, 0))
	for _, key := range []gfx.Key{gfx.KeyDown, gfx.KeyUp} {
		tab.source.text.MoveTo(1, false)
		check(s.Frame())
		check(s.Driver().Key(key, gfx.ModifierAlt|gfx.ModifierShift))
		if tab.source.text.String() != "word one\nword one\nword two\nword three" {
			t.Fatalf("Alt+Shift+%v did not duplicate exactly one line: %q", key, tab.source.text.String())
		}
		chord(testPrimary, 'z')
	}
	tab.source.text.MoveTo(1, false)
	check(s.Frame())
	check(s.Driver().Key(gfx.KeyDown, testPrimary|gfx.ModifierAlt|gfx.ModifierShift))
	if tab.source.text.SelectionCount() != 2 {
		t.Fatal("VS Code column selection did not add the second line")
	}
	check(s.Driver().Key(gfx.KeyEscape, 0))
	tab.source.text.MoveTo(1, false)
	check(s.Frame())
	chord(testPrimary|gfx.ModifierShift, 'k')
	if tab.source.text.String() != "word two\nword three" {
		t.Fatalf("Ctrl+Shift+K did not delete exactly one line: %q", tab.source.text.String())
	}
	m.tools.terminalOpen = true
	chord(testPrimary, '`')
	if m.tools.terminalOpen {
		t.Fatal("Ctrl+backtick did not toggle the terminal")
	}
}

func TestEfficiencySaveAllRestoredLargeDraft(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	path := filepath.Join(m.dataDirectory, "sample.out")
	if err := os.WriteFile(path, []byte("before\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := readDocument(path)
	if err != nil {
		t.Fatal(err)
	}
	page, err := readLargeTextPage(path, 0, -1, "", "")
	if err != nil {
		t.Fatal(err)
	}
	tab := m.openLoadedFile(openedEditorFile{doc: document{path: path}, largeText: &page})
	tab.largeText.editSession = &largeEditSession{BaseHash: doc.diskHash, Changes: []largeEditChange{{Start: 0, End: 6, Text: "after"}}}
	tab.largeText.resumeEdit = true
	t.Cleanup(tab.largeText.close)
	m.newDocument()
	s := openTestSession(t, m)
	m.saveAllTabs()
	if err := s.WaitFor(func(app.Snapshot) bool { return !m.savingAll }, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "after\r\n" || tab.modified() || m.showError {
		t.Fatalf("save large draft: %q %v %s", data, err, m.errorText)
	}
}

func TestEfficiencyQuickOpenProjectAndNavigation(t *testing.T) {
	m := newEditorApp()
	dir := t.TempDir()
	for _, name := range []string{"alpha.txt", "beta.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m.addProjects(dir)
	s := openTestSession(t, m)
	_, err := s.Driver().ShortcutChord(testPrimary, 'p')
	if err != nil {
		t.Fatal(err)
	}
	if err = s.WaitFor(func(app.Snapshot) bool { return m.palette != nil && m.palette.scan == nil }, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if err = s.Driver().Key(gfx.KeyUp, 0); err != nil {
		t.Fatal(err)
	}
	if m.palette.list.Selected() != 1 {
		t.Fatalf("up did not wrap to last file: selected=%d items=%+v matches=%+v root=%q temp=%q git=%q raw=%+v",
			m.palette.list.Selected(), m.palette.items, m.palette.matches, dir, os.TempDir(), nearestGitWorktree(dir),
			scanPaletteFiles(t.Context(), []string{dir}))
	}
	if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
		if err = s.Screenshot(filepath.Join(dir, "quick-open.png")); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.Driver().Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if m.active == nil || m.active.doc.path != filepath.Join(dir, "beta.txt") {
		t.Fatal("project file did not open")
	}
}

func BenchmarkEfficiencyPalette20K(b *testing.B) {
	state := &navigationPalette{}
	for i := 0; i < paletteFileLimit; i++ {
		name := fmt.Sprintf("file-%05d.go", i)
		state.items = append(state.items, navigationItem{label: name, search: "d:/project/src/" + name})
	}
	state.query.SetText("f19999")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		state.dirty = true
		state.filter()
	}
}
