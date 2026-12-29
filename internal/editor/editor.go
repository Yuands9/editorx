package editor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	uimarkdown "github.com/vivaui/viva/ui/markdown"
)

const applicationName = "EditorX"
const applicationIDEName = applicationName + " IDE"

type editorTab struct {
	lastActivated     uint64
	refreshSeconds    int
	refreshMenu       bool
	protection        *protectedFileState
	projectPreview    bool
	autoSave          textAutoSaveState
	diskChange        *diskChangeState
	savingText        *textSaveJob
	frontendProblems  *frontendDocumentProblems
	javaTests         javaMavenTestSource
	debugLines        textBookmarks
	httpRequest       ideHTTPDocument
	jsonPreview       *jsonPreviewJob
	jsonRestore       *paneSession
	pendingText       *tabSession
	draftID           string
	recoveryNotice    bool
	id                int
	name              string
	displayName       string
	languageOverride  string
	suggestedFormat   string
	formatPromptOpen  bool
	doc               document
	projectConfig     editorConfig
	projectConfigPath string
	eolOverride       bool
	linked            bool
	picture           *imageDocument
	preview           *documentPreview
	largeText         *largeTextView
	office            *officeDocument
	table             *spreadsheetViewState
	html              htmlPreview
	htmlMode          string
	source            *editorPane
	result            *editorPane
	pinned            bool
	tabHit            gfx.ID
	tabBounds         gfx.Rect
	group             *tabGroup
	split             ui.SplitterState
	jsonAction        string
	jsonIndent        int
	jsonMenu          bool
	jsonPane          jsonPaneView
	jsonStacked       bool
	jsonStackedSplit  ui.SplitterState
	jsonCompare       bool
	comparison        *editorPane
	diffMenus         [2]bool
	diffSplit         ui.SplitterState
	diffList          ui.ListState
	diffLeft          string
	diffRight         string
	diffReady         bool
	diffError         string
	differences       []jsonDifference
	resultErrorOffset int
	resultErrorPane   *editorPane
	indentOverride    bool
	wrapOverride      bool
	resultSource      string
	resultOutput      string
	resultDraft       bool
	resultError       string
	resultReady       bool
	resultKind        string
	markdown          uimarkdown.State
	markdownInput     markdownPreviewInput
	markdownTextEdit  *markdownTextEdit
	markdownMode      string
	markdownPreviewAt time.Duration
	previewPartial    bool
	previewAtLimit    bool
	previewBlocked    int
	previewDelta      float32
	previewRestoreY   float32
	emptyOutlineOpen  bool
	previewUpdateCost time.Duration
	markdownImages    markdownImageCache
	markdownMenu      bool
	headings          []heading
	outlineSource     string
	outlineCollapsed  map[int]bool
	outlineFilter     ui.Field
	previewHeight     float32
	previewJump       int
	search            documentSearch
	bookmarks         textBookmarks
	scroll            scrollSync
	detectedFormat    string

	documentTranslation *documentTranslationState
}

func (t *editorTab) title() string {
	if t.doc.path != "" {
		return filepath.Base(t.doc.path)
	}
	return t.name
}

func (t *editorTab) tabTitle() string {
	if t.displayName != "" {
		return t.displayName
	}
	return t.title()
}

func (t *editorTab) format() string {
	if t.largeText != nil {
		return "纯文本"
	}
	if t.preview != nil {
		return t.preview.kind
	}
	if t.office != nil {
		return strings.ToUpper(t.office.state.Kind)
	}
	if t.picture != nil {
		return "图片"
	}
	if t.languageOverride != "" {
		return t.languageOverride
	}
	if t.doc.path != "" {
		return documentFormat(t.doc.path)
	}
	if filepath.Ext(t.name) != "" {
		return documentFormat(t.name)
	}
	if t.jsonCompare {
		return "JSON"
	}
	if t.detectedFormat != "" {
		return t.detectedFormat
	}
	return "纯文本"
}

func (t *editorTab) comparingJSON() bool {
	return t.jsonCompare && t.format() == "JSON"
}

func documentFormat(name string) string {
	extension := strings.ToLower(filepath.Ext(name))
	switch extension {
	case ".json":
		return "JSON"
	case ".jsonl", ".ndjson":
		return "JSON Lines"
	case ".csv":
		return "CSV"
	case ".tsv":
		return "TSV"
	case ".log", ".out":
		return "日志"
	case ".md", ".markdown":
		return "Markdown"
	case ".html", ".htm":
		return "HTML"
	case ".http":
		return "HTTP"
	case ".vue":
		return "Vue"
	case ".xml", ".svg", ".xsd", ".xsl", ".xslt", ".wsdl", ".xhtml", ".plist", ".csproj":
		return "XML"
	case ".yaml", ".yml":
		return "YAML"
	case ".properties":
		return "Properties"
	case ".ini":
		return "INI"
	case ".toml":
		return "TOML"
	case ".env":
		return "ENV"
	}
	if syntax := codeSyntaxByExtension[extension]; syntax != nil {
		return syntax.name
	}
	if strings.HasPrefix(strings.ToLower(filepath.Base(name)), ".env.") {
		return "ENV"
	}
	return "纯文本"
}

func (t *editorTab) readOnlyPreview() bool {
	return t.recoveryNotice || t.protection != nil && t.protection.pane == nil || t.picture != nil || t.preview != nil || t.largeText != nil && t.largeText.editing == nil
}

func (t *editorTab) canSaveDocument() bool {
	return t != nil && (!t.readOnlyPreview() || t.preview != nil && t.preview.drawio != nil)
}

func (t *editorTab) isTemporaryLink() bool {
	return t.linked && t.doc.path == "" && !t.modified() && !t.hasResultDraft() &&
		(!t.jsonCompare || t.comparison.text.CommittedString() == "")
}

func (t *editorTab) modified() bool {
	if t.protection != nil {
		return t.protection.dirty()
	}
	if t.table != nil && t.table.editing && t.table.field.Text() != t.table.original {
		return true
	}
	if edit := t.markdownTextEdit; edit != nil && edit.field.Text() != edit.initial {
		return true
	}
	if state := t.largeText; state != nil {
		if edit := state.editing; edit != nil {
			return edit.revision != edit.saved
		}
		return state.editSession.hasChanges() || state.editSession != nil && state.editSession.BasePath != ""
	}
	if t.office != nil {
		return t.office.state.Dirty
	}
	if t.markdownInput.live.batch {
		base, edit := t.source.text.PendingInsertion()
		if edit.Text != "" && len(base)+len(edit.Text) != len(t.doc.saved) {
			return true
		}
	}
	source := t.source.text.String()
	if t.markdownInput.live.ownsComposition() {
		source = t.source.text.CommittedString()
	}
	return t.canSaveDocument() && (source != t.doc.saved || t.doc.formatDirty ||
		t.format() == "JSON" && !t.jsonCompare && t.jsonLiveResult() && !t.hasResultDraft() && t.result.text.CommittedString() != t.resultOutput)
}

type editorApp struct {
	markdownImageNotice  *markdownImageNotice
	mcp                  mcpWindowState
	markdownCell         *markdownCellEdit
	markdownTablePrompt  *markdownTablePrompt
	markdownLinkEdit     *markdownLinkForm
	markdownRecentColors [6]string
	backlinks            *markdownBacklinkPanel
	backlinksPinned      bool
	backlinksShowOutline bool
	markdownCopy         *ui.EffectState[markdownClipboard, int]
	markdownImageAudit   *markdownImageAuditPanel
	wikiOpen             *markdownWikiOpenJob
	markdownPDF          *markdownPDFDialog
	markdownExport       *ui.EffectState[string, int]

	documentResources         map[string]*doccomponents.Archive
	documentResourceUsed      map[string]time.Time
	documentComponentDownload *documentComponentRequest

	todoX              todoXLauncher
	todoXDownload      downloadFallback
	todoXEnabled       bool
	todoXEnablePrompt  *todoXEnablePrompt
	todoPanel          *todoXPanel
	localTodoWorkbench todoXWorkbench
	protectedDialog    *protectedFileDialog
	workspaceToolbar   workspaceToolbarState
	gitToasts          ui.Toaster
	gitPatchCheckToast ui.ToastID
	gitOperations      gitOperationHistory
	gitActivity        gitActivityState
	gitReplay          *gitReplayDialog
	gitPatchImport     *gitPatchDialog
	gitRevisionRestore *gitRevisionRestoreDialog
	gitPatchExport     *ui.EffectState[string, int]
	gitBatch           *gitBatchUpdate
	debug              editorDebugLog
	projectWatches     map[string]*projectWatchState
	lastPreviewPath    string
	lastPreviewAt      time.Time
	comparePicker      *textComparePicker
	fileWatches        map[string]*app.DirectoryWatch
	watchFiles         bool
	checkFiles         bool
	macro              *macroRecording
	lastMacro          *editorMacro
	workflow           *workflowDialog

	directorySearch         *directorySearchState
	textOpens               []*textOpenJob
	eolMenu                 bool
	palette                 *navigationPalette
	paletteProjects         map[string]paletteProjectResult
	closedTabs              []closedEditorTab
	editorSplit             *editorSplitState
	navigation              editorNavigation
	savingAll               bool
	saveConflict            *saveConflictState
	passwordVault           *passwordVaultView
	passwordClipboard       *passwordClipboardCleanup // Clipboard expiry continues after the password panel closes.
	linkedFile              linkedFileState
	imageOCR                *imageOCRDialog
	imageAI                 *imageAIDialog
	theme                   gfx.Theme
	light                   bool
	workbenchStyle          string
	translucentWindowFrame  bool
	windowFrameTransparency int
	workbenchPalette        string
	workbenchBackground     workbenchBackground
	workbenchAccent         string
	backdropActive          bool
	tabs                    []*editorTab
	active                  *editorTab
	tabActivation           uint64
	nextID                  int
	status                  string
	errorText               string
	showError               bool
	confirm                 bool
	confirmFocus            bool
	dontAskToSave           bool
	confirmTab              *editorTab
	pending                 func()
	workspace               *folderTree
	showFiles               bool
	filesVisibilityChosen   bool
	compactMarkdown         bool
	compactGit              bool
	showProjectWithGit      bool
	showOutline             bool
	outlinePopup            bool
	filesSplit              ui.SplitterState
	outlineSplit            ui.SplitterState
	aiEditorSplit           ui.SplitterState
	toolDockSplit           ui.SplitterState
	maximizedPanel          workbenchPanelID
	sidebarSplitOnLeft      bool
	aiPromptSplit           ui.SplitterState
	newWindow               func()
	ide                     *ideWindowState
	tabReveal               bool
	tabActionsCompact       bool
	tabDrag                 ui.DragState
	tabScrollAt             time.Duration
	tabEndHit               gfx.ID
	tabGhost                *editorTab
	groupGhost              *tabGroup
	tabGrabX                float32
	nextGroupID             int
	groupClick              tabGroupClick
	rename                  tabRenameState
	fileMenu                bool
	newFileMenu             bool
	templateDialog          *templateDialogState
	projectFolder           *projectFolderDialog
	projectRename           *projectRenameDialog
	docTool                 *documentToolDialog
	caseCycle               *namingCycle
	projectDelete           *projectDeleteDialog
	projectRemoval          *fileNode

	templatePanel      *templateDialogState
	sidebarPrefs       sidebarPreferences
	toolRailHover      [4]bool
	translationEnabled bool
	translation        *translationPanelState
	languageMenu       bool
	encodingMenu       bool
	gotoLine           gotoLineState
	results            searchResults
	searchBatch        *documentSearchBatch
	ai                 aiAssistant
	tools              projectTools
	browser            *ui.EffectState[string, int]
	desktop            *editorDesktop
	nativeWindow       *app.Window
	application        *app.Application
	appSettings        settingsPageState
	localHistory       *localHistoryStore
	historyCompare     *historyCompareState
	gitLogWindow       *gitReviewState
	update             editorUpdateState
	editorPrefs        editorPreferences
	keyBindings        shortcutOverrides
	keyPreset          string
	menuLanguage       menuLanguage
	store              *sessionStore
	dataDirectory      string
	showHistory        bool
	recentFiles        recentFilesView
	markdownSaveAs     *markdownSaveAsDialog
	workspaces         *namedWorkspaceDialog
	namedWorkspaceKey  string
	recoverySummary    string
	clearPinnedHistory bool
	openingMore        bool
	plugins            pluginCenter
	pluginBoard        *pluginBoard
	ctool              *ctoolPanel
	webHost            app.WebHost
	webReady           bool
	backgroundPreviews []backgroundPreview
	previewReclaim     *time.Timer
	previewReclaimID   uint64
	invalidator        app.Invalidator
	droppedPaths       []string
	post               func(func())
	windowFrame        gfx.Rect
	maximized          bool
	windowClosePending bool
	windowClosed       bool
	closedSession      *windowSession
}

func newEditorApp() *editorApp {
	preferences := defaultApplicationPreferences()
	return &editorApp{
		theme: editorTheme(), status: uiText("就绪"), showFiles: true, showOutline: true, editorPrefs: preferences.Editor,
		sidebarPrefs: preferences.Sidebar, translationEnabled: preferences.TranslationEnabled, todoXEnabled: preferences.TodoXEnabled,
		filesSplit:    ui.SplitterState{Pos: 252},
		outlineSplit:  ui.SplitterState{Ratio: 0.20},
		aiEditorSplit: ui.SplitterState{Ratio: 0.66},
		aiPromptSplit: ui.SplitterState{Ratio: aiTranscriptRatio},
		tools:         projectTools{split: ui.SplitterState{Ratio: 0.70}},
	}
}

func (m *editorApp) addTab(doc document, name string) *editorTab {
	t := m.appendTab(doc, name)
	m.activate(t)
	return t
}

func (m *editorApp) appendTab(doc document, name string) *editorTab {
	m.nextID++
	t := &editorTab{}
	m.initializeTab(t, doc, name, m.nextID)
	m.tabs = append(m.tabs, t)
	return t
}

func (m *editorApp) initializeTab(t *editorTab, doc document, name string, id int) {
	*t = editorTab{
		id: id, name: name, doc: doc, source: newEditorPane(doc.saved, false),
		result: newEditorPane("", false), split: ui.SplitterState{Ratio: 0.5},
		jsonAction: "格式化", comparison: newEditorPane("", false), diffSplit: ui.SplitterState{Ratio: 0.74},
		markdownMode: "预览", htmlMode: "分屏", outlineCollapsed: map[int]bool{}, previewJump: -1, previewBlocked: -1,
	}
	t.source.light, t.result.light, t.comparison.light = m.light, m.light, m.light
	t.projectConfig, t.projectConfigPath = readEditorConfig(doc.path), doc.path
	t.applyEditorPreferences(m.editorPrefs)
	t.result.placeholder = "在此粘贴 JSON 或编辑结果"
	formatPaste := func(value string) string {
		if t.format() == "JSON" || t.doc.path == "" && filepath.Ext(t.name) == "" &&
			t.languageOverride == "" && strings.TrimSpace(t.source.text.CommittedString()) == "" {
			return formatJSONPaste(value, t.jsonIndent)
		}
		return value
	}
	t.source.input.TransformPaste = t.untitledPaste
	t.result.input.TransformPaste = formatPaste
	t.comparison.input.TransformPaste = formatPaste
	t.initSearch(m)
	t.scroll.enabled = true
	t.markdown.Style = uimarkdown.Style{Size: 16, LineHeight: 27}
	t.markdown.WikiHeadingLinks = true
	t.markdown.WikiFileLink = markdownWikiDestination
	t.markdown.LocalLink = func(destination string) bool {
		return strings.HasPrefix(destination, "#") || markdownRelativeLink(destination) != nil
	}
	t.markdownInput.link = func(event gfx.PointerEvent) gfx.EventResult { return m.followMarkdownLink(t, event) }
	t.markdown.Scroll = func(event gfx.ScrollEvent) gfx.EventResult {
		t.markdown.Offset = max(0, min(t.markdown.Offset+event.StepY(48), max(0, t.markdown.Height()-t.previewHeight)))
		return gfx.EventResult{Handled: true, Repaint: true}
	}

}

func (m *editorApp) newDocument() {
	m.addTab(document{eol: "CRLF"}, m.untitledName(""))
	m.status = uiText("新文档")
}

func (m *editorApp) untitledName(extension string) string {
	usedNames := make(map[string]bool, len(m.tabs))
	for _, tab := range m.tabs {
		for _, name := range []string{tab.title(), tab.tabTitle()} {
			if base, matches := strings.CutSuffix(name, extension); matches {
				usedNames[base] = true
			}
		}
	}
	return nextUntitledName(usedNames) + extension
}

func nextUntitledName(usedNames map[string]bool) string {
	for number := 1; ; number++ {
		name := fmt.Sprintf(uiText("未命名-%d"), number)
		if !usedNames[name] {
			return name
		}
	}
}

func (m *editorApp) activate(t *editorTab) {
	if t != nil {
		m.closeGitInlineDiff()
		m.loadRestoredTextTab(t)
		m.maximizedPanel = panelNone
	}
	if s := m.editorSplit; s != nil && t != nil {
		switch {
		case t == s.left || t == s.right:
			if s.left != s.right {
				s.rightFocused = t == s.right
			}
		case !historyEditableTab(t):
			m.editorSplit = nil
		case s.rightFocused:
			s.right, s.mirror = t, nil
		default:
			s.left = t
		}
	}
	m.leavePasswordVault()
	m.languageMenu, m.encodingMenu, m.eolMenu = false, false, false
	if m.active != t {
		m.imageOCR, m.imageAI = nil, nil
	}
	if m.active != t && m.translation != nil {
		m.translation.clearLookup()
		m.translation.message, m.translation.problem = "", ""
	}
	// 切换时取消尚未提交的组合，避免把拼音音节当成正文存入旧标签。
	if m.active != nil && m.active != t {
		m.active.source.text.CancelComposition()
		m.active.result.text.CancelComposition()
		m.active.comparison.text.CancelComposition()
		m.active.search.query.CancelComposition()
		if edit := m.active.markdownTextEdit; edit != nil {
			edit.field.GetEditor().CancelComposition()
			edit.focus = true
		}
	}
	previous := m.active
	m.active = t
	if previous != t {
		if t != nil {
			m.tabActivation++
			t.lastActivated = m.tabActivation
		}
		m.backlinks = nil
		m.wikiOpen = nil
		m.caseCycle = nil
		m.openingMore, m.outlinePopup, m.newFileMenu = false, false, false
		if previous != nil {
			previous.refreshMenu = false
			if completion := previous.source.completion; completion != nil && completion.wiki != nil {
				previous.source.completion = nil
			}
		}
		m.trackBackgroundPreview(previous)
	}
	if t != nil {
		if project := m.projectRoot(t.doc.path); project != "" {
			if m.ide != nil {
				if m.workspaceToolbar.recentTabs == nil {
					m.workspaceToolbar.recentTabs = make(map[string]int)
				}
				m.workspaceToolbar.recentTabs[strings.ToLower(project)] = t.id
			}
			m.chooseToolbarProject(project)
			if root := m.gitRepositoryAt(t.doc.path); root != "" {
				m.workspaceToolbar.git.selectRepository(root)
			}
		}
	}
	if m.templatePanel != nil && m.templatePanel.project != m.activeTextProject(t) {
		m.loadTemplatePicker(&templateDialogState{open: true, project: m.activeTextProject(t)}, "", "")
	}
	m.tabReveal = t != nil
	if t == nil {
		return
	}
	if t.group != nil {
		t.group.Collapsed = false
	}
	if t.jsonRestore != nil {
		t.updateResult()
	}
	if t.office != nil && m.webReady {
		m.openOffice(t)
	}
	if t.preview != nil && t.preview.issue == "" && (m.webReady || t.preview.drawio != nil) {
		m.openDocumentPreview(t)
	}
	t.source.focus = t.largeText != nil || t.office == nil && !t.readOnlyPreview()
	if t.largeText == nil && t.protection == nil && t.markdownMode == "预览" && t.format() == "Markdown" {
		t.source.focus = false
		t.markdownInput.focus = !t.source.readOnly
		if previous != t {
			t.markdownInput.live.revealAtCaret = false
		}
	}
	m.queueHTMLPreview(t)
}

func (m *editorApp) focusActiveSource() {
	if t := m.active; t != nil {
		if t.protection != nil {
			if pane := t.protection.pane; pane != nil {
				pane.focus = true
			}
			return
		}
		format := t.format()
		markdownPreview := t.largeText == nil && format == "Markdown" && t.markdownMode == "预览" && !t.showingDocumentTranslation()
		t.markdownInput.focus = markdownPreview && !t.source.readOnly
		t.source.focus = t.largeText != nil || !t.readOnlyPreview() && t.office == nil && !markdownPreview &&
			(format != "HTML" || t.htmlMode != "预览")
	}
}

func (m *editorApp) fail(err error) {
	m.recordDiagnostic("editor.error", err)
	m.errorText, m.showError = err.Error(), true
}

func (m *editorApp) requestTab(t *editorTab, action func()) {
	if !t.modified() {
		action()
		return
	}
	if m.desktop != nil || m.dataDirectory != "" {
		preferences, err := m.applicationPreferences()
		if err == nil && preferences.SkipSaveConfirmation {
			m.activate(t)
			m.saveBeforeClosing(t, func(saved bool) {
				if saved {
					action()
				}
			})
			return
		}
	}
	m.activate(t)
	m.confirmTab, m.pending, m.confirm, m.confirmFocus, m.dontAskToSave = t, action, true, true, false
}

func (m *editorApp) saveBeforeClosing(tab *editorTab, complete func(bool)) {
	if tab.protection != nil {
		complete(m.saveProtectedFile(tab, false))
		return
	}
	if !m.commitTableCell(tab) {
		complete(false)
		return
	}
	if tab.largeText != nil && tab.largeText.editing != nil {
		m.startLargeEditSave(tab, false, complete)
		return
	}
	if tab.office != nil {
		m.saveOfficeTab(tab, false, complete)
		return
	}
	if !tab.canSaveDocument() || tab.jsonComposing() {
		complete(false)
		return
	}
	if tab.format() == "JSON" && !tab.jsonCompare {
		tab.updateResult()
	}
	m.saveTextTabWithCallback(tab, false, complete)
}

func (m *editorApp) clearSaveConfirmation() {
	m.confirm, m.confirmFocus, m.dontAskToSave = false, false, false
	m.pending, m.confirmTab = nil, nil
}

func (m *editorApp) cancelSaveConfirmation() {
	m.clearSaveConfirmation()
	m.focusActiveSource()
}

func (m *editorApp) finishSaveConfirmation() {
	proceed, dontAsk := m.pending, m.dontAskToSave
	m.clearSaveConfirmation()
	if dontAsk {
		if err := m.rememberSkippingSaveConfirmation(); err != nil {
			m.fail(fmt.Errorf(uiText("无法保存询问设置：%w"), err))
		}
	}
	if proceed != nil {
		proceed()
	}
}

func (m *editorApp) closeTab(t *editorTab) {
	m.closeTabs([]*editorTab{t}, false)
}

func (m *editorApp) closeTabs(tabs []*editorTab, keepPinned bool) {
	m.reviewTabClosures(tabs, keepPinned, m.removeTab, nil)
}

// tabs is a snapshot, so closing a tab does not move the remaining targets.
func (m *editorApp) reviewTabClosures(tabs []*editorTab, keepPinned bool, closeTab func(*editorTab), complete func()) {
	for index, tab := range tabs {
		if (keepPinned && tab.isPinned()) || !slices.Contains(m.tabs, tab) {
			continue
		}
		if tab.savingText != nil || tab.largeText != nil && tab.largeText.saving != nil {
			m.status = uiText("请等待大文件保存完成")
			return
		}
		waitingForOffice := tab.office != nil && tab.office.view != nil && tab.office.ready
		if !waitingForOffice && !tab.modified() {
			if closeTab != nil {
				closeTab(tab)
			}
			continue
		}
		proceed := func() {
			if closeTab != nil && (!keepPinned || !tab.isPinned()) {
				closeTab(tab)
			}
			m.reviewTabClosures(tabs[index+1:], keepPinned, closeTab, complete)
		}
		if waitingForOffice {
			tab.office.flush(func(err error) {
				if (keepPinned && tab.isPinned()) || !slices.Contains(m.tabs, tab) {
					m.reviewTabClosures(tabs[index+1:], keepPinned, closeTab, complete)
					return
				}
				if err != nil {
					m.fail(err)
					return
				}
				m.requestTab(tab, proceed)
			})
		} else {
			m.requestTab(tab, proceed)
		}
		return
	}
	if complete != nil {
		complete()
	}
}

func (m *editorApp) removeTab(t *editorTab) {
	if m.tools.git.conflict == t {
		m.tools.git.conflict, m.tools.git.mergeEditor = nil, nil
	}
	if s := m.editorSplit; s != nil && (s.left == t || s.right == t) {
		m.editorSplit = nil
	}
	index := slices.Index(m.tabs, t)
	if index < 0 {
		return
	}
	if turn := m.ai.undoTurn; turn != nil {
		for i := range turn.applied {
			if turn.applied[i].tabID == t.id {
				turn.applied[i].editor = nil
			}
		}
	}
	m.rememberClosedTab(t)
	if m.markdownImageNotice != nil && m.markdownImageNotice.tab == t {
		m.markdownImageNotice = nil
	}
	m.untrackBackgroundPreview(t)
	if t.hasMarkdownPreviewCache() {
		t.markdown.ReleaseLayout()
		t.markdownImages = markdownImageCache{}
	}
	if t.protection != nil {
		if t.protection.dirty() {
			m.removeProtectedDraft(t)
		}
		t.protection.dropPlaintext()
	}
	t.html.close()
	t.office.close()
	t.preview.close()
	t.largeText.close()
	m.tabs = slices.Delete(m.tabs, index, index+1)
	m.results.removeTab(t)
	if m.searchBatch != nil && m.searchBatch.origin == t {
		m.searchBatch = nil
	}
	m.ai.attachments = slices.DeleteFunc(m.ai.attachments, func(item aiAttachment) bool { return item.tabID == t.id })
	if m.active == t {
		next := m.visibleTabNear(index)
		if next == nil && len(m.tabs) > 0 && !m.onlyProjectFileTabs() {
			next = m.tabs[min(index, len(m.tabs)-1)]
		}
		m.activate(next)
	}
	if len(m.tabs) == 0 {
		m.results = searchResults{}
		m.status = uiText("就绪")
	}
	m.releaseClosedTabText(t)
}

func (m *editorApp) requestClose(allow func()) {
	if m.pluginBoard != nil {
		m.flushPluginBoard(func() { m.closePluginBoard(); m.requestClose(allow) })
		return
	}
	if s := m.directorySearch; s != nil && (s.replacing || s.replaceJob != nil) {
		m.status = uiText("请等待目录替换完成，或先停止替换")
		return
	}
	if m.savingAll || m.windowClosePending || m.largeEditOperationPending() {
		return
	}
	if err := m.lockProtectedDocuments(); err != nil {
		m.fail(err)
		return
	}
	m.windowClosePending = true
	m.flushOfficeTabs(0, func(err error) {
		if err != nil {
			m.windowClosePending = false
			m.fail(err)
			return
		}
		m.flushIDETextBeforeClose(func(err error) {
			m.windowClosePending = false
			if err != nil {
				m.fail(err)
				return
			}
			m.finishClose(allow)
		})
	})
}

func (m *editorApp) finishClose(allow func()) {
	if m.store != nil {
		if err := m.store.save(); err != nil {
			m.fail(fmt.Errorf(uiText("无法保存本次会话，窗口保持打开：%w"), err))
			return
		}
		state := m.snapshotSession()
		m.closedSession = &state
		for _, t := range m.tabs {
			t.html.close()
			t.office.close()
			t.preview.close()
		}
		allow()
		return
	}
	for _, t := range m.tabs {
		if t.modified() {
			m.requestTab(t, func() {
				// 已明确选择放弃或保存这一份，继续询问其他有改动的标签。
				index := slices.Index(m.tabs, t)
				if index >= 0 {
					t.html.close()
					t.office.close()
					t.preview.close()
					t.largeText.close()
					m.results.removeTab(t)
					m.ai.attachments = slices.DeleteFunc(m.ai.attachments, func(item aiAttachment) bool { return item.tabID == t.id })
					m.tabs = slices.Delete(m.tabs, index, index+1)
				}
				m.activate(m.visibleTabNear(0))
				m.requestClose(allow)
			})
			return
		}
	}
	allow()
}

func (m *editorApp) open() { m.openWithEncoding("") }

func (m *editorApp) openWithEncoding(enc textEncoding) {
	title := uiText("打开文件")
	if enc != "" {
		title = uiText("按 ") + string(enc) + uiText(" 打开文本")
	}
	paths, err := app.OpenFiles(app.OpenFileOptions{
		Title: title, AllowMultiple: true,
		Filters: []app.FileFilter{{Name: uiText("所有文件"), Pattern: "*.*"}, {Name: uiText("代码与配置"), Pattern: "*.xml;*.json;*.md;*.yaml;*.yml;*.properties;*.toml;*.ini;*.env;.env.*;*.go;*.java;*.txt;*.html;*.htm;*.css;*.js;*.svg;*.code-workspace"}, {Name: uiText("Excel 工作簿"), Pattern: "*.xlsx"}, {Name: uiText("PDF 与思维导图"), Pattern: "*.pdf;*.xmind"}, {Name: "draw.io", Pattern: "*.drawio;*.dio"}, {Name: uiText("图片"), Pattern: imageFilePatterns}},
	})
	m.focusActiveSource()
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		m.fail(err)
		return
	}
	var workspaces []string
	for _, path := range paths {
		if m.ideWorkspaceFile(path, enc) {
			workspaces = append(workspaces, path)
		} else {
			m.loadWithEncoding(path, enc)
		}
	}
	if len(workspaces) > 0 {
		m.openVSCodeWorkspaces(workspaces)
	}
}

func (m *editorApp) tabAtPath(path string) *editorTab {
	key := protectedPathID(path)
	for _, tab := range m.tabs {
		if tab.doc.path != "" && (tab.doc.path == path || protectedPathID(tab.doc.path) == key) {
			m.loadRestoredTextTab(tab)
			return tab
		}
	}
	return nil
}

func (m *editorApp) load(path string) {
	m.recordDiagnostic("document.open.request", nil)
	m.loadWithEncoding(path, "")
}

func (m *editorApp) loadWithEncoding(path string, enc textEncoding) {
	if enc == "" && strings.EqualFold(filepath.Ext(path), ".excalidraw") && m.drawingPluginEnabled() {
		m.openPluginBoard(path)
		return
	}
	if m.ideWorkspaceFile(path, enc) {
		m.openVSCodeWorkspaces([]string{path})
		return
	}
	m.loadTextFile(path, enc, nil)
}

func (m *editorApp) ideWorkspaceFile(path string, enc textEncoding) bool {
	return m.ide != nil && enc == "" && strings.EqualFold(filepath.Ext(path), ".code-workspace")
}

type openedEditorFile struct {
	protected       bool
	name            string
	doc             document
	picture         *imageDocument
	office          *officeDocument
	preview         *documentPreview
	largeText       *largeTextPage
	suggestedFormat string
}

func readEditorFile(path string, enc textEncoding) (openedEditorFile, error) {
	var file openedEditorFile
	var err error
	if protectedFileOnDisk(path) {
		return openedEditorFile{protected: true, doc: document{path: path}}, nil
	}
	if binaryPreviewFile(path) {
		return readBinaryEditorFile(path)
	}
	if previewFormat(path) == drawioPreviewKind {
		file.doc, err = readDrawioDocument(path)
		if err == nil {
			file.preview, err = readDocumentPreview(path)
		}
		return file, err
	}
	if enc == "" && delimitedFileName(path) {
		file.doc, file.office, err = readRenamedWorkbook(path)
		if err != nil || file.office != nil {
			return file, err
		}
	}
	switch {
	case previewFormat(path) != "":
		file.preview, err = readDocumentPreview(path)
		file.doc.path = path
	case officeKind(path) != "":
		file.doc, file.office, err = readOffice(path)
	case isImageFile(path):
		file.picture, err = readImage(path)
		file.doc.path = path
	case largeTextFile(path):
		var page largeTextPage
		page, err = readLargeTextPage(path, 0, -1, "", enc)
		file.doc.path, file.largeText = path, &page
	default:
		file.doc, err = readDocumentAs(path, enc)
		if err == nil {
			file.suggestedFormat = suggestOpenedFormat(path, file.doc.saved)
		}
	}
	if err != nil && (previewFormat(path) != "" || officeKind(path) != "" || isImageFile(path) ||
		errors.Is(err, errTextHasNUL) || errors.Is(err, errTextPE) || enc == "" && errors.Is(err, errTextEncoding)) {
		if binaryFile, binaryErr := readBinaryEditorFile(path); binaryErr == nil {
			return binaryFile, nil
		}
	}
	return file, err
}

func (m *editorApp) openLoadedFile(file openedEditorFile) *editorTab {
	return m.openLoadedFileInTab(file, nil)
}

func (m *editorApp) reusableBlankTab() *editorTab {
	tab := m.active
	if tab == nil || tab.isPinned() || m.editorSplit != nil || tab.doc.path != "" || tab.linked || tab.protection != nil ||
		tab.office != nil || tab.readOnlyPreview() || tab.savingText != nil || tab.documentTranslation != nil {
		return nil
	}
	editor := tab.source.text
	if editor.RuneCount() != 0 || editor.CompositionActive() || editor.CanUndo() || editor.CanRedo() ||
		tab.format() != "纯文本" || tab.modified() || tab.hasResultDraft() {
		return nil
	}
	return tab
}

func (m *editorApp) openLoadedFileInTab(file openedEditorFile, reuse *editorTab) *editorTab {
	path, name := file.doc.path, file.name
	if path != "" {
		name = filepath.Base(path)
	}
	tab := reuse
	if tab != nil && tab == m.reusableBlankTab() {
		group, pinned := tab.group, tab.pinned
		m.results.removeTab(tab)
		if m.searchBatch != nil && m.searchBatch.origin == tab {
			m.searchBatch = nil
		}
		m.ai.attachments = slices.DeleteFunc(m.ai.attachments, func(item aiAttachment) bool { return item.tabID == tab.id })
		m.nextID++
		m.initializeTab(tab, file.doc, name, m.nextID)
		tab.group, tab.pinned = group, pinned
		m.openingMore = false
		m.activate(tab)
	} else {
		tab = m.addTab(file.doc, name)
	}
	if file.protected {
		m.installProtectedTab(tab, file.doc)
	}
	tab.suggestedFormat = file.suggestedFormat
	tab.formatPromptOpen = file.suggestedFormat != ""
	tab.linked = path == "" && file.name != ""
	tab.picture, tab.office, tab.preview = file.picture, file.office, file.preview
	if tab.office != nil && m.webReady {
		m.openOffice(tab)
	}
	if tab.preview != nil && (m.webReady || tab.preview.drawio != nil) {
		m.openDocumentPreview(tab)
	}
	if tab.readOnlyPreview() || tab.office != nil {
		tab.source.readOnly, tab.source.view.Snapshot.ReadOnly = true, true
		tab.source.focus = false
	}
	if file.largeText != nil {
		tab.startLargeText(*file.largeText)
		tab.source.focus = true
	}
	if path != "" {
		m.rememberPath(path, false)
	}
	m.status = uiText("已打开 ") + tab.title()
	m.recordDiagnostic("document.open", nil)
	return tab
}

func (m *editorApp) saveTab(t *editorTab, saveAs bool) bool {
	m.loadRestoredTextTab(t)
	if t.protection != nil {
		return m.saveProtectedFile(t, saveAs)
	}
	if !m.commitTableCell(t) {
		return false
	}
	t.projectPreview = false
	if t.largeText != nil && t.largeText.editing != nil {
		m.startLargeEditSave(t, saveAs, nil)
		return false
	}
	if t.office != nil {
		m.saveOfficeTab(t, saveAs, nil)
		return false
	}
	if !t.canSaveDocument() {
		return false
	}
	if t.format() == "JSON" && !t.jsonCompare {
		if t.jsonComposing() {
			m.fail(errors.New(uiText("请先完成中文选词，再保存文件")))
			return false
		}
		t.updateResult()
	}
	if _, composing := t.source.text.Composition(); composing {
		m.fail(errors.New(uiText("请先完成中文选词，再保存文件")))
		return false
	}
	return m.saveTextTab(t, saveAs)
}

func (m *editorApp) textSavePath(t *editorTab, saveAs bool) (string, bool) {
	path := t.doc.path
	if saveAs || path == "" {
		var err error
		suggested := t.title()
		if t.format() == "HTML" && filepath.Ext(suggested) == "" {
			suggested += ".html"
		}
		path, err = app.SaveFile(app.SaveFileOptions{
			Title: uiText("保存 ") + t.title(), SuggestedName: suggested,
			Filters: []app.FileFilter{{Name: uiText("所有文件"), Pattern: "*.*"}},
		})
		if errors.Is(err, app.ErrCanceled) {
			return "", false
		}
		if err != nil {
			m.fail(err)
			return "", false
		}
	}
	path, err := filepath.Abs(path)
	if err != nil {
		m.fail(err)
		return "", false
	}
	if m.savePathInUse(t, path) {
		m.fail(errors.New(uiText("该文件已在另一个标签中打开，请切换到该标签或使用其他文件名")))
		return "", false
	}
	return path, true
}

func (m *editorApp) savePathInUse(t *editorTab, path string) bool {
	key := protectedPathID(path)
	matches := func(other string) bool {
		return other != "" && (other == path || protectedPathID(other) == key)
	}
	for _, other := range m.tabs {
		if other != t && (other.savingText != nil && matches(other.savingText.path) || matches(other.doc.path) || other.largeText != nil && matches(other.largeText.savePath)) {
			return true
		}
	}
	if t != nil && t.doc.path == "" && m.desktop != nil && m.desktop.exitConfirmation != nil {
		for _, window := range m.desktop.store.windows {
			if window != m && window.tabAtPath(path) != nil {
				return true
			}
		}
	}
	return false
}

func (m *editorApp) saveTextTab(t *editorTab, saveAs bool) bool {
	return m.saveTextTabWithCallback(t, saveAs, nil)
}

func (m *editorApp) openFolder() {
	paths, err := app.OpenDirectories(app.OpenDirectoryOptions{Title: uiText("选择项目文件夹")})
	m.focusActiveSource()
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		m.fail(err)
		return
	}
	m.chooseProjectWindow(paths...)
}

func openEditorWindow(application *app.Application, m *editorApp) error {
	page := m.newWindowPage()
	page.SetApplication(application)
	config := m.withMarkdownBlockPointer(m.withLocationNavigation(m.withSearchResultPointer(m.withTodoXPaste(ui.Configure(page, m.editorWindowConfig(application))))))
	window, err := application.OpenWindow(config, new(gfx.Canvas))
	if err != nil {
		page.Close()
		return err
	}
	m.nativeWindow = window
	if m.maximized {
		maximizeEditorWindow()
	}
	return nil
}

func (m *editorApp) editorWindowConfig(application *app.Application) app.Config {
	m.application = application
	m.post = application.Post
	if m.dataDirectory == "" {
		m.dataDirectory, _ = editorDataDirectory()
	}
	m.newWindow = func() { m.openTextWindow(false) }
	m.webHost.OnReady = func() {
		m.webReady = true
		m.mountPluginBoard()
		m.mountCtool()
		for _, shell := range m.tools.terminals {
			m.mountShell(shell)
		}
		if len(m.tools.terminals) > 0 {
			m.invalidator.Invalidate()
		}
		t := m.active
		if t == nil {
			return
		}
		if t.office != nil {
			m.openOffice(t)
		}
		if t.preview != nil && t.preview.issue == "" {
			m.openDocumentPreview(t)
		}
		m.queueHTMLPreview(t)
	}
	m.watchFiles = true
	width, height := 1440, 900
	var origin *gfx.Point
	if m.windowFrame.Width >= 900 && m.windowFrame.Height >= 560 {
		width, height = int(m.windowFrame.Width), int(m.windowFrame.Height)
		origin = &gfx.Point{X: m.windowFrame.X, Y: m.windowFrame.Y}
	}
	title := applicationName
	var modifierTap func(gfx.ModifierTapEvent) gfx.EventResult
	if m.ide != nil {
		title = applicationIDEName
		modifierTap = m.ideModifierTap
	}
	windowMode := app.WindowTitled
	if supportsWindowBackdrop {
		windowMode = app.WindowCustomTitlebar
	}
	return app.Config{
		Title: title, Icon: themedApplicationIcon(m.light), Width: width, Height: height, MinWidth: 900, MinHeight: 560, Origin: origin, Web: &m.webHost,
		ClearColor:     app.Color{Red: float64(m.theme.Card.Red), Green: float64(m.theme.Card.Green), Blue: float64(m.theme.Card.Blue), Alpha: 1},
		WindowBackdrop: m.workbenchBackdrop,
		OnBackdropChange: func(active bool) {
			m.backdropActive = active
		},
		WindowBorderColor: m.workbenchWindowBorder,
		WindowMode:        windowMode,
		TitlebarHeight:    editorTitlebarHeight,
		WindowControls:    m.windowControlsStyle,
		Invalidator:       &m.invalidator,
		OnShortcut:        m.windowShortcut,
		OnKey:             m.functionShortcut,
		OnModifierTap:     modifierTap,
		OnFileDrop:        m.dropFiles,
		OnPointer:         m.floatingBallPointer,
		OnWake:            m.handleWindowWake,
		OnActivate: func() {
			m.checkFiles = true
			if m.desktop != nil && !m.nativeWindow.Hidden() {
				if panel := m.desktop.todoDesktop.ballTools.panel; panel != nil && panel != m {
					m.desktop.closeFloatingBallPanel()
				}
				m.desktop.lastActive = m
				setUILanguage(m.displayLanguage())
				app.SetNativeAppearance(themeAppearance(m.desktop.preferences.forMode(m.ide != nil).Theme))
				m.desktop.refreshTodoXBallTheme()
			}
		},
		OnCloseRequest: func(allow func()) {
			m.lockPasswordVault()
			if m.desktop == nil {
				if m.appSettings.open {
					m.closeSettings()
				}
				m.requestClose(allow)
				return
			}
			m.desktop.close(m, allow)
		},
		OnFrameChange: func(frame gfx.Rect) { m.windowFrame = frame },
		OnMaximize:    func(value bool) { m.maximized = value },
		OnClosed:      m.releaseWindowState,
	}
}

// Run starts EditorX or forwards the requested paths to the running instance.
func Run(paths []string) {
	if len(paths) > 0 && paths[0] == "--editorx-save-elevated" {
		os.Exit(runElevatedSave(paths[1:]))
	}
	if len(paths) > 0 && paths[0] == "--skip-session" {
		directory, err := freshEditorDataDirectory()
		if err == nil {
			err = os.Setenv(editorDataDirectoryEnv, directory)
		}
		if err != nil {
			app.ShowFatalError(applicationName, err.Error())
			return
		}
		paths = paths[1:]
	}
	paths, err := editorLaunchPaths(paths)
	if err != nil {
		app.ShowFatalError(applicationName, err.Error())
		return
	}
	update, restart, reopen, err := runEditor(paths)
	if err == nil {
		switch {
		case update.path != "":
			err = update.restart(reopen...)
		case restart || len(reopen) != 0:
			var executable string
			executable, err = os.Executable()
			if err == nil {
				err = startEditorExecutable(executable, reopen...)
			}
			if err != nil {
				err = fmt.Errorf(uiText("无法重新启动 EditorX：%w"), err)
			}
		}
	}
	if err != nil {
		app.ShowFatalError(applicationName, err.Error())
	}
}

func freshEditorDataDirectory() (string, error) {
	directory, err := editorDataDirectory()
	if err != nil {
		return "", err
	}
	parent := filepath.Join(directory, "safe-workspaces")
	if err := os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	// Keep every isolated launch separate so neither the normal session nor
	// any drafts left in earlier isolated launches can be overwritten.
	return os.MkdirTemp(parent, "workspace-")
}

func runEditor(paths []string) (installedEditorUpdate, bool, []string, error) {
	location, err := currentEditorDataLocation()
	if err != nil {
		return installedEditorUpdate{}, false, nil, err
	}
	location, release, locationStatus, err := claimEditorDataLocation(location, paths)
	if err != nil || release == nil {
		return installedEditorUpdate{}, false, nil, err
	}
	defer release()

	directory := location.Directory
	preferences, settingsErr := readApplicationPreferences(directory)
	setUILanguage(preferences.MenuLanguage)
	startIDE := preferences.effectiveOpenMode() == ideOpenMode
	store := &sessionStore{directory: directory}
	if !startIDE {
		store, err = openSessionStore(directory)
		if err != nil {
			return installedEditorUpdate{}, false, nil, err
		}
		if len(store.windows) == 0 {
			store.attach(newEditorApp())
		}
	}
	cleanWebCache := prepareEditorWebCache(directory)
	defer cleanWebCache()
	desktop := &editorDesktop{store: store, dataLocation: location, preferences: preferences, textSessionDeferred: startIDE}
	desktop.update.initialize(directory, time.Now())
	defer desktop.update.close()
	defer desktop.todoWorkbench.close()
	defer desktop.closeTodoXBall()
	for _, window := range store.windows {
		desktop.configureWindow(window)
	}
	if !startIDE {
		store.windows[0].openLaunchPaths(paths)
	}
	desktop.history = &localHistoryStore{
		directory: filepath.Join(directory, localHistoryDirectory),
		policy:    desktop.preferences.LocalHistory,
	}
	defer desktop.historyWork.Wait()
	defer desktop.buildWork.Wait()
	defer stopEditorTools()

	// 激活窗口与 Viva 的窗口使用同一 Windows 消息线程。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var stopActivation, stopAppearance func()
	defer func() {
		if stopActivation != nil {
			stopActivation()
		}
		if stopAppearance != nil {
			stopAppearance()
		}
	}()
	stop := make(chan struct{})
	defer close(stop)
	err = app.RunApplication(func(application *app.Application) error {
		desktop.application = application
		stopActivation, desktop.watchPasswordSession, err = listenForEditorActivation(directory, func(paths []string) bool {
			return desktop.forwardActivation(paths, application.Post, stop)
		}, desktop.lockPasswordVaults)
		if err != nil {
			return err
		}
		app.SetNativeAppearance(themeAppearance(desktop.preferences.Theme))
		stopAppearance = app.WatchSystemAppearance(desktop.refreshSystemTheme)
		if startIDE {
			if _, err := desktop.showIDE("", "", paths, false); err != nil {
				return err
			}
		} else {
			for _, window := range store.windows {
				if err := openEditorWindow(application, window); err != nil {
					return err
				}
			}
		}
		application.OnOpenFile(func(path string) { desktop.openSystemFiles([]string{path}) })
		application.OnReopen(func() { desktop.presentFromTray() })
		application.OnQuitRequest(func(allow func()) { desktop.quit() })
		firstWindow := store.windows[0]
		if preferences.TodoXEnabled {
			firstWindow.submitTodoX(nil, nil)
		}
		desktop.syncFloatingBall()
		if settingsErr != nil {
			firstWindow.status = uiText("无法读取应用设置，已使用默认值：") + settingsErr.Error()
		}
		if locationStatus != "" {
			firstWindow.status = locationStatus
		}
		if err := desktop.syncTray(); err != nil {
			firstWindow.status = uiText("无法显示系统托盘图标：") + err.Error()
		}
		if executable, err := os.Executable(); err == nil {
			go func() {
				cleanupPreviousEditorExecutable(executable)
				if err := registerEditorCommand(executable); err != nil {
					application.Post(func() {
						if !firstWindow.windowClosed {
							firstWindow.status = uiText("无法注册 EditorX 命令：") + err.Error()
							firstWindow.invalidator.Invalidate()
						}
					})
				}
			}()
		}
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					application.Post(func() {
						now := time.Now()
						desktop.checkEditorUpdates(now)
						desktop.maintainLocalHistory(now)
						desktop.tickTodoX(now)
						if !desktop.textSessionDeferred {
							desktop.saveSessionInBackground(desktop.store)
						}
						if desktop.ide != nil && desktop.ide.store != nil {
							desktop.saveSessionInBackground(desktop.ide.store)
						}
					})
				}
			}
		}()
		return nil
	})
	return desktop.updated, desktop.restart, desktop.reopenPaths, err
}

func (d *editorDesktop) forwardActivation(paths []string, post func(func()), stopped <-chan struct{}) bool {
	if runtime.GOOS == "windows" {
		// WM_COPYDATA already runs on the UI thread. Defer file I/O until the reply.
		if d.exiting {
			return false
		}
		post(func() { d.openSystemFiles(paths) })
		return true
	}
	// The Unix socket runs on a worker. Only the UI thread can accept a launch
	// or tell the caller to retry while the current instance is quitting.
	accepted := make(chan bool, 1)
	post(func() {
		accepted <- !d.exiting
		if !d.exiting {
			d.activate(paths)
		}
	})
	select {
	case ok := <-accepted:
		return ok
	case <-stopped:
		select {
		case ok := <-accepted:
			return ok
		default:
			return false
		}
	}
}

func (m *editorApp) interactionBlocked() bool {
	return m.fileFormatPromptPending() || m.mcp.confirming ||
		m.pluginCenterOpen() && (m.plugins.reviewOpen || m.plugins.guideOpen) ||
		m.otherInteractionsBlocked()
}

func (m *editorApp) otherInteractionsBlocked() bool {
	if m.plugins.preview != nil && m.plugins.preview.Ready {
		return true
	}
	if m.markdownCell != nil || m.markdownTablePrompt != nil || m.markdownLinkEdit != nil || m.markdownPDF != nil || m.markdownImageAudit != nil || m.markdownSaveAs != nil || m.workspaces != nil || m.documentComponentDownload != nil {
		return true
	}
	if m.ide != nil && (m.ide.springRun != nil || m.ide.springGroup != nil || m.ide.testFailure != nil || m.ide.contentSearch != nil && m.ide.contentSearch.open) {
		return true
	}
	return m.todoX.open || m.todoXEnablePrompt != nil || m.todoXDownload.open || m.protectedDialog != nil || m.ide != nil && (m.ide.restore != nil || m.ide.java.config != nil || m.ide.java.debugTools != nil || m.ide.java.debug.conditionDialog != nil || m.ide.mavenConfig != nil || m.ide.maven.batch != nil || m.ide.build.pythonConfig != nil || m.ide.runtime != nil || m.ide.java.assistance != nil || m.ide.java.refactor != nil || m.ide.maven.goalInput != nil || len(m.ide.openProjects) > 0 || m.ide.recentOpen) || m.comparePicker != nil || m.workflow != nil || m.directorySearch != nil && m.directorySearch.open || m.palette != nil || m.savingAll || m.windowClosed || m.windowClosePending || m.linkedFile.open || m.imageOCR != nil || m.imageAI != nil || m.confirm || m.showError || m.saveConflict != nil || m.showHistory || m.rename.open || m.gotoLine.open || m.update.open ||
		m.templateDialog != nil || m.projectFolder != nil || m.docTool != nil || m.projectRename != nil || m.projectDelete != nil || m.projectRemoval != nil || m.workspaceToolbar.clone != nil || m.workspaceToolbar.git.task != nil || m.workspaceToolbar.git.confirm != nil || (m.passwordVault != nil && m.passwordVault.dialog != nil) ||
		m.gitActivity.hosting != nil || m.gitActivity.checks != nil || m.gitActivity.partial != nil || m.gitActivity.action != nil || m.gitActivity.pushBatch != nil || m.gitBatch != nil && m.gitBatch.open || m.tools.git.tasks.open || m.tools.git.tasks.confirmStash || m.gitReplay != nil || m.gitPatchImport != nil || m.gitRevisionRestore != nil || m.gitOperations.open || m.tools.git.conflicts.open || m.tools.git.pullBlock.open || m.tools.git.restore != nil || m.tools.git.tags != nil || m.tools.git.remotesDialog != nil || m.tools.git.interactive != nil || m.tools.git.review != nil && !m.tools.git.review.inline || m.tools.git.commitReview != nil || m.tools.git.commitAttempt != nil && m.tools.git.commitAttempt.open || m.tools.git.branches.creating || m.tools.git.branches.switching || m.tools.git.stashConfirm || m.tools.git.stashDiscard != nil ||
		m.ai.reviewOpen || m.ai.referencePreview != nil || m.ai.conversationEdit.open || m.ai.settings.discardPending ||
		(m.desktop != nil && m.desktop.exiting)
}

func (m *editorApp) dropFiles(event gfx.FileDropEvent) gfx.EventResult {
	if m.interactionBlocked() {
		return gfx.EventResult{}
	}
	if result := m.aiAttachmentDrop(event); result.Handled {
		return result
	}
	if m.todoXAttachmentDrop(event) {
		return gfx.EventResult{Handled: true}
	}
	if event.Phase == gfx.FileDropOver {
		return gfx.EventResult{Handled: true}
	}
	if event.Phase != gfx.FileDropDrop || len(event.Paths) == 0 {
		return gfx.EventResult{}
	}

	// Wake the window itself. A Windows modal loop can discard thread-only
	// messages, and opening a document must wait until the drop callback returns.
	m.droppedPaths = append(m.droppedPaths, event.Paths...)
	m.invalidator.Invalidate()
	return gfx.EventResult{Handled: true}
}

func (m *editorApp) handleWindowWake() {
	if m.desktop != nil && m.desktop.application != nil {
		m.desktop.finishTodoXWork()
	}
	m.openDroppedFiles()
}

func (m *editorApp) openDroppedFiles() {
	paths := m.droppedPaths
	m.droppedPaths = nil
	if len(paths) == 0 || m.interactionBlocked() {
		return
	}
	if m.appSettings.open && m.appSettings.section == settingsPlugins {
		if len(paths) == 1 && strings.EqualFold(filepath.Ext(paths[0]), ".editorx-plugin") {
			if m.plugins.load != nil {
				m.plugins.problem = uiText("正在检查另一个插件包，请稍候")
			} else {
				m.loadLocalPlugin(paths[0], false)
			}
			return
		}
	}
	if m.appSettings.open {
		m.closeSettings()
	}
	m.openLaunchPaths(paths)
}

func (m *editorApp) openLaunchPaths(paths []string) {
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			m.addProjects(path)
		} else {
			m.load(path)
		}
	}
}

// 保留多窗口恢复所需的轻量快照，窗口关闭后释放撤销栈、图片像素和布局缓存。
func (m *editorApp) releaseWindowState() {
	if m.windowClosed {
		return
	}
	m.closePluginBoard()
	m.closeCtool()
	_ = m.lockProtectedDocuments()
	m.releasePasswordClipboard()
	if m.passwordVault != nil {
		m.closePasswordVault()
	}
	if m.ide == nil {
		state := m.snapshotSession()
		m.closedSession = &state
	} else {
		if m.nativeWindow != nil {
			defer releaseUnusedEditorMemory()
		}
		m.ide.cancelBuilds()
		if m.ide.contentSearch != nil {
			m.ide.contentSearch.cache.close()
		}
		m.ide.java.stop()
		m.ide.python.stopLanguage()
		m.ide.frontend.stop()
		m.ide.browser.stop()
		m.ide.python.debug.stop()
		m.ide, m.store = nil, nil
		m.workspaceToolbar = workspaceToolbarState{}
		if m.desktop != nil && m.desktop.ide == m {
			m.desktop.ide = nil
			for _, window := range m.desktop.store.windows {
				if window != m && window.ide != nil && !window.windowClosed {
					m.desktop.ide = window
					break
				}
			}
		}
	}
	if m.desktop != nil && m.desktop.todoDesktop.ballTools.panel == m {
		m.desktop.todoDesktop.ballTools.panel = nil
	}
	m.windowClosed = true
	m.stopPreviewReclaim()
	m.backgroundPreviews = nil
	m.workbenchBackground = workbenchBackground{}
	m.documentComponentDownload, m.documentResources = nil, nil
	m.documentResourceUsed = nil
	m.markdownImageNotice = nil
	m.debug = editorDebugLog{}
	m.closeFileWatches()
	m.closeProjectWatches()
	m.tools.git.watch.close()
	m.tools.git = gitPanelState{}
	m.tools.repositories = projectGitRepositories{}
	m.tools.gitStatuses, m.tools.gitOverview = nil, gitRepositoryOverview{}
	m.projectRemoval = nil
	m.stopMacroRecording()
	if m.workflow != nil && m.workflow.cancel != nil {
		m.workflow.cancel()
	}
	m.workflow, m.comparePicker, m.lastMacro = nil, nil, nil
	m.closedTabs, m.palette = nil, nil
	m.editorSplit, m.navigation = nil, editorNavigation{}
	m.directorySearch, m.textOpens = nil, nil
	m.closeHistoryComparison()
	m.closeGitLog()
	m.droppedPaths = nil
	for len(m.tools.terminals) > 0 {
		m.closeLocalShell(m.tools.terminals[len(m.tools.terminals)-1])
	}
	for _, tab := range m.tabs {
		tab.html.close()
		tab.office.close()
		tab.preview.close()
		tab.largeText.close()
	}
	m.tabs, m.active, m.workspace = nil, nil, nil
	m.results = searchResults{}
	m.searchBatch = nil
	m.ai = aiAssistant{}
	m.translation, m.templateDialog, m.templatePanel = nil, nil, nil
	m.closeTodoXPanel()
	m.localTodoWorkbench.close()
	m.projectFolder = nil
	if m.desktop == nil {
		m.update.close()
	}
	m.update = editorUpdateState{}
	m.linkedFile = linkedFileState{}
	m.imageOCR, m.imageAI = nil, nil
	m.tabDrag = ui.DragState{}
	m.tabGhost, m.groupGhost = nil, nil
	m.rename = tabRenameState{}
	m.gotoLine = gotoLineState{}
	m.clearSaveConfirmation()
	m.newWindow, m.browser = nil, nil
	m.webHost = app.WebHost{}
	m.webReady = false
	m.nativeWindow, m.application = nil, nil
}
