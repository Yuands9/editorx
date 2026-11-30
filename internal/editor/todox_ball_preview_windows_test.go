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
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func TestTodoXPreviewStaysBesideBallOnSecondMonitor(t *testing.T) {
	anchor := tododesktop.Anchor{
		Bounds: tododesktop.Rect{Left: -170, Top: 120, Right: -62, Bottom: 228},
		Work:   tododesktop.Rect{Left: -1920, Top: 0, Right: 0, Bottom: 1050}, DPI: 192,
	}
	bounds := todoXPreviewBounds(anchor, 472, 112, false)
	if bounds.Right != anchor.Bounds.Right || bounds.Top != anchor.Bounds.Bottom+12 {
		t.Fatalf("preview should align under the right-side ball: %+v", bounds)
	}
	anchor.Bounds.Top, anchor.Bounds.Bottom = 922, 1030
	bounds = todoXPreviewBounds(anchor, 472, 112, false)
	if bounds.Right != anchor.Bounds.Right || bounds.Bottom != anchor.Bounds.Top-12 {
		t.Fatalf("preview should open above a ball near the bottom edge: %+v", bounds)
	}
}

func TestTodoXPreviewMenuAlignment(t *testing.T) {
	anchor := tododesktop.Anchor{
		Bounds: tododesktop.Rect{Left: -500, Top: 120, Right: -28, Bottom: 232},
		Work:   tododesktop.Rect{Left: -1920, Top: 0, Right: 0, Bottom: 1050}, DPI: 192,
	}
	width, height := int32(todoXPreviewMenuWidth*2), int32(todoXPreviewMenuHeight*2)
	bounds := todoXPreviewBounds(anchor, width, height, true)
	if bounds.Right != anchor.Bounds.Right-14 || bounds.Top != anchor.Bounds.Bottom+10 {
		t.Fatalf("menu should align under the right edge of the card: %+v", bounds)
	}
	anchor.Bounds.Top, anchor.Bounds.Bottom = 800, 912
	bounds = todoXPreviewBounds(anchor, width, height, true)
	if bounds.Right != anchor.Bounds.Right-14 || bounds.Bottom != anchor.Bounds.Top-10 {
		t.Fatalf("menu should open above a card near the bottom edge: %+v", bounds)
	}
}

func TestTodoXPreviewMenuRowsAndDeleteConfirmation(t *testing.T) {
	task := todo.Task{ID: 1, Title: "整理发布清单", StepCount: 1}
	preview := todoXBallPreview{theme: editorTheme(), tasks: []todo.Task{task}}
	menu := &todoXPreviewMenu{taskID: task.ID}
	d := &editorDesktop{}
	session := todoXPreviewTestPage(t, todoXPreviewMenuWidth, todoXPreviewMenuHeight, 2, &preview.theme,
		func(c ui.C) { d.todoXPreviewMenuView(c, &preview, menu) })
	var previous gfx.Rect
	for _, label := range []string{"完成", "加急", "查看步骤", "搁置", "删除"} {
		row, err := session.Locate("button:" + label)
		if err != nil {
			t.Fatal(err)
		}
		if row.Bounds.Height != 31 || row.Bounds.Bottom() > todoXPreviewMenuHeight ||
			previous.Width != 0 && (row.Bounds.X != previous.X || row.Bounds.Width != previous.Width || row.Bounds.Y < previous.Bottom()) {
			t.Fatalf("misaligned menu row %s: %+v", label, row.Bounds)
		}
		previous = row.Bounds
	}
	for _, label := range session.Snapshot().Texts {
		if label.Value == "删除" && label.Style.Color != preview.theme.Danger {
			t.Fatal("delete text should use the danger color")
		}
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		if err := session.Screenshot(filepath.Join(output, "TodoX-More-Menu.png")); err != nil {
			t.Fatal(err)
		}
	}
	if err := session.ClickLabel("button:删除"); err != nil || !menu.confirmDelete {
		t.Fatalf("delete did not show its confirmation: %v", err)
	}
	if err := session.ClickLabel("button:取消"); err != nil || menu.confirmDelete {
		t.Fatalf("cancel did not return to the menu: %v", err)
	}
}

func TestTodoXPreviewActionsStayVisibleBesideLongTitle(t *testing.T) {
	task := todo.Task{ID: 1, Title: strings.Repeat("很长的待办任务名称", 12), StepCount: 1, State: todo.Pending, Due: "2030-12-09"}
	stage := todo.Stage{ID: 1}
	preview := todoXBallPreview{theme: editorTheme(), tasks: []todo.Task{task}, snapshot: &todoXSnapshot{stages: []todo.Stage{stage}}}
	d := &editorDesktop{}
	session := todoXPreviewTestPage(t, 236, 56, 2, &preview.theme, func(c ui.C) { d.todoXPreviewView(c, &preview) })
	start, err := session.Locate("button:开始任务")
	if err != nil {
		t.Fatal(err)
	}
	more, err := session.Locate("button:更多任务操作")
	if err != nil {
		t.Fatal(err)
	}
	title, err := session.Locate("button:" + task.Title)
	if err != nil {
		t.Fatal(err)
	}
	if title.Bounds.Right() > start.Bounds.X || start.Bounds.Right() > more.Bounds.X || more.Bounds.Right() > 236 ||
		start.Bounds.Width < 20 || more.Bounds.Width < 20 || start.Bounds.Y != more.Bounds.Y {
		t.Fatalf("title and actions overlap or clip: %v %v %v", title.Bounds, start.Bounds, more.Bounds)
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		if err := session.Screenshot(filepath.Join(output, "TodoX-Floating-Long-Title.png")); err != nil {
			t.Fatal(err)
		}
	}
}

func todoXPreviewTestPage(t *testing.T, width, height int, scale float64, theme *gfx.Theme, view func(ui.C)) *headless.Session {
	t.Helper()
	page := ui.NewPage(ui.PageConfig{View: view, Theme: theme, Styles: &editorControlStyles})
	session, err := headless.Open(ui.Configure(page, app.Config{Width: width, Height: height}), nil, headless.Options{Scale: scale})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	return session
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
