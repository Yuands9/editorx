package editor

import (
	"strings"

	"github.com/Yuands9/editorx/internal/markdownoutput/diagramrender"
	"github.com/Yuands9/editorx/internal/markdownoutput/vectorrender"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
)

func markdownMermaidPreview(canvas *gfx.Canvas, info, source string, width float32) components.MarkdownCodePreview {
	language, _, _ := strings.Cut(strings.TrimSpace(info), " ")
	const padding = 12
	if !strings.EqualFold(language, "mermaid") || width <= 3*padding {
		return components.MarkdownCodePreview{}
	}
	scene, err := diagramrender.Layout(source, func(label string, size float64) float64 {
		return float64(canvas.TextWidth(label, float32(size)))
	})
	if err != nil || scene.Width <= 0 || scene.Height <= 0 {
		return components.MarkdownCodePreview{}
	}
	scale := min(1, float64(width-2*padding)/scene.Width)
	paths := make([]gfx.Path, len(scene.Ops))
	for index, op := range scene.Ops {
		if len(op.Points) < 2 {
			continue
		}
		commands := make([]gfx.PathCommand, 0, len(op.Points)+1)
		for i, point := range op.Points {
			if i == 0 {
				commands = append(commands, gfx.MoveTo(float32(point.X), float32(point.Y)))
			} else {
				commands = append(commands, gfx.LineTo(float32(point.X), float32(point.Y)))
			}
		}
		if op.Kind == vectorrender.Polygon {
			commands = append(commands, gfx.ClosePath())
		}
		paths[index] = gfx.NewPath(float32(scene.Width), float32(scene.Height), commands...)
	}
	return components.MarkdownCodePreview{
		Height: float32(scene.Height*scale) + 2*padding,
		Draw: func(canvas *gfx.Canvas, bounds gfx.Rect, look components.MarkdownLook) {
			width := float32(scene.Width * scale)
			inner := gfx.Rect{X: bounds.X + (bounds.Width-width)/2, Y: bounds.Y + padding, Width: width, Height: float32(scene.Height * scale)}
			canvas.RoundedBorder(bounds, look.Radius, 1, look.Line, look.CodeFill)
			canvas.Clip(bounds)
			defer canvas.Unclip()
			for i, op := range scene.Ops {
				paintMarkdownMermaidOp(canvas, inner, look, op, paths[i], float32(scale))
			}
		},
	}
}

func paintMarkdownMermaidOp(canvas *gfx.Canvas, bounds gfx.Rect, look components.MarkdownLook, op vectorrender.Op, path gfx.Path, scale float32) {
	x, y := bounds.X+float32(op.At.X)*scale, bounds.Y+float32(op.At.Y)*scale
	width, height := float32(op.Width)*scale, float32(op.Height)*scale
	size := float32(op.Size) * scale
	switch op.Kind {
	case vectorrender.Text:
		if op.Label {
			canvas.Rounded(gfx.Rect{X: x - 3*scale, Y: y - size, Width: width + 6*scale, Height: size + 4*scale}, 2*scale, look.CodeFill)
		}
		canvas.LabelOnBaseline(op.Text, gfx.Rect{X: x, Y: y - size, Width: max(width+4*scale, bounds.Width-(x-bounds.X)), Height: size * 2}, y,
			gfx.TextStyle{Size: size, Weight: gfx.WeightRegular, Color: look.Text})
	case vectorrender.Rect:
		fill := look.InlineCodeFill
		if op.Group {
			fill = look.CodeFill
		}
		canvas.RoundedBorder(gfx.Rect{X: x, Y: y, Width: width, Height: height}, float32(op.Radius)*scale, size, look.Muted, fill)
	case vectorrender.Line, vectorrender.Polygon:
		style := gfx.PathStyle{Stroke: look.Muted, StrokeWidth: size, Dashed: op.Dashed, Join: gfx.JoinRound}
		if op.Kind == vectorrender.Polygon {
			style.Fill = look.InlineCodeFill
			if size == 0 {
				style.Fill = look.Muted
			}
		}
		canvas.DrawPath(path, bounds, style)
	}
}
