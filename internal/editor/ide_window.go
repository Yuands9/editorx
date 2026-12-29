package editor

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

const ideSessionFile = "ide-session.json"

type ideWindowState struct {
	gitBlame          gitBlameState
	gitCommitRail     bool
	lastShiftTap      time.Time
	restore           *ui.EffectState[*sessionStore, int]
	seedRoot          string
	seedFile          string
	launchPaths       []string
	showGit           bool
	commit            bool
	dock              ideToolWindows
	contentSearch     *projectContentSearch
	contentResults    projectContentResults
	structureSplit    ui.SplitterState
	build             ideBuildState
	tests             ideTestExplorer
	coverage          ideCoverageState
	testFailure       *ideTestFailureDialog
	testSource        *ui.EffectState[ideBuildDiagnostic, int]
	maven             mavenToolState
	mavenConfig       *ideMavenConfig
	springRun         *springRunDialog
	springGroup       *springGroupDialog
	activeSpringGroup *springGroupRun
	mavenProfiles     map[string]map[string]bool
	java              ideJavaState
	python            idePythonLanguage
	runtime           *ideRuntimeDialog
	frontend          ideFrontendLanguage
	browser           ideBrowserDebug
	projectType       ideProjectDetection
	projectRightSplit ui.SplitterState
	openProjects      []string
	recentOpen        bool
	recentQuery       ui.Field
}

func newIDEEditorApp() *editorApp {
	m := newEditorApp()
	m.sidebarPrefs = defaultIDEModePreferences().Sidebar
	m.ide = &ideWindowState{structureSplit: ui.SplitterState{Ratio: .76, Pos: 675}}
	return m
}

func (m *editorApp) configureCompanionWindow(next *editorApp) {
	next.desktop, next.dataDirectory = m.desktop, m.dataDirectory
	if preferences, err := m.allApplicationPreferences(); err == nil {
		next.applyModePreferences(preferences.forMode(next.ide != nil))
	}
}

func (d *editorDesktop) configureWindow(window *editorApp) {
	window.desktop, window.dataDirectory = d, d.store.directory
	window.applyModePreferences(d.preferences.forMode(window.ide != nil))
}

func (d *editorDesktop) restoreTextWindows() (*editorApp, error) {
	store, err := openSessionStore(d.store.directory)
	if err != nil {
		return nil, err
	}
	if len(store.windows) == 0 {
		store.attach(newEditorApp())
	}
	for i, window := range store.windows {
		d.configureWindow(window)
		if err := openEditorWindow(d.application, window); err != nil {
			for _, opened := range store.windows[:i] {
				opened.nativeWindow.Close()
			}
			d.lastActive = d.ide
			return nil, err
		}
	}
	first := store.windows[0]
	store.windows = append(store.windows, d.store.windows...)
	d.store, d.textSessionDeferred = store, false
	first.nativeWindow.Show()
	return first, nil
}

func (m *editorApp) openTextWindow(reuse bool) *editorApp {
	if m.application == nil || !m.modeEnabled(false) {
		return nil
	}
	store := m.store
	if m.desktop != nil {
		if m.desktop.textSessionDeferred {
			window, err := m.desktop.restoreTextWindows()
			if err != nil {
				m.fail(err)
			}
			return window
		}
		store = m.desktop.store
		if reuse {
			for _, window := range store.windows {
				if window.ide == nil && !window.nativeWindow.Closed() {
					window.nativeWindow.Show()
					return window
				}
			}
		}
	}
	next := newEditorApp()
	m.configureCompanionWindow(next)
	if err := openEditorWindow(m.application, next); err != nil {
		m.fail(err)
		return nil
	}
	if store != nil {
		store.attach(next)
	}
	return next
}

func (m *editorApp) openIDE(showGit bool) *editorApp {
	d := m.desktop
	if d == nil || d.exiting || !m.modeEnabled(true) {
		return nil
	}
	var file string
	if m.active != nil {
		file = m.active.doc.path
	}
	window, err := d.showIDE(m.currentToolbarProject(), file, nil, showGit)
	if err != nil {
		m.fail(err)
	}
	return window
}

func (d *editorDesktop) showIDE(root, file string, paths []string, showGit bool) (*editorApp, error) {
	target := d.ide
	if active := d.lastActive; active != nil && active.ide != nil && !active.windowClosed {
		target = active
	}
	requested := file
	if len(paths) == 1 {
		requested = paths[0]
	}
	if requested != "" {
		for _, window := range d.store.windows {
			if window.ide != nil && !window.windowClosed && (window.tabAtPath(requested) != nil || window.projectRoot(requested) != "") {
				target = window
				break
			}
		}
	}
	if existing := target; existing != nil && !existing.nativeWindow.Closed() {
		existing.nativeWindow.Show()
		d.lastActive = existing
		if existing.ide.restore != nil {
			existing.ide.launchPaths = append(existing.ide.launchPaths, paths...)
		} else {
			existing.openLaunchPaths(paths)
		}
		if showGit {
			existing.openIDEGit()
		}
		existing.invalidator.Invalidate()
		return existing, nil
	}
	next := newIDEEditorApp()
	d.configureWindow(next)
	next.ide.seedRoot, next.ide.seedFile, next.ide.showGit = root, file, showGit
	next.ide.launchPaths = slices.Clone(paths)
	directory := d.store.directory
	next.ide.restore = ui.NewEffect[*sessionStore, int](func(ctx context.Context) (*sessionStore, error) {
		return openWindowSessionStore(ctx, directory, ideSessionFile)
	})
	if err := openEditorWindow(d.application, next); err != nil {
		return nil, err
	}
	d.ide, d.lastActive = next, next
	d.store.windows = append(d.store.windows, next)
	return next, nil
}

func (m *editorApp) openIDEGit() {
	if m.ide.restore != nil {
		m.ide.showGit = true
		return
	}
	if !m.tools.gitOpen {
		m.openProjectGit(m.gitProjectDirectory())
	}
	m.invalidator.Invalidate()
}

func (m *editorApp) updateIDE(c ui.C) {
	ide := m.ide
	if ide == nil {
		return
	}
	if ide.restore == nil {
		if ide.commit && m.tools.gitOpen && m.tools.git.request == nil && m.tools.repositories.scan == nil {
			ide.commit = false
			m.tools.git.stashPage = ""
			m.tools.git.focusCommit = true
		}
		m.updateGitBlame(c.Part("git-blame"))
		m.updateIDEProjectType(c.Part("project-type"))
		m.updateProjectContentTabs(c.Part("project-content-tabs"))
		m.updateIDEBuild(c.Part("build"))
		m.updateIDETestSource(c.Part("test-source"))
		m.updateIDECoverage(c.Part("coverage"))
		m.updateMavenTools(c.Part("maven"))
		m.updateIDEJava(c.Part("java"))
		m.updateJavaInspections(c.Part("java-inspection"))
		m.updatePythonLanguage(c.Part("python"))
		m.updateFrontendLanguage(c.Part("frontend-language"))
		m.updateFrontendChecks(c.Part("frontend-checks"))
		m.updateFrontendFormatting(c.Part("frontend-formatting"))
		m.updateBrowserDebug(c.Part("browser-debug"))
		m.updatePythonDebug(c.Part("python-debug"))
		return
	}
	ui.Effect(c, ide.restore, 0)
	store, err, done := ide.restore.Take()
	if !done {
		return
	}
	ide.restore = nil
	if err != nil {
		m.openLaunchPaths(ide.launchPaths)
		ide.launchPaths = nil
		m.fail(err)
		return
	}
	var peers []*editorApp
	if len(store.windows) != 0 {
		restored := store.windows[0]
		peers = slices.Clone(store.windows[1:])
		m.showFiles, m.showOutline, m.filesSplit = restored.showFiles, restored.showOutline, restored.filesSplit
		m.activate(m.mergeRestoredWindow(restored, nil))
		m.ai = restored.ai
		if restored.ide != nil {
			m.workspaceToolbar.showAllFileTabs = restored.workspaceToolbar.showAllFileTabs
			m.chooseToolbarProject(restored.currentToolbarProject())
			ide.projectRightSplit.Ratio = restored.ide.projectRightSplit.Ratio
			ide.java.debug.breakpoints = restored.ide.java.debug.breakpoints
			ide.java.debug.breakpointConditions = restored.ide.java.debug.breakpointConditions
			ide.java.debug.watches = restored.ide.java.debug.watches
			ide.python.debug.state.breakpoints = restored.ide.python.debug.state.breakpoints
			ide.browser.state.breakpoints = restored.ide.browser.state.breakpoints
			ide.dock.edges = restored.ide.dock.edges
			ide.structureSplit = restored.ide.structureSplit
		}
		m.status = restored.status
		m.recoverySummary, m.namedWorkspaceKey = restored.recoverySummary, restored.namedWorkspaceKey
	}
	store.windows = nil
	store.attach(m)
	store.windows = append(store.windows, peers...)
	if len(peers) > 0 && m.desktop != nil {
		d := m.desktop
		d.application.Post(func() {
			if d.exiting || m.windowClosed {
				return
			}
			for _, peer := range peers {
				d.configureWindow(peer)
				if err := openEditorWindow(d.application, peer); err != nil {
					m.fail(err)
					continue
				}
				d.store.windows = append(d.store.windows, peer)
			}
			m.nativeWindow.Show()
		})
	}
	if ide.seedRoot != "" && !slices.ContainsFunc(m.projectDirectories(), func(path string) bool { return strings.EqualFold(path, ide.seedRoot) }) {
		m.addProjects(ide.seedRoot)
	}
	if ide.seedFile != "" {
		m.load(ide.seedFile)
	}
	m.openLaunchPaths(ide.launchPaths)
	ide.seedRoot, ide.seedFile, ide.launchPaths = "", "", nil
	if ide.showGit {
		ide.showGit = false
		m.openIDEGit()
	}
}

func (d *editorDesktop) saveSessionInBackground(store *sessionStore) {
	if store.backgroundSaving {
		return
	}
	store.backgroundSaving = true
	saved, sequence := store.capture()
	go func() {
		err := store.write(saved, sequence)
		d.application.Post(func() {
			store.backgroundSaving = false
			if err != nil {
				for _, window := range store.windows {
					if !window.windowClosed {
						window.status = uiText("会话自动保存失败：") + err.Error()
					}
				}
			}
		})
	}()
}
