package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
	"weak"

	"github.com/vivaui/viva/app"
)

func TestNativeJavaControlClick(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native Java control-click check is opt-in")
	}
	root := t.TempDir()
	const source = "class Example {\n  int field;\n  int compute() { return field; }\n  int run() { int local = compute(); return local; }\n}\n"
	path := filepath.Join(root, "Example.java")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	m := newIDEEditorApp()
	m.dataDirectory = filepath.Join(root, "data")
	m.addProjects(root)
	m.load(path)
	tab := m.active
	probes := []struct {
		use, want int
		split     bool
	}{
		{strings.Index(source, "compute()"), strings.LastIndex(source, "compute()"), false},
		{strings.LastIndex(source, "compute()"), strings.Index(source, "compute()"), false},
		{strings.LastIndex(source, "field;"), strings.Index(source, "field;"), true},
		{strings.LastIndex(source, "local;"), strings.Index(source, "local ="), true},
	}
	stop := make(chan struct{})
	defer close(stop)
	var failure error
	err := app.RunApplication(func(application *app.Application) error {
		if err := openEditorWindow(application, m); err != nil {
			return err
		}
		title, err := syscall.UTF16PtrFromString(applicationIDEName)
		if err != nil {
			return err
		}
		hwnd, _, _ := editorUser.NewProc("FindWindowW").Call(0, uintptr(unsafe.Pointer(title)))
		if hwnd == 0 {
			return fmt.Errorf("native IDE window not found")
		}
		dpi, _, _ := editorUser.NewProc("GetDpiForWindow").Call(hwnd)
		scale := float32(dpi) / 96
		send := editorUser.NewProc("SendMessageW")
		probeIndex, phase := 0, 0
		complete := false
		deadline := time.Now().Add(18 * time.Second)
		go func() {
			ticker := time.NewTicker(65 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					application.Post(func() {
						if complete {
							return
						}
						finish := func(err error) {
							failure, complete = err, true
							application.Quit()
						}
						if time.Now().After(deadline) {
							finish(fmt.Errorf("native Java navigation timed out, probe=%d phase=%d caret=%d status=%s", probeIndex, phase, tab.source.text.Caret(), m.ide.java.status))
							return
						}
						probe := probes[probeIndex]
						switch phase {
						case 0:
							if probe.split && m.editorSplit == nil {
								m.openEditorSplit(tab)
							}
							tab.source.text.MoveTo(probe.use+1, false)
							tab.source.focus = true
							m.invalidator.Invalidate()
							phase = 1
						case 1, 3:
							pane := tab.source
							if probe.split {
								pane = m.editorSplit.mirror
							}
							if pane == nil {
								return
							}
							position, visible := pane.view.Code.CaretBounds()
							if !visible {
								if !probe.split {
									return
								}
								// The mirror has its own caret placement and only paints it when focused.
								m.editorSplit.rightFocused = true
								tab.source.focus = false
								pane.focus = true
								m.invalidator.Invalidate()
								return
							}
							if phase == 3 && probeIndex == len(probes)-1 {
								position.X += 32 // Click past the end of the empty final line.
							}
							x, y := uintptr(position.X*scale), uintptr((position.Y+position.Height/2)*scale)
							phase++
							send.Call(hwnd, 0x201, 0x0009, x|y<<16)
							send.Call(hwnd, 0x202, 0x0008, x|y<<16)
						case 2:
							if m.active != tab || tab.source.text.Caret() != probe.want {
								return
							}
							if probeIndex == len(probes)-1 {
								tab.source.text.MoveTo(tab.source.text.RuneCount(), false)
								m.invalidator.Invalidate()
							}
							phase = 3
						case 4:
							if m.active != tab || tab.source.text.Caret() != probe.use+1 {
								return
							}
							probeIndex++
							phase = 0
							if probeIndex == len(probes) {
								finish(nil)
							}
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
}

func TestNativeIDEProjectMemory(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native project lifetime check is opt-in")
	}
	const files = 320
	project := t.TempDir()
	var body strings.Builder
	for method := 0; method < 80; method++ {
		fmt.Fprintf(&body, " int get%d(int value) { return value + %d; }\n", method, method)
	}
	for i := 0; i < files; i++ {
		name := fmt.Sprintf("Service%d", i)
		if err := os.WriteFile(filepath.Join(project, name+".java"), []byte("class "+name+" {\n"+body.String()+"}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	store, err := openSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main := newEditorApp()
	store.attach(main)
	desktop := &editorDesktop{store: store}
	main.desktop = desktop
	stop := make(chan struct{})
	defer close(stop)
	var failure error
	type sample struct {
		languageResourceSample
		heap uint64
	}
	var samples [3][4]sample
	capture := func() sample {
		process := languageProcessResources(t)
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		return sample{process, mem.HeapAlloc}
	}
	err = app.RunApplication(func(application *app.Application) error {
		desktop.application = application
		if err := openEditorWindow(application, main); err != nil {
			return err
		}
		step, cycle := 0, 0
		var ide *editorApp
		var index weak.Pointer[javaSourceIndex]
		var closed weak.Pointer[editorApp]
		next, deadline := time.Now().Add(time.Second), time.Now().Add(50*time.Second)
		go func() {
			ticker := time.NewTicker(125 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					application.Post(func() {
						if step < 0 || time.Now().Before(next) {
							return
						}
						finish := func(err error) {
							failure, step = err, -1
							application.Quit()
						}
						if time.Now().After(deadline) {
							finish(fmt.Errorf("project memory test timed out at step %d", step))
							return
						}
						switch step {
						case 0:
							samples[cycle][0] = capture()
							ide = main.openIDE(false)
							if ide == nil {
								finish(fmt.Errorf("could not open IDE"))
								return
							}
						case 1:
							if ide.ide.restore != nil {
								return
							}
							ide.addProjects(project)
							ide.load(filepath.Join(project, "Service0.java"))
							ide.invalidator.Invalidate()
						case 2:
							java := &ide.ide.java
							if java.index == nil || len(java.index.files) != files || java.cacheJob != nil || java.cacheNext != nil {
								return
							}
							samples[cycle][1] = capture()
							index = weak.Make(java.index)
							ide.closeProjectTabsAndRemove(ide.workspace.project(project))
							ide.invalidator.Invalidate()
							next = time.Now().Add(2 * time.Second)
						case 3:
							if ide.workspace != nil || index.Value() != nil || len(ide.projectWatches) != 0 {
								finish(fmt.Errorf("removed project still has a live tree, source index or watch"))
								return
							}
							samples[cycle][2] = capture()
							closed = weak.Make(ide)
							desktop.close(ide, ide.nativeWindow.Close)
							ide = nil
							next = time.Now().Add(2 * time.Second)
						case 4:
							if desktop.ide != nil || closed.Value() != nil || len(store.windows) != 1 || main.nativeWindow.Closed() {
								finish(fmt.Errorf("closed IDE still reachable or main window closed in cycle %d", cycle+1))
								return
							}
							samples[cycle][3] = capture()
							cycle++
							if cycle == len(samples) {
								finish(nil)
								return
							}
							step = 0
							return
						}
						step++
					})
				}
			}
		}()
		return nil
	})
	if err != nil || failure != nil {
		t.Fatal(err, failure)
	}
	for cycle, stages := range samples {
		for i, stage := range []string{"editor only", "project indexed", "project removed", "IDE closed"} {
			s := stages[i]
			t.Logf("cycle %d %s: private %.1f MiB, working set %.1f MiB, Go heap %.1f MiB, children %v",
				cycle+1, stage, float64(s.Own)/(1<<20), float64(s.Working)/(1<<20), float64(s.heap)/(1<<20), s.Children)
		}
		if stages[1].Own == 0 || stages[3].Own >= stages[1].Own {
			t.Errorf("cycle %d did not release private memory", cycle+1)
		}
	}
}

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
	store.attach(text)
	desktop := &editorDesktop{store: store}
	text.desktop = desktop
	text.addProjects(project)
	text.load(file)
	done := make(chan struct{})
	defer close(done)
	var failure error
	finished := false
	err = app.RunApplication(func(application *app.Application) error {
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
							if err := peer.nativeWindow.SetSize(1120, 720); err != nil {
								finish(err)
								return
							}
							step++
						case 4:
							frame, ok := peer.nativeWindow.Frame()
							if ok && frame.Width >= 1118 && frame.Width <= 1122 {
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
