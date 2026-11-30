package editor

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type searchResultPosition struct {
	row, offset int
}

type searchResultSelection struct {
	anchor, end searchResultPosition
	press       gfx.Point
	pressed     bool
	dragged     bool
	all         bool
}

func (s searchResultSelection) ordered() (start, end searchResultPosition) {
	start, end = s.anchor, s.end
	if start.row > end.row || start.row == end.row && start.offset > end.offset {
		start, end = end, start
	}
	return start, end
}

func (s searchResultSelection) rangeOnRow(row, length int) (int, int) {
	if s.all {
		return 0, length
	}
	start, end := s.ordered()
	if row < start.row || row > end.row {
		return 0, 0
	}
	first, last := 0, length
	if start.row == row {
		first = min(start.offset, length)
	}
	if end.row == row {
		last = min(end.offset, length)
	}
	return first, last
}

func (r *searchResults) heading(row searchResultRow) (label string, collapsed bool, indent float32) {
	if row.group < 0 {
		return r.summary(), r.collapsed, 6
	}
	group := &r.groups[row.group]
	return group.name() + "  (" + searchResultCount(group.count()) + uiText(" 处匹配") + ")", group.collapsed, 22
}

type searchResultRowText struct {
	label, excerpt string
	line           *searchResultLine
}

func (r *searchResults) rowText(index int) searchResultRowText {
	row := r.rows[index]
	if row.line < 0 {
		label, _, _ := r.heading(row)
		return searchResultRowText{label: label}
	}
	line := &r.groups[row.group].lines[row.line]
	return searchResultRowText{label: "行 " + strconv.Itoa(line.number), excerpt: line.excerpt, line: line}
}

func (row searchResultRowText) plain() string {
	if row.line == nil {
		return row.label
	}
	return row.label + "\t" + row.excerpt
}

func (row searchResultRowText) style(face gfx.MonoFace) gfx.TextStyle {
	if row.line == nil {
		return gfx.TextStyle{Size: searchResultFontSize, Weight: gfx.WeightBold}
	}
	return gfx.TextStyle{Size: searchResultFontSize, Mono: true, MonoFace: face}
}

func (row searchResultRowText) labelX(canvas *gfx.Canvas, style gfx.TextStyle, indent, numberWidth float32) float32 {
	if row.line != nil {
		return 30 + numberWidth - canvas.TextWidthStyle(row.label, style)
	}
	if indent > 6 {
		return indent + 22
	}
	return indent + 17
}

func (row searchResultRowText) excerptX(numberWidth, cell float32) float32 {
	x := 40 + numberWidth
	if row.line.clippedLeft {
		x += cell
	}
	return x
}

func (row searchResultRowText) excerptWidth(canvas *gfx.Canvas, style gfx.TextStyle, offset int) float32 {
	value := strings.ReplaceAll(row.excerpt[:offset], "\t", "    ")
	width := canvas.TextWidthStyle(value, style)
	cell, _ := canvas.MonoCellSize(style.Size, style.MonoFace)
	for _, mark := range row.line.marks {
		if mark.Start >= offset {
			break
		}
		if mark.Start == mark.End {
			width += cell
		}
	}
	return width
}

func (r *searchResults) selectionOffset(index int, canvas *gfx.Canvas, face gfx.MonoFace, x, cell, numberWidth float32) int {
	row := r.rowText(index)
	style := row.style(face)
	layout := r.rows[index]
	indent := float32(6)
	if layout.group >= 0 {
		indent = 22
	}
	labelX := row.labelX(canvas, style, indent, numberWidth)
	if row.line == nil || x <= labelX+canvas.TextWidthStyle(row.label, style) {
		return canvas.TextOffsetAtStyle(row.label, style, x-labelX)
	}
	excerptX := row.excerptX(numberWidth, cell)
	if x <= excerptX {
		return len(row.label) + 1
	}
	cells, markIndex := 0, 0
	for start := 0; start < len(row.excerpt); {
		end := text.NextGraphemeBoundary(row.excerpt, start)
		for markIndex < len(row.line.marks) && row.line.marks[markIndex].Start < end {
			mark := row.line.marks[markIndex]
			if mark.Start == mark.End {
				cells++
			}
			markIndex++
		}
		clusterCells := 0
		for _, ch := range row.excerpt[start:end] {
			if ch == '\t' {
				clusterCells += 4
			} else {
				clusterCells += text.CellWidth(ch)
			}
		}
		if x < excerptX+cell*(float32(cells)+float32(clusterCells)/2) {
			return len(row.label) + 1 + start
		}
		cells += clusterCells
		start = end
	}
	return len(row.label) + 1 + len(row.excerpt)
}

func (r *searchResults) drawSelection(d *ui.DrawContext, index int, face gfx.MonoFace, cell, numberWidth float32, selectionColor gfx.Color) {
	s := r.selection
	if !s.all && s.anchor == s.end {
		return
	}
	row := r.rowText(index)
	length := len(row.label)
	if row.line != nil {
		length += 1 + len(row.excerpt)
	}
	start, end := s.rangeOnRow(index, length)
	if start >= end {
		return
	}
	canvas := d.Canvas
	style := row.style(face)
	indent := float32(6)
	if r.rows[index].group >= 0 {
		indent = 22
	}
	fill := func(left, right float32) {
		if right > left {
			canvas.Fill(gfx.Rect{X: d.Rect.X + left, Y: d.Rect.Y + 2, Width: right - left, Height: d.Rect.Height - 4}, selectionColor)
		}
	}
	if start < len(row.label) {
		labelX := row.labelX(canvas, style, indent, numberWidth)
		right := canvas.TextCaretStyle(row.label, style, min(end, len(row.label)))
		if row.line == nil {
			right = min(right, searchResultLabelPixels/canvas.PixelScale(), max(0, d.Rect.Width-labelX-6))
		}
		fill(labelX+canvas.TextCaretStyle(row.label, style, start), labelX+right)
	}
	if row.line != nil && end > len(row.label)+1 {
		excerptX := row.excerptX(numberWidth, cell)
		fill(excerptX+row.excerptWidth(canvas, style, max(0, start-len(row.label)-1)),
			excerptX+row.excerptWidth(canvas, style, end-len(row.label)-1))
	}
}

func (r *searchResults) selectWithPointer(d *ui.DrawContext, scroll *ui.ScrollState, face gfx.MonoFace, cell, numberWidth float32) {
	canvas := d.Canvas
	row, event, ok := canvas.PointerIn(r.list.RowID(0).Scope())
	if !ok {
		return
	}
	s := &r.selection
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary || row >= len(r.rows) {
			return
		}
		*s = searchResultSelection{pressed: true, press: gfx.Point{X: event.X, Y: event.Y}}
	case gfx.PointerMove, gfx.PointerUp:
		if !s.pressed {
			return
		}
		dx, dy := event.X-s.press.X, event.Y-s.press.Y
		if !s.dragged && dx*dx+dy*dy < 9 {
			if event.Kind == gfx.PointerUp {
				s.pressed = false
			}
			return
		}
		s.dragged = true
		y := event.Y - d.Rect.Y + float32(math.Round(float64(scroll.Offset)))
		row = min(len(r.rows)-1, sort.Search(len(r.rows), func(i int) bool { return r.list.RowOffset(i+1) > y }))
	default:
		return
	}
	x := event.X - d.Rect.X + float32(math.Round(float64(scroll.OffsetX)))
	point := searchResultPosition{row: row, offset: r.selectionOffset(row, canvas, face, x, cell, numberWidth)}
	s.end = point
	if event.Kind == gfx.PointerDown {
		s.anchor = point
		canvas.RequestFrame()
		return
	}
	if event.Kind == gfx.PointerUp {
		s.pressed = false
	}
	canvas.Consume()
}

func (r *searchResults) selectedText() string {
	start, end := r.selection.ordered()
	if start == end {
		return ""
	}
	var out strings.Builder
	for index := start.row; index <= end.row; index++ {
		if index != start.row {
			out.WriteByte('\n')
		}
		row := r.rowText(index).plain()
		from, to := r.selection.rangeOnRow(index, len(row))
		out.WriteString(row[from:to])
	}
	return out.String()
}
