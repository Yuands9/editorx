package desktop

import (
	"os"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

func TestBallDockHotspotWithTaskbar(t *testing.T) {
	ball := Ball{placement: Placement{Edge: "bottom"}, screen: Rect{-1560, 0, 0, 1040}, work: Rect{-1560, 0, 0, 992},
		position: Point{-800, 938}, diameter: 54, dpi: 96}
	for _, point := range []Point{{-773, 1039}, {-773, 991}} {
		if !ball.atDockEdge(point) {
			t.Errorf("point %+v should reveal the bottom-docked ball", point)
		}
	}
	for _, point := range []Point{{-773, 1040}, {-830, 1039}, {-773, 968}} {
		if ball.atDockEdge(point) {
			t.Errorf("point %+v is outside the reveal area", point)
		}
	}
}

func TestNativeBallRecovery(t *testing.T) {
	if os.Getenv("TODOX_DESKTOP_TEST") != "1" {
		t.Skip("requires a Windows desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if setThreadDPI.Find() == nil {
		previous, _, _ := setThreadDPI.Call(^uintptr(3))
		defer setThreadDPI.Call(previous)
	}
	work := screenInfo(cursorPosition()).Work
	moved := make(chan Placement, 1)
	ball, err := NewBall(false, false, ParseBallAppearance("folded-ear", "c"),
		Placement{X: work.Left + 100, Y: work.Top + 100, Saved: true}, DockOptions{Opacity: 1, AutoHide: true},
		func(Action, Anchor) {}, func(placement Placement) { moved <- placement })
	if err != nil {
		t.Fatal(err)
	}
	defer ball.Close()
	ball.SetAppearance(false, ParseBallAppearance("ceramic-key", "d"))
	ball.SetDockOptions(DockOptions{Opacity: 100, AutoHide: true, DisableAnimation: true})
	ball.Show(true)
	ball.ResetPosition()
	select {
	case placement := <-moved:
		bounds, ok := windowBounds(ball.window)
		margin := work.Right - bounds.Right
		if !ok || !placement.Saved || placement.Edge != "" || placement.X != bounds.Left ||
			placement.Y != bounds.Top || margin <= 0 || margin >= bounds.Right-bounds.Left {
			t.Fatalf("recovery did not move the ball to the current screen's right edge: placement=%+v bounds=%+v work=%+v", placement, bounds, work)
		}
		result, _, _ := isWindowVisible.Call(ball.window)
		if result == 0 {
			t.Fatal("the recovered ball is hidden")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("recovery did not publish the new placement")
	}
}

func TestNativeBallDesktop(t *testing.T) {
	if os.Getenv("TODOX_DESKTOP_TEST") != "1" {
		t.Skip("requires an unlocked Windows desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if setThreadDPI.Find() == nil {
		previous, _, _ := setThreadDPI.Call(^uintptr(3))
		defer setThreadDPI.Call(previous)
	}
	getForeground := user32.NewProc("GetForegroundWindow")
	before, _, _ := getForeground.Call()
	work := screenInfo(Point{}).Work
	actions := make(chan Action, 8)
	ball, err := NewBall(true, false, BallAppearance{Material: BallPearl, Eyes: BallEyesArc}, Placement{X: work.Left + 100, Y: work.Top + 100, Saved: true}, DockOptions{Opacity: 100},
		func(action Action, _ Anchor) { actions <- action }, func(Placement) {})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if ball != nil {
			ball.Close()
		}
	}()
	var bounds Rect
	if ok, _, err := user32.NewProc("GetWindowRect").Call(ball.window, uintptr(unsafe.Pointer(&bounds))); ok == 0 {
		t.Fatal(err)
	}
	if after, _, _ := getForeground.Call(); after != before {
		t.Fatal("showing the floating ball changed the foreground window")
	}
	windowAt := user32.NewProc("WindowFromPoint")
	point := func(x, y int32) uintptr {
		window, _, _ := windowAt.Call(uintptr(uint64(uint32(x)) | uint64(uint32(y))<<32))
		return window
	}
	if point((bounds.Left+bounds.Right)/2, (bounds.Top+bounds.Bottom)/2) != ball.window {
		t.Fatal("ball center is not hit-testable")
	}
	if point(bounds.Left, bounds.Top) == ball.window {
		t.Fatal("transparent corner blocks the desktop")
	}
	activation, _, _ := user32.NewProc("SendMessageW").Call(ball.window, wmMouseActivate, 0, 0)
	if activation != maNoActivate {
		t.Fatal("ball does not reject mouse activation")
	}
	waitAction := func(expected Action) {
		t.Helper()
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		for {
			select {
			case action := <-actions:
				if action == expected {
					return
				}
			case <-timer.C:
				cursor := cursorPosition()
				t.Fatalf("ball did not dispatch action %d at cursor %+v (window %#x)", expected, cursor, point(cursor.X, cursor.Y))
			}
		}
	}
	var original Point
	getCursorPos.Call(uintptr(unsafe.Pointer(&original)))
	setCursor := user32.NewProc("SetCursorPos")
	center := Point{(bounds.Left + bounds.Right) / 2, (bounds.Top + bounds.Bottom) / 2}
	away := Point{bounds.Left - 15, bounds.Top - 15}
	defer func() {
		if actual := cursorPosition(); actual == away || actual == center {
			setCursor.Call(uintptr(original.X), uintptr(original.Y))
		}
	}()
	setCursor.Call(uintptr(center.X), uintptr(center.Y))
	waitAction(PreviewBall)
	setCursor.Call(uintptr(away.X), uintptr(away.Y))
	waitAction(LeaveBall)
	setCursor.Call(uintptr(center.X), uintptr(center.Y))
	waitAction(PreviewBall)
	if point(center.X, center.Y) != ball.window {
		t.Fatal("the floating ball did not receive the mouse")
	}
	client := uintptr(uint16(center.X-bounds.Left)) | uintptr(uint16(center.Y-bounds.Top))<<16
	send := user32.NewProc("SendMessageW")
	send.Call(ball.window, wmLeftDown, 1, client)
	send.Call(ball.window, wmLeftUp, 0, client)
	waitAction(TogglePanel)
	ball.Close()
	ball = nil

	moved := make(chan Placement, 1)
	docked, err := NewBall(true, false, BallAppearance{}, Placement{Edge: "right", Fraction: .4, Saved: true},
		DockOptions{Opacity: 100, AutoHide: true}, func(action Action, _ Anchor) { actions <- action }, func(placement Placement) { moved <- placement })
	if err != nil {
		t.Fatal(err)
	}
	defer docked.Close()
	visible := func() bool {
		result, _, _ := user32.NewProc("IsWindowVisible").Call(docked.window)
		return result != 0
	}
	var dockBounds Rect
	user32.NewProc("GetWindowRect").Call(docked.window, uintptr(unsafe.Pointer(&dockBounds)))
	body := Point{(dockBounds.Left + dockBounds.Right) / 2, (dockBounds.Top + dockBounds.Bottom) / 2}
	ballIsOut := func() bool { return point(body.X, body.Y) == docked.window }
	waitFor := func(want func() bool, message string) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for !want() && time.Now().Before(deadline) {
			time.Sleep(15 * time.Millisecond)
		}
		if !want() {
			t.Fatal(message)
		}
	}
	if !visible() || !ballIsOut() {
		t.Fatal("saved docked ball did not briefly show up on startup")
	}
	waitFor(func() bool { return !ballIsOut() }, "docked ball did not retract after the startup reveal")
	edge := Point{dockBounds.Right - max(2, (dockBounds.Right-dockBounds.Left)*3/54), body.Y}
	if !visible() || point(edge.X, edge.Y) != docked.window {
		t.Fatal("the retracted ball did not leave a discoverable edge handle")
	}
	defer func() {
		if cursorPosition() == edge {
			setCursor.Call(uintptr(original.X), uintptr(original.Y))
		}
	}()
	setCursor.Call(uintptr(edge.X), uintptr(edge.Y))
	waitAction(PreviewBall)
	if !ballIsOut() || !docked.ContainsCursor() {
		t.Fatal("edge hotspot did not show the ball and keep its preview active")
	}
	away = Point{dockBounds.Left - 30, dockBounds.Top}
	setCursor.Call(uintptr(away.X), uintptr(away.Y))
	waitAction(LeaveBall)
	waitFor(func() bool { return !ballIsOut() }, "docked ball did not retract after leaving the edge")
	docked.Show(false)
	waitFor(func() bool { return !visible() }, "disabling the floating ball did not remove its edge handle")
	docked.Show(true)
	waitFor(ballIsOut, "turning the floating ball back on did not reveal it")
	waitFor(func() bool { return !ballIsOut() }, "re-enabled ball stopped auto-hiding")
	docked.SetDockOptions(DockOptions{Opacity: 1})
	waitFor(ballIsOut, "a 1% opacity ball should remain clickable with auto-hide off")
	docked.SetDockOptions(DockOptions{Opacity: 100, AutoHide: true})
	waitFor(func() bool { return !ballIsOut() }, "switching auto-hide back on did not restore the handle")
	docked.ResetPosition()
	select {
	case placement := <-moved:
		if !placement.Saved || placement.Edge != "" || placement.X >= dockBounds.Left {
			t.Fatalf("reset did not persist a visible, undocked position: %+v", placement)
		}
		size := dockBounds.Right - dockBounds.Left
		if point(placement.X+size/2, placement.Y+size/2) != docked.window {
			t.Fatal("reset did not show the ball at the new position")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("reset did not publish the new position")
	}
}
