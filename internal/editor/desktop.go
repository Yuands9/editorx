package editor

import (
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

type editorDesktop struct {
	application          *app.Application
	store                *sessionStore
	dataLocation         editorDataLocation
	preferences          applicationPreferences
	tray                 *app.StatusItem
	lastActive           *editorApp
	textSessionDeferred  bool
	ide                  *editorApp
	exiting              bool
	reopenPaths          []string
	exitConfirmation     *exitSaveConfirmation
	restart              bool
	updateFile           string
	updated              installedEditorUpdate
	update               editorUpdateState
	debug                editorDebugLog
	todoWorkbench        todoXWorkbench
	todoDesktop          todoXDesktop
	history              *localHistoryStore
	nextHistoryCleanup   time.Time
	historyWork          sync.WaitGroup
	buildWork            sync.WaitGroup
	pythonTools          sync.Mutex
	watchPasswordSession func() bool
}

func (d *editorDesktop) syncTray() error {
	if !d.preferences.ShowTrayIcon {
		if d.tray != nil {
			d.tray.Remove()
			d.tray = nil
		}
		return nil
	}
	logo := themedApplicationIcon(editorThemeIsLight(d.preferences.Theme))
	icon := app.StatusIcon{Size: logo.Size, RGBA: logo.RGBA}
	if d.tray != nil {
		return d.tray.SetIcon(icon)
	}
	item, err := d.application.AddStatusItem(app.StatusItemConfig{
		Tooltip: applicationName,
		Icon:    icon,
		OnClick: func(click app.StatusClick) {
			if click.Button == gfx.PointerButtonPrimary {
				d.presentFromTray()
			}
		},
		Menu: func() []app.MenuItem {
			language := d.preferences.MenuLanguage
			items := []app.MenuItem{
				{Title: language.text("显示 EditorX"), Disabled: d.exiting, OnSelect: func() { d.presentFromTray() }},
				{Title: language.text("设置…"), Disabled: d.exiting, OnSelect: func() {
					if window := d.presentFromTray(); window != nil {
						window.openApplicationSettings()
					}
				}},
			}
			if d.preferences.TodoXEnabled {
				items = append(items, app.MenuItem{Title: language.text("打开 TodoX"), Disabled: d.exiting, OnSelect: func() { d.presentTodoX(false, false) }},
					app.MenuItem{Title: language.text("快速添加待办"), Disabled: d.exiting, OnSelect: func() { d.presentTodoX(true, false) }})
			}
			return append(items, app.MenuItem{Separator: true}, app.MenuItem{Title: language.text("退出 EditorX"), Disabled: d.exiting, OnSelect: d.quit})
		},
	})
	if err != nil {
		return err
	}
	d.tray = item
	return nil
}

func (d *editorDesktop) activate(paths []string) {
	if d.exiting {
		return
	}
	if d.preferences.effectiveOpenMode() != ideOpenMode {
		d.present(paths)
		return
	}
	d.presentIDE(paths)
}

func (d *editorDesktop) presentIDE(paths []string) *editorApp {
	window, err := d.showIDE("", "", paths, false)
	if err != nil {
		if d.lastActive != nil && !d.lastActive.windowClosed {
			d.lastActive.fail(err)
		} else {
			app.ShowFatalError(applicationName, err.Error())
		}
	}
	return window
}

func (d *editorDesktop) openSystemFiles(paths []string) {
	if d.exiting {
		// Finder delivers files to this process even while the quit dialog is open.
		d.reopenPaths = append(d.reopenPaths, paths...)
		return
	}
	d.activate(paths)
}

func (d *editorDesktop) presentFromTray() *editorApp {
	if d.exiting {
		return nil
	}
	if !d.preferences.modeEnabled(false) {
		return d.presentIDE(nil)
	}
	if d.preferences.effectiveOpenMode() == ideOpenMode && d.textSessionDeferred && d.ide != nil && !d.ide.nativeWindow.Closed() {
		d.ide.nativeWindow.Show()
		return d.ide
	}
	return d.present(nil)
}

func (d *editorDesktop) present(paths []string) *editorApp {
	if d.exiting {
		return nil
	}
	target := d.lastActive
	if target != nil && (target.ide != nil || target.nativeWindow.Closed()) {
		target = nil
	}
	for _, window := range d.store.windows {
		if window.ide != nil || window.nativeWindow.Closed() {
			continue
		}
		if target == nil {
			target = window
		}
		// Opening a file from the shell selects its existing tab in any window.
		if len(paths) == 1 && window.tabAtPath(paths[0]) != nil && target.tabAtPath(paths[0]) == nil {
			target = window
		}
	}
	if target == nil && d.ide != nil {
		target = d.ide.openTextWindow(false)
	}
	if target == nil {
		return nil
	}
	for _, window := range d.store.windows {
		if window != target && window.ide == nil && window.nativeWindow.Hidden() {
			window.nativeWindow.Show()
		}
	}
	target.nativeWindow.Show()
	d.lastActive = target
	target.openLaunchPaths(paths)
	if len(paths) > 0 {
		target.invalidator.Invalidate()
	}
	return target
}

func (d *editorDesktop) close(window *editorApp, allow func()) {
	if d.exiting || window.windowClosed || window.windowClosePending || window.confirm {
		return
	}
	if window.savingAll || window.largeEditOperationPending() {
		window.invalidator.Invalidate()
		return
	}
	if err := window.lockProtectedDocuments(); err != nil {
		window.fail(err)
		window.invalidator.Invalidate()
		return
	}
	d.lastActive = window
	if len(d.store.windows) == 1 {
		d.closeLastWindow(window)
		return
	}
	if window.appSettings.open {
		window.closeSettings()
	}
	window.windowClosePending = true
	finish := func(err error) {
		window.windowClosePending = false
		if err != nil {
			window.fail(err)
		} else {
			d.closeWindowAfterDrafts(window, slices.Clone(window.tabs), allow)
		}
		window.invalidator.Invalidate()
	}
	window.flushOfficeTabs(0, func(err error) {
		if err != nil {
			finish(err)
			return
		}
		window.flushIDETextBeforeClose(finish)
	})
}

func (d *editorDesktop) lockPasswordVaults() {
	for _, window := range d.store.windows {
		_ = window.lockProtectedDocuments()
		window.invalidator.Invalidate()
		if window.passwordVault != nil {
			window.passwordVault.lock()
			window.invalidator.Invalidate()
		}
	}
}

func (d *editorDesktop) closeLastWindow(window *editorApp) {
	d.lastActive = window
	if window.ide != nil || d.preferences.ExitOnClose {
		d.quit()
		return
	}
	window.closeHistoryComparison()
	window.closeGitLog()
	window.debug = editorDebugLog{}
	window.nativeWindow.Hide()
}

func (d *editorDesktop) closeWindowAfterDrafts(window *editorApp, remaining []*editorTab, allow func()) {
	if d.exiting || window.windowClosed {
		return
	}
	previous := d.store.windows
	index := slices.Index(previous, window)
	if index < 0 {
		return
	}
	if len(previous) == 1 {
		d.closeLastWindow(window)
		return
	}
	otherWindows := slices.Delete(slices.Clone(previous), index, index+1)
	keepTextSession := window.ide == nil && !slices.ContainsFunc(otherWindows, func(other *editorApp) bool {
		return other.ide == nil
	})
	if !keepTextSession {
		for index, tab := range remaining {
			if tab.modified() && slices.Contains(window.tabs, tab) {
				window.requestTab(tab, func() {
					if window.ide != nil && tab.modified() {
						window.removeTab(tab)
					}
					d.closeWindowAfterDrafts(window, remaining[index+1:], allow)
				})
				return
			}
		}
	}
	if window.ide != nil && window.store != nil {
		ideWindows := window.store.windows
		if i := slices.Index(ideWindows, window); i >= 0 && len(ideWindows) > 1 {
			window.store.windows = slices.Delete(slices.Clone(ideWindows), i, i+1)
		}
		if err := window.store.save(); err != nil {
			window.store.windows = ideWindows
			window.fail(fmt.Errorf(uiText("无法保存本次会话，窗口保持打开：%w"), err))
			window.invalidator.Invalidate()
			return
		}
	}
	if !keepTextSession {
		d.store.windows = otherWindows
	}
	if window.ide == nil && !d.textSessionDeferred {
		if err := d.store.save(); err != nil {
			d.store.windows = previous
			window.fail(fmt.Errorf(uiText("无法保存本次会话，窗口保持打开：%w"), err))
			window.invalidator.Invalidate()
			return
		}
	}
	if keepTextSession {
		// IDE remains open. Restore the saved editor windows on demand and pause editor autosave until then.
		d.store.windows = otherWindows
		d.textSessionDeferred = true
	}
	if d.lastActive == window {
		d.lastActive = nil
	}
	allow()
}

func (d *editorDesktop) restartForUpdate(path string) {
	if d.exiting {
		return
	}
	d.updateFile = path
	d.quit()
}

func (d *editorDesktop) quit() {
	if d.exiting {
		return
	}
	for _, window := range d.store.windows {
		if window.savingAll || window.confirm || window.windowClosePending {
			d.cancelExit(window, nil)
			return
		}
	}
	d.exiting = true
	d.lockPasswordVaults()
	d.flushForExit(0)
}

func (d *editorDesktop) flushForExit(index int) {
	for index < len(d.store.windows) {
		window := d.store.windows[index]
		index++
		if window.windowClosed {
			continue
		}
		if err := window.lockProtectedDocuments(); err != nil {
			d.cancelExit(window, err)
			return
		}
		if window.largeEditOperationPending() {
			d.cancelExit(window, fmt.Errorf("%s", uiText("请等待大文件保存完成")))
			return
		}
		if window.appSettings.open {
			window.closeSettings()
		}
		window.flushOfficeTabs(0, func(err error) {
			if err != nil {
				d.cancelExit(window, err)
				return
			}
			window.flushIDETextBeforeClose(func(err error) {
				if err != nil {
					d.cancelExit(window, err)
					return
				}
				d.flushForExit(index)
			})
		})
		return
	}
	d.confirmExitSave()
}

func (d *editorDesktop) finishExit() {
	if d.ide != nil && d.ide.store != nil {
		if err := d.ide.store.save(); err != nil {
			d.cancelExit(d.ide, fmt.Errorf(uiText("无法保存本次会话：%w"), err))
			return
		}
	}
	if !d.textSessionDeferred {
		if err := d.store.save(); err != nil {
			d.cancelExit(d.lastActive, fmt.Errorf(uiText("无法保存本次会话：%w"), err))
			return
		}
	}
	if d.exitConfirmation != nil && d.exitConfirmation.dontAsk {
		preferences := d.preferences
		preferences.SkipExitSaveConfirmation = true
		if err := preferences.save(d.store.directory); err != nil {
			d.cancelExit(d.lastActive, fmt.Errorf(uiText("无法保存退出询问设置：%w"), err))
			return
		}
		d.preferences = preferences
	}
	if d.updateFile != "" {
		executable, err := os.Executable()
		if err == nil {
			d.updated, err = replaceEditorExecutable(executable, d.updateFile)
		}
		if err != nil {
			d.cancelExit(d.lastActive, fmt.Errorf(uiText("无法替换 EditorX 程序：%w"), err))
			return
		}
	}
	if d.tray != nil {
		d.tray.Remove()
		d.tray = nil
	}
	d.exitConfirmation = nil
	for _, window := range d.store.windows {
		window.debug = editorDebugLog{}
	}
	d.syncTodoXDesktop()
	d.application.Quit()
}

func (d *editorDesktop) cancelExit(window *editorApp, err error) {
	d.exiting, d.restart, d.updateFile, d.exitConfirmation = false, false, "", nil
	if len(d.reopenPaths) != 0 {
		paths := d.reopenPaths
		d.reopenPaths = nil
		d.activate(paths)
	}
	if window == nil || window.windowClosed {
		window = d.presentFromTray()
	}
	if window != nil {
		d.lastActive = window
		window.nativeWindow.Show()
		if err != nil {
			window.fail(err)
		}
	}
	for _, openWindow := range d.store.windows {
		openWindow.invalidator.Invalidate()
	}
}
