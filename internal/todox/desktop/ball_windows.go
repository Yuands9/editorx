package desktop

import (
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var user32 = windows.NewLazySystemDLL("user32.dll")
var gdi32 = windows.NewLazySystemDLL("gdi32.dll")
var kernel32 = windows.NewLazySystemDLL("kernel32.dll")

var ballsByThread sync.Map

// Windows retains Go callback thunks for the lifetime of the process.
// Reuse one thunk so toggling the floating ball releases each old instance.
var ballWindowCallback = sync.OnceValue(func() uintptr {
	return windows.NewCallback(func(window uintptr, message uint32, w, l uintptr) uintptr {
		if ball, found := ballsByThread.Load(windows.GetCurrentThreadId()); found {
			return ball.(*Ball).windowProc(window, message, w, l)
		}
		result, _, _ := defaultWindowProc.Call(window, uintptr(message), w, l)
		return result
	})
})

var (
	registerClass       = user32.NewProc("RegisterClassExW")
	unregisterClass     = user32.NewProc("UnregisterClassW")
	createWindow        = user32.NewProc("CreateWindowExW")
	destroyWindow       = user32.NewProc("DestroyWindow")
	defaultWindowProc   = user32.NewProc("DefWindowProcW")
	getMessage          = user32.NewProc("GetMessageW")
	dispatchMessage     = user32.NewProc("DispatchMessageW")
	postMessage         = user32.NewProc("PostMessageW")
	postQuitMessage     = user32.NewProc("PostQuitMessage")
	showWindow          = user32.NewProc("ShowWindow")
	setWindowPos        = user32.NewProc("SetWindowPos")
	setThreadDPI        = user32.NewProc("SetThreadDpiAwarenessContext")
	getDPI              = user32.NewProc("GetDpiForWindow")
	monitorFromPoint    = user32.NewProc("MonitorFromPoint")
	enumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	getMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	getCursorPos        = user32.NewProc("GetCursorPos")
	windowFromPoint     = user32.NewProc("WindowFromPoint")
	loadCursor          = user32.NewProc("LoadCursorW")
	setCapture          = user32.NewProc("SetCapture")
	releaseCapture      = user32.NewProc("ReleaseCapture")
	getAsyncKeyState    = user32.NewProc("GetAsyncKeyState")
	setTimer            = user32.NewProc("SetTimer")
	killTimer           = user32.NewProc("KillTimer")
	updateLayeredWindow = user32.NewProc("UpdateLayeredWindow")
	createDC            = gdi32.NewProc("CreateCompatibleDC")
	deleteDC            = gdi32.NewProc("DeleteDC")
	createDIB           = gdi32.NewProc("CreateDIBSection")
	selectObject        = gdi32.NewProc("SelectObject")
	deleteObject        = gdi32.NewProc("DeleteObject")
)

const (
	wmDestroy        = 0x0002
	wmMouseActivate  = 0x0021
	wmNCHitTest      = 0x0084
	wmClose          = 0x0010
	wmSettingChange  = 0x001a
	wmTimeChange     = 0x001e
	wmDisplayChange  = 0x007e
	wmTimer          = 0x0113
	wmMouseMove      = 0x0200
	wmLeftDown       = 0x0201
	wmLeftUp         = 0x0202
	wmRightUp        = 0x0205
	wmPowerBroadcast = 0x0218
	wmDPIChanged     = 0x02e0
	wmVisibility     = 0x8001
	wmAccent         = 0x8002
	wmAppearance     = 0x8003
	wmPreviewGaze    = 0x8004
	wmFaceReaction   = 0x8005
	wmDockOptions    = 0x8006
	wmResetPosition  = 0x8007

	wsPopup               = 0x80000000
	wsExTopmost           = 0x00000008
	wsExToolWindow        = 0x00000080
	wsExLayered           = 0x00080000
	wsExNoActivate        = 0x08000000
	swpNoSize             = 0x0001
	swpNoZOrder           = 0x0004
	swpNoActivate         = 0x0010
	swShowNoActivate      = 4
	maNoActivate          = 3
	monitorDefaultNearest = 2
	ulwAlpha              = 2
	ballSurfaceSize       = 54
)

type Point struct{ X, Y int32 }
type Rect struct{ Left, Top, Right, Bottom int32 }

type Placement struct {
	X, Y     int32
	Edge     string
	Fraction float64
	Monitor  string
	Saved    bool
}

type Anchor struct {
	Bounds Rect
	Work   Rect
	DPI    int32
}

type Action int

const (
	TogglePanel Action = iota + 1
	NewTask
	OpenWorkbench
	ToggleFocus
	HideBall
	ClockChanged
	PreviewBall
	LeaveBall
	DragBall
	BallContextMenu
)

type Ball struct {
	window                                      uintptr
	closed                                      chan struct{}
	onAction                                    func(Action, Anchor)
	onMove                                      func(Placement)
	placement                                   Placement
	position                                    Point
	work, screen                                Rect
	dock                                        DockOptions
	retracted, pointerTimer, previewRequested   bool
	waitEdgeExit                                bool
	pointerInside                               atomic.Bool
	hoverAt, hideAt                             time.Time
	surface                                     ballSurface
	diameter, dpi                               int32
	visible, hover, pressing, dragging, focused bool
	light                                       bool
	appearance                                  BallAppearance
	previewTracking                             bool
	animation                                   ballAnimation
	pressPoint, pressPosition                   Point
}

type windowClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	Menu, ClassName                    *uint16
	SmallIcon                          uintptr
}

type message struct {
	HWND    uintptr
	ID      uint32
	W, L    uintptr
	Time    uint32
	Point   Point
	Private uint32
}

type monitorInfo struct {
	Size          uint32
	Monitor, Work Rect
	Flags         uint32
	Device        [32]uint16
}

type bitmapInfo struct {
	Size                    uint32
	Width, Height           int32
	Planes, Bits            uint16
	Compression, ImageSize  uint32
	XPixels, YPixels        int32
	Colors, ImportantColors uint32
}

func NewBall(visible, light bool, appearance BallAppearance, placement Placement, dock DockOptions, onAction func(Action, Anchor), onMove func(Placement)) (*Ball, error) {
	ball := &Ball{closed: make(chan struct{}), placement: placement, onAction: onAction, onMove: onMove,
		visible: visible, light: light, appearance: appearance, dock: dock}
	if ball.dock.Opacity == 0 {
		ball.dock.Opacity = 100
	}
	ready := make(chan error, 1)
	go ball.run(ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	return ball, nil
}

func (ball *Ball) run(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(ball.closed)
	defer ball.surface.close()
	if setThreadDPI.Find() == nil {
		setThreadDPI.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2.
	}
	instance, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	className := windows.StringToUTF16Ptr("TodoX.FloatingBall")
	cursor, _, _ := loadCursor.Call(0, 32649) // IDC_HAND.
	thread := windows.GetCurrentThreadId()
	ballsByThread.Store(thread, ball)
	defer ballsByThread.Delete(thread)
	class := windowClass{Proc: ballWindowCallback(), Instance: instance, Cursor: cursor, ClassName: className}
	class.Size = uint32(unsafe.Sizeof(class))
	if ok, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class))); ok == 0 {
		ready <- fmt.Errorf("注册浮球窗口：%w", err)
		return
	}
	defer unregisterClass.Call(uintptr(unsafe.Pointer(className)), instance)
	ball.dpi, ball.diameter = 96, ballSurfaceSize
	work := screenInfo(Point{ball.placement.X, ball.placement.Y}).Work
	ball.position = Point{work.Right - ball.diameter - 8, work.Top + (work.Bottom-work.Top)/3}
	if ball.placement.Saved {
		ball.position = clampPoint(Point{ball.placement.X, ball.placement.Y}, work, ball.diameter)
	}
	window, _, err := createWindow.Call(wsExTopmost|wsExToolWindow|wsExLayered|wsExNoActivate,
		uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("TodoX 桌面浮球"))), wsPopup,
		uintptr(ball.position.X), uintptr(ball.position.Y), uintptr(ball.diameter), uintptr(ball.diameter), 0, 0, instance, 0)
	if window == 0 {
		ready <- fmt.Errorf("创建浮球窗口：%w", err)
		return
	}
	ball.window = window
	if getDPI.Find() == nil {
		if dpi, _, _ := getDPI.Call(window); dpi != 0 {
			ball.dpi = int32(dpi)
		}
	}
	ball.diameter = ball.scale(ballSurfaceSize)
	ball.restorePosition()
	if err := ball.paint(); err != nil {
		destroyWindow.Call(window)
		ready <- err
		return
	}
	if ball.visible {
		now := time.Now()
		ball.hideAt = now.Add(ballRevealDelay)
		ball.updateDockVisibility(now)
		showWindow.Call(window, swShowNoActivate)
		ball.animate(now)
	}
	ready <- nil
	var msg message
	for {
		result, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(result) <= 0 {
			return
		}
		dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func (ball *Ball) Show(visible bool) {
	var value uintptr
	if visible {
		value = 1
	}
	postMessage.Call(ball.window, wmVisibility, value, 0)
}

func (ball *Ball) ResetPosition() {
	postMessage.Call(ball.window, wmResetPosition, 0, 0)
}

func (ball *Ball) Focus(active bool) {
	var value uintptr
	if active {
		value = 1
	}
	postMessage.Call(ball.window, wmAccent, value, 0)
}

func (ball *Ball) SetAppearance(light bool, appearance BallAppearance) {
	value := uintptr(appearance.Material) << 1
	if light {
		value |= 1
	}
	postMessage.Call(ball.window, wmAppearance, value, uintptr(appearance.Eyes))
}

func (ball *Ball) TrackPreview(active bool) {
	var value uintptr
	if active {
		value = 1
	}
	postMessage.Call(ball.window, wmPreviewGaze, value, 0)
}

func (ball *Ball) React(reaction BallReaction) {
	postMessage.Call(ball.window, wmFaceReaction, uintptr(reaction), 0)
}

// ContainsCursor uses the floating ball's native hit area.
func (ball *Ball) ContainsCursor() bool {
	return ball.pointerInside.Load() || ball.hitByCursor()
}

func (ball *Ball) hitByCursor() bool {
	point := cursorPosition()
	window, _, _ := windowFromPoint.Call(uintptr(uint64(uint32(point.X)) | uint64(uint32(point.Y))<<32))
	return window == ball.window
}

func (ball *Ball) Close() {
	postMessage.Call(ball.window, wmClose, 0, 0)
	<-ball.closed
}

func (ball *Ball) windowProc(window uintptr, id uint32, w, l uintptr) uintptr {
	if ball.window == 0 {
		result, _, _ := defaultWindowProc.Call(window, uintptr(id), w, l)
		return result
	}
	switch id {
	case wmNCHitTest:
		point := Point{int32(int16(l)), int32(int16(l >> 16))}
		if ball.retracted {
			if ball.atDockEdge(point) {
				return 1
			}
			return ^uintptr(0)
		}
		center := float64(ball.diameter) / 2
		face := ball.animation.frame
		radius := (ballRadius + face.growth) * center
		x := (float64(point.X-ball.position.X) + .5 - center) / radius
		y := (float64(point.Y-ball.position.Y) + .5 - center*(1-ballCenterOffset-ballLiftFactor*face.up)) / radius
		if (1-math.Hypot(x, y))*radius < -.5 {
			return ^uintptr(0) // HTTRANSPARENT, including the shadow.
		}
		return 1 // HTCLIENT
	case wmMouseActivate:
		return maNoActivate
	case wmMouseMove:
		if ball.pressing {
			ball.drag(cursorPosition())
			return 0
		}
		ball.updatePointer(time.Now())
		return 0
	case wmLeftDown:
		if ball.retracted {
			ball.waitEdgeExit = false
			ball.updatePointer(time.Now())
		}
		ball.pressing, ball.dragging = true, false
		ball.pressPoint, ball.pressPosition = cursorPosition(), ball.position
		setCapture.Call(window)
		setTimer.Call(window, 1, 16, 0)
		ball.animate(time.Now())
		return 0
	case wmTimer:
		if w == ballPointerTimer {
			ball.updatePointer(time.Now())
			return 0
		}
		if w == ballFaceTimer {
			ball.animate(time.Now())
			return 0
		}
		if w == 1 && ball.pressing {
			state, _, _ := getAsyncKeyState.Call(1)
			ball.drag(cursorPosition())
			if state&0x8000 == 0 {
				ball.release()
			}
		}
		return 0
	case wmLeftUp:
		if ball.pressing {
			ball.drag(cursorPosition())
		}
		ball.release()
		return 0
	case wmRightUp:
		ball.onAction(BallContextMenu, ball.anchor())
		return 0
	case wmDPIChanged:
		ball.dpi = int32(w & 0xffff)
		ball.diameter = ball.scale(ballSurfaceSize)
		if !ball.dragging {
			ball.restorePosition()
		}
		_ = ball.paint()
		return 0
	case wmDisplayChange, wmSettingChange:
		if !ball.dragging {
			ball.restorePosition()
		}
		return 0
	case wmTimeChange, wmPowerBroadcast:
		if id == wmTimeChange || w == 0x12 || w == 7 {
			ball.onAction(ClockChanged, ball.anchor())
		}
		return 1
	case wmVisibility:
		if ball.visible == (w != 0) {
			return 0
		}
		ball.visible = w != 0
		ball.waitEdgeExit = false
		now := time.Now()
		if ball.visible {
			ball.hideAt = now.Add(ballRevealDelay)
			ball.restorePosition()
			_ = ball.paint()
			ball.updateDockVisibility(now)
			showWindow.Call(window, swShowNoActivate)
			ball.updatePointer(now)
		} else {
			if ball.pressing {
				releaseCapture.Call()
				killTimer.Call(window, 1)
				ball.pressing, ball.dragging = false, false
			}
			ball.hover, ball.previewTracking, ball.retracted, ball.previewRequested = false, false, false, false
			ball.hoverAt = time.Time{}
			ball.pointerInside.Store(false)
			ball.stopPointerTimer()
			showWindow.Call(window, 0)
		}
		ball.animate(now)
		return 0
	case wmAccent:
		ball.focused = w != 0
		ball.animate(time.Now())
		_ = ball.paint()
		return 0
	case wmAppearance:
		light := w&1 != 0
		appearance := BallAppearance{Material: BallMaterial(w >> 1), Eyes: BallEyes(l)}
		if ball.light != light || ball.appearance != appearance {
			ball.light, ball.appearance = light, appearance
			_ = ball.paint()
		}
		return 0
	case wmPreviewGaze:
		ball.previewTracking = w != 0 && ball.visible
		ball.updateDockVisibility(time.Now())
		ball.animate(time.Now())
		return 0
	case wmDockOptions:
		ball.dock = DockOptions{Opacity: int(w), AutoHide: l&1 != 0, DisableAnimation: l&2 != 0}
		now := time.Now()
		ball.updateDockVisibility(now)
		ball.animate(now)
		_ = ball.paint()
		return 0
	case wmResetPosition:
		ball.resetPosition()
		return 0
	case wmFaceReaction:
		ball.react(BallReaction(w))
		return 0
	case wmClose:
		destroyWindow.Call(window)
		return 0
	case wmDestroy:
		postQuitMessage.Call(0)
		return 0
	}
	result, _, _ := defaultWindowProc.Call(window, uintptr(id), w, l)
	return result
}

func (ball *Ball) scale(value int32) int32 { return (value*ball.dpi + 48) / 96 }

func cursorPosition() Point {
	var point Point
	getCursorPos.Call(uintptr(unsafe.Pointer(&point)))
	return point
}

func screenInfo(point Point) monitorInfo {
	coordinates := uintptr(uint64(uint32(point.X)) | uint64(uint32(point.Y))<<32)
	monitor, _, _ := monitorFromPoint.Call(coordinates, monitorDefaultNearest)
	fallback := Rect{0, 0, 1024, 768}
	info := monitorInfo{Monitor: fallback, Work: fallback}
	fillMonitorInfo(monitor, &info)
	return info
}

func fillMonitorInfo(handle uintptr, info *monitorInfo) bool {
	info.Size = uint32(unsafe.Sizeof(*info))
	ok, _, _ := getMonitorInfo.Call(handle, uintptr(unsafe.Pointer(info)))
	return ok != 0
}

type monitorLookup struct {
	name string
	info monitorInfo
}

var matchMonitor = windows.NewCallback(func(handle, _ uintptr, _ *Rect, lookup *monitorLookup) uintptr {
	var info monitorInfo
	if fillMonitorInfo(handle, &info) && windows.UTF16ToString(info.Device[:]) == lookup.name {
		lookup.info = info
		return 0
	}
	return 1
})

func placementScreen(point Point, name string) monitorInfo {
	info := screenInfo(point)
	if name != "" && windows.UTF16ToString(info.Device[:]) != name {
		lookup := monitorLookup{name: name}
		enumDisplayMonitors.Call(0, 0, matchMonitor, uintptr(unsafe.Pointer(&lookup)))
		if lookup.info.Size != 0 {
			return lookup.info
		}
	}
	return info
}

func clampPoint(point Point, work Rect, size int32) Point {
	return Point{max(work.Left, min(point.X, work.Right-size)), max(work.Top, min(point.Y, work.Bottom-size))}
}

func (ball *Ball) move(point Point) {
	ball.position = point
	setWindowPos.Call(ball.window, 0, uintptr(point.X), uintptr(point.Y), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
}

func (ball *Ball) restorePosition() {
	base := ball.position
	if ball.placement.Saved {
		base = Point{ball.placement.X, ball.placement.Y}
	}
	info := placementScreen(base, ball.placement.Monitor)
	work := info.Work
	ball.work, ball.screen = work, info.Monitor
	target := clampPoint(base, work, ball.diameter)
	fraction := max(0, min(1, ball.placement.Fraction))
	switch ball.placement.Edge {
	case "left", "right":
		target.Y = work.Top + int32(float64(work.Bottom-work.Top-ball.diameter)*fraction)
		if ball.placement.Edge == "left" {
			target.X = work.Left
		} else {
			target.X = work.Right - ball.diameter
		}
	case "top", "bottom":
		target.X = work.Left + int32(float64(work.Right-work.Left-ball.diameter)*fraction)
		target.Y = work.Top
		if ball.placement.Edge == "bottom" {
			target.Y = work.Bottom - ball.diameter
		}
	}
	ball.move(target)
}

func (ball *Ball) resetPosition() {
	info := screenInfo(cursorPosition())
	work := info.Work
	ball.placement = Placement{X: work.Right - ball.diameter - ball.scale(20),
		Y: work.Top + (work.Bottom-work.Top)/3, Monitor: windows.UTF16ToString(info.Device[:]), Saved: true}
	ball.waitEdgeExit = false
	ball.restorePosition()
	ball.placement.X, ball.placement.Y = ball.position.X, ball.position.Y
	ball.updateDockVisibility(time.Now())
	_ = ball.paint()
	ball.onMove(ball.placement)
}

func (ball *Ball) drag(point Point) {
	x, y := point.X-ball.pressPoint.X, point.Y-ball.pressPoint.Y
	threshold := ball.scale(5)
	if !ball.dragging && x*x+y*y < threshold*threshold {
		return
	}
	if !ball.dragging {
		ball.dragging = true
		ball.onAction(DragBall, ball.anchor())
		ball.animate(time.Now())
	}
	position := Point{ball.pressPosition.X + x, ball.pressPosition.Y + y}
	if position != ball.position {
		ball.move(position)
	}
}

func (ball *Ball) release() {
	if !ball.pressing {
		return
	}
	ball.pressing = false
	killTimer.Call(ball.window, 1)
	releaseCapture.Call()
	if !ball.dragging {
		ball.previewRequested = true
		ball.react(BallProgress)
		ball.onAction(TogglePanel, ball.anchor())
		return
	}
	ball.dragging = false
	cursor := cursorPosition()
	info := screenInfo(cursor)
	work := info.Work
	point := clampPoint(ball.position, work, ball.diameter)
	placement := Placement{X: point.X, Y: point.Y, Saved: true, Monitor: windows.UTF16ToString(info.Device[:])}
	edgeDistance := ball.scale(28)
	switch {
	case cursor.X-work.Left <= edgeDistance || point.X == work.Left:
		placement.Edge = "left"
	case work.Right-cursor.X <= edgeDistance || point.X == work.Right-ball.diameter:
		placement.Edge = "right"
	case cursor.Y-work.Top <= edgeDistance || point.Y == work.Top:
		placement.Edge = "top"
	case work.Bottom-cursor.Y <= edgeDistance || point.Y == work.Bottom-ball.diameter:
		placement.Edge = "bottom"
	}
	if placement.Edge == "left" || placement.Edge == "right" {
		placement.Fraction = float64(point.Y-work.Top) / float64(max(1, work.Bottom-work.Top-ball.diameter))
	} else if placement.Edge == "top" || placement.Edge == "bottom" {
		placement.Fraction = float64(point.X-work.Left) / float64(max(1, work.Right-work.Left-ball.diameter))
	}
	ball.placement = placement
	ball.restorePosition()
	if ball.dock.AutoHide && placement.Edge != "" {
		ball.hover, ball.previewRequested = false, false
		ball.pointerInside.Store(false)
		ball.hideAt = time.Time{}
		ball.waitEdgeExit = ball.atDockEdge(cursor)
		ball.updateDockVisibility(time.Now())
	}
	ball.react(ballLanded)
	ball.onMove(placement)
}

func (ball *Ball) anchor() Anchor {
	x, y := ball.position.X, ball.position.Y
	return Anchor{Bounds: Rect{x, y, x + ball.diameter, y + ball.diameter},
		Work: placementScreen(Point{x + ball.diameter/2, y + ball.diameter/2}, ball.placement.Monitor).Work, DPI: ball.dpi}
}

type ballSurface struct {
	dc, bitmap, previous uintptr
	memory               unsafe.Pointer
	diameter             int32
}

func (surface *ballSurface) resize(diameter int32) error {
	if surface.diameter == diameter && surface.bitmap != 0 {
		return nil
	}
	surface.close()
	dc, _, err := createDC.Call(0)
	if dc == 0 {
		return err
	}
	surface.dc = dc
	info := bitmapInfo{Size: uint32(unsafe.Sizeof(bitmapInfo{})), Width: diameter, Height: -diameter, Planes: 1, Bits: 32}
	bitmap, _, err := createDIB.Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&surface.memory)), 0, 0)
	if bitmap == 0 || surface.memory == nil {
		if bitmap != 0 {
			deleteObject.Call(bitmap)
		}
		surface.close()
		return err
	}
	surface.bitmap, surface.diameter = bitmap, diameter
	surface.previous, _, _ = selectObject.Call(dc, bitmap)
	return nil
}

func (surface *ballSurface) close() {
	if surface.bitmap != 0 {
		selectObject.Call(surface.dc, surface.previous)
		deleteObject.Call(surface.bitmap)
	}
	if surface.dc != 0 {
		deleteDC.Call(surface.dc)
	}
	*surface = ballSurface{}
}

func (ball *Ball) paint() error {
	if err := ball.surface.resize(ball.diameter); err != nil {
		return err
	}
	size := int(ball.diameter)
	pixels := unsafe.Slice((*uint32)(ball.surface.memory), size*size)
	opacity := max(1, min(100, ball.dock.Opacity))
	if ball.retracted {
		opacity = 100
		ball.paintEdgeHandle(pixels)
	} else {
		art := newBallArtwork(ball.light, ball.focused, ball.appearance, ball.animation.frame)
		for y := range size {
			for x := range size {
				pixels[y*size+x] = art.pixel(x, y, size)
			}
		}
	}
	dimensions, origin := Point{ball.diameter, ball.diameter}, Point{}
	alpha := uint32((opacity*255 + 50) / 100)
	blend := 0x01000000 | alpha<<16 // AC_SRC_ALPHA with the configured overall opacity.
	result, _, err := updateLayeredWindow.Call(ball.window, 0, uintptr(unsafe.Pointer(&ball.position)),
		uintptr(unsafe.Pointer(&dimensions)), ball.surface.dc, uintptr(unsafe.Pointer(&origin)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha)
	if result == 0 {
		return fmt.Errorf("绘制浮球：%w", err)
	}
	return nil
}

func coverage(distance float64) uint32 {
	return uint32(max(0, min(1, distance+.5))*255 + .5)
}

func blendRGB(base, top, alpha uint32) uint32 {
	var mixed uint32
	for _, shift := range [...]uint{0, 8, 16} {
		from, to := (base>>shift)&255, (top>>shift)&255
		mixed |= ((from*(255-alpha) + to*alpha + 127) / 255) << shift
	}
	return mixed
}
