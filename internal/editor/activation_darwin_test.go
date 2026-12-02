package editor

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestMacActivationDuringShutdown(t *testing.T) {
	directory := t.TempDir()
	release, err := lockSessionDirectory(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	desktop := &editorDesktop{exiting: true}
	stopped := make(chan struct{})
	queue := make(chan func(), 1)
	stopListening, _, err := listenForEditorActivation(directory, func(paths []string) bool {
		return desktop.forwardActivation(paths, func(fn func()) { queue <- fn }, stopped)
	}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer stopListening()
	defer close(stopped)
	type claim struct {
		release func()
		err     error
	}
	result := make(chan claim, 1)
	go func() {
		release, err := claimEditorInstance(directory, []string{filepath.Join(directory, "文件.txt")})
		result <- claim{release, err}
	}()
	select {
	case dispatch := <-queue:
		release()
		dispatch()
	case <-time.After(3 * time.Second):
		t.Fatal("first instance never received the open request")
	}
	select {
	case next := <-result:
		if next.err != nil || next.release == nil {
			t.Fatalf("second instance must take over the directory and open its files: %v", next.err)
		}
		next.release()
	case <-time.After(3 * time.Second):
		t.Fatal("second instance failed to take over")
	}
}

func TestMacActivationAfterEventLoopStopped(t *testing.T) {
	stopped := make(chan struct{})
	close(stopped)
	if (&editorDesktop{}).forwardActivation(nil, func(func()) {}, stopped) {
		t.Fatal("discarded UI work was acknowledged")
	}
}

type finderTestHost struct{ app.Host }
type finderTestWindow struct {
	app.WindowControl
	closed func()
}

func (finderTestHost) OpenWindow(_ app.Config, _ *gfx.Canvas, closed func()) (app.WindowControl, error) {
	return finderTestWindow{closed: closed}, nil
}
func (finderTestWindow) Show()    {}
func (w finderTestWindow) Close() { w.closed() }

func TestFinderFilesDuringExitConfirmation(t *testing.T) {
	directory := t.TempDir()
	files := []string{filepath.Join(directory, "cancel.txt"), filepath.Join(directory, "reopen.txt")}
	for _, path := range files {
		if err := os.WriteFile(path, []byte("contents"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	store, err := openSessionStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	window := newTestEditorWithDocument()
	draft := window.active
	draft.source.replace("unsaved draft")
	store.attach(window)
	desktop := &editorDesktop{store: store, lastActive: window}
	window.desktop = desktop
	app.UseApplicationRunner(func(start func(app.Host) error) error { return start(finderTestHost{}) })
	defer app.UseApplicationRunner(nil)
	err = app.RunApplication(func(a *app.Application) error {
		var err error
		window.nativeWindow, err = a.OpenWindow(app.Config{}, nil)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	defer window.nativeWindow.Close()
	desktop.quit()
	if desktop.exitConfirmation == nil {
		t.Fatal("missing exit confirmation for unsaved draft")
	}
	desktop.openSystemFiles(files[:1])
	desktop.cancelExit(window, nil)
	if desktop.exiting || len(desktop.reopenPaths) != 0 || window.tabAtPath(files[0]) == nil || !draft.modified() {
		t.Fatal("cancelled quit did not open Finder document alongside the unsaved draft")
	}
	desktop.quit()
	desktop.openSystemFiles(files)
	desktop.finishExit()
	if !desktop.exiting || desktop.exitConfirmation != nil || !slices.Equal(desktop.reopenPaths, files) {
		t.Fatal("completed quit did not carry all Finder documents to the new process")
	}
	restored, err := openSessionStore(directory)
	if err != nil || len(restored.windows) != 1 {
		t.Fatalf("cannot reopen saved session: %v", err)
	}
	restored.windows[0].openLaunchPaths(desktop.reopenPaths)
	if len(restored.windows[0].tabs) != 3 || restored.windows[0].tabAtPath(files[1]) == nil {
		t.Fatal("restarted session lost or duplicated a queued Finder document")
	}
}
