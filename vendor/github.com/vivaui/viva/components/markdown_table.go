package components

import (
	"sort"

	"github.com/vivaui/viva/gfx"
)

// MarkdownTableBorder is the rendered right edge of a column or bottom edge of a row.
type MarkdownTableBorder struct {
	SourceStart, Index, Columns int
	Column                      bool
	Bounds                      gfx.Rect
	Size, AvailableWidth        float32
}

// TableBounds returns the outline of a rendered table at its last paint position.
func (v *MarkdownView) TableBounds(start int) (gfx.Rect, bool) {
	if !v.painted {
		return gfx.Rect{}, false
	}
	first := sort.Search(len(v.tableCells), func(i int) bool { return v.tableCells[i].SourceStart >= start })
	if first == len(v.tableCells) || v.tableCells[first].SourceStart != start {
		return gfx.Rect{}, false
	}
	table := v.tableCells[first:]
	last := sort.Search(len(table), func(i int) bool { return table[i].SourceStart > start }) - 1
	top, bottom := table[0].bounds, table[last].bounds
	return gfx.Rect{X: v.paintX + top.X, Y: v.paintY + top.Y, Width: bottom.Right() - top.X, Height: bottom.Bottom() - top.Y}, true
}

// TableBorders visits the borders near the viewport in screen coordinates.
func (v *MarkdownView) TableBorders(viewport gfx.Rect, visit func(MarkdownTableBorder)) {
	if !v.painted {
		return
	}
	for first := 0; first < len(v.tableCells); {
		cell := v.tableCells[first]
		rest := v.tableCells[first:]
		size := sort.Search(len(rest), func(i int) bool { return rest[i].SourceStart > cell.SourceStart })
		table := rest[:size]
		first += size
		top := cell.bounds.Y + v.paintY
		bottom := table[len(table)-1].bounds.Bottom() + v.paintY
		if bottom < viewport.Y-4 || top > viewport.Bottom()+4 {
			continue
		}
		columns := sort.Search(len(table), func(i int) bool { return table[i].Row > 0 })
		left := cell.bounds.X + v.paintX
		width := table[columns-1].bounds.Right() + v.paintX - left
		for index, header := range table[:columns] {
			visit(MarkdownTableBorder{SourceStart: cell.SourceStart, Index: index, Columns: columns, Column: true,
				Bounds: gfx.Rect{X: header.bounds.Right() + v.paintX, Y: top, Height: bottom - top},
				Size:   header.bounds.Width, AvailableWidth: cell.availableWidth})
		}
		rows := len(table) / columns
		row := sort.Search(rows, func(i int) bool { return table[i*columns].bounds.Bottom()+v.paintY >= viewport.Y-4 })
		for ; row < rows; row++ {
			bounds := table[row*columns].bounds
			bottom := bounds.Bottom() + v.paintY
			if bottom > viewport.Bottom()+4 {
				break
			}
			visit(MarkdownTableBorder{SourceStart: cell.SourceStart, Index: row, Columns: columns,
				Bounds: gfx.Rect{X: left, Y: bottom, Width: width}, Size: bounds.Height})
		}
	}
}

func markdownTableAccent(accent uint8) gfx.Color {
	switch accent {
	case 1:
		return gfx.RGB(72, 133, 220)
	case 2:
		return gfx.RGB(103, 153, 76)
	case 3:
		return gfx.RGB(190, 97, 120)
	default:
		return gfx.Color{}
	}
}
