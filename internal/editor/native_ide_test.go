package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestNativeIDEWindow(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native IDE check is opt-in")
	}
	root := t.TempDir()
	store, err := openSessionStore(filepath.Join(root, "data"))
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "project")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	secondProject := filepath.Join(root, "second project")
	if err := os.Mkdir(secondProject, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(project, "Main.java")
	if err := os.WriteFile(file, []byte("class Main {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	text := newEditorApp()
	// SetSize only applies to a normal window. The default 1440x900 frame
	// fills the work area on smaller Macs and AppKit considers it zoomed.
	text.windowFrame = gfx.Rect{X: 30, Y: 60, Width: 1024, Height: 600}
	store.attach(text)
	desktop := &editorDesktop{store: store}
	text.desktop = desktop
	text.addProjects(project)
	text.load(file)
	done := make(chan struct{})
	defer close(done)
	var failure error
	finished := false
	err = runNativeTestApplication(func(application *app.Application) error {
		desktop.application = application
		if err := openEditorWindow(application, text); err != nil {
			return err
		}
		start := time.Now()
		ide := text.openIDE(false)
		if ide == nil || ide.nativeWindow == text.nativeWindow || text.openIDE(false) != ide {
			return fmt.Errorf("IDE should be a distinct reusable native window")
		}
		openDuration := time.Since(start)
		var second, peer, companion *editorApp
		step := 0
		deadline := time.Now().Add(12 * time.Second)
		go func() {
			ticker := time.NewTicker(20 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					application.Post(func() {
						if finished {
							return
						}
						finish := func(err error) {
							failure, finished = err, true
							application.Quit()
						}
						if time.Now().After(deadline) {
							if step == 4 {
								frame, ok := companion.nativeWindow.Frame()
								finish(fmt.Errorf("companion resize timed out, frame=%+v available=%v", frame, ok))
								return
							}
							finish(fmt.Errorf("IDE lifecycle timed out at step %d", step))
							return
						}
						switch step {
						case 0:
							if ide.ide.restore != nil || ide.active == nil {
								return
							}
							if ide.openTextWindow(true) != text || ide.active == text.active || ide.active.doc.path != file || text.tools.repositories.scan != nil || ide.ide.java.cancel != nil {
								finish(fmt.Errorf("IDE did not keep an isolated editor state"))
								return
							}
							t.Logf("native IDE open returned in %s; project/file ready in %s", openDuration.Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
							ide.active.source.replace("class Main { int savedOnClose; }\n")
							step++
							desktop.close(ide, ide.nativeWindow.Close)
						case 1:
							if !ide.windowClosed {
								return
							}
							content, readErr := os.ReadFile(file)
							if readErr != nil || string(content) != "class Main { int savedOnClose; }\n" {
								finish(fmt.Errorf("closing the IDE did not save named code: %q %v", content, readErr))
								return
							}
							if desktop.ide != nil || text.nativeWindow.Closed() {
								finish(fmt.Errorf("closing IDE retained IDE state or affected the text window"))
								return
							}
							// Launch from a text window with no active file to exercise lazy IDE restore.
							text.activate(nil)
							second = text.openIDE(false)
							if second == nil || second == ide {
								finish(fmt.Errorf("IDE could not open again"))
								return
							}
							step++
						case 2:
							if second.ide.restore != nil || second.active == nil {
								return
							}
							if second.active.doc.path != file || second.workspace == nil || second.workspace.project(project) == nil {
								finish(fmt.Errorf("IDE session did not restore on demand"))
								return
							}
							if err := desktop.store.save(); err != nil {
								finish(err)
								return
							}
							text.nativeWindow.Close()
							desktop.store = &sessionStore{directory: desktop.store.directory, windows: []*editorApp{second}}
							desktop.textSessionDeferred = true
							companion = second.openTextWindow(true)
							if companion == nil || companion.ide != nil || companion.tabAtPath(file) == nil ||
								desktop.textSessionDeferred || len(desktop.store.windows) != 2 {
								finish(fmt.Errorf("switching back from an IDE-only startup did not restore the isolated text session"))
								return
							}
							if err := second.openProjectInNewIDE([]string{secondProject}); err != nil {
								finish(err)
								return
							}
							peer = desktop.lastActive
							if peer == second || peer.ide == nil || peer.nativeWindow == second.nativeWindow ||
								peer.store != second.store || peer.workspace.project(secondProject) == nil || peer.workspace.project(project) != nil ||
								second.workspace.project(secondProject) != nil {
								finish(fmt.Errorf("the added project was not isolated in a new IDE window"))
								return
							}
							step++
							desktop.close(second, second.nativeWindow.Close)
						case 3:
							if !second.windowClosed {
								return
							}
							if desktop.ide != peer || peer.nativeWindow.Closed() || len(peer.store.windows) != 1 {
								finish(fmt.Errorf("closing one IDE window changed the independent peer"))
								return
							}
							if err := companion.nativeWindow.SetSize(960, 600); err != nil {
								finish(err)
								return
							}
							step++
						case 4:
							frame, ok := companion.nativeWindow.Frame()
							if ok && frame.Width >= 958 && frame.Width <= 962 {
								step++
								desktop.close(companion, companion.nativeWindow.Close)
							}
						case 5:
							if !companion.windowClosed {
								return
							}
							if len(desktop.store.windows) != 1 || desktop.store.windows[0] != peer {
								finish(fmt.Errorf("expected the IDE to be the only remaining window"))
								return
							}
							step++
							desktop.close(peer, peer.nativeWindow.Close)
							if !desktop.exiting {
								finish(fmt.Errorf("closing the last IDE kept the application in the tray"))
								return
							}
							finished = true
						}
					})
				}
			}
		}()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if failure != nil {
		t.Fatal(failure)
	}
	if !finished {
		t.Fatal("native application ended before the IDE check completed")
	}
}
