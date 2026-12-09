package components

import (
	"sort"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

type MarkdownColumn struct {
	Bounds                 gfx.Rect
	Start, End             int
	firstAnchor, endAnchor int
}

type MarkdownColumns struct {
	Bounds         gfx.Rect
	Divider        gfx.Rect
	Start, Percent int
	Contents       [2]MarkdownColumn
}

// ColumnGroups reports geometry in document coordinates after layout.
func (v *MarkdownView) ColumnGroups() []MarkdownColumns { return v.columnGroups }

// ColumnAnchors returns the blocks laid out in one of a group's columns.
func (v *MarkdownView) ColumnAnchors(column MarkdownColumn) []MarkdownAnchor {
	return v.columnAnchors[column.firstAnchor:column.endAnchor]
}

func (l *mdLayout) columns(block *markdown.Block, body mdFont, x, width, top float32) float32 {
	v := l.v
	group := block.ColumnGroup
	ratio := group.Percent
	if l.style.ColumnWidth != nil {
		ratio = min(max(l.style.ColumnWidth(block.Start, ratio), markdown.ColumnsMinPercent), markdown.ColumnsMaxPercent)
	}
	const gap, pad, gutter = 10, 8, 24
	usable := max(2, width-gap)
	leftWidth := usable * float32(ratio) / 100
	content := MarkdownColumns{
		Start: block.Start, Percent: ratio,
		Bounds:  gfx.Rect{X: x, Y: top, Width: width},
		Divider: gfx.Rect{X: x + leftWidth, Y: top, Width: gap},
	}
	originDoc := l.doc
	bottom := top + body.line + pad*2
	for i := range group.Contents {
		part := &group.Contents[i]
		partX, partWidth := x, leftWidth
		if i == 1 {
			partX, partWidth = x+leftWidth+gap, usable-leftWidth
		}
		box := MarkdownColumn{Bounds: gfx.Rect{X: partX, Y: top, Width: partWidth},
			Start: part.Start, End: part.End, firstAnchor: len(v.columnAnchors)}
		l.doc = &part.Document
		v.bars = [markdownMaxQuote + 1]int32{}
		y := top + pad
		var last *markdown.Block
		for j := range part.Document.Blocks {
			if l.lines >= markdownMaxLines {
				break
			}
			child := &part.Document.Blocks[j]
			y += l.gap(last, child)
			anchor := l.layoutBlock(child, body, partX+gutter, max(1, partWidth-gutter-pad), y)
			v.columnAnchors = append(v.columnAnchors, anchor)
			y, last = anchor.Bottom, child
		}
		if l.style.Live {
			y = l.trailingEditableLines(last, y, part.Start, part.End, partX+gutter, &v.columnAnchors)
		}
		box.endAnchor = len(v.columnAnchors)
		content.Contents[i] = box
		bottom = max(bottom, y+pad)
	}
	l.doc = originDoc
	v.bars = [markdownMaxQuote + 1]int32{}
	content.Bounds.Height, content.Divider.Height = bottom-top, bottom-top
	for i := range content.Contents {
		bounds := &content.Contents[i].Bounds
		bounds.Height = bottom - top
	}
	v.columnGroups = append(v.columnGroups, content)
	return bottom
}

func (v *MarkdownView) columnPoint(x, y float32) (*MarkdownColumn, bool) {
	index := sort.Search(len(v.columnGroups), func(i int) bool { return v.columnGroups[i].Bounds.Bottom() > y })
	if index >= len(v.columnGroups) {
		return nil, false
	}
	group := &v.columnGroups[index]
	if y < group.Bounds.Y {
		return nil, false
	}
	if x < group.Divider.X+group.Divider.Width/2 {
		return &group.Contents[0], true
	}
	return &group.Contents[1], true
}

func (v *MarkdownView) columnSource(offset int) *MarkdownColumn {
	index := sort.Search(len(v.columnGroups), func(i int) bool { return v.columnGroups[i].Contents[1].End >= offset })
	if index < len(v.columnGroups) {
		for i := range v.columnGroups[index].Contents {
			column := &v.columnGroups[index].Contents[i]
			if column.Start <= offset && offset <= column.End {
				return column
			}
		}
	}
	return nil
}
