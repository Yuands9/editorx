package editor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/app"

	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func TestNativeFloatingBallActionsAfterDialog(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("requires a Windows desktop")
	}
	title := fmt.Sprintf("EditorX floating ball message test %d", os.Getpid())
	name, _ := syscall.UTF16PtrFromString(title)
	var completed []string
	err := app.RunApplication(func(application *app.Application) error {
		window, err := ui.OpenWindow(application, app.Config{Title: title + " host", Width: 240, Height: 120},
			ui.PageConfig{View: func(c ui.C) { ui.Text(c, title) }})
		if err != nil {
			return err
		}
		done := make(chan struct{})
		defer close(done)
		go func() {
			ticker := time.NewTicker(10 * time.Millisecond)
			defer ticker.Stop()
			for {
				dialog, _, _ := editorUser.NewProc("FindWindowW").Call(0, uintptr(unsafe.Pointer(name)))
				if dialog != 0 {
					application.Post(func() { completed = append(completed, "hover") })
					editorUser.NewProc("PostMessageW").Call(dialog, 0x0010, 0, 0)
					return
				}
				select {
				case <-done:
					return
				case <-ticker.C:
				}
			}
		}()
		if result, _, err := editorUser.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), 0); result == 0 {
			return err
		}
		application.Post(func() {
			completed = append(completed, "click")
			window.Close()
		})
		time.AfterFunc(2*time.Second, window.Close)
		return nil
	})
	if err != nil || strings.Join(completed, ",") != "hover,click" {
		t.Fatalf("floating ball UI callbacks after a native dialog: %v, %v", completed, err)
	}
}

func TestNativeTodoXBallPreview(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native floating card check is opt-in")
	}
	scale, err := strconv.Atoi(os.Getenv("VIVA_SCALE"))
	if err != nil || scale < 1 {
		scale = 1
		t.Setenv("VIVA_SCALE", "1")
	}
	title := strings.Repeat("很长的待办任务名称", 12)
	fixture := todo.Task{ID: 1, Title: title, State: todo.Pending, StepCount: 1}
	card := todoXBallPreview{theme: editorTheme(), tasks: []todo.Task{fixture}, snapshot: &todoXSnapshot{stages: []todo.Stage{{ID: 1}}}}
	d := &editorDesktop{store: &sessionStore{directory: t.TempDir()}}
	anchor := tododesktop.Anchor{
		Bounds: tododesktop.Rect{Left: 70, Top: 70, Right: 128, Bottom: 128},
		Work:   tododesktop.Rect{Right: 1100, Bottom: 720}, DPI: 96,
	}
	width, height := todoXPreviewSize(anchor, 1)
	cardSession := todoXPreviewTestPage(t, width, height, float64(scale), &card.theme, func(c ui.C) { d.todoXPreviewView(c, &card) })
	menuSession := todoXPreviewTestPage(t, todoXPreviewMenuWidth, todoXPreviewMenuHeight, float64(scale), &card.theme, func(c ui.C) {
		d.todoXPreviewMenuView(c, &card, &todoXPreviewMenu{taskID: fixture.ID})
	})
	pointFor := func(session *headless.Session, label string) uintptr {
		t.Helper()
		hit, err := session.Locate("button:" + label)
		if err != nil {
			t.Fatal(err)
		}
		x, y := uint16((hit.Bounds.X+hit.Bounds.Width/2)*float32(scale)), uint16((hit.Bounds.Y+hit.Bounds.Height/2)*float32(scale))
		return uintptr(uint32(x) | uint32(y)<<16)
	}
	primary := pointFor(cardSession, "开始任务")
	more := pointFor(cardSession, "更多任务操作")
	urgent := pointFor(menuSession, "加急")

	t.Setenv("LOCALAPPDATA", t.TempDir())
	d.todoWorkbench.directory = filepath.Join(d.store.directory, embeddedTodoXDirectory)
	mainWindow := newIDEEditorApp()
	d.store.attach(mainWindow)
	d.preferences, err = readApplicationPreferences(d.store.directory)
	if err != nil || d.preferences.TodoXEnabled || !d.preferences.TodoXFloatingBall {
		t.Fatalf("TodoX startup defaults: %+v, %v", d.preferences, err)
	}
	d.preferences.TodoXEnabled = true
	d.preferences.OpenMode = ideOpenMode
	d.configureWindow(mainWindow)
	d.lastActive = mainWindow
	defer d.todoWorkbench.close()
	done := make(chan struct{})
	defer close(done)
	var failure error
	var complete bool
	err = app.RunApplication(func(application *app.Application) error {
		d.application = application
		if err := openEditorWindow(application, mainWindow); err != nil {
			return err
		}
		finish := func(err error) {
			failure, complete = err, true
			d.closeTodoXBall()
			application.Quit()
		}
		d.submitTodoX(func(_ context.Context, store *todo.Store) error {
			_, err := store.Save(todo.Task{Title: title, Steps: []todo.Step{{Title: "下一阶段"}}}, time.Now())
			return err
		}, func(err error) {
			if err != nil {
				finish(err)
			}
		})
		ballClass, _ := syscall.UTF16PtrFromString("TodoX.FloatingBall")
		previewTitle, _ := syscall.UTF16PtrFromString(todoXPreviewTitle)
		menuTitle, _ := syscall.UTF16PtrFromString(todoXPreviewMenuTitle)
		findWindow := editorUser.NewProc("FindWindowW")
		isVisible := editorUser.NewProc("IsWindowVisible")
		foreground := editorUser.NewProc("GetForegroundWindow")
		post := editorUser.NewProc("PostMessageW")
		click := func(window, point uintptr) {
			down, _, _ := post.Call(window, 0x0201, 1, point)
			up, _, _ := post.Call(window, 0x0202, 0, point)
			if down == 0 || up == 0 {
				finish(fmt.Errorf("could not click floating window"))
			}
		}
		deadline := time.Now().Add(12 * time.Second)
		var ballWindow uintptr
		phase := 0
		go func() {
			ticker := time.NewTicker(25 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					application.Post(func() {
						if complete {
							return
						}
						if time.Now().After(deadline) {
							finish(fmt.Errorf("floating card phase %d did not settle (preview=%t): %s, %v", phase, d.todoDesktop.preview != nil, d.todoDesktop.problem, d.todoWorkbench.problem))
							return
						}
						if d.todoDesktop.ball == nil {
							return
						}
						window, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(previewTitle)))
						visible, _, _ := isVisible.Call(window)
						task := d.todoWorkbench.current.tasks[0]
						// The isolated desktop sends native button messages without moving the system cursor.
						if preview := d.todoDesktop.preview; phase >= 5 && preview != nil {
							preview.lastInside = time.Now()
						}
						switch phase {
						case 0:
							ballWindow, _, _ = findWindow.Call(uintptr(unsafe.Pointer(ballClass)), 0)
							if ballWindow != 0 {
								d.handleTodoXBall(tododesktop.PreviewBall, anchor)
								phase++
							}
						case 1:
							if visible != 0 {
								mainWindow.setTodoXDesktopPreferences(false, false)
								if d.todoDesktop.preview != nil || d.todoDesktop.ballVisible {
									finish(fmt.Errorf("hiding the ball kept a preview open"))
									return
								}
								phase++
							}
						case 2:
							if visible, _, _ := isVisible.Call(ballWindow); visible == 0 {
								mainWindow.setTodoXDesktopPreferences(false, true)
								phase++
							}
						case 3:
							if visible, _, _ := isVisible.Call(ballWindow); visible != 0 {
								before, _, _ := foreground.Call()
								d.handleTodoXBall(tododesktop.PreviewBall, anchor)
								if after, _, _ := foreground.Call(); after != before {
									finish(fmt.Errorf("reopened preview stole the foreground"))
									return
								}
								phase++
							}
						case 4:
							if visible != 0 && time.Since(d.todoDesktop.preview.lastInside) >= 100*time.Millisecond {
								style, _, _ := editorUser.NewProc("GetWindowLongPtrW").Call(window, ^uintptr(19))
								if style&0x08000000 == 0 {
									finish(fmt.Errorf("floating preview activates on click"))
									return
								}

								bounds, found := tododesktop.CurrentThreadWindowBounds(todoXPreviewTitle)
								if !found || bounds.Left != anchor.Bounds.Left || bounds.Top != anchor.Bounds.Bottom+6 {
									finish(fmt.Errorf("native card opened at %+v instead of directly below the ball", bounds))
									return
								}
								if err := todoXCheckNativeCardBounds(window, width*scale, height*scale, primary, more); err != nil {
									finish(err)
									return
								}
								click(window, primary)
								phase++
							}
						case 5:
							if task.State == todo.Active {
								if visible == 0 {
									finish(fmt.Errorf("preview closed before opening More"))
									return
								}
								click(window, more)
								phase++
							}
						case 6:
							if menuWindow, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(menuTitle))); menuWindow != 0 {
								cardBounds, cardFound := tododesktop.CurrentThreadWindowBounds(todoXPreviewTitle)
								menuBounds, menuFound := tododesktop.CurrentThreadWindowBounds(todoXPreviewMenuTitle)
								if !cardFound || !menuFound || menuBounds.Top != cardBounds.Bottom+int32(5*scale) ||
									menuBounds.Right != cardBounds.Right-int32(7*scale) {
									finish(fmt.Errorf("More menu is misplaced: card=%+v menu=%+v", cardBounds, menuBounds))
									return
								}
								if err := todoXCheckNativeCardBounds(menuWindow, todoXPreviewMenuWidth*scale, todoXPreviewMenuHeight*scale, urgent); err != nil {
									finish(err)
									return
								}
								click(menuWindow, urgent)
								phase++
							}
						case 7:
							if task.Urgent {
								click(window, primary)
								phase++
							}

						case 8:
							if task.DoneStepCount == 1 {
								d.submitTodoX(func(_ context.Context, store *todo.Store) error {
									_, err := store.Save(todo.Task{Title: "第二条待办"}, time.Now())
									return err
								}, nil)
								phase++
							}
						case 9:
							if len(d.todoWorkbench.current.tasks) == 2 {
								resizedWidth, resizedHeight := todoXPreviewSize(anchor, 2)
								if err := todoXCheckNativeCardBounds(window, resizedWidth*scale, resizedHeight*scale); err != nil {
									finish(err)
									return
								}
								preferences := d.preferences
								preferences.TodoXEnabled = false
								if !mainWindow.persistAllApplicationSettings(preferences) || d.todoDesktop.ball != nil ||
									d.todoDesktop.preview != nil || d.todoWorkbench.database != nil {
									finish(fmt.Errorf("turning off TodoX kept native resources open"))
									return
								}
								preferences.TodoXEnabled = true
								if !mainWindow.persistAllApplicationSettings(preferences) {
									finish(fmt.Errorf("could not re-enable TodoX"))
									return
								}
								phase++
							}
						case 10:
							if len(d.todoWorkbench.current.tasks) == 2 && d.todoDesktop.ballVisible {
								finish(nil)
							}
						}
					})
				}
			}
		}()
		return nil
	})
	if err != nil || failure != nil || !complete {
		t.Fatalf("native floating card: %v, %v", err, failure)
	}
}

func todoXCheckNativeCardBounds(window uintptr, width, height int, points ...uintptr) error {
	var client tododesktop.Rect
	editorUser.NewProc("GetClientRect").Call(window, uintptr(unsafe.Pointer(&client)))
	if int(client.Right) != width || int(client.Bottom) != height {
		return fmt.Errorf("native card client is %dx%d px, want %dx%d", client.Right, client.Bottom, width, height)
	}
	gdi := syscall.NewLazyDLL("gdi32.dll")
	region, _, _ := gdi.NewProc("CreateRectRgn").Call(0, 0, 0, 0)
	defer gdi.NewProc("DeleteObject").Call(region)
	if kind, _, _ := editorUser.NewProc("GetWindowRgn").Call(window, region); kind == 0 {
		return fmt.Errorf("native card has no rounded region")
	}
	contains := gdi.NewProc("PtInRegion")
	for _, point := range points {
		if inside, _, _ := contains.Call(region, uintptr(uint16(point)), uintptr(uint16(point>>16))); inside == 0 {
			return fmt.Errorf("native region cuts off action at (%d,%d)", uint16(point), uint16(point>>16))
		}
	}
	return nil
}
