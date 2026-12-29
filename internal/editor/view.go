package editor

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

const workspaceInset = 8
const toolRailWidth = 44

func skipButtonTabStop(button ui.Box, id gfx.ID) {
	button.DrawOver(func(d *ui.DrawContext) {
		hits := d.Canvas.Hits()
		for i := len(hits) - 1; i >= 0; i-- {
			if hits[i].ID == id && hits[i].Role == gfx.RoleButton && !hits[i].IsLabel {
				hits[i].SkipTab = true
				return
			}
		}
	})
}

func (m *editorApp) workspaceReadingPanel(c ui.C) ui.Box {
	panel := ui.Column(c).FillHeight().MinWidth(0).Radius(m.theme.Metrics.RadiusSurface).
		Background(m.wallpaperSurface(m.theme.Background)).Clip()
	switch m.workbenchStyle {
	case gridWorkbench:
		panel.Border(1, m.theme.Border)
	case classicWorkbench:
		panel.Border(1, m.theme.Border).DrawOver(func(d *ui.DrawContext) {
			r := d.Rect
			edge := m.theme.Card.Mix(m.theme.Foreground, .18)
			d.Canvas.Fill(gfx.Rect{X: r.X + 1, Y: r.Y + r.Height - 2, Width: max(0, r.Width-2), Height: 1}, d.Fade(edge))
			d.Canvas.Fill(gfx.Rect{X: r.X + r.Width - 2, Y: r.Y + 1, Width: 1, Height: max(0, r.Height-2)}, d.Fade(edge))
		})
	case floatingWorkbench:
		panel.Border(1, m.theme.Border)
	}
	return panel
}

func (m *editorApp) workspacePanel(c ui.C) ui.Box {
	return m.workspaceGlassPanel(c, m.macGlassStrength())
}

func (m *editorApp) workspaceGlassPanel(c ui.C, macGlass float32) ui.Box {
	panel := m.workspaceReadingPanel(c)
	if !m.nativeGlassActive() {
		return panel
	}
	tint := m.theme.Card.Mix(m.theme.Background, .25)
	highlight := tint.Mix(gfx.RGB(255, 255, 255), .12)
	top, middle, bottom := float32(.51), float32(.50), float32(.40)
	if macGlass > 0 {
		tint = m.theme.Background
		highlight = tint.Mix(m.theme.Foreground, .08)
		top, middle, bottom = 1-.80*macGlass, 1-.83*macGlass, 1-.88*macGlass
		tintScale := m.macGlassTintScale(macGlass)
		top, middle, bottom = top*tintScale, middle*tintScale, bottom*tintScale
	}
	return panel.Background(gfx.Color{}).GradientStops(ui.ToBottom,
		gfx.Stop(0, m.wallpaperSurface(highlight.WithAlpha(top))),
		gfx.Stop(.18, m.wallpaperSurface(tint.WithAlpha(middle))),
		gfx.Stop(1, m.wallpaperSurface(tint.WithAlpha(bottom))),
	).Draw(func(d *ui.DrawContext) {
		d.Canvas.RoundedOutline(d.Rect, m.theme.Metrics.RadiusSurface, .5, d.Fade(m.theme.Foreground.WithAlpha(.07)))
	})
}

func (m *editorApp) page(c ui.C) {
	defer m.useWindowLanguage()()
	m.compactMarkdown = c.Bounds().Width < 1160
	m.compactGit = m.tools.gitOpen && c.Bounds().Width < 1040
	if !m.compactGit {
		m.showProjectWithGit = false
	}
	m.updateWorkbenchBackground(c.Part("workbench-background"))
	m.updateProtectedFiles(c.Part("protected-files"))
	m.observeNavigation()
	m.updateProjectWatches(c.Part("project-watches"))
	m.updateProjectDirectories(c.Part("project-directories"))
	m.updateProjectExpansion(c.Part("project-expansion"))
	m.updateIDE(c.Part("ide"))
	if m.ide != nil {
		m.updateIDEHTTPRequests(c)
	}
	if m.ide != nil || m.tools.gitOpen {
		m.updateProjectRepositories(c.Part("project-repositories"))
	}
	if m.ide != nil {
		m.updateGitWorkspace(c.Part("git-workspace"))
	}
	m.updateTextIO(c.Part("document-io"))
	m.updateMarkdownWikiOpen(c.Part("markdown-wiki-open"))
	m.updateDocumentComponent(c.Part("document-component-download"))
	if len(m.documentResources) != 0 {
		before := len(m.documentResources)
		next := m.reclaimDocumentResources(time.Now())
		if before > len(m.documentResources) && m.nativeWindow != nil {
			releaseUnusedEditorMemory()
		}
		if canvas := c.Canvas(); canvas != nil && !next.IsZero() {
			canvas.RequestFrameIn(max(time.Millisecond, time.Until(next)))
		}
	}
	m.updateMarkdownExport(c.Part("markdown-export"))
	m.updateMarkdownRichCopy(c.Part("markdown-copy"))
	m.updateFileWatches(c.Part("file-watch"))
	m.updateTextAutoSave(c)
	m.enforceOpenTabLimit()
	m.checkMacroRecording()
	m.updateProgress()
	m.browserUpdate(c)
	m.aiUpdate(c)
	m.updateSelectionTranslation(c.Part("selection-translation"))
	m.updateTranslationDictionary(c.Part("dictionary-download"))
	m.updateOfflineTranslation(c.Part("offline-translation"))
	if m.ide != nil || m.tools.gitOpen || m.tools.git.request != nil || m.tools.git.snapshot.root != "" {
		m.updateProjectGit(c)
	}
	m.updateGitRepositoryOverview(c.Part("git-repository-overview"))
	m.updateLocalShell()
	m.updateLinkedFile(c.Part("link-download"))
	m.updateImageOCR(c.Part("image-ocr-job"))
	m.updateImageAI(c.Part("image-ai-job"))
	var afterLargeSaves []func()
	for _, tab := range m.tabs {
		if tab.protection != nil {
			continue
		}
		if tab.projectPreview && (tab.modified() || tab.pinned || tab.group != nil || tab.hasResultDraft()) {
			tab.projectPreview = false
		}
		if tab == m.active && tab.format() == "JSON" {
			tab.updateResult()
		}
		tab.updateJSONPreview(c.Part("json-preview").KeyInt(tab.id))
		jobs := c.Part("large-file").KeyInt(tab.id)
		if after := m.updateLargeTextEdit(jobs, tab); after != nil {
			afterLargeSaves = append(afterLargeSaves, after)
		}
		m.updateLargeFindAll(jobs.Part("find-all"), tab)
		m.updateDocumentTranslation(c.Part("document-translation-job").KeyInt(tab.id), tab)
	}
	for _, after := range afterLargeSaves {
		if m.post != nil {
			m.post(after)
		} else {
			after()
		}
	}
	m.updateSearchBatch(c.Part("search-batch"))
	m.updateHistoryWindow(c.Part("history-window"))
	m.updatePluginCenter(c.Part("plugin-jobs"))
	blocked := m.interactionBlocked()
	if blocked || m.appSettings.open || m.active == nil || m.active.format() != "Markdown" ||
		m.editorSplit != nil || !m.markdownOutlineFloating(m.active) {
		m.outlinePopup = false
	}
	if !blocked && !m.shortcutCaptureFocused(c) && m.shortcutPressed(c, shortcutOpenSettings) {
		c.After(m.toggleApplicationSettings)
	}
	content := func() {
		if m.appSettings.open {
			m.settingsPage(c.Part("settings"))
		} else if m.ctool != nil {
			m.ctoolView(c.Part("ctool"), blocked)
		} else if m.pluginBoard != nil {
			m.pluginBoardView(c.Part("plugin-board"), blocked)
		} else {
			m.editorPage(c.Part("editor"), blocked)
		}
	}
	preferences := m.sidebarPrefs.normalized()
	if m.ide != nil {
		workspace := ui.Column(c.Part("workspace")).Fill().Background(m.workbenchShell())
		m.drawWorkbenchBackground(workspace)
		workspace.Children(func() {
			if !m.appSettings.open {
				m.workspaceTopBar(c.Part("workspace-toolbar"), blocked)
			}
			m.toolRail(c.Part("top-rail"), "top", blocked)
			ui.Row(c.Part("work-area")).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
				m.toolRail(c.Part("left-rail"), "left", blocked)
				content()
				m.toolRail(c.Part("right-rail"), "right", blocked)
			})
			m.toolRail(c.Part("bottom-rail"), "bottom", blocked)
			if !m.appSettings.open {
				m.javaIndexProgressBar(c.Part("index-progress"))
				if m.active != nil {
					m.workbenchRule(c.Part("status-rule"))
					m.statusBar(c.Part("ide-status"), m.active, blocked)
				}
			}
		})
	} else {
		layout := ui.Row
		if preferences.horizontal() {
			layout = ui.Column
		}
		workspace := layout(c.Part("workspace")).Fill().Background(m.workbenchShell())
		m.drawWorkbenchBackground(workspace)
		workspace.Children(func() {
			first := preferences.Position == "left" || preferences.Position == "top"
			if first {
				m.toolRail(c.Part("tool-rail"), preferences.Position, blocked)
			}
			content()
			if !first {
				m.toolRail(c.Part("tool-rail"), preferences.Position, blocked)
			}
		})
	}
	if preferences.Hidden {
		m.hoverToolRails(c.Part("hover-tool-rails"), blocked)
	} else {
		m.toolRailHover = [4]bool{}
	}
	if !m.appSettings.open {
		if m.ide == nil && m.active != nil && !blocked {
			m.searchDialog(c, m.active)
		}
		m.historyDialog(c)
		m.renameDialog(c)
		m.gotoLineDialog(c.Part("goto-line"))
		m.aiConversationDialog(c)
		m.aiReviewDialog(c.Part("ai-review"))
		m.aiReferenceDialog(c.Part("ai-reference"))
	}
	m.aiDiscardDraftDialog(c.Part("ai-discard-draft"))
	m.mcpApprovalDialog(c.Part("mcp-approval"))
	m.updateDialog(c.Part("update-dialog"))
	m.linkedFileDialog(c.Part("link-dialog"))
	m.imageOCRView(c.Part("image-ocr-dialog"))
	m.imageAIView(c.Part("image-ai-dialog"))
	m.showTemplateDialog(c.Part("template-dialog"))
	m.showProjectFolderDialog(c.Part("project-folder-dialog"))
	m.showCloneProjectDialog(c.Part("project-clone-dialog"))
	m.showGitReferenceDialog(c.Part("git-reference-dialog"))
	m.showGitBranchAction(c.Part("git-branch-action"))
	m.gitPushPickerView(c.Part("git-push-picker"))
	m.gitBatchPushDialog(c.Part("git-push-batch"))
	m.gitRepoActionView(c.Part("git-repo-action"))
	m.gitPartialView(c.Part("git-partial"))
	m.gitChecksView(c.Part("git-checks"))
	m.gitHostingView(c.Part("git-hosting"))
	if m.ide != nil {
		m.javaAssistanceDialog(c.Part("java-assistance"))
		m.javaRefactorWindow(c.Part("java-refactor"))
		m.ideJavaSettingsDialog(c.Part("java-settings"))
		m.ideMavenSettingsDialog(c.Part("maven-settings"))
		m.idePythonConfigDialog(c.Part("python-settings"))
		m.ideRuntimeEnvironmentDialog(c.Part("runtime-environment"))
		m.springRunConfigDialog(c.Part("spring-run"))
		m.springGroupConfigDialog(c.Part("spring-group"))
		m.mavenGoalDialog(c.Part("maven-goal"))
		m.testFailureDialog(c.Part("test-failure"))
		m.mavenBatchWindow(c.Part("maven-batch"))
		m.ideOpenProjectDialog(c.Part("ide-open-project"))
		m.ideRecentProjectsDialog(c.Part("ide-recent-projects"))
	}
	m.showProjectRenameDialog(c.Part("project-rename-dialog"))
	if cycle := m.caseCycle; cycle != nil && cycle.editor.TrackEdits() != cycle.revision {
		m.caseCycle = nil
	}
	m.showDocumentTool(c.Part("document-tool-dialog"))
	m.showProjectDeleteDialog(c.Part("project-delete-dialog"))
	m.projectRemovalDialog(c.Part("project-removal-dialog"))
	m.gitBranchDialog(c.Part("git-branch-dialog"))
	m.gitStashDialog(c.Part("git-stash-dialog"))
	m.gitStashDiscardDialog(c.Part("git-stash-discard"))
	m.gitOperationsDialog(c.Part("git-operations-history"))
	m.gitReplayDialog(c.Part("git-replay-dialog"))
	m.showGitPatches(c.Part("git-patches"))
	m.gitTaskDialog(c.Part("git-task-dialog"))
	m.gitBatchDialog(c.Part("git-batch-dialog"))
	m.gitCommitCheckDialog(c.Part("git-commit-check"))
	m.showGitCommitReview(c.Part("git-commit-review"))
	m.gitPullBlockDialog(c.Part("git-pull-block"))
	m.gitReviewDialog(c.Part("git-review-dialog"))
	m.gitConflictsDialog(c.Part("git-conflicts-dialog"))
	m.showGitRestoreDialog(c.Part("git-restore-dialog"))
	m.showGitRevisionRestore(c.Part("git-revision-restore"))
	m.showGitTags(c.Part("git-tags-dialog"))
	m.showGitRemotes(c.Part("git-remotes-dialog"))
	m.showGitInteractiveRebase(c.Part("git-interactive-dialog"))
	m.passwordVaultModal(c.Part("password-vault-dialog"))
	m.protectedFileModal(c.Part("protected-file-dialog"))
	m.todoXLaunchDialog(c.Part("todox-launch-dialog"))
	m.todoXEnableDialog(c.Part("todox-enable-dialog"))
	m.downloadFallbackDialog(c.Part("download-fallback"))
	m.fileFormatDialog(c.Part("file-format-dialog"))
	m.exitConfirmationDialog(c.Part("exit-confirmation"))
	m.navigationPaletteDialog(c.Part("navigation-palette"))
	m.namedWorkspaceView(c.Part("workspace-snapshots"))
	m.directorySearchDialog(c.Part("directory-search"))
	m.projectContentSearchDialog(c.Part("project-content-search"))
	m.textCompareDialog(c.Part("compare-picker"))
	m.workflowDialogView(c.Part("workflow"))
	m.pluginResultDialog(c.Part("plugin-result"))
	m.dialogs(c)
	m.saveConflictDialog(c.Part("save-conflict"))
	m.markdownCellDialog(c.Part("markdown-cell"))
	m.markdownTableQuantityDialog(c.Part("markdown-table-quantity"))
	m.markdownLinkDialog(c.Part("markdown-link"))
	m.markdownImageAuditDialog(c.Part("markdown-images-audit"))
	m.markdownSaveAsView(c.Part("markdown-save-images"))
	m.markdownPDFDialog(c.Part("markdown-pdf"))
	m.documentComponentDialog(c.Part("document-component"))
	if dialog := m.workspaceToolbar.git.confirm; m.gitActivity.picker != nil || dialog != nil && dialog.push != nil {
		return
	}
	m.gitCommitReceipt(c.Part("git-receipt"))
	m.gitToasts.Position = ui.ToastBottomRight
	if m.workspaceToolbar.git.confirm != nil || m.tools.git.commitReview != nil || m.gitBatch != nil && m.gitBatch.open || m.gitActivity.pushBatch != nil || m.gitActivity.action != nil || m.gitActivity.partial != nil || m.gitActivity.receipt != nil {
		m.gitToasts.Position = ui.ToastTopRight
	}
	ui.Toasts(c.Part("git-toasts"), &m.gitToasts)
	if id, acted := m.gitToasts.Acted(); acted {
		for i := len(m.gitOperations.items) - 1; i >= 0; i-- {
			notice := m.gitOperations.items[i]
			if notice.toast == id {
				c.After(func() { m.followGitNotice(notice) })
				break
			}
		}
	}
}

func (m *editorApp) editorPage(c ui.C, blocked bool) {
	t := m.active
	if t != nil {
		t.applyDefaultWrap(m.editorPrefs)
	}
	if !blocked && !m.shortcutCaptureFocused(c) {
		m.editorShortcuts(c)
		if m.ide != nil {
			m.ideToolShortcuts(c.Part("tool-shortcuts"))
			if m.frontendTab(t) && ui.Shortcut(c.Part("prettier"), ui.Alt|ui.Shift, "f") {
				c.After(m.requestFrontendFormat)
			}
			if m.ide.dock.expanded && ui.Shortcut(c.Part("hide-tool-window"), ui.Shift, "escape") {
				c.After(m.hideIDETools)
			}
		}
		previewVisible := m.inlineGitReview() != nil && m.maximizedPanel == panelNone
		if !previewVisible && ui.Shortcut(c, 0, "escape") {
			if t != nil && t.search.open {
				c.After(t.closeDocumentSearch)
			}
			if m.vaultActive() {
				c.After(func() {
					if v := m.passwordVault; v != nil {
						v.revealed = false
						v.password.Secure, v.confirmation.Secure = true, true
					}
				})
			}
		}
	}

	page := ui.Column(c).Grow(1).MinWidth(0).FillHeight()
	if t != nil {
		page.DrawOver(func(d *ui.DrawContext) { t.syncViews(d.Canvas) })
	}
	page.Children(func() {
		ui.Column(c.Part("editor-and-tools")).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
			if m.renderMaximizedPanel(c, t, blocked) {
				return
			}
			if m.ide != nil {
				m.ideDockedEditor(c.Part("ide-dock"), t, blocked)
				return
			}
			upper := ui.Row(c).FillWidth().MinHeight(0)
			if m.tools.terminalOpen || m.tools.gitLogDockOpen {
				upper.Height(m.tools.split.Pos).Shrink(0)
			} else {
				upper.Grow(1).Basis(0)
			}
			m.declareEditorWorkArea(c, upper, t, blocked)
			if m.tools.terminalOpen || m.tools.gitLogDockOpen {
				ui.Splitter(c.Part("tools-split"), &m.tools.split).Mins(150, 175).
					SplitterThickness(7).Label(uiText("调整底部面板高度"))
				if m.tools.gitLogDockOpen {
					m.gitClassicLogDock(c.Part("git-dock"), blocked)
				} else {
					m.terminalPanel(c.Part("terminal"), blocked)
				}
			} else {
				m.directoryResultsPanel(c.Part("directory-results"), blocked)
			}
		})
		if m.ide == nil && t != nil {
			m.workbenchRule(c.Part("status-rule"))
			m.statusBar(c, t, blocked)
		}
	})
}

func (m *editorApp) declareEditorWorkArea(c ui.C, upper ui.Box, t *editorTab, blocked bool) {
	upper.PadY(workspaceInset).PadLeft(workspaceInset).Children(func() {
		project := func(box ui.Box) {
			box.PadBottom(6).Children(func() { m.sidebar(c, t, blocked) })
		}
		showProjects := m.projectPanelVisible()
		if m.todoPanel != nil && m.todoPanel.preferences != nil && c.Bounds().Width < 840 {
			showProjects = false
		}
		if showProjects && m.projectPanelEdge() == "right" {
			split := &m.ide.projectRightSplit
			if split.Ratio == 0 {
				split.Ratio = .73
			}
			ui.Column(c.Part("right-project-editor")).Width(split.Pos).Shrink(0).FillHeight().MinWidth(0).Children(func() {
				m.editorWorkbench(c, t, blocked)
			})
			ui.Splitter(c.Part("right-project-split"), split).Mins(250, 190).
				SplitterThickness(workspaceInset).Label(uiText("调整项目栏宽度"))
			project(m.workspacePanel(c.Part("sidebar")).Grow(1).MarginRight(workspaceInset))
			return
		}
		if showProjects {
			project(m.workspacePanel(c.Part("sidebar")).Width(m.filesSplit.Pos).Shrink(0))
			ui.Splitter(c, &m.filesSplit).Mins(210, 580).
				SplitterThickness(workspaceInset).Label(uiText("调整项目栏宽度"))
		}
		m.editorWorkbench(c, t, blocked)
	})
}

func (m *editorApp) editorWorkbench(c ui.C, t *editorTab, blocked bool) {
	split := m.activeAssetSplit()
	if m.ai.open {
		split = &m.aiEditorSplit
	}
	position := m.sidebarPrefs.Position
	if m.todoPanel != nil && split == &m.todoPanel.settingsSplit {
		position = "right"
	}
	if m.ide != nil {
		if split == &m.tools.gitSplit {
			position = "left"
		} else if m.todoPanel != nil && split == &m.todoPanel.split {
			position = "right"
		}
	}
	if split != nil && (position == "top" || position == "bottom") {
		dock := &m.toolDockSplit
		top := position == "top"
		ui.Column(c.Part("editing-area")).Grow(1).MinWidth(0).FillHeight().Clip().Children(func() {
			panel := func(fixed bool) {
				box := ui.Column(c.Part("tool-panel")).FillWidth().MinHeight(0).Clip()
				if fixed {
					box.Height(dock.Pos).Shrink(0)
				} else {
					box.Grow(1)
				}
				box.Children(func() { m.sideToolPanel(c, blocked) })
			}
			divider := func(first, second float32) {
				ui.Splitter(c.Part("tool-split"), dock).Mins(first, second).SplitterThickness(workspaceInset).
					Label(uiText("调整工具面板高度"))
			}
			if top {
				panel(true)
				divider(180, 130)
			}
			workbench := ui.Row(c.Part("workbench")).FillWidth().MinHeight(0).PadRight(workspaceInset).Clip()
			if top {
				workbench.Grow(1).Basis(0)
			} else {
				workbench.Height(dock.Pos).Shrink(0)
			}
			m.workbenchDocuments(c, workbench, t, blocked)
			if !top {
				divider(130, 180)
				panel(false)
			}
		})
		return
	}
	ui.Row(c.Part("editing-area")).Grow(1).MinWidth(0).FillHeight().Clip().Children(func() {
		left := position == "left"
		if split != nil && left {
			ui.Column(c.Part("tool-panel")).Width(split.Pos).Shrink(0).FillHeight().MinWidth(0).Children(func() { m.sideToolPanel(c, blocked) })
			m.toolPanelDivider(c.Part("tool-split"), split, true)
		}
		workbench := ui.Row(c.Part("workbench")).MinWidth(0).FillHeight().PadRight(workspaceInset).Clip()
		if split != nil && !left {
			workbench.Width(split.Pos).Shrink(0).PadRight(0)
		} else {
			workbench.Grow(1)
		}
		m.workbenchDocuments(c, workbench, t, blocked)
		if split != nil && !left {
			m.toolPanelDivider(c.Part("tool-split"), split, false)
			ui.Column(c.Part("tool-panel")).Grow(1).MinWidth(0).FillHeight().Children(func() { m.sideToolPanel(c, blocked) })
		}
	})
}

func (m *editorApp) workbenchDocuments(c ui.C, workbench ui.Box, t *editorTab, blocked bool) {
	workbench.Children(func() {
		// Use the regular workbench surface behind the document tabs and controls.
		m.workspaceGlassPanel(c.Part("documents"), 0).Grow(1).PadX(4).PadBottom(6).Children(func() {
			if m.workbenchStyle == classicWorkbench {
				m.classicWorkbenchToolbar(c.Part("classic-toolbar"), t, blocked)
			}
			m.tabBar(c, blocked)
			m.workbenchRule(c.Part("tab-rule"))
			if s := m.inlineGitReview(); s != nil {
				m.gitInlineDiff(c.Part("git-diff"), s, blocked)
				return
			}
			if t == nil {
				ui.Stack(c.Part("opening")).FillWidth().Grow(1).MinHeight(0).Children(func() {
					m.openingPage(c, blocked)
				})
				return
			}
			if m.ide != nil {
				m.ideDocumentPath(c.Part("document-path"), t, blocked)
			}
			m.fileChangeBar(c.Part("disk-change"), t, blocked)
			m.macroRecordingBar(c.Part("macro-recording"), t)
			m.documentHeader(c, t, blocked)
			m.searchView(c, t, blocked)
			if t.search.open && t.usesMarkdownPreviewSearch() {
				m.markdownPreviewSearchBar(c.Part("markdown-find-bar"), t, blocked)
			} else if m.ide != nil {
				m.ideSearchBar(c.Part("find-bar"), t, blocked)
			}
			m.documentPanes(c.Part("document-panes"), t, blocked)
		})
	})
}

func (m *editorApp) sideToolPanel(c ui.C, blocked bool) {
	switch m.activeSidePanel() {
	case panelVault:
		m.passwordVaultPage(c.Part("vault"), blocked)
	case panelGit:
		m.gitSidebar(c.Part("git"), blocked)
	case panelAI:
		m.aiPanel(c.Part("assistant"), blocked)
	case panelTranslation:
		m.translationPanel(c.Part("translation"), blocked)
	case panelTemplates:
		m.templatesPanel(c.Part("templates"), blocked)
	case panelTodoX:
		m.todoXPanelView(c.Part("todox"), blocked)
	}
}

func (m *editorApp) toolPanelDivider(c ui.C, split *ui.SplitterState, left bool) {
	divider := ui.Splitter(c, split).SplitterThickness(workspaceInset).Label(uiText("调整侧栏宽度"))
	panelMin := float32(300)
	if m.ai.open {
		panelMin = 290
		if c.Bounds().Width >= 1040 {
			panelMin = 350
		}
	}
	if left {
		divider.Mins(panelMin, 230)
	} else {
		divider.Mins(230, panelMin)
	}
	if m.ai.open {
		divider.SplitterThickness(12).Label(uiText("调整编辑区与 AI 助手宽度"))
	}
}

func (m *editorApp) documentPanes(c ui.C, t *editorTab, blocked bool) {
	area := ui.Row(c).FillWidth().Grow(1).MinHeight(0)
	if t.recoveryNotice {
		area.Children(func() { m.recoveryNoticeView(c, t, blocked) })
		return
	}
	// The JSON workbench paints its own reading surfaces on either side of the splitter.
	if m.nativeGlassActive() && (t.format() != "JSON" || m.editorSplit != nil ||
		t.protection != nil || t.largeText != nil || t.showingDocumentTranslation()) {
		area.Background(m.wallpaperSurface(m.theme.Background)).Radius(m.theme.Metrics.RadiusControl).Clip()
	}
	if m.tools.git.conflict == t && m.tools.git.mergeEditor != nil {
		area.Children(func() { m.gitMergeEditorView(c.Part("git-merge-editor"), t, blocked) })
		return
	}
	if t.protection != nil {
		area.Children(func() { m.protectedFileView(c.Part("protected"), t, blocked) })
		return
	}
	if t.format() == "Markdown" {
		t.markdown.Style.Live = true
		t.updateMarkdownPresentation(c.Canvas())
	}
	area.Children(func() {
		showOutline := !m.ai.open && m.activeAssetSplit() == nil
		javaStructure := showOutline && m.ide != nil && m.ide.java.structureOpen && m.javaTab(t) && m.editorSplit == nil
		if t.format() == "Markdown" && !m.markdownOutlineFloating(t) && (m.backlinksPinned || m.markdownOutlineVisible(t)) {
			ui.Column(c.Part("outline")).Width(m.outlineSplit.Pos).Shrink(0).FillHeight().Clip().
				Children(func() {
					if m.backlinksPinned {
						m.markdownBacklinksSidebar(c, t, blocked)
					} else {
						m.outlinePanel(c, t)
					}
				})
			ui.Splitter(c, &m.outlineSplit).Mins(160, 420).SplitterThickness(workspaceInset).
				Label(uiText("调整大纲宽度"))
		}
		document := ui.Column(c.Part("document-content")).MinWidth(0).FillHeight()
		if javaStructure {
			document.Width(m.ide.structureSplit.Pos).Shrink(0)
		} else {
			document.Grow(1)
		}
		document.Children(func() {
			showInlineResults := m.ide == nil && m.results.open
			splitResults := showInlineResults && !m.results.panelCollapsed
			body := ui.Column(c.Part("editor-body")).FillWidth().MinHeight(0)
			if splitResults {
				body.Height(m.results.split.Pos)
			} else {
				body.Grow(1)
			}
			body.Children(func() { m.splitDocumentView(c, t, blocked) })
			if splitResults {
				ui.Splitter(c, &m.results.split).Mins(120, 100).SplitterThickness(6)
			}
			if showInlineResults {
				m.searchResultsView(c)
			}
		})
		if javaStructure {
			ui.Splitter(c.Part("structure-split"), &m.ide.structureSplit).Mins(220, 155).
				SplitterThickness(workspaceInset).Label(uiText("调整大纲宽度"))
			ui.Column(c.Part("java-outline")).Grow(1).MinWidth(0).FillHeight().Clip().
				Children(func() { m.javaStructurePanel(c, t, blocked) })
		}
	})
}

func (m *editorApp) toolRail(c ui.C, edge string, blocked bool) {
	preferences := m.sidebarPrefs
	if preferences.Hidden {
		return
	}
	m.paintToolRail(c, edge, blocked, false)
}

func (m *editorApp) toolRailAvailable(edge string) bool {
	p := m.sidebarPrefs.normalized()
	if m.ide == nil && p.Position != edge {
		return false
	}
	textTools := m.ide == nil && (!p.HideSave || !p.HideSearch || !p.HideWrap || !p.HideTerminal)
	utilities := p.Position == edge && (!p.HideAI || !p.HideTheme || !p.HideSettings ||
		p.PasswordVault || p.Templates || p.ShowTodoX || m.translationEnabled || m.editorUpdates().available())
	return textTools || utilities || m.ide != nil && m.ideToolEdgeAvailable(edge)
}

func (m *editorApp) hoverToolRails(c ui.C, blocked bool) {
	if blocked {
		m.toolRailHover = [4]bool{}
		return
	}
	for i, edge := range []string{"left", "right", "top", "bottom"} {
		if !m.toolRailAvailable(edge) {
			m.toolRailHover[i] = false
			continue
		}
		bounds := c.Bounds()
		if m.ide != nil && !m.appSettings.open && (edge == "left" || edge == "right") {
			bounds.Y += workspaceToolbarHeight
			bounds.Height = max(0, bounds.Height-workspaceToolbarHeight)
			if m.active != nil {
				bounds.Height = max(0, bounds.Height-29)
			}
		}
		thickness := float32(4)
		if m.toolRailHover[i] {
			thickness = toolRailWidth
		}
		switch edge {
		case "left":
			bounds.Width = thickness
		case "right":
			bounds.X += bounds.Width - thickness
			bounds.Width = thickness
		case "top":
			bounds.Height = thickness
		case "bottom":
			bounds.Y += bounds.Height - thickness
			bounds.Height = thickness
		}
		id := ui.ID(c.Key("hover-" + edge))
		ui.Overlay(c.Key(edge), ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: bounds}).
			Hit(id, "").DrawOver(func(d *ui.DrawContext) {
			hovered := d.Canvas.Hovered()
			inside := hovered == id
			if !inside && !hovered.IsZero() && m.toolRailHover[i] {
				for _, hit := range d.Canvas.Hits() {
					if hit.ID == hovered && hit.Layer == uint16(ui.LayerPaneChrome) &&
						hit.Bounds.X >= bounds.X && hit.Bounds.Y >= bounds.Y &&
						hit.Bounds.X+hit.Bounds.Width <= bounds.X+bounds.Width &&
						hit.Bounds.Y+hit.Bounds.Height <= bounds.Y+bounds.Height {
						inside = true
						break
					}
				}
			}
			if inside != m.toolRailHover[i] {
				m.toolRailHover[i] = inside
				m.invalidator.Invalidate()
			}
		}).Children(func() {
			if m.toolRailHover[i] {
				m.paintToolRail(c.Part("rail"), edge, false, true)
			}
		})
	}
}

func (m *editorApp) paintToolRail(c ui.C, edge string, blocked, floating bool) {
	if !m.toolRailAvailable(edge) {
		return
	}
	preferences := m.sidebarPrefs.normalized()
	common := m.ide == nil || preferences.Position == edge
	layout := ui.Column
	horizontal := edge == "top" || edge == "bottom"
	if horizontal {
		layout = ui.Row
	}
	rail := layout(c).Shrink(0).PadX(6).Gap(5).Radius(13)
	if m.workbenchStyle != "" {
		rail.Radius(m.theme.Metrics.RadiusSurface)
	}
	if horizontal {
		rail.FillWidth().Height(41).Items(ui.Center)
	} else {
		rail.Width(toolRailWidth).FillHeight().PadY(workspaceInset + 4)
	}
	if floating {
		rail.Fill()
	} else if m.ide != nil {
		if horizontal {
			rail.MarginX(6)
		} else {
			rail.MarginY(5)
		}
	}
	background := m.theme.Background
	if m.nativeGlassActive() {
		background = m.theme.Background.WithAlpha(.54)
		if macGlass := m.macGlassStrength(); macGlass > 0 {
			background = m.theme.Background.WithAlpha((1 - .94*macGlass) * m.macGlassTintScale(macGlass))
		}
	}
	if floating && !preferences.Transparent {
		background = m.theme.Popover
	}
	if preferences.Transparent {
		percent := preferences.transparencyPercent()
		if m.appSettings.open && m.appSettings.sidebarTransparency.Dragging() {
			percent = m.appSettings.draft.Sidebar.transparencyPercent()
		}
		background.Alpha *= 1 - float32(percent)/100
	}
	if background.Alpha > 0 {
		rail.Background(m.wallpaperSurface(background))
	}
	rail.Children(func() {
		t := m.active
		vaultActive := m.vaultActive()
		if m.ide != nil {
			m.ideSidebarTools(c.Part("ide-tools"), edge, false, blocked)
			if edge != "left" {
				m.ideToolWindowButtons(c.Part("tool-windows"), edge, blocked)
			}
		}
		if !common {
			if edge == "left" && m.ide != nil {
				ui.Slot(c).Grow(1)
				m.ideSidebarTools(c.Part("ide-lower"), edge, true, blocked)
				m.ideToolWindowButtons(c.Part("tool-windows"), edge, blocked)
			}
			return
		}
		if m.ide == nil && !preferences.HideSave {
			save := ui.Button(c, m.menuText("保存文件")).Icon(saveIcon).IconOnly().Ghost().Width(32).Height(34).Radius(11).Disabled(!t.canSaveDocument() || blocked).Tooltip(m.shortcutHint(uiText("保存文件"), shortcutSave))
			if t != nil && t.modified() && !m.quietTextAutoSave(t) {
				save.Secondary().ButtonRecipe(m.pinButtonRecipe)
			}
			if save.Clicked() {
				c.After(func() {
					if m.leavePasswordVault() {
						m.focusActiveSource()
					}
					m.saveTab(t, false)
				})
			}
		}
		if m.ide == nil && !preferences.HideSearch {
			searchHint := m.shortcutHint(uiText("查找"), shortcutFind)
			if t != nil && t.office != nil {
				searchHint = m.menuText("Office 文档请使用文档内的查找功能")
			}
			if ui.Button(c, m.menuText("查找内容")).Icon(searchIcon).IconOnly().Ghost().Width(32).Height(34).Radius(11).Disabled(t == nil || !t.canFind() || blocked).Tooltip(searchHint).Clicked() {
				c.After(func() {
					m.closeSettings()
					m.leavePasswordVault()
					m.maximizedPanel = panelNone
					t.openSearch()
				})
			}
		}
		if m.ide == nil && !preferences.HideWrap {
			wrap := ui.Button(c, m.menuText("自动折行")).Icon(wrapIcon).IconOnly().Ghost().Width(32).Height(34).Disabled(t == nil || t.readOnlyPreview() || t.office != nil || blocked).Tooltip(m.shortcutHint(uiText("自动折行"), shortcutWrap))
			if t != nil && !t.readOnlyPreview() && t.source.view.Snapshot.Wrap {
				wrap.Secondary()
			}
			if wrap.Clicked() {
				c.After(func() {
					if m.leavePasswordVault() {
						m.focusActiveSource()
					}
					t.toggleWrap()
				})
			}
		}
		if !preferences.HideAI {
			label := m.menuText("AI 助手")
			assistant := ui.Button(c, label).Icon(aiIcon).IconOnly().Ghost().Width(32).Height(34).Tooltip(label).Disabled(blocked)
			if !vaultActive && (m.ai.open || m.ai.hasPendingRequest()) {
				assistant.Secondary()
			}
			if assistant.Clicked() {
				c.After(func() { m.closeSettings(); m.toggleAIPanel() })
			}
		}
		if m.ide == nil && !preferences.HideGit {
			button := ui.Button(c.Part("git"), "Git").Icon(gitBranchIcon).IconOnly().Ghost().Size(32, 34).
				Tooltip(m.shortcutHint("Git", shortcutGit)).Disabled(blocked)
			if m.tools.gitOpen {
				button.Secondary()
			}
			if button.Clicked() {
				c.After(func() { m.closeSettings(); m.useTool("Git") })
			}
		}
		if m.ide == nil && !preferences.HideTerminal {
			label := m.menuText("终端")
			entry := ui.Button(c.Part("terminal"), label).Icon(shellIcon).IconOnly().Ghost().Size(32, 34).Tooltip(label).Disabled(blocked)
			if m.tools.terminalOpen {
				entry.Secondary()
			}
			if entry.Clicked() {
				c.After(func() { m.closeSettings(); m.useTool("终端") })
			}
		}
		if m.translationEnabled {
			label := m.menuText("翻译")
			button := ui.Button(c.Part("translation"), label).Icon(translationIcon).IconOnly().Ghost().Size(32, 34).
				Tooltip(label).Disabled(blocked)
			if !vaultActive && m.translation != nil {
				button.Secondary()
			}
			if button.Clicked() {
				c.After(func() { m.closeSettings(); m.toggleTranslation() })
			}
		}
		if preferences.PasswordVault {
			hint := uiText("密码本")
			if vaultActive {
				hint = uiText("关闭密码本")
			}
			button := ui.Button(c.Part("password-vault"), uiText("密码本")).Icon(passwordVaultIcon).IconOnly().Ghost().Size(32, 34).Tooltip(hint).Disabled(blocked)
			if vaultActive {
				button.Secondary()
			}
			if button.Clicked() {
				c.After(m.togglePasswordVault)
			}
		}
		if preferences.Templates {
			label := m.menuText("模板库")
			button := ui.Button(c.Part("templates"), label).Icon(templateIcon).IconOnly().Ghost().Size(32, 34).Tooltip(label).Disabled(blocked)
			if !vaultActive && m.templatePanel != nil {
				button.Secondary()
			}
			if button.Clicked() {
				c.After(func() { m.closeSettings(); m.toggleTemplates() })
			}
		}
		if preferences.ShowTodoX {
			m.todoXRailButton(c.Part("todox"), blocked)
		}
		ui.Slot(c).Grow(1)
		if edge == "left" && m.ide != nil {
			m.ideSidebarTools(c.Part("ide-lower"), edge, true, blocked)
			m.ideToolWindowButtons(c.Part("tool-windows"), edge, blocked)
		}
		m.updateButton(c.Part("update-available"), blocked)
		if !preferences.HideTheme {
			m.themeButton(c.Part("theme-toggle"), blocked)
		}
		plugins := ui.Button(c.Part("plugins"), uiText("插件中心")).Icon(pluginCenterIcon).IconOnly().Ghost().Size(32, 34).
			Disabled(blocked).Tooltip(uiText("插件中心"))
		pluginsOpen := m.appSettings.open && m.appSettings.section == settingsPlugins
		if pluginsOpen {
			plugins.Secondary()
		}
		if plugins.Clicked() {
			if pluginsOpen {
				c.After(m.backFromSettings)
			} else {
				c.After(m.openPluginCenter)
			}
		}
		if preferences.HideSettings {
			return
		}
		label := "设置"
		if m.appSettings.open {
			label = "关闭设置"
		}
		gear := ui.Button(c.Part("settings-toggle"), m.menuText(label)).Icon(settingsIcon).IconOnly().Ghost().Size(32, 34).
			Disabled(blocked).Tooltip(m.shortcutHint(label, shortcutOpenSettings))
		if m.appSettings.open {
			gear.Secondary()
		}
		if gear.Clicked() {
			c.After(m.toggleApplicationSettings)
		}
	})
}

func (m *editorApp) fileAppearance(name string) (gfx.Icon, gfx.Color) {
	if icon, ok := m.plugins.appearance.fileIcon(name); ok {
		return icon, m.theme.Foreground.WithAlpha(1)
	}
	if isImageFile(name) {
		return imageIcon, m.theme.Ring
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		return textFileIcon, m.projectFileTint(0xa13f4a, 0xe6959d)
	case ".xmind":
		return folderIcon, m.theme.Ring
	case ".xlsx", ".xlsm":
		if m.light {
			return spreadsheetIcon, gfx.RGB(28, 119, 80)
		}
		return spreadsheetIcon, gfx.RGB(116, 196, 159)
	case ".csv", ".tsv":
		return tableViewIcon, m.projectFileTint(0x287365, 0x82c9b9)
	case ".json", ".jsonl", ".ndjson":
		if m.light {
			return jsonIcon, gfx.RGB(151, 84, 22)
		}
		return jsonIcon, gfx.RGB(218, 184, 126)
	case ".md", ".markdown":
		if m.light {
			return markdownIcon, gfx.RGB(34, 91, 164)
		}
		return markdownIcon, gfx.RGB(132, 181, 233)
	case ".xml", ".svg":
		return xmlFileIcon, m.projectFileTint(0xa2631e, 0xe4ae65)
	case ".yml", ".yaml":
		return yamlFileIcon, m.projectFileTint(0x8b477b, 0xd89ac9)
	case ".properties", ".toml", ".ini", ".env":
		return settingsIcon, m.projectFileTint(0x596aa5, 0xa4aeea)
	case ".log", ".out":
		return textFileIcon, m.projectFileTint(0x8d5a21, 0xe0b67b)
	case ".sql":
		return tableViewIcon, m.projectFileTint(0x65449b, 0xc5a9eb)
	case ".http":
		return codeIcon, m.projectFileTint(0x245c95, 0x89b9ed)
	case ".txt":
		return textFileIcon, m.projectFileTint(0x586773, 0xb7c2ce)
	case ".java":
		return javaFileIcon, m.projectFileTint(0x9f402f, 0xf19b83)
	case ".go":
		return codeIcon, m.projectFileTint(0x226875, 0x82c8d8)
	case ".py", ".pyw", ".pyi":
		return codeIcon, m.projectFileTint(0x78611c, 0xdec480)
	case ".sh", ".bash", ".zsh", ".ksh", ".ps1", ".psm1", ".psd1", ".bat", ".cmd":
		return shellIcon, m.projectFileTint(0x32734c, 0x96c8a3)
	case ".rs":
		return codeIcon, m.projectFileTint(0x994d35, 0xe5a087)
	case ".kt", ".kts", ".cs":
		return codeIcon, m.projectFileTint(0x734a9d, 0xc6a8e9)
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx":
		return codeIcon, m.projectFileTint(0x315c93, 0x94b9ec)
	case ".html", ".htm":
		return codeIcon, m.projectFileTint(0x267744, 0x91c9a7)
	case ".vue":
		return codeIcon, m.projectFileTint(0x177553, 0x7cd9aa)
	case ".js", ".mjs", ".cjs", ".jsx":
		return javascriptFileIcon, m.projectFileTint(0x806014, 0xf0d265)
	case ".ts", ".mts", ".cts", ".tsx":
		return javascriptFileIcon, m.projectFileTint(0x285bad, 0x8bb6f6)
	case ".css", ".scss", ".less":
		return cssFileIcon, m.projectFileTint(0x6b4a9b, 0xbfabea)
	default:
		if m.light {
			return fileIcon, gfx.RGB(96, 105, 118)
		}
		return fileIcon, gfx.RGB(142, 155, 174)
	}
}

func (m *editorApp) tabBar(c ui.C, blocked bool) {
	if !blocked {
		blocked = m.handleGroupDoubleClick(c)
	}
	bar := ui.Row(c).FillWidth().PadX(4).PadY(2).Items(ui.Center)
	if !m.editorPrefs.WrapFileTabs {
		bar.Height(tabStripHeight + 4)
	}
	bar.Children(func() {
		if !m.projectPanelVisible() && m.ide == nil {
			m.mainMenu(c, m.active, blocked)
			if ui.Button(c, m.menuText("展开文件栏")).Icon(leftPanelIcon).IconOnly().Ghost().Width(32).Height(32).Tooltip(m.shortcutHint(uiText("展开文件栏"), shortcutFiles)).Disabled(blocked).Clicked() {
				c.After(m.toggleFiles)
			}
			for _, action := range []struct {
				label string
				icon  gfx.Icon
				run   func()
			}{
				{"打开文件", fileIcon, m.open}, {"添加项目", folderIcon, m.openFolder},
			} {
				label := m.menuText(action.label)
				if ui.Button(c, label).Icon(action.icon).IconOnly().Ghost().Width(30).Height(32).Tooltip(label).Disabled(m.confirm || m.showError).Clicked() {
					c.After(action.run)
				}
			}
		}
		m.fileTabScopePicker(c.Part("file-tab-scope"), blocked)
		scroll := ui.Scroll(c).Scrollbars().Grow(1).MinWidth(0)
		if m.editorPrefs.WrapFileTabs {
			// Leave room for the document. Additional rows scroll vertically.
			rows := max(1, int(c.Bounds().Height/(3*tabStripHeight)))
			scroll.MinHeight(tabStripHeight).MaxHeight(float32(rows) * tabStripHeight)
		} else {
			scroll.Sideways().Height(tabStripHeight)
		}
		usedWidth := m.tabStrip(c, scroll, blocked)
		showIDE := m.ide == nil && m.companionModeVisible()
		fullActionsWidth := tabActionSize + 2*tabNewMargin + tabFormatActionWidth
		if showIDE {
			fullActionsWidth += tabIDEActionWidth
		}
		compact := m.tabActionsCompact
		currentActionsWidth := fullActionsWidth
		if compact {
			currentActionsWidth = tabActionSize
		}
		bar.DrawOver(func(d *ui.DrawContext) {
			fullViewport := scroll.Rect().Width + currentActionsWidth - fullActionsWidth
			if next := usedWidth > max(0, fullViewport)+0.5; next != compact {
				m.tabActionsCompact, m.newFileMenu, m.tabReveal = next, false, true
				d.Canvas.RequestFrame()
			}
		})
		m.tabBarActions(c.Part("tab-actions"), compact, showIDE, blocked)
		if len(m.tabs) > 1 {
			label := uiText("已打开文件")
			if ui.Button(c.Part("open-tabs"), fmt.Sprint(len(m.tabs))).Icon(searchIcon).Ghost().Height(tabActionSize).
				FontSize(12).PadX(8).Radius(8).Shrink(0).Disabled(blocked).Tooltip(m.shortcutHint(label, shortcutOpenTabs)).Clicked() {
				c.After(m.openTabPalette)
			}
		}
	})
}

func (m *editorApp) tabBarActions(c ui.C, compact, showIDE, blocked bool) {
	if blocked {
		m.newFileMenu = false
	}
	if compact {
		label := uiText("更多标签操作")
		button := ui.Button(c.Part("overflow"), label).Icon(projectActionsIcon).IconOnly().Ghost().Size(tabActionSize, tabActionSize).
			Shrink(0).Tooltip(label).Disabled(blocked)
		if button.Clicked() {
			m.newFileMenu = !m.newFileMenu
		}
		ui.Menu(c, button, &m.newFileMenu, func(menu *ui.MenuItems) {
			if m.shortcutMenu(menu.Item(m.menuText("新建标签")).Icon(plusIcon), shortcutNewFile).Clicked() {
				c.After(m.newDocument)
			}
			menu.Sub(m.menuText("新建格式与模板"), func(items *ui.MenuItems) { m.newFileOptions(c, items) }).Icon(fileIcon)
			if showIDE {
				label, icon, open := m.windowModeAction()
				if menu.Item(label).Icon(icon).Clicked() {
					c.After(open)
				}
			}
		})
		return
	}
	if ui.Button(c.Part("new-tab"), m.menuText("新建标签")).Icon(plusIcon).IconOnly().Ghost().Size(tabActionSize, tabActionSize).MarginX(tabNewMargin).
		Shrink(0).Radius(10).Tooltip(m.shortcutHint(uiText("新建标签"), shortcutNewFile)).Disabled(blocked).Clicked() {
		c.After(m.newDocument)
	}
	options := ui.Button(c.Part("new-options"), m.menuText("新建选项")).Icon(chevronDownIcon).IconOnly().Ghost().Size(tabFormatActionWidth, tabActionSize).
		Shrink(0).Tooltip(m.menuText("新建格式与模板")).Disabled(blocked)
	if options.Clicked() {
		m.newFileMenu = !m.newFileMenu
	}
	ui.Menu(c, options, &m.newFileMenu, func(menu *ui.MenuItems) { m.newFileOptions(c, menu) })
	if showIDE {
		m.windowModeButton(c.Part("open-ide"), blocked)
	}
}

func (m *editorApp) documentHeader(c ui.C, t *editorTab, blocked bool) {
	if m.editorSplit != nil {
		return
	}
	format := t.format()
	showTranslation := t.showingDocumentTranslation()
	if m.ide != nil {
		nav := &m.navigation
		if nav.index > 0 && nav.index < len(nav.points) {
			point := nav.points[nav.index]
			if point.tabID == t.id && point.symbol.name != "" {
				ui.Row(c.Part("symbol-return")).FillWidth().Height(28).PadX(10).Items(ui.Center).Children(func() {
					if ui.Button(c.Part("back"), uiText("返回上一个位置")+" · "+point.symbol.name).Icon(chevronLeftIcon).Ghost().Height(25).
						Tooltip(m.shortcutHint("返回上一个位置", shortcutNavigateBack)).Disabled(blocked).Clicked() {
						c.After(func() { m.navigateLocation(-1) })
					}
				})
			}
		}
	}
	if m.ide != nil && m.javaTab(t) && !m.ai.open && m.activeAssetSplit() == nil {
		ui.Row(c).FillWidth().Height(31).PadX(10).Items(ui.Center).Children(func() {
			button := ui.Button(c.Part("java-structure"), uiText("文件结构")).Icon(leftPanelIcon).Ghost().Height(26).
				Tooltip(m.shortcutHint(uiText("当前 Java 文件结构"), shortcutOutline)).Disabled(blocked)
			if m.ide.java.structureOpen {
				button.Secondary()
			}
			if button.Clicked() {
				c.After(m.toggleJavaStructure)
			}
			ui.Slot(c).Grow(1)
			m.ideDiagnosticSummary(c, t, blocked)
		})
		return
	}
	if format != "Markdown" && format != "HTML" {
		if m.ide != nil && m.frontendTab(t) && !m.editorPrefs.DisableFrontendDiagnostics && t.frontendProblems.current(t) && t.frontendProblems.count() != 0 {
			ui.Row(c.Part("diagnostics")).FillWidth().Height(28).PadX(9).Items(ui.Center).Children(func() {
				ui.Slot(c).Grow(1)
				m.ideDiagnosticSummary(c, t, blocked)
			})
		}
		return
	}
	ui.Flow(c).FillWidth().MinHeight(34).PadX(10).Gap(4).LineGap(3).Items(ui.Center).Children(func() {
		if format == "Markdown" && t.protection == nil && t.largeText == nil {
			m.markdownOutlineControl(c.Part("outline-toggle"), t, blocked)
		}
		ui.Slot(c).Grow(1)
		if t.format() == "HTML" {
			ui.Row(c).Pad(3).Gap(2).Radius(14).Background(m.theme.Card).Children(func() {
				for _, mode := range []string{"编辑", "分屏", "预览"} {
					button := ui.Button(c, mode).Ghost().Height(26).FontSize(12)
					if t.htmlMode == mode {
						button.Secondary()
					}
					if button.Clicked() {
						c.After(func() {
							t.htmlMode = mode
							t.source.focus = mode != "预览"
							if mode != "编辑" && (t.html.view == nil || t.html.source != t.source.text.String() || t.html.path != t.doc.path) {
								m.refreshHTML(t)
							}
						})
					}
				}
			})
			label := "刷新预览"
			if t.html.view != nil && t.html.source != t.source.text.String() {
				label = "刷新预览（有修改）"
			}
			if ui.Button(c, label).Secondary().Height(28).FontSize(12).Disabled(!m.webReady || m.confirm || m.showError).Clicked() {
				c.After(func() { m.refreshHTML(t) })
			}
			label = "在浏览器打开"
			if t.doc.path == "" || t.modified() {
				label = "保存并在浏览器打开"
			}
			if ui.Button(c, label).Icon(browserIcon).Secondary().Height(28).FontSize(12).Disabled(m.browser != nil || m.confirm || m.showError).Clicked() {
				c.After(func() { m.openHTML(t) })
			}
		}
		if t.format() == "Markdown" {
			if limit, partial := t.markdown.View.Partial(); partial && t.markdownMode != "编辑" && !showTranslation {
				label, hint := uiText("部分预览"), uiText("滚动加载更多，点击转到源码")
				if t.previewAtLimit {
					label, hint = uiText("已达预览上限"), uiText("点击转到源码")
				} else {
					hint = fmt.Sprintf(uiText("已加载 %d%% · %s"), min(99, int(100*float64(limit)/float64(max(1, len(t.markdown.Source))))), hint)
				}
				if t.previewBlocked >= 0 && !t.markdownInput.editingClosed {
					label = uiText("定位源码")
				}
				if ui.Button(c.Part("preview-limit"), label).Ghost().Height(26).FontSize(12).
					Tooltip(hint).Disabled(blocked || t.markdownInput.editingClosed || t.markdownTextEdit != nil).Clicked() {
					c.After(func() {
						t.markdownMode, t.source.focus = "编辑", true
						if t.previewBlocked >= 0 {
							limit, t.previewBlocked = t.previewBlocked, -1
						}
						next := min(limit, len(t.source.text.CommittedString()))
						t.source.text.MoveTo(t.source.text.RuneIndex(next), false)
						if t.search.open {
							p := &t.search.markdown
							end := next
							if p.blocked && p.full != nil && p.source == t.source.text.CommittedString() && p.current >= 0 && p.current < len(p.matches) {
								match := p.matches[p.current]
								if runs := p.full.SourceRunsForText([]text.Span{match})[0]; len(runs) > 0 && runs[0].Start == next {
									end = runs[len(runs)-1].End
								}
							}
							// Keep the query for Ctrl+F but don't let a different literal
							// source hit steal the selection or obscure the destination.
							t.closeDocumentSearch()
							if end > next {
								t.source.text.SetSelection(text.Range{Start: t.source.text.RuneIndex(next), End: t.source.text.RuneIndex(end)})
								if t.source.text.CommittedString()[next:end] != t.search.query.String() {
									m.status = uiText("已定位预览匹配，源码中包含格式标记")
								}
							}
						}
						t.source.view.Code.Reveal(next)
					})
				}
			}
			ui.Row(c).Pad(3).Gap(2).Radius(14).Background(m.theme.Card).Children(func() {
				for _, mode := range []string{"编辑", "分屏", "预览"} {
					button := ui.Button(c, mode).Ghost().Height(26).FontSize(12).
						Disabled(blocked || t.markdownInput.editingClosed && mode != "预览")
					if t.markdownMode == mode && !showTranslation {
						button.Secondary()
					}
					if button.Clicked() {
						c.After(func() {
							if mode == "编辑" {
								if err := m.commitMarkdownTextEdit(t); err != nil {
									m.fail(err)
									return
								}
							}
							if showTranslation {
								m.closeDocumentTranslation(t)
							}
							t.markdownMode, t.source.focus = mode, mode != "预览"
						})
					}
				}
			})
			m.markdownMoreMenu(c.Part("markdown-more"), t, blocked, showTranslation)
		}
	})
}

func (m *editorApp) documentView(c ui.C, t *editorTab, blocked bool) {
	if t.protection != nil {
		m.protectedFileView(c.Part("protected"), t, blocked)
		return
	}
	if t.preview != nil && t.preview.binary != nil {
		ui.Column(c.KeyInt(t.id)).FillWidth().Grow(1).MinHeight(0).Gap(6).Children(func() {
			m.binaryPreviewView(c.Part("binary"), t, blocked)
		})
		return
	}
	if t.largeText == nil {
		m.updateBookmarkMarkers(t)
		if m.ide != nil {
			m.markIDECoverage(t)
		}
		if m.ide != nil && (m.javaTab(t) || m.pythonTab(t) || m.frontendTab(t)) {
			m.addIDEBreakpointMarkers(t)
		}
	}
	if t.largeText != nil {
		ui.Column(c.KeyInt(t.id)).FillWidth().Grow(1).MinHeight(0).Children(func() {
			m.largeTextView(c, t, blocked)
		})
		return
	}
	format := t.format()
	t.source.view.Snapshot.Language = format
	t.source.syntaxDisabled = t.languageOverride == "纯文本"
	if format != "JSON" {
		t.source.view.Snapshot.MarkLayers = nil
		if format == "Java" && m.ide != nil {
			m.markJavaInspections(t)
		} else if m.ide != nil && m.frontendTab(t) {
			m.markFrontendDiagnostics(t)
		}
	}
	ui.Column(c.KeyInt(t.id)).FillWidth().Grow(1).MinHeight(0).Children(func() {
		if m.ide != nil && format == "Java" {
			m.addMavenTestMarkers(c, t, blocked)
		}
		if t.showingDocumentTranslation() {
			m.documentTranslationView(c.Part("translation"), t, blocked)
			return
		}
		switch format {
		case "CSV", "TSV":
			m.delimitedTableView(c.Part("delimited-table"), t, blocked)
		case "XLSX":
			m.officeView(c, t, blocked)
		case "HTML":
			m.htmlView(c, t, blocked)
		case "图片":
			m.imageView(c, t, blocked)
		case "PDF", "XMind", "Word", drawioPreviewKind:
			m.documentPreviewView(c, t, blocked)
		case "JSON":
			m.jsonToolbar(c, t, blocked)
			m.jsonView(c, t, blocked)
		case "Markdown":
			m.markdownImageLocationNotice(c.Part("markdown-image-location"), t, blocked)
			ui.Row(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
				if t.markdownMode != "预览" {
					column := ui.Column(c).FillHeight().MinWidth(0)
					if t.markdownMode == "分屏" {
						column.Width(t.split.Pos)
					} else {
						column.Grow(1)
					}
					column.Children(func() {
						ui.Text(c, uiText("源文件")).Muted().FontSize(12).Height(36).PadX(14).PadY(9)
						m.sourceEditor(c, t, blocked).FillWidth().Grow(1)
					})
				}
				if t.markdownMode == "分屏" {
					ui.Splitter(c, &t.split).Mins(180, 180).SplitterThickness(1)
				}
				if t.markdownMode != "编辑" {
					m.markdownPreview(c, t, blocked)
				}
			})
		default:
			if m.ide != nil && httpDocumentTab(t) {
				m.ideHTTPDocumentView(c, t, blocked)
				return
			}
			t.source.placeholder = ""
			if t.doc.path != "" {
				t.source.placeholder = "文件为空，输入开始编辑"
			}
			ui.Stack(c).FillWidth().Grow(1).MinHeight(0).Clip().Children(func() {
				m.sourceEditor(c, t, blocked).Fill()
				if t.doc.path == "" && t.source.text.RuneCount() == 0 && !t.source.text.CompositionActive() {
					m.openingPage(c.Part("blank-home"), blocked)
				}
			})
		}
	})
}

func (m *editorApp) statusBarRow(c ui.C, background gfx.Color) ui.Box {
	row := ui.Row(c).FillWidth().Height(28).PadX(14).Gap(18).Items(ui.Center)
	// The workspace already paints the native material underneath the status bar.
	if !m.backdropActive {
		row.Background(background)
	}
	return row
}

func (m *editorApp) statusBar(c ui.C, t *editorTab, blocked bool) {
	if t.largeText != nil && t.largeText.editing != nil {
		m.largeEditStatusBar(c, t, blocked)
		return
	}
	secondary := m.glassChromeSecondaryColor()
	if t.largeText != nil {
		m.statusBarRow(c, m.wallpaperSurface(m.theme.Card)).Children(func() {
			label, color := m.fileStatus(t, m.status, secondary)
			ui.Text(c, label).Color(color).FontSize(12).Grow(1).MinWidth(0).Ellipsis()
			state := t.largeText
			if int(state.index) < len(state.lines.breaks) && sameTextFile(state.lines.file, state.file) {
				value := t.source.text.String()
				offset := t.source.text.ByteOffset(t.source.text.Caret())
				line := state.lines.breaks[state.index] + strings.Count(value[:offset], "\n") + 1
				total := state.lines.total + 1
				ui.Text(c, fmt.Sprintf(uiText("行 %d · 共 %d 行"), line, total)).Color(secondary).FontSize(12)
			}
			ui.Text(c, fmt.Sprintf(uiText("只读 · %.1f MiB"), float64(state.size)/(1<<20))).Color(secondary).FontSize(12)
			m.fileRefreshControls(c.Part("file-refresh"), t, blocked)
			m.encodingPicker(c, t, blocked)
		})
		return
	}
	if t.office != nil {
		status := m.status
		if t.modified() {
			status = uiText("未保存")
		}
		if t.office.errorText != "" {
			status = t.office.errorText
		}
		m.statusBarRow(c, m.wallpaperSurface(m.theme.Card)).Children(func() {
			ui.Text(c, status).Color(secondary).FontSize(12).Grow(1).MinWidth(0).Ellipsis()
			if t.office.grid != nil && t.table != nil && t.office.grid.book != nil {
				ui.Text(c, tableCellName(t.table.active)).Color(secondary).FontSize(12)
			}
			ui.Text(c, uiText("本地编辑 · ")+t.format()).Color(secondary).FontSize(12)
		})
		return
	}
	if t.preview != nil {
		m.statusBarRow(c, m.wallpaperSurface(m.theme.Card)).Children(func() {
			ui.Text(c, m.status).Color(secondary).FontSize(12).Grow(1).MinWidth(0).Ellipsis()
			label := uiText(t.preview.kind)
			if t.preview.drawio == nil {
				label += uiText(" · 只读预览")
			}
			ui.Text(c, label).Color(secondary).FontSize(12)
		})
		return
	}
	if t.picture != nil {
		m.imageStatus(c, t)
		return
	}
	var position string
	if grid := t.table; grid != nil && grid.data != nil && grid.data.issue == nil && !grid.sourceMode && !t.search.open && (t.format() == "CSV" || t.format() == "TSV") {
		position = tableCellName(grid.active)
	} else {
		value, edit := t.source.text.PendingInsertion()
		caret := edit.At
		extra := utf8.RuneCountInString(edit.Text)
		if !t.markdownInput.live.batch || edit.Text == "" {
			value = t.source.text.String()
			caret = t.source.text.ByteOffset(t.source.text.Caret())
			extra = 0
		}
		line := strings.Count(value[:caret], "\n") + 1
		column := utf8.RuneCountInString(value[strings.LastIndex(value[:caret], "\n")+1:caret]) + 1 + extra
		position = fmt.Sprintf(uiText("行 %d，列 %d"), line, column)
	}

	status, color := m.status, secondary
	if t.modified() && !m.quietTextAutoSave(t) {
		status, color = uiText("未保存"), m.theme.Ring
	}
	if _, composing := t.source.text.Composition(); composing {
		status, color = uiText("正在输入"), m.theme.Ring
	}
	status, color = m.fileStatus(t, status, color)
	m.statusBarRow(c, m.wallpaperSurface(m.theme.Card)).Children(func() {
		ui.Text(c, "●").FontSize(7).Color(color)
		ui.Text(c, status).Color(color).FontSize(12).Grow(1).MinWidth(0).Ellipsis()
		if m.ide != nil {
			m.ideProjectProblemsSummary(c.Part("project-problems"), blocked)
		}
		files := fmt.Sprintf(uiText("%d 个文件"), len(m.tabs))
		if len(m.tabs) == 1 && englishInterface.Load() {
			files = "1 file"
		}
		m.fileRefreshControls(c.Part("file-refresh"), t, blocked)
		for _, value := range []string{files, position} {
			field := ui.Text(c, value).Color(secondary).FontSize(12)
			if m.workbenchStyle == classicWorkbench {
				field.PadX(6).PadY(2).Border(1, m.theme.Border)
			}
		}
		m.encodingPicker(c, t, blocked)
		m.eolPicker(c, t, blocked)
		m.languagePicker(c, t, blocked)
	})
}

func (m *editorApp) languagePicker(c ui.C, t *editorTab, blocked bool) {
	if blocked {
		m.languageMenu = false
	}
	button := ui.Button(c, m.menuText(t.format())).Icon(dropdownIcon(m.languageMenu)).
		ButtonRecipe(dropdownButtonRecipe(m.languageMenu)).Height(24).FontSize(12).PadX(7).
		Tooltip(m.menuText("切换文件类型")).Disabled(blocked)
	if button.Clicked() {
		m.languageMenu = !m.languageMenu
	}
	ui.Menu(c, button, &m.languageMenu, func(menu *ui.MenuItems) {
		menu.Above()
		menu.WidthRange(160, 190)
		menu.RowHeight(28)
		menu.Label(m.menuText("文件类型"))
		if menu.Item(m.menuText("自动识别")).Checked(t.languageOverride == "").Clicked() {
			c.After(func() { m.selectLanguage(t, "") })
		}
		menu.Separator()
		addLanguage := func(items *ui.MenuItems, language string) {
			if items.Item(m.menuText(language)).Checked(t.languageOverride == language).Clicked() {
				c.After(func() { m.selectLanguage(t, language) })
			}
		}
		for _, language := range syntaxLanguages {
			addLanguage(menu, language)
		}
		menu.Separator()
		menu.Sub(m.menuText("代码与脚本"), func(items *ui.MenuItems) {
			for _, syntax := range codeSyntaxes {
				addLanguage(items, syntax.name)
			}
		})
		menu.Sub(m.menuText("数据与日志"), func(items *ui.MenuItems) {
			for _, language := range dataSyntaxLanguages {
				addLanguage(items, language)
			}
		})
	})
}

func (m *editorApp) dialogs(c ui.C) {
	description := ""
	if m.confirmTab != nil {
		description = m.confirmTab.title() + uiText(" 有未保存的修改。")
	}
	dismissed := ui.ModalWith(c, &m.confirm, uiText("保存当前修改？"), ui.ModalSpec{Description: description, Width: 480, NoClose: true}, func() {
		ui.Checkbox(c.Part("save-confirmation-choice"), &m.dontAskToSave, uiText("不再询问")).Height(28)
	}, func() {
		if ui.Button(c, uiText("取消")).Outline().Clicked() {
			c.After(m.cancelSaveConfirmation)
		}
		var state *largeTextView
		if m.confirmTab != nil {
			state = m.confirmTab.largeText
		}
		saving := state != nil && state.saving != nil
		if ui.Button(c, uiText("放弃修改")).Outline().Disabled(saving).Clicked() {
			c.After(m.finishSaveConfirmation)
		}
		save := ui.Button(c, uiText("保存并继续")).Disabled(saving || state != nil && state.editing == nil)
		if m.confirmFocus {
			save.AutoFocus()
			m.confirmFocus = false
		}
		if save.Clicked() && m.confirmTab != nil {
			tab := m.confirmTab
			c.After(func() {
				m.saveBeforeClosing(tab, func(saved bool) {
					if saved && m.confirmTab == tab {
						m.finishSaveConfirmation()
					}
				})
			})
		}
	})
	if dismissed {
		c.After(m.cancelSaveConfirmation)
	}
	ui.ModalWith(c, &m.showError, uiText("操作未完成"), ui.ModalSpec{Description: m.errorText, Width: 640, NoClose: true}, nil, func() {
		if ui.Button(c, uiText("确定")).Clicked() {
			m.showError = false
			m.focusActiveSource()
		}
	})
}
