package desktop

import (
	"math"
	"time"
)

const (
	ballPointerTimer = 3
	ballHoverDelay   = 320 * time.Millisecond
	ballHideDelay    = 650 * time.Millisecond
	ballRevealDelay  = 2 * time.Second
)

type DockOptions struct {
	Opacity          int
	AutoHide         bool
	DisableAnimation bool
}

func (ball *Ball) SetDockOptions(options DockOptions) {
	var flags uintptr
	if options.AutoHide {
		flags |= 1
	}
	if options.DisableAnimation {
		flags |= 2
	}
	postMessage.Call(ball.window, wmDockOptions, uintptr(max(1, min(100, options.Opacity))), flags)
}

func (ball *Ball) atDockEdge(point Point) bool {
	work, screen := ball.work, ball.screen
	if point.X < screen.Left || point.X >= screen.Right || point.Y < screen.Top || point.Y >= screen.Bottom {
		return false
	}
	x, y := ball.position.X, ball.position.Y
	reach, padding := ball.scale(12), ball.scale(10)
	near := func(value, workEdge, screenEdge int32) bool {
		return value >= workEdge-reach && value <= workEdge+reach ||
			value >= screenEdge-reach && value <= screenEdge+reach
	}
	switch ball.placement.Edge {
	case "left":
		return near(point.X, work.Left, screen.Left) && point.Y >= y-padding && point.Y < y+ball.diameter+padding
	case "right":
		return near(point.X, work.Right-1, screen.Right-1) && point.Y >= y-padding && point.Y < y+ball.diameter+padding
	case "top":
		return near(point.Y, work.Top, screen.Top) && point.X >= x-padding && point.X < x+ball.diameter+padding
	case "bottom":
		return near(point.Y, work.Bottom-1, screen.Bottom-1) && point.X >= x-padding && point.X < x+ball.diameter+padding
	default:
		return false
	}
}

func (ball *Ball) updatePointer(now time.Time) {
	if !ball.visible || ball.pressing {
		return
	}
	point := cursorPosition()
	atEdge := ball.dock.AutoHide && ball.atDockEdge(point)
	if ball.waitEdgeExit && !atEdge {
		ball.waitEdgeExit = false
	}
	inBounds := point.X >= ball.position.X && point.X < ball.position.X+ball.diameter &&
		point.Y >= ball.position.Y && point.Y < ball.position.Y+ball.diameter
	inside := atEdge && !ball.waitEdgeExit || !ball.retracted && inBounds && ball.hitByCursor()
	if ball.hover != inside {
		ball.hover, ball.previewRequested = inside, false
		ball.pointerInside.Store(inside)
		if inside {
			ball.hoverAt = now
		} else {
			if deadline := now.Add(ballHideDelay); ball.hideAt.Before(deadline) {
				ball.hideAt = deadline
			}
			ball.onAction(LeaveBall, ball.anchor())
		}
		ball.updateDockVisibility(now)
		ball.animate(now)
	}
	if inside && !ball.previewRequested && now.Sub(ball.hoverAt) >= ballHoverDelay {
		ball.previewRequested = true
		ball.onAction(PreviewBall, ball.anchor())
	}
	ball.updateDockVisibility(now)
}

func (ball *Ball) updateDockVisibility(now time.Time) {
	if !ball.visible {
		return
	}
	docked := ball.dock.AutoHide && ball.placement.Edge != ""
	hide := docked && !ball.hover && !ball.previewTracking && !ball.pressing && !now.Before(ball.hideAt)
	if hide != ball.retracted {
		ball.retracted = hide
		_ = ball.paint()
		ball.animate(now)
	}
	if !ball.pointerTimer {
		if timer, _, _ := setTimer.Call(ball.window, ballPointerTimer, 55, 0); timer != 0 {
			ball.pointerTimer = true
		}
	}
}

func (ball *Ball) paintEdgeHandle(pixels []uint32) {
	clear(pixels)
	size := int(ball.diameter)
	width, length, inset := int(ball.scale(4)), int(ball.scale(26)), int(ball.scale(1))
	left, top := inset, (size-length)/2
	switch ball.placement.Edge {
	case "right":
		left = size - width - inset
	case "top", "bottom":
		left, top = (size-length)/2, inset
		width, length = length, width
		if ball.placement.Edge == "bottom" {
			top = size - length - inset
		}
	}
	color := uint32(0xa9b6ce)
	if ball.light {
		color = 0x52617a
	}
	radius := float64(min(width, length)) / 2
	for y := range length {
		for x := range width {
			dx := math.Abs(float64(x)+.5-float64(width)/2) - (float64(width)/2 - radius)
			dy := math.Abs(float64(y)+.5-float64(length)/2) - (float64(length)/2 - radius)
			alpha := coverage(radius-math.Hypot(max(0, dx), max(0, dy))) * 160 / 255
			pixels[(top+y)*size+left+x] = alpha<<24 | blendRGB(0, color, alpha)
		}
	}
}

func (ball *Ball) stopPointerTimer() {
	if ball.pointerTimer {
		killTimer.Call(ball.window, ballPointerTimer)
		ball.pointerTimer = false
	}
}
