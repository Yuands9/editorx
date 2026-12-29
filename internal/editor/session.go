package editor

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"sync"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/text/find"
	"github.com/vivaui/viva/ui"
)

type recentPath struct {
	Path      string
	Directory bool
	Pinned    bool `json:",omitempty"`
	OpenedAt  time.Time
}
type paneSession struct {
	Content   string
	Selection text.Range
	Caret     int
	Scroll    gfx.Point
	Collapsed map[int]bool
}
type tabSession struct {
	RefreshSeconds             int  `json:",omitempty"`
	Protected                  bool `json:",omitempty"`
	FormatDirty                bool `json:",omitempty"`
	Name, Path, Saved, EOL     string
	SourceText, SavedText      *sessionTextRef `json:",omitempty"`
	DraftID                    string          `json:",omitempty"`
	RecoveryNotice             bool            `json:",omitempty"`
	DisplayName                string          `json:",omitempty"`
	LanguageOverride           string          `json:",omitempty"`
	DetectedFormat             string          `json:",omitempty"`
	SavedMatchesSource         bool            `json:",omitempty"`
	BOM                        bool
	Encoding                   textEncoding `json:",omitempty"`
	DiskHash                   [32]byte
	Picture                    bool
	BinaryPreviewOffset        *int64            `json:",omitempty"`
	LargeTextPage              *int64            `json:",omitempty"`
	LargeEdit                  *largeEditSession `json:",omitempty"`
	Bookmarks                  []int             `json:",omitempty"`
	Office                     *officeSession    `json:",omitempty"`
	Pinned                     bool
	GroupID                    int `json:",omitempty"`
	Source, Comparison, Result paneSession
	SplitPos, SplitRatio       float32
	JSONAction                 string
	JSONIndentOverride         int   `json:",omitempty"`
	WrapOverride               *bool `json:",omitempty"`
	JSONCompare                bool
	JSONPane                   jsonPaneView `json:",omitempty"`
	JSONResultKind             string       `json:",omitempty"`
	JSONDiffRatio              float32      `json:",omitempty"`
	MarkdownMode, HTMLMode     string
	MarkdownEditingClosed      bool `json:",omitempty"`
	MarkdownOffset             float32
	MarkdownPosition           *markdownReadingPosition `json:",omitempty"`
	HTMLScroll                 gfx.Point
	OutlineCollapsed           map[int]bool
	SyncScroll                 bool
	ImageZoom                  float32
	ImagePan                   gfx.Point
	SearchQuery                string
	SearchOptions              find.Options
	SearchEscapes              bool `json:",omitempty"`
	SearchOpen, SearchWrap     bool
	SearchBounds               gfx.Rect
}
type projectSession struct {
	Path            string
	ExpandedFolders []string `json:",omitempty"`
}

type windowSession struct {
	Tabs                          []tabSession
	TabGroups                     []tabGroup `json:",omitempty"`
	NamedWorkspaceID              string     `json:",omitempty"`
	Active                        int
	Light, ShowFiles, ShowOutline bool
	FilesVisibilityChosen         bool `json:",omitempty"`
	FilesWidth                    float32
	OutlineRatio                  float32                   // 保存编辑区所占比例，兼容右侧大纲的旧版会话。
	AIEditorRatio                 float32                   `json:",omitempty"`
	AIPromptRatio                 float32                   `json:",omitempty"`
	AI                            *aiWindowSession          `json:",omitempty"`
	Projects                      []projectSession          `json:",omitempty"`
	IDEToolEdges                  [ideToolCount]string      `json:",omitzero"`
	IDEStructureSplitRatio        float32                   `json:",omitempty"`
	IDEProjectRightRatio          float32                   `json:",omitempty"`
	IDEActiveProject              string                    `json:",omitempty"`
	IDEAllProjectFiles            bool                      `json:",omitempty"`
	GitFavoriteBranches           map[string][]string       `json:",omitempty"`
	BrowserBreakpoints            map[string][]int          `json:",omitempty"`
	PythonBreakpoints             map[string][]int          `json:",omitempty"`
	JavaBreakpoints               map[string][]int          `json:",omitempty"`
	JavaBreakpointConditions      map[string]map[int]string `json:",omitempty"`
	JavaDebugWatches              []string                  `json:",omitempty"`
	Frame                         gfx.Rect
	Maximized                     bool
}

const editorSessionVersion = 1

type savedSession struct {
	Version         int
	Windows         []windowSession
	History         []recentPath
	RecentProjects  []ideRecentProject
	SeparateWindows bool `json:",omitempty"` // 旧版未标记的额外窗口可能来自 ZIP 导入。
}
type sessionStore struct {
	directory           string
	fileName            string
	windows             []*editorApp
	history             []recentPath
	recentProjects      []ideRecentProject
	mu                  sync.Mutex
	lastHash            [32]byte
	primaryInfo         os.FileInfo
	textFiles           map[string]os.FileInfo
	textRefs            map[string]*sessionTextRef
	hasLast             bool
	recovered           bool
	recoveryNotes       []string
	damagedTabs         []tabSession
	recoveryFiles       map[string]recoveryFile
	lastSnapshot        savedSession
	backgroundSaving    bool
	generation, written uint64
}

func openSessionStore(directory string) (*sessionStore, error) {
	return openWindowSessionStore(context.Background(), directory, "session.json")
}

func openWindowSessionStore(ctx context.Context, directory, fileName string) (*sessionStore, error) {
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	store := &sessionStore{directory: directory, fileName: fileName}
	path := filepath.Join(directory, fileName)
	data, err := os.ReadFile(path)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return nil, err
	}
	var saved savedSession
	if !missing {
		saved, err = store.decodeSession(path, data)
	}
	recovered := len(store.recoveryNotes) != 0
	if err != nil {
		backup, backupErr := os.ReadFile(path + ".bak")
		if missing && errors.Is(backupErr, os.ErrNotExist) {
			return store, nil
		}
		if backupErr == nil {
			saved, backupErr = store.decodeSession(path, backup)
		}
		if backupErr != nil {
			if missing {
				path, err = path+".bak", backupErr
			}
			return nil, fmt.Errorf(uiText("会话记录无法读取，原文件已保留：%s：%w"), path, err)
		}
		recovered = true
	}
	store.hasLast, store.recovered = true, recovered
	if !recovered {
		store.primaryInfo, _ = os.Stat(path)
	}
	bindLargeEditDraftPaths(saved, directory)
	store.lastSnapshot = saved
	store.history = slices.Clone(saved.History)
	if fileName == ideSessionFile {
		store.recentProjects = saved.RecentProjects
		if store.recentProjects == nil {
			store.recentProjects = migrateIDERecentProjects(saved)
		}
	}
	if len(store.history) > 30 {
		store.history = store.history[:30]
	}
	preferences, _ := readApplicationPreferences(directory)
	preferences = preferences.forMode(fileName == ideSessionFile)
	merged := false
	for _, state := range saved.Windows {
		m := newEditorApp()
		if fileName == ideSessionFile {
			m.ide = &ideWindowState{}
		}
		m.editorPrefs = preferences.Editor
		m.keyBindings = preferences.Shortcuts
		m.keyPreset = preferences.ShortcutPreset
		m.menuLanguage = preferences.MenuLanguage
		m.applySidebarPreferences(preferences.Sidebar)
		m.store, m.dataDirectory = store, directory
		if len(store.windows) > 0 && !saved.SeparateWindows {
			conversations := state.AI
			state.AI = nil
			if err := m.restoreSessionWithProgress(ctx, state, nil); err != nil {
				return nil, err
			}
			main := store.windows[0]
			active := main.mergeRestoredWindow(m, conversations)
			if main.active == nil {
				main.activate(active)
			}
			merged = true
			continue
		}
		if err := m.restoreSessionWithProgress(ctx, state, nil); err != nil {
			return nil, err
		}
		if len(store.recoveryNotes) != 0 {
			m.status = store.recoveryNotes[0]
			if len(store.recoveryNotes) > 1 {
				m.status = fmt.Sprintf(uiText("会话中有 %d 个标签需要核对"), len(store.recoveryNotes))
			}
		} else if recovered {
			m.status = uiText("主会话记录损坏，已从上一份备份恢复")
		}
		if recovered {
			m.recoverySummary = m.status
		}
		store.windows = append(store.windows, m)
	}
	if merged {
		main := store.windows[0]
		main.sortPinnedTabs()
		if !recovered {
			main.status = uiText("已将旧会话的文件和项目恢复到当前窗口")
		}
	}
	return store, nil
}

func decodeEditorSession(data []byte) (savedSession, error) {
	var saved savedSession
	if err := json.Unmarshal(data, &saved); err != nil {
		return savedSession{}, err
	}
	if err := saved.validateVersion(); err != nil {
		return savedSession{}, err
	}
	return saved, nil
}

func (saved savedSession) validateVersion() error {
	if saved.Version != editorSessionVersion && saved.Version != sessionTextVersion && saved.Version != sessionMediumVersion {
		return fmt.Errorf(uiText("不支持的会话版本：%d"), saved.Version)
	}
	return nil
}

func (store *sessionStore) attach(m *editorApp) {
	m.store, m.dataDirectory = store, store.directory
	store.windows = append(store.windows, m)
}

func (m *editorApp) mergeRestoredWindow(restored *editorApp, conversations *aiWindowSession) *editorTab {
	groups := make(map[*tabGroup]bool)
	var active *editorTab
	for index, tab := range restored.tabs {
		if existing := m.tabAtPath(tab.doc.path); existing != nil {
			restored.loadRestoredTextTab(tab)
			sameContent := tab.source.text.CommittedString() == existing.source.text.CommittedString()
			if tab.readOnlyPreview() && !tab.modified() || (sameContent && !tab.modified() && !tab.hasResultDraft()) {
				tab.largeText.close()
				if tab == restored.active {
					active = existing
				}
				restored.tabs[index] = existing
				continue
			}
			// 同一路径已有标签时，保留恢复的版本为可另存的副本。
			tab.name = tab.title()
			tab.displayName = tab.tabTitle() + "（备份）"
			if state := tab.largeText; state != nil && state.editSession != nil && state.editSession.BasePath == "" {
				state.editSession.BasePath = tab.doc.path
			}
			tab.doc.path = ""
		}
		if tab.group != nil && !groups[tab.group] {
			m.nextGroupID++
			tab.group.ID = m.nextGroupID
			groups[tab.group] = true
		}
		m.nextID++
		tab.id = m.nextID
		tab.source.light, tab.result.light, tab.comparison.light = m.light, m.light, m.light
		if !m.editorPrefs.equal(restored.editorPrefs) {
			tab.applyEditorPreferences(m.editorPrefs)
		}
		tab.bindSearchWindow(m)
		m.tabs = append(m.tabs, tab)
		if tab == restored.active {
			active = tab
		}
	}
	if m.workspace == nil {
		m.workspace = restored.workspace
	} else if restored.workspace != nil {
		m.workspace.mergeProjects(restored.workspace)
	}
	if conversations != nil {
		for _, record := range conversations.History {
			m.ai.history = append(m.ai.history, record.restore(restored.tabs))
		}
		if current := conversations.Current.restore(restored.tabs); current.hasContent() {
			m.ai.history = append(m.ai.history, current)
		}
	}
	return active
}

func snapshotPane(p *editorPane) paneSession {
	scroll := gfx.Point{X: p.view.Code.ScrollX(), Y: p.view.Code.ScrollY()}
	if p.restoreScroll != nil {
		scroll = *p.restoreScroll
	}
	return paneSession{Content: p.text.CommittedString(), Selection: p.text.Selection(), Caret: p.text.Caret(),
		Scroll: scroll, Collapsed: maps.Clone(p.collapsed)}
}

func (m *editorApp) snapshotSession() windowSession {
	if m.closedSession != nil {
		return *m.closedSession
	}
	tabs := m.tabs
	if slices.ContainsFunc(tabs, (*editorTab).isTemporaryLink) {
		tabs = slices.DeleteFunc(slices.Clone(tabs), (*editorTab).isTemporaryLink)
	}
	state := windowSession{Active: slices.Index(tabs, m.active), Light: m.light, ShowFiles: m.showFiles, ShowOutline: m.showOutline, NamedWorkspaceID: m.namedWorkspaceKey,
		FilesVisibilityChosen: m.filesVisibilityChosen,
		FilesWidth:            m.filesSplit.Pos, OutlineRatio: 1 - m.outlineSplit.Ratio,
		AIEditorRatio: m.aiEditorSplit.Ratio, AIPromptRatio: m.aiPromptSplit.Ratio, Frame: m.windowFrame, Maximized: m.maximized}
	if m.sidebarPrefs.Position == "left" {
		state.AIEditorRatio = 1 - state.AIEditorRatio
	}
	state.AI = m.snapshotAI(tabs)
	state.GitFavoriteBranches = maps.Clone(m.workspaceToolbar.git.favorites)
	if m.ide != nil {
		state.JavaDebugWatches = slices.Clone(m.ide.java.debug.watches)
		state.PythonBreakpoints = cloneIDEBreakpoints(m.ide.python.debug.state.breakpoints)
		state.BrowserBreakpoints = cloneIDEBreakpoints(m.ide.browser.state.breakpoints)
		state.IDEToolEdges = m.ide.dock.edges
		state.IDEStructureSplitRatio = m.ide.structureSplit.Ratio
		state.IDEProjectRightRatio = m.ide.projectRightSplit.Ratio
		state.IDEActiveProject = m.currentToolbarProject()
		state.IDEAllProjectFiles = m.workspaceToolbar.showAllFileTabs
	}
	if m.ide != nil && len(m.ide.java.debug.breakpoints) > 0 {
		m.syncOpenDebugBreakpoints(&m.ide.java.debug)
		state.JavaBreakpointConditions = cloneIDEBreakpointConditions(m.ide.java.debug.breakpointConditions)
		state.JavaBreakpoints = make(map[string][]int, len(m.ide.java.debug.breakpoints))
		for path, lines := range m.ide.java.debug.breakpoints {
			if len(lines) > 0 {
				state.JavaBreakpoints[path] = slices.Clone(lines)
			}
		}
	}
	if m.workspace != nil {
		for _, root := range m.workspace.roots {
			state.Projects = append(state.Projects, projectSession{Path: root.path, ExpandedFolders: expandedProjectFolders(root)})
		}
	}
	var previousGroup *tabGroup
	for _, tab := range tabs {
		if tab.format() == "JSON" && tab.resultReady {
			tab.updateResult()
		}
		item := tabSession{RefreshSeconds: tab.refreshSeconds, FormatDirty: tab.doc.formatDirty, Name: tab.name, DisplayName: tab.displayName, LanguageOverride: tab.languageOverride, DetectedFormat: tab.detectedFormat, Path: tab.doc.path, Saved: tab.doc.saved, EOL: tab.doc.eol, BOM: tab.doc.bom, Encoding: tab.doc.encoding, DiskHash: tab.doc.diskHash,
			Picture: tab.picture != nil, Pinned: tab.pinned, Source: snapshotPane(tab.source), Comparison: snapshotPane(tab.comparison), Result: snapshotPane(tab.result),
			SplitPos: tab.split.Pos, SplitRatio: tab.split.Ratio, JSONAction: tab.jsonAction, JSONCompare: tab.jsonCompare, JSONPane: tab.jsonPane, JSONDiffRatio: tab.diffSplit.Ratio,
			MarkdownMode: tab.markdownMode, HTMLMode: tab.htmlMode, MarkdownEditingClosed: tab.markdownInput.editingClosed, MarkdownOffset: tab.markdown.Offset, HTMLScroll: tab.html.scroll, OutlineCollapsed: maps.Clone(tab.outlineCollapsed), SyncScroll: tab.scroll.enabled}
		item.MarkdownPosition = tab.readingPosition()
		item.RecoveryNotice = tab.recoveryNotice
		if item.Path == "" {
			// Untitled names can be reused after closing a draft.
			if tab.draftID == "" {
				tab.draftID = rand.Text()
			}
			item.DraftID = tab.draftID
		}
		if tab.indentOverride {
			item.JSONIndentOverride = tab.jsonIndent
		}
		if tab.wrapOverride {
			wrap := tab.source.view.Snapshot.Wrap
			item.WrapOverride = &wrap
		}
		if tab.group != nil {
			item.GroupID = tab.group.ID
			if tab.group != previousGroup {
				state.TabGroups = append(state.TabGroups, tabGroup{ID: tab.group.ID, Name: tab.group.Name, Color: tab.group.Color, Collapsed: tab.group.Collapsed, Pinned: tab.group.Pinned})
			}
		}
		previousGroup = tab.group
		if tab.protection != nil {
			state.Tabs = append(state.Tabs, item.protectedMetadata())
			continue
		}
		if tab.preview != nil && tab.preview.binary != nil {
			offset := tab.preview.binary.page.start
			item.BinaryPreviewOffset = &offset
		}
		item.SearchQuery, item.SearchOptions = tab.search.query.CommittedString(), tab.search.options.findOptions()
		item.SearchEscapes, item.SearchOpen = tab.search.options.mode == searchEscapes, tab.search.open
		item.SearchWrap, item.SearchBounds = tab.search.wrap, tab.search.bounds
		tab.syncBookmarks()
		item.Bookmarks = slices.Clone(tab.bookmarks.lines)
		if tab.largeText != nil {
			page := tab.largeText.index
			item.LargeTextPage, item.Source = &page, paneSession{}
			item.LargeEdit = tab.snapshotLargeEdit(m.dataDirectory)
		}
		if item.Saved != "" && item.Saved == item.Source.Content {
			item.Saved, item.SavedMatchesSource = "", true
		}
		if tab.hasResultDraft() {
			item.JSONResultKind = tab.resultKind
			if item.JSONResultKind == "" {
				item.JSONResultKind = "JSON"
			}
		} else if tab.jsonRestore != nil {
			item.Result = *tab.jsonRestore
		} else {
			item.Result.Content = ""
		}
		if tab.office != nil {
			item.Office = tab.office.snapshotSession()
		}
		if tab.picture != nil {
			item.ImageZoom, item.ImagePan = tab.picture.zoom, tab.picture.pan
		}
		if saved := tab.pendingText; saved != nil {
			item.Source, item.Saved = saved.Source, saved.Saved
			item.SourceText, item.SavedText = saved.SourceText, saved.SavedText
			item.SavedMatchesSource = saved.SavedMatchesSource
			item.RecoveryNotice = saved.RecoveryNotice
			if item.SavedMatchesSource {
				item.Saved = ""
			}
			item.LargeTextPage, item.LargeEdit = saved.LargeTextPage, saved.LargeEdit
		}
		state.Tabs = append(state.Tabs, item)
	}
	return state
}

func restorePane(p *editorPane, state paneSession) {
	p.setResult(state.Content)
	restorePanePosition(p, state)
}

func restorePanePosition(p *editorPane, state paneSession) {
	selection := state.Selection
	if state.Caret == selection.Start {
		selection.Start, selection.End = selection.End, selection.Start
	}
	p.text.SetSelection(selection)
	p.updateFolds()
	if state.Collapsed != nil {
		p.collapsed = maps.Clone(state.Collapsed)
	}
	scroll := state.Scroll
	p.restoreScroll = &scroll
}

func (m *editorApp) restoreSession(state windowSession) {
	_ = m.restoreSessionWithProgress(context.Background(), state, nil)
}

func cleanSessionText(item tabSession) bool {
	return item.Path != "" && previewFormat(item.Path) == "" && !item.Picture && item.Office == nil &&
		!item.FormatDirty && (item.SavedMatchesSource || item.Source.Content == item.Saved) && !item.JSONCompare && item.JSONResultKind == "" &&
		(item.LargeEdit == nil || !item.LargeEdit.hasChanges() && item.LargeEdit.BasePath == "")
}

func (m *editorApp) loadRestoredTextTab(tab *editorTab) {
	if tab == nil || tab.pendingText == nil {
		return
	}
	item, path := tab.pendingText, tab.doc.path
	tab.pendingText = nil
	if protectedFileOnDisk(path) {
		m.installProtectedTab(tab, document{path: path})
		return
	}
	if item.LargeTextPage != nil || largeTextFile(path) {
		var index int64
		if item.LargeTextPage != nil {
			index = *item.LargeTextPage
		}
		page, err := readLargeTextPage(path, index, -1, "", item.Encoding)
		if err == nil || item.LargeTextPage != nil {
			tab.restoreLargeTextTab(page, *item, index, err)
			return
		}
	}
	source := item.Source
	doc, err := readDocumentAs(path, item.Encoding)
	if errors.Is(err, errFileProtected) {
		m.installProtectedTab(tab, document{path: path})
		return
	}
	if err == nil {
		tab.doc = doc
		source.Content = doc.saved
	} else {
		if item.SourceText != nil && m.store != nil {
			var value strings.Builder
			filename := filepath.Join(m.store.directory, m.store.fileName+sessionTextSuffix)
			if _, readErr := item.SourceText.readInto(filename, path, &value); readErr != nil {
				tab.pendingText = item
				tab.recoveryNotice = true
				m.status = uiText("原文件和会话副本暂时无法读取，恢复记录已保留")
				return
			}
			source.Content, item.Saved = value.String(), value.String()
		}
		tab.doc.saved = item.Saved
		m.status = fmt.Sprintf(uiText("已恢复会话；%d 个文件或目录暂时无法读取，文本副本已保留"), 1)
	}
	restorePane(tab.source, source)
	tab.recoveryNotice = false
	tab.syncBookmarks()
	tab.search.ready = false
	tab.search.refresh()
}

func (m *editorApp) restoreSessionWithProgress(ctx context.Context, state windowSession, restoredTab func()) error {
	m.stopPreviewReclaim()
	for _, item := range m.backgroundPreviews {
		item.tab.html.close()
		item.tab.preview.close()
	}
	m.backgroundPreviews = nil
	m.tabs, m.active = nil, nil
	m.namedWorkspaceKey = state.NamedWorkspaceID
	if m.ide != nil {
		m.ide.java.debug.breakpointConditions = cloneIDEBreakpointConditions(state.JavaBreakpointConditions)
		m.ide.java.debug.watches = slices.Clone(state.JavaDebugWatches[:min(20, len(state.JavaDebugWatches))])
		m.ide.python.debug.state.breakpoints = cloneIDEBreakpoints(state.PythonBreakpoints)
		m.ide.browser.state.breakpoints = cloneIDEBreakpoints(state.BrowserBreakpoints)
		m.ide.dock.edges = state.IDEToolEdges
		if state.IDEStructureSplitRatio > 0 && state.IDEStructureSplitRatio < 1 {
			m.ide.structureSplit.Ratio = state.IDEStructureSplitRatio
		}
		if state.IDEProjectRightRatio > 0 && state.IDEProjectRightRatio < 1 {
			m.ide.projectRightSplit.Ratio = state.IDEProjectRightRatio
		}
	}
	if m.ide != nil && len(state.JavaBreakpoints) != 0 {
		m.ide.java.debug.breakpoints = make(map[string][]int, len(state.JavaBreakpoints))
		for path, lines := range state.JavaBreakpoints {
			m.ide.java.debug.breakpoints[path] = slices.Clone(lines)
		}
	}
	m.setLightMode(state.Light)
	m.showFiles, m.showOutline = state.ShowFiles, state.ShowOutline
	m.filesVisibilityChosen = state.FilesVisibilityChosen
	m.filesSplit.Pos = state.FilesWidth
	if m.filesSplit.Pos < 210 {
		m.filesSplit.Pos = 252
	}
	if state.OutlineRatio > 0 && state.OutlineRatio < 1 {
		m.outlineSplit.Ratio = 1 - state.OutlineRatio
	}
	if state.AIEditorRatio > 0 && state.AIEditorRatio < 1 {
		m.aiEditorSplit.Ratio = state.AIEditorRatio
		if m.sidebarPrefs.Position == "left" {
			m.aiEditorSplit.Ratio = 1 - m.aiEditorSplit.Ratio
		}
	}
	// Older sessions persisted the default ratio even before the divider was moved.
	if state.AIPromptRatio > 0 && state.AIPromptRatio < 1 && state.AIPromptRatio != 0.92 && state.AIPromptRatio != 0.76 {
		m.aiPromptSplit.Ratio = state.AIPromptRatio
	}
	m.windowFrame, m.maximized = state.Frame, state.Maximized
	issues := 0
	groups := make(map[int]*tabGroup, len(state.TabGroups))
	for _, group := range state.TabGroups {
		groups[group.ID] = &group
		m.nextGroupID = max(m.nextGroupID, group.ID)
	}
	activeIndex := min(state.Active, len(state.Tabs)-1)
	if activeIndex < 0 && (m.ide == nil || state.IDEActiveProject == "") {
		activeIndex = 0
	}
	for index, item := range state.Tabs {
		if err := ctx.Err(); err != nil {
			return err
		}
		protected := item.Protected
		var diskErr error
		if !protected {
			protected, diskErr = probeProtectedFile(item.Path)
		}
		if protected {
			doc := document{path: item.Path}
			tab := m.appendTab(doc, item.Name)
			tab.displayName, tab.pinned, tab.group = item.DisplayName, item.Pinned, groups[item.GroupID]
			m.installProtectedTab(tab, doc)
			if restoredTab != nil {
				restoredTab()
			}
			continue
		}
		if item.BinaryPreviewOffset != nil || javaHeapDumpFile(item.Path) && !item.FormatDirty && !item.LargeEdit.hasChanges() &&
			(item.SavedMatchesSource || item.Source.Content == item.Saved) {
			var offset int64
			if item.BinaryPreviewOffset != nil {
				offset = *item.BinaryPreviewOffset
			}
			tab := m.appendTab(document{path: item.Path}, item.Name)
			tab.displayName, tab.pinned, tab.group = item.DisplayName, item.Pinned, groups[item.GroupID]
			preview, err := readBinaryPreview(item.Path, offset)
			if err != nil {
				issues++
				preview.issue = uiText("原文件暂时无法读取：") + err.Error()
			}
			tab.preview = preview
			tab.source.readOnly, tab.source.view.Snapshot.ReadOnly = true, true
			if restoredTab != nil {
				restoredTab()
			}
			continue
		}
		if item.SavedMatchesSource {
			item.Saved = item.Source.Content
		}
		doc := document{formatDirty: item.FormatDirty, path: item.Path, saved: item.Saved, eol: item.EOL, bom: item.BOM, encoding: item.Encoding, diskHash: item.DiskHash}
		previewKind := previewFormat(item.Path)
		cleanText := cleanSessionText(item)
		var pending *tabSession
		// Show the session copy immediately if the original cannot be opened.
		if index != activeIndex && cleanText && (diskErr == nil || item.SourceText != nil) {
			saved := item
			pending = &saved
			doc.saved, item.Source.Content = "", ""
		}
		if pending == nil && (item.LargeTextPage != nil || previewKind == "" && !item.Picture && item.Office == nil &&
			!item.FormatDirty && item.Source.Content == item.Saved && largeTextFile(item.Path)) {
			index := int64(0)
			if item.LargeTextPage != nil {
				index = *item.LargeTextPage
			}
			path := item.Path
			if item.LargeEdit != nil && item.LargeEdit.BasePath != "" {
				path = item.LargeEdit.BasePath
			}
			page, err := readLargeTextPage(path, index, -1, "", item.Encoding)
			if err == nil || item.LargeTextPage != nil {
				tab := m.appendTab(document{path: item.Path, encoding: item.Encoding, bom: item.BOM}, item.Name)
				tab.displayName, tab.pinned, tab.group = item.DisplayName, item.Pinned, groups[item.GroupID]
				tab.restoreLargeTextTab(page, item, index, err)
				if err != nil {
					issues++
				}
				if restoredTab != nil {
					restoredTab()
				}
				continue
			}
		}
		if pending == nil && item.Path != "" && (previewKind == "" || previewKind == drawioPreviewKind) &&
			!item.Picture && item.Office == nil && !item.FormatDirty && item.Source.Content == item.Saved {
			var current document
			var err error
			if previewKind == drawioPreviewKind {
				current, err = readDrawioDocument(item.Path)
			} else {
				current, err = readDocumentAs(item.Path, item.Encoding)
			}
			if err == nil {
				doc = current
				item.Source.Content = current.saved
			} else {
				issues++
			}
		}
		tab := m.appendTab(doc, item.Name)
		tab.displayName = item.DisplayName
		tab.draftID = item.DraftID
		tab.recoveryNotice = item.RecoveryNotice && item.Path == ""
		if tab.recoveryNotice {
			tab.source.readOnly, tab.source.view.Snapshot.ReadOnly = true, true
		}
		tab.pendingText = pending
		if pending != nil && item.LargeTextPage != nil {
			tab.startLargeText(largeTextPage{index: *item.LargeTextPage, encoding: item.Encoding, bom: item.BOM})
		}
		if supportedSyntaxLanguage(item.LanguageOverride) {
			tab.languageOverride = item.LanguageOverride
		}
		if item.Path == "" && supportedSyntaxLanguage(item.DetectedFormat) {
			tab.detectedFormat = item.DetectedFormat
		}
		if slices.Contains(fileRefreshIntervals, item.RefreshSeconds) {
			tab.refreshSeconds = item.RefreshSeconds
		}
		if item.Office != nil && item.Office.Kind == "docx" && !item.Office.Dirty {
			item.Office = nil
		}
		if item.Office != nil {
			var err error
			if !item.Office.Dirty {
				var current document
				if item.Office.Kind == "xlsx" && delimitedFileName(item.Path) {
					current, tab.office, err = readRenamedWorkbook(item.Path)
				} else {
					current, tab.office, err = readOffice(item.Path)
				}
				if err == nil && tab.office != nil {
					tab.doc = current
				}
			}
			if tab.office == nil {
				tab.office, err = restoreOffice(*item.Office, tab.title())
			} else if item.Office.NativeTable && item.Office.Kind == "xlsx" {
				tab.office.startWorkbookGrid()
			}
			if err != nil {
				issues++
				tab.office = &officeDocument{state: *item.Office, errorText: err.Error()}
			}
			tab.source.readOnly, tab.source.view.Snapshot.ReadOnly = true, true
		}
		tab.pinned = item.Pinned
		if item.GroupID != 0 {
			tab.group = groups[item.GroupID]
		}
		tab.source.view.Snapshot.Language = tab.format()
		if tab.source.text.CommittedString() != item.Source.Content {
			tab.source.setResult(item.Source.Content)
		}
		tab.bookmarks.lines = item.Bookmarks
		if pending == nil {
			restorePanePosition(tab.source, item.Source)
			tab.syncBookmarks()
		}
		tab.split = ui.SplitterState{Pos: item.SplitPos, Ratio: item.SplitRatio}
		if item.JSONAction != "" {
			tab.jsonAction = item.JSONAction
		}
		if item.JSONIndentOverride == 2 || item.JSONIndentOverride == 4 {
			tab.indentOverride = true
			tab.setJSONIndent(item.JSONIndentOverride)
		}
		tab.jsonCompare = item.JSONCompare
		if item.JSONPane <= jsonResultOnly {
			tab.jsonPane = item.JSONPane
		}
		if item.JSONDiffRatio > 0 && item.JSONDiffRatio < 1 {
			tab.diffSplit.Ratio = item.JSONDiffRatio
		}
		tab.markdownMode, tab.htmlMode = item.MarkdownMode, item.HTMLMode
		if tab.markdownMode == "" {
			tab.markdownMode = "预览"
		}
		if item.MarkdownEditingClosed && tab.format() == "Markdown" && !tab.source.readOnly {
			tab.setMarkdownEditingClosed(true)
		}
		if tab.htmlMode == "" {
			tab.htmlMode = "分屏"
		}
		tab.markdown.Offset = item.MarkdownOffset
		if pos := item.MarkdownPosition; pos != nil && pos.Source >= 0 {
			tab.previewJump, tab.previewDelta = pos.Source, pos.Delta
		} else {
			tab.previewRestoreY = item.MarkdownOffset
		}
		tab.html.scroll = item.HTMLScroll
		if item.OutlineCollapsed != nil {
			tab.outlineCollapsed = maps.Clone(item.OutlineCollapsed)
		}
		tab.scroll.enabled = item.SyncScroll
		tab.comparison.view.Snapshot.Language = "JSON"
		restorePane(tab.comparison, item.Comparison)
		isJSON := tab.format() == "JSON"
		if item.JSONResultKind != "" {
			tab.resultDraft, tab.resultKind = true, item.JSONResultKind
			tab.result.view.Snapshot.Language = tab.resultKind
		}
		if isJSON && !tab.jsonCompare && !tab.resultDraft {
			item.Result.Content = ""
			tab.jsonRestore = &item.Result
		} else {
			restorePane(tab.result, item.Result)
			tab.resultOutput = tab.result.text.CommittedString()
		}
		tab.applyDefaultWrap(m.editorPrefs)
		if item.WrapOverride != nil {
			tab.wrapOverride = true
			tab.setWrap(*item.WrapOverride)
		}
		if previewKind != "" && item.Office == nil {
			preview, err := readDocumentPreview(item.Path)
			if err != nil {
				issues++
				preview.issue = uiText("原文件暂时无法读取：") + err.Error()
			}
			tab.preview = preview
			tab.source.readOnly, tab.source.view.Snapshot.ReadOnly = true, true
		}
		if item.Picture {
			picture, err := readImage(item.Path)
			if err != nil {
				issues++
				picture = &imageDocument{errorText: uiText("原图片暂时无法读取：") + err.Error()}
			}
			tab.picture = picture
			picture.zoom, picture.pan = item.ImageZoom, item.ImagePan
			tab.source.readOnly, tab.source.view.Snapshot.ReadOnly = true, true
		}
		tab.search.query.Insert(item.SearchQuery)
		options := searchOptions{CaseSensitive: item.SearchOptions.CaseSensitive, WholeWord: item.SearchOptions.WholeWord}
		if item.SearchOptions.Regexp {
			options.mode = searchRegexp
		} else if item.SearchEscapes {
			options.mode = searchEscapes
		}
		tab.search.options, tab.search.wrap, tab.search.bounds = options, item.SearchWrap, item.SearchBounds
		tab.search.open = item.SearchOpen && !tab.readOnlyPreview() && item.Office == nil
		if pending == nil && !tab.usesMarkdownPreviewSearch() {
			tab.search.refresh()
		}
		if restoredTab != nil {
			restoredTab()
		}
	}
	if state.Active >= 0 && len(m.tabs) > 0 {
		m.activate(m.tabs[min(state.Active, len(m.tabs)-1)])
	} else if m.ide != nil && state.IDEActiveProject != "" {
		m.activate(nil)
	} else {
		m.activate(m.visibleTabNear(0))
	}
	if m.active != nil && m.active.search.open {
		m.active.search.focus = true
		m.active.source.focus = false
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	issues += m.restoreProjects(state)
	m.workspaceToolbar.git.favorites = maps.Clone(state.GitFavoriteBranches)
	if m.ide != nil && m.workspace != nil {
		project := state.IDEActiveProject
		if m.workspace.project(project) == nil && m.active != nil {
			project = m.projectRoot(m.active.doc.path)
		}
		m.chooseToolbarProject(project)
		m.workspaceToolbar.showAllFileTabs = state.IDEAllProjectFiles
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.restoreAI(state.AI)
	m.status = uiText("已恢复上次会话")
	if issues > 0 {
		m.status = fmt.Sprintf(uiText("已恢复会话；%d 个文件或目录暂时无法读取，文本副本已保留"), issues)
	}
	return nil
}

func (m *editorApp) restoreProjects(state windowSession) int {
	m.workspace = nil
	if len(state.Projects) == 0 {
		return 0
	}
	tree := newFolderTree()
	tree.showHidden = m.sidebarPrefs.ShowHiddenProjectFiles
	issues := 0
	for _, project := range state.Projects {
		path, err := filepath.Abs(project.Path)
		if err != nil || project.Path == "" {
			issues++
			continue
		}
		if tree.project(path) != nil {
			continue
		}
		root := tree.newProject(path)
		tree.roots = append(tree.roots, root)
		for _, folder := range project.ExpandedFolders {
			if editorPathsEqual(folder, root.path) {
				root.expanded = true
			}
		}
		tree.queueDirectory(root, project.ExpandedFolders, "")
	}
	if len(tree.roots) > 0 {
		tree.flatten()
		m.workspace = tree
	}
	return issues
}

func (store *sessionStore) capture() (savedSession, uint64) {
	store.generation++
	saved := savedSession{
		Version: editorSessionVersion, History: slices.Clone(store.history),
		RecentProjects: slices.Clone(store.recentProjects),
	}
	for _, m := range store.windows {
		if m.ide == nil || m.store == store {
			saved.Windows = append(saved.Windows, m.snapshotSession())
		}
	}
	saved.SeparateWindows = len(saved.Windows) > 1
	return saved, store.generation
}

func (store *sessionStore) write(saved savedSession, generation uint64) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if generation < store.written {
		return nil
	}
	saved, _ = redactProtectedSession(saved, registeredProtectedPath)
	for _, draft := range saved.largeDrafts() {
		if draft.patchError != "" {
			return errors.New(draft.patchError)
		}
	}
	fileName := store.fileName
	if fileName == "" {
		fileName = "session.json"
	}
	path := filepath.Join(store.directory, fileName)
	if err := store.preserveDamagedTabs(path + sessionTextSuffix); err != nil {
		return err
	}
	// An unchanged buffer still needs a full save if its recovery files disappeared.
	intact := store.hasLast && !store.recovered && store.primaryInfo != nil &&
		sessionFileUnchanged(path, store.primaryInfo) && store.sessionTextsIntact(path)
	if intact {
		if reflect.DeepEqual(saved, store.lastSnapshot) {
			store.written = generation
			return nil
		}
		if layout, ok := changedSessionLayout(saved, store.lastSnapshot); ok {
			data, err := json.Marshal(sessionLayoutFile{Base: store.lastHash, Windows: layout})
			if err != nil {
				return err
			}
			if len(data) <= maxSessionLayoutBytes {
				if err := writeFile(path+sessionLayoutSuffix, data); err != nil {
					return err
				}
				store.lastSnapshot, store.written = saved, generation
				return nil
			}
		}
	}
	index, textFiles, err := store.stageSessionTexts(path, saved, intact)
	if err != nil {
		return err
	}
	data, err := json.Marshal(index)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	if store.hasLast && !store.recovered && digest == store.lastHash && store.primaryInfo != nil &&
		sessionFileUnchanged(path, store.primaryInfo) {
		_ = os.Remove(path + sessionLayoutSuffix)
		store.lastSnapshot, store.written, store.textFiles = saved, generation, textFiles
		return nil
	}
	backedUp := false
	if intact {
		backedUp, err = backupSessionFile(path, store.lastHash)
		if err != nil {
			return err
		}
	}
	if err = writeFile(path, data); err != nil {
		return err
	}
	store.primaryInfo, _ = os.Stat(path)
	_ = os.Remove(path + sessionLayoutSuffix)
	previous := store.lastSnapshot
	if backedUp {
		if store.recoveryFiles == nil {
			store.recoveryFiles = make(map[string]recoveryFile)
		}
		_ = pruneSessionTexts(path+sessionTextSuffix, textFiles, store.textFiles, "", store.recoveryFiles)
	}
	store.textFiles = textFiles
	store.lastHash, store.hasLast, store.recovered = digest, true, false
	store.lastSnapshot, store.written = saved, generation
	if backedUp {
		pruneLargeEditDrafts(store.directory, saved, previous)
	}
	return nil
}

// 流式备份已验证的上一份会话，常驻内存中不再保留整份 JSON 副本。
func backupSessionFile(path string, expected [32]byte) (bool, error) {
	input, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer input.Close()
	output, err := os.CreateTemp(filepath.Dir(path), ".viva-backup-*")
	if err != nil {
		return false, err
	}
	temp := output.Name()
	defer os.Remove(temp)
	digest := sha256.New()
	if _, err = io.Copy(io.MultiWriter(output, digest), input); err != nil {
		output.Close()
		return false, err
	}
	var actual [32]byte
	copy(actual[:], digest.Sum(nil))
	if actual != expected {
		output.Close()
		// 保留上一份有效备份，用当前内存快照修复被外部修改的主记录。
		return false, nil
	}
	if err = output.Sync(); err != nil {
		output.Close()
		return false, err
	}
	if err = output.Close(); err != nil {
		return false, err
	}
	err = os.Rename(temp, path+".bak")
	return err == nil, err
}

func (store *sessionStore) save() error {
	saved, sequence := store.capture()
	return store.write(saved, sequence)
}

func (m *editorApp) rememberPath(path string, directory bool) {
	if m.store == nil {
		return
	}
	path = filepath.Clean(path)
	recent := recentPath{Path: path, Directory: directory, OpenedAt: time.Now()}
	if index := slices.IndexFunc(m.store.history, func(item recentPath) bool { return editorPathsEqual(item.Path, path) }); index >= 0 {
		recent.Pinned = m.store.history[index].Pinned && !directory
		m.store.history = slices.Delete(m.store.history, index, index+1)
	}
	m.store.history = append([]recentPath{recent}, m.store.history...)
	if len(m.store.history) > 30 {
		index := len(m.store.history) - 1
		for index > 0 && m.store.history[index].Pinned {
			index--
		}
		m.store.history = slices.Delete(m.store.history, index, index+1)
	}
}
