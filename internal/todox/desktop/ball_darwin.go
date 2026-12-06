package desktop

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework QuartzCore
#include "ball_darwin.h"
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"errors"
	"runtime/cgo"
	"strconv"
	"time"
	"unsafe"
)

// All AppKit calls and event callbacks run on Viva's main application thread.
type Ball struct {
	panel                                                                          C.TXBall
	handle                                                                         cgo.Handle
	onAction                                                                       func(Action, Anchor)
	onMove                                                                         func(Placement)
	onDrop                                                                         func([]string)
	pendingClick, doubleClick, fileHover                                           bool
	placement                                                                      Placement
	position, pressPoint, pressPosition                                            Point
	diameter                                                                       int32
	visible, hover, pressing, dragging, focused, retracted, previewTracking, light bool
	appearance                                                                     BallAppearance
	animation                                                                      ballAnimation
	dock                                                                           DockOptions
	pixels                                                                         []uint32
}

func NewBall(visible, light bool, appearance BallAppearance, placement Placement, dock DockOptions, onAction func(Action, Anchor), onMove func(Placement), onDrop func([]string)) (*Ball, error) {
	ball := &Ball{light: light, appearance: appearance, placement: placement, diameter: 54, onAction: onAction, onMove: onMove, onDrop: onDrop}
	ball.handle = cgo.NewHandle(ball)
	ball.panel = C.tx_create(C.uintptr_t(ball.handle))
	if ball.panel == nil {
		ball.handle.Delete()
		return nil, errors.New("无法创建 TodoX 桌面浮球")
	}
	ball.restorePosition()
	ball.SetDockOptions(dock)
	ball.Show(visible)
	return ball, nil
}

func (ball *Ball) Close() {
	if ball.panel == nil {
		return
	}
	C.tx_destroy(ball.panel)
	ball.handle.Delete()
	ball.panel = nil
	ball.pixels = nil
}

func (ball *Ball) Show(visible bool) {
	if ball.visible == visible {
		return
	}
	ball.visible = visible
	if visible {
		ball.restorePosition()
		ball.paint()
		C.tx_show(ball.panel, 1)
		ball.delayHide()
	} else {
		ball.cancelClick()
		ball.setFileHover(false)
		C.tx_defer(ball.panel, C.TXHover, 0)
		C.tx_defer(ball.panel, C.TXHide, 0)
		ball.hover, ball.pressing, ball.dragging, ball.previewTracking, ball.retracted = false, false, false, false, false
		C.tx_show(ball.panel, 0)
	}
	ball.animate(time.Now())
}

func (ball *Ball) SetAppearance(light bool, appearance BallAppearance) {
	if light == ball.light && appearance == ball.appearance {
		return
	}
	ball.light, ball.appearance = light, appearance
	if ball.visible {
		ball.paint()
	}
}

func (ball *Ball) SetDockOptions(options DockOptions) {
	if options.Opacity == 0 {
		options.Opacity = 100
	}
	if options == ball.dock {
		return
	}
	ball.dock = options
	C.tx_opacity(ball.panel, C.double(max(1, min(100, options.Opacity)))/100)
	if !options.AutoHide {
		ball.retract(false)
	}
	ball.delayHide()
	ball.animate(time.Now())
	if ball.visible {
		ball.paint()
	}
}

func (ball *Ball) Focus(active bool) {
	if ball.focused != active {
		ball.focused = active
		ball.animate(time.Now())
		if ball.visible {
			ball.paint()
		}
	}
}
func (ball *Ball) React(reaction BallReaction) { ball.react(reaction) }
func (ball *Ball) ContainsCursor() bool        { return ball.panel != nil && C.tx_contains(ball.panel) != 0 }
func (ball *Ball) TrackPreview(active bool) {
	ball.previewTracking = active
	if active {
		ball.retract(false)
	}
	ball.delayHide()
	ball.animate(time.Now())
}

func (ball *Ball) delayHide() {
	ms := 0
	if ball.visible && ball.dock.AutoHide && ball.placement.Edge != "" && !ball.hover && !ball.previewTracking && !ball.pressing && !ball.fileHover {
		ms = 650
	}
	C.tx_defer(ball.panel, C.TXHide, C.int(ms))
}

func (ball *Ball) retract(hidden bool) {
	if hidden == ball.retracted {
		return
	}
	ball.retracted = hidden
	ball.move(ball.position)
	ball.paint()
	ball.animate(time.Now())
}

func (ball *Ball) paint() error {
	if !ball.visible {
		return nil
	}
	if ball.retracted {
		var light C.int
		if ball.light {
			light = 1
		}
		C.tx_handle(ball.panel, light)
		return nil
	}
	size := int(ball.diameter) * int(C.tx_scale(ball.panel))
	if len(ball.pixels) != size*size {
		ball.pixels = make([]uint32, size*size)
	}
	art := newBallArtwork(ball.light, ball.focused, ball.appearance, ball.animation.frame)
	for y := range size {
		for x := range size {
			pixel := art.pixel(x, y, size)
			if ball.fileHover {
				pixel = ballDropRing(pixel, x, y, size)
			}
			ball.pixels[y*size+x] = pixel
		}
	}
	C.tx_paint(ball.panel, unsafe.Pointer(&ball.pixels[0]), C.int(size))
	return nil
}
func (ball *Ball) setFaceTimer(period time.Duration) {
	ms := uintptr(period / time.Millisecond)
	if ms != ball.animation.timerMilliseconds {
		C.tx_timer(ball.panel, C.int(ms))
		ball.animation.timerMilliseconds = ms
	}
}

// AppKit uses logical points for global window geometry, even on Retina displays.
func (ball *Ball) scale(points int32) int32 { return points }
func cursorPosition() Point {
	pt := C.tx_cursor()
	return Point{int32(pt.x), int32(pt.y)}
}
func ballScreen(pt Point, monitor string) (Rect, string) {
	id, _ := strconv.ParseUint(monitor, 10, 32)
	info := C.tx_screen(C.TXPoint{x: C.int(pt.X), y: C.int(pt.Y)}, C.uint32_t(id))
	return goRect(info.work), strconv.FormatUint(uint64(info.display), 10)
}
func goRect(r C.TXRect) Rect { return Rect{int32(r.l), int32(r.t), int32(r.r), int32(r.b)} }
func cocoaRect(r Rect) C.TXRect {
	return C.TXRect{l: C.int(r.Left), t: C.int(r.Top), r: C.int(r.Right), b: C.int(r.Bottom)}
}

func (ball *Ball) move(point Point) {
	ball.position = point
	x, y, size := point.X, point.Y, ball.diameter
	bounds := Rect{x, y, x + size, y + size}
	if ball.retracted {
		const inset = 14
		switch ball.placement.Edge {
		case "left":
			bounds = Rect{x, y + inset, x + 4, y + size - inset}
		case "right":
			bounds = Rect{x + size - 4, y + inset, x + size, y + size - inset}
		case "top":
			bounds = Rect{x + inset, y, x + size - inset, y + 4}
		case "bottom":
			bounds = Rect{x + inset, y + size - 4, x + size - inset, y + size}
		}
	}
	C.tx_frame(ball.panel, cocoaRect(bounds))
}
func (ball *Ball) restorePosition() {
	base := Point{ball.placement.X, ball.placement.Y}
	if !ball.placement.Saved {
		base = cursorPosition()
	}
	work, _ := ballScreen(base, ball.placement.Monitor)
	if !ball.placement.Saved {
		base = Point{work.Right - ball.diameter - 20, work.Top + (work.Bottom-work.Top)/3}
	}
	ball.move(placedBallPoint(ball.placement, base, work, ball.diameter))
}
func (ball *Ball) ResetPosition() {
	ball.placement = Placement{}
	ball.retracted = false
	ball.restorePosition()
	_, monitor := ballScreen(ball.position, "")
	ball.placement = Placement{X: ball.position.X, Y: ball.position.Y, Monitor: monitor, Saved: true}
	ball.paint()
	ball.onMove(ball.placement)
}
func (ball *Ball) anchor() Anchor {
	x, y := ball.position.X, ball.position.Y
	work, _ := ballScreen(ball.position, ball.placement.Monitor)
	return Anchor{Rect{x, y, x + ball.diameter, y + ball.diameter}, work, 96}
}

func (ball *Ball) release() {
	if !ball.pressing {
		return
	}
	cursor := cursorPosition()
	ball.drag(cursor)
	ball.pressing = false
	if ball.dragging {
		ball.dragging = false
		work, monitor := ballScreen(cursor, "")
		ball.placement = dockBallPlacement(ball.position, cursor, work, ball.diameter, 28, monitor)
		ball.restorePosition()
		ball.react(ballLanded)
		ball.onMove(ball.placement)
	} else {
		ball.react(BallProgress)
		if ball.doubleClick {
			ball.doubleClick = false
			ball.onAction(OpenEditor, ball.anchor())
		} else {
			ball.pendingClick = true
			C.tx_click_timer(ball.panel, 1)
		}
	}
	ball.delayHide()
}

func (ball *Ball) cancelClick() {
	ball.doubleClick = false
	if ball.pendingClick {
		ball.pendingClick = false
		C.tx_click_timer(ball.panel, 0)
	}
}

func (ball *Ball) updateFileHover() {
	if ball.fileHover {
		ball.retract(false)
		C.tx_defer(ball.panel, C.TXHover, 0)
		C.tx_opacity(ball.panel, 1)
	} else {
		C.tx_opacity(ball.panel, C.double(max(1, min(100, ball.dock.Opacity)))/100)
	}
	ball.delayHide()
}

//export todoXBallDrop
func todoXBallDrop(handle C.uintptr_t, data unsafe.Pointer, length C.int) {
	ball := cgo.Handle(handle).Value().(*Ball)
	var paths []string
	if json.Unmarshal(C.GoBytes(data, length), &paths) == nil {
		ball.dropFiles(paths)
	}
}

//export todoXBallEvent
func todoXBallEvent(handle C.uintptr_t, event C.int) {
	ball := cgo.Handle(handle).Value().(*Ball)
	if event == C.TXWake {
		ball.onAction(ClockChanged, ball.anchor())
		return
	}
	if !ball.visible {
		return
	}
	switch event {
	case C.TXScreenChange:
		ball.restorePosition()
		ball.paint()
	case C.TXFace:
		ball.animate(time.Now())
	case C.TXEnter:
		ball.hover = true
		ball.retract(false)
		C.tx_defer(ball.panel, C.TXHide, 0)
		C.tx_defer(ball.panel, C.TXHover, 320)
		ball.animate(time.Now())
	case C.TXExit:
		ball.hover = false
		C.tx_defer(ball.panel, C.TXHover, 0)
		ball.onAction(LeaveBall, ball.anchor())
		ball.delayHide()
		ball.animate(time.Now())
	case C.TXHover:
		if ball.hover && !ball.pressing && !ball.pendingClick && !ball.fileHover {
			ball.onAction(PreviewBall, ball.anchor())
		}
	case C.TXHide:
		if !ball.hover && !ball.pressing && !ball.fileHover && !ball.previewTracking && ball.dock.AutoHide && ball.placement.Edge != "" {
			ball.retract(true)
		}
	case C.TXFilesOver:
		ball.setFileHover(true)
	case C.TXFilesLeave:
		ball.setFileHover(false)
	case C.TXSingle:
		if ball.pendingClick {
			ball.cancelClick()
			ball.onAction(TogglePanel, ball.anchor())
		}
	case C.TXDown, C.TXDoubleDown:
		if event == C.TXDoubleDown {
			ball.cancelClick()
		}
		ball.doubleClick = event == C.TXDoubleDown
		C.tx_defer(ball.panel, C.TXHover, 0)
		ball.pressing = true
		ball.dragging = false
		ball.pressPoint, ball.pressPosition = cursorPosition(), ball.position
		ball.animate(time.Now())
	case C.TXDrag:
		if ball.pressing {
			ball.drag(cursorPosition())
		}
	case C.TXUp:
		ball.release()
	case C.TXMenu:
		ball.cancelClick()
		ball.onAction(BallContextMenu, ball.anchor())
	}
}

func PreviewCoordinateScale(float32) float32 { return 1 }
func CurrentThreadWindowBounds(title string) (Rect, bool) {
	name := C.CString(title)
	defer C.free(unsafe.Pointer(name))
	var bounds C.TXRect
	ok := C.tx_preview_bounds(name, &bounds)
	return goRect(bounds), ok != 0
}
func ResizeCurrentThreadPreview(title string, bounds Rect) {
	name := C.CString(title)
	defer C.free(unsafe.Pointer(name))
	C.tx_preview_frame(name, cocoaRect(bounds))
}
func RoundCurrentThreadPreview(title string, radius int) {
	name := C.CString(title)
	defer C.free(unsafe.Pointer(name))
	C.tx_preview_round(name, C.int(radius))
}
func CursorInCurrentThreadWindow(title string) bool {
	name := C.CString(title)
	defer C.free(unsafe.Pointer(name))
	return C.tx_preview_contains(name) != 0
}
