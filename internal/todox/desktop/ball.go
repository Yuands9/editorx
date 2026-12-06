package desktop

import (
	"math"
	"time"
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
	NewProject
	OpenEditor
	FilesOverBall
	FilesLeaveBall
)

type BallMenuItem struct {
	Action   Action
	Title    string
	Disabled bool
}

type DockOptions struct {
	Opacity          int
	AutoHide         bool
	DisableAnimation bool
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
func clampPoint(point Point, work Rect, size int32) Point {
	return Point{max(work.Left, min(point.X, work.Right-size)), max(work.Top, min(point.Y, work.Bottom-size))}
}

func placedBallPoint(placement Placement, base Point, work Rect, size int32) Point {
	target := clampPoint(base, work, size)
	fraction := max(0, min(1, placement.Fraction))
	switch placement.Edge {
	case "left", "right":
		target.Y = work.Top + int32(float64(work.Bottom-work.Top-size)*fraction)
		if placement.Edge == "left" {
			target.X = work.Left
		} else {
			target.X = work.Right - size
		}
	case "top", "bottom":
		target.X = work.Left + int32(float64(work.Right-work.Left-size)*fraction)
		target.Y = work.Top
		if placement.Edge == "bottom" {
			target.Y = work.Bottom - size
		}
	}
	return target
}
func dockBallPlacement(position, cursor Point, work Rect, size, edgeDistance int32, monitor string) Placement {
	point := clampPoint(position, work, size)
	placement := Placement{X: point.X, Y: point.Y, Saved: true, Monitor: monitor}

	switch {
	case cursor.X-work.Left <= edgeDistance || point.X == work.Left:
		placement.Edge = "left"
	case work.Right-cursor.X <= edgeDistance || point.X == work.Right-size:
		placement.Edge = "right"
	case cursor.Y-work.Top <= edgeDistance || point.Y == work.Top:
		placement.Edge = "top"
	case work.Bottom-cursor.Y <= edgeDistance || point.Y == work.Bottom-size:
		placement.Edge = "bottom"
	}
	if placement.Edge == "left" || placement.Edge == "right" {
		placement.Fraction = float64(point.Y-work.Top) / float64(max(1, work.Bottom-work.Top-size))
	} else if placement.Edge == "top" || placement.Edge == "bottom" {
		placement.Fraction = float64(point.X-work.Left) / float64(max(1, work.Right-work.Left-size))
	}
	return placement
}
func (ball *Ball) setFileHover(over bool) {
	if ball.fileHover == over {
		return
	}
	ball.fileHover = over
	ball.updateFileHover()
	_ = ball.paint()
	action := FilesLeaveBall
	if over {
		ball.cancelClick()
		action = FilesOverBall
	}
	ball.onAction(action, ball.anchor())
}

func (ball *Ball) dropFiles(paths []string) bool {
	if !ball.visible || len(paths) == 0 || ball.onDrop == nil {
		return false
	}
	ball.setFileHover(false)
	ball.onDrop(paths)
	return true
}

func ballDropRing(pixel uint32, x, y, size int) uint32 {
	center := float64(size) / 2
	distance := math.Hypot(float64(x)+.5-center, float64(y)+.5-center)
	stroke := coverage(float64(size)*.025 - math.Abs(distance-float64(size)*.45))
	if stroke == 0 {
		return pixel
	}
	color := blendRGB(0, 0x52aaff, stroke)
	return (stroke+(pixel>>24)*(255-stroke)/255)<<24 | (color + blendRGB(0, pixel&0xffffff, 255-stroke))
}

func (ball *Ball) drag(point Point) {
	x, y := point.X-ball.pressPoint.X, point.Y-ball.pressPoint.Y
	threshold := ball.scale(5)
	if !ball.dragging && x*x+y*y < threshold*threshold {
		return
	}
	if !ball.dragging {
		ball.cancelClick()
		ball.dragging = true
		ball.onAction(DragBall, ball.anchor())
		ball.animate(time.Now())
	}
	position := Point{ball.pressPosition.X + x, ball.pressPosition.Y + y}
	if position != ball.position {
		ball.move(position)
	}
}
