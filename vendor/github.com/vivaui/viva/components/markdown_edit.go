package components

import (
	"slices"
	"sort"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

// ReflowPlain updates the geometry of one plain paragraph. Cached geometry
// after it only moves when the paragraph gains or loses a wrapped line.
func (v *MarkdownView) ReflowPlain(canvas *gfx.Canvas, style MarkdownStyle, doc *markdown.Document, width float32, index int, split bool) bool {
	if index >= v.blockAnchors || style.Reveal.End != 0 ||
		v.lineCount >= v.lineLimit && index+1 == v.blockAnchors {
		return false
	}
	old := v.anchors[index]
	block := &doc.Blocks[index]
	if block.Start != old.Start || style.Size <= 0 {
		return false
	}
	if style.LineHeight <= 0 {
		style.LineHeight = float32(int(style.Size*1.55 + 0.5))
	}
	changed := MarkdownView{lineLimit: v.lineLimit}
	layout := mdLayout{v: &changed, canvas: canvas, style: style, doc: doc}
	spans := doc.Spans(block)
	layout.appendSpans(spans)
	font := mdFont{size: style.Size, line: style.LineHeight, weight: gfx.WeightRegular, color: mdColText}
	bottom := layout.inline(spans, 0, max(width, 40), old.Top, font, block.Align)
	firstBottom, firstPlain, firstPiece := bottom, len(changed.plain), len(changed.pieces)
	var second MarkdownAnchor
	if split {
		changed.liveSource = style.Source
		second = layout.layoutBlock(block, &doc.Blocks[index+1], 0, font, 0, max(width, 40), bottom)
		bottom = second.Bottom
	}
	lineCount := v.lineCount - int((old.Bottom-old.Top)/style.LineHeight+.5) + layout.lines
	if changed.partial || (lineCount >= v.lineLimit || v.lineCount >= v.lineLimit) && lineCount != v.lineCount &&
		(!split || !v.partial || v.AtLimit() || lineCount > v.lineLimit+128) {
		return false
	}
	v.lineCount = lineCount
	sourceDelta := block.End - old.End
	if split {
		sourceDelta = second.End - old.End
	}
	plainDelta := len(changed.plain) - (old.plainEnd - old.plainStart)
	pieceDelta := len(changed.pieces) - (old.pieceEnd - old.pieceStart)
	dy := bottom - old.Bottom

	for i := range changed.pieces {
		p := &changed.pieces[i]
		// A substring in each edited paragraph would otherwise keep a distinct
		// full document revision alive until the next complete layout.
		if len(style.Source) >= 128<<10 {
			p.text = strings.Clone(p.text)
		}
		p.plainLo += int32(old.plainStart)
		p.plainHi += int32(old.plainStart)
	}
	firstRun := sort.Search(len(v.sourceText), func(i int) bool { return v.sourceText[i].start >= old.plainStart })
	lastRun := sort.Search(len(v.sourceText), func(i int) bool { return v.sourceText[i].start >= old.plainEnd })
	for i := range changed.sourceText {
		run := &changed.sourceText[i]
		run.start += old.plainStart
		run.end += old.plainStart
		run.shift -= old.plainStart
	}
	v.sourceText = slices.Replace(v.sourceText, firstRun, lastRun, changed.sourceText...)
	for i := firstRun + len(changed.sourceText); i < len(v.sourceText); i++ {
		run := &v.sourceText[i]
		run.start += plainDelta
		run.end += plainDelta
		run.shift += sourceDelta - plainDelta
	}
	v.plain = slices.Replace(v.plain, old.plainStart, old.plainEnd, changed.plain...)
	v.pieces = slices.Replace(v.pieces, old.pieceStart, old.pieceEnd, changed.pieces...)
	v.anchors[index].End = block.End
	v.anchors[index].Bottom = firstBottom
	v.anchors[index].plainEnd = old.plainStart + firstPlain
	v.anchors[index].pieceEnd = old.pieceStart + firstPiece
	v.shiftFollowing(index, old, dy, sourceDelta, plainDelta, pieceDelta)
	if split {
		second.plainStart += old.plainStart
		second.plainEnd += old.plainStart
		second.pieceStart += old.pieceStart
		second.pieceEnd += old.pieceStart
		second.imageStart, second.imageEnd = old.imageEnd, old.imageEnd
		second.cellStart, second.cellEnd = old.cellEnd, old.cellEnd
		v.anchors = slices.Insert(v.anchors, index+1, second)
		v.blockAnchors++
	}
	v.liveSource, v.measure = style.Source, canvas
	return true
}

// ExpandGap moves the following paragraphs without measuring their text again.
func (v *MarkdownView) ExpandGap(index int, after string) bool {
	if index <= 0 || index >= v.blockAnchors || v.lineCount+1 >= v.lineLimit && !v.partial {
		return false
	}
	old := v.anchors[index-1]
	v.anchors[index].blankRows++
	v.lineCount++
	first := sort.Search(len(v.sourceText), func(i int) bool { return v.sourceText[i].start >= old.plainEnd })
	for i := first; i < len(v.sourceText); i++ {
		v.sourceText[i].shift++
	}
	v.shiftFollowing(index-1, old, v.lineHeight, 1, 0, 0)
	v.liveSource = after
	return true
}

func (v *MarkdownView) shiftFollowing(index int, old MarkdownAnchor, dy float32, sourceDelta, plainDelta, pieceDelta int) {
	for i := old.pieceEnd + pieceDelta; i < len(v.pieces); i++ {
		p := &v.pieces[i]
		p.y += dy
		if p.plainLo >= 0 {
			p.plainLo += int32(plainDelta)
			p.plainHi += int32(plainDelta)
		}
		if p.source > 0 {
			p.source += int32(sourceDelta)
		}
	}

	for i := index + 1; i < len(v.anchors); i++ {
		a := &v.anchors[i]
		a.Start, a.End, a.editStart = a.Start+sourceDelta, a.End+sourceDelta, a.editStart+sourceDelta
		a.Top, a.Bottom = a.Top+dy, a.Bottom+dy
		a.plainStart, a.plainEnd = a.plainStart+plainDelta, a.plainEnd+plainDelta
		a.pieceStart, a.pieceEnd = a.pieceStart+pieceDelta, a.pieceEnd+pieceDelta
	}

	for i := range v.boxes {
		if v.boxes[i].y >= old.Bottom {
			v.boxes[i].y += dy
		}
	}
	for i := range v.codes {
		if v.codes[i].Bounds.Y >= old.Bottom {
			v.codes[i].Bounds.Y += dy
		}
	}
	for i := range v.links {
		if v.links[i].y >= old.Bottom {
			v.links[i].y += dy
		}
	}
	for i := range v.previews {
		if v.previews[i].bounds.Y >= old.Bottom {
			v.previews[i].bounds.Y += dy
		}
	}
	for i := old.imageEnd; i < len(v.images); i++ {
		v.images[i].y += dy
		if v.images[i].source > 0 {
			v.images[i].source += int32(sourceDelta)
		}
	}
	for i := old.cellEnd; i < len(v.tableCells); i++ {
		cell := &v.tableCells[i]
		cell.bounds.Y += dy
		cell.SourceStart += sourceDelta
		if cell.TextStart >= 0 {
			cell.TextStart, cell.TextEnd = cell.TextStart+sourceDelta, cell.TextEnd+sourceDelta
		}
	}
	for i := range v.tasks {
		task := &v.tasks[i]
		if task.Offset > old.End {
			task.Offset += sourceDelta
			task.Bounds.Y += dy
		}
	}
	for i := range v.details {
		detail := &v.details[i]
		if detail.Start > old.End {
			detail.Start += sourceDelta
			detail.Bounds.Y += dy
		}
	}
	v.sourceEnd += sourceDelta
	v.height += dy
}

func (l *mdLayout) editableSpans(spans []markdown.Span) []markdown.Span {
	object := l.style.Reveal
	if !l.style.Live || object.End == 0 || object.End > len(l.style.Source) {
		return spans
	}
	ref := int32(object.Start + 1)
	i := 0
	matches := func(span markdown.Span) bool {
		if object.Image {
			return span.ImageSource == ref
		}
		return span.LinkSource == ref
	}
	for i < len(spans) && !matches(spans[i]) {
		i++
	}
	if i == len(spans) {
		return spans
	}
	next := append(l.projected[:0], spans[:i]...)
	if object.Image && spans[i].Image != "" && l.style.Image != nil {
		if _, ok := l.style.Image(spans[i].Image); ok {
			image := spans[i]
			image.ImageSource = 0
			next = append(next, image, markdown.Span{Text: markdown.Newline})
		}
	}
	next = append(next, markdown.Span{Text: l.style.Source[object.Start:object.End], Source: ref})
	for i < len(spans) && matches(spans[i]) {
		i++
	}
	l.projected = append(next, spans[i:]...)
	return l.projected
}

func (l *mdLayout) blockEditStart(block *markdown.Block) int {
	at := block.Start
	if !l.style.Live || at > len(l.style.Source) {
		return at
	}
	line, _, newline := strings.Cut(l.style.Source[at:], "\n")
	switch block.Kind {
	case markdown.Code:
		if newline {
			return at + len(line) + 1
		}
		return at + len(line)
	case markdown.Item:
		return block.ItemTextStart
	case markdown.Heading:
		prefix := markdown.QuotePrefixUpTo(line, block.Quote)
		body := strings.TrimLeft(line[prefix:], " \t")
		if block.HeadingTextEnd > 0 {
			return at + len(line) - len(body)
		}
		return at + len(line) - len(strings.TrimLeft(body[block.Level:], " \t"))
	case markdown.Paragraph:
		prefix := markdown.QuotePrefixUpTo(line, block.Quote)
		return at + len(line) - len(strings.TrimLeft(line[prefix:], " \t"))
	default:
		return at
	}
}

// SourceOffsetAt maps a painted point to the UTF-8 Markdown source, including
// table cells, bitmap images and code lines.
func (v *MarkdownView) SourceOffsetAt(point gfx.Point) (int, bool) {
	if !v.painted || v.measure == nil {
		return 0, false
	}
	x, y := point.X-v.paintX, point.Y-v.paintY
	anchors, end := v.anchors, len(v.liveSource)
	if column, ok := v.columnPoint(x, y); ok {
		anchors, end = v.columnAnchors[column.firstAnchor:column.endAnchor], column.End
	}
	index := sort.Search(len(anchors), func(i int) bool { return anchors[i].Bottom > y })
	if index == len(anchors) {
		if v.partial && end > v.sourceEnd {
			return v.sourceEnd, true
		}
		return end, true
	}
	anchor := anchors[index]
	if y < anchor.Top {
		if anchor.blankRows > 0 {
			offset := anchor.Start
			for i := int32(1); i <= anchor.blankRows; i++ {
				offset = strings.LastIndexByte(v.liveSource[:offset-1], '\n') + 1
				if y >= anchor.Top-float32(i)*v.lineHeight {
					break
				}
			}
			return offset, true
		}
		if index > 0 {
			prev := anchors[index-1]
			if between := v.liveSource[prev.End:anchor.Start]; len(between) > 1 {
				_, rest, found := strings.Cut(between, "\n")
				if found {
					return anchor.Start - len(rest), true
				}
			}
		}
		return anchor.editStart, true
	}
	for _, image := range v.images[anchor.imageStart:anchor.imageEnd] {
		if image.source != 0 && x >= image.x && x < image.x+image.w && y >= image.y && y < image.y+image.h {
			return int(image.source) - 1, true
		}
	}
	var cell MarkdownTableCell
	inCell := false
	for _, target := range v.tableCells[anchor.cellStart:anchor.cellEnd] {
		r := target.bounds
		if x >= r.X && x < r.Right() && y >= r.Y && y < r.Bottom() {
			if target.TextStart < 0 {
				return 0, false
			}
			cell, inCell = target, true
			break
		}
	}
	var best *mdPiece
	var score float32
	for i := anchor.pieceStart; i < anchor.pieceEnd; i++ {
		piece := &v.pieces[i]
		if piece.source == 0 || inCell && (int(piece.source)-1 < cell.TextStart || int(piece.source)-1 > cell.TextEnd) {
			continue
		}
		dx := max(piece.x-x, x-piece.x-piece.w, 0)
		dy := max(piece.y-y, y-piece.y-piece.h, 0)
		if best == nil || dy*1_000_000+dx < score {
			best, score = piece, dy*1_000_000+dx
		}
	}
	if best == nil {
		if inCell {
			return cell.TextStart, true
		}
		return anchor.editStart, true
	}
	localX := min(max(x-best.x, 0), best.w)
	var offset int
	if best.mono {
		offset = v.codeOffsetAt(best, localX)
	} else {
		offset = v.measure.TextOffsetAtStyle(best.text, gfx.TextStyle{
			Size: best.size, Weight: best.weight, Italic: best.italic,
		}, localX)
	}
	return int(best.source) - 1 + min(max(offset, 0), int(best.plainHi-best.plainLo)), true
}

// CaretAtSource returns the geometry of a caret in the original Markdown.
func (v *MarkdownView) CaretAtSource(offset int) (gfx.Rect, bool) {
	if v.partial && offset > v.sourceEnd || !v.painted || v.measure == nil {
		return gfx.Rect{}, false
	}
	anchors := v.anchors
	if column := v.columnSource(offset); column != nil {
		anchors = v.columnAnchors[column.firstAnchor:column.endAnchor]
	}
	index := sort.Search(len(anchors), func(i int) bool { return anchors[i].End >= offset })
	if index == len(anchors) {
		return gfx.Rect{X: v.paintX, Y: v.paintY + v.height, Width: 1, Height: 20}, true
	}
	anchor := anchors[index]
	if offset < anchor.Start {
		if anchor.blankRows > 0 {
			rows := min(int(anchor.blankRows), strings.Count(v.liveSource[max(0, offset):anchor.Start], "\n"))
			top := anchor.Top - float32(rows)*v.lineHeight
			return gfx.Rect{X: v.paintX + anchor.editX, Y: v.paintY + top,
				Width: 1, Height: v.lineHeight}, true
		}
		return gfx.Rect{X: v.paintX, Y: v.paintY + max(0, anchor.Top-20), Width: 1, Height: 20}, true
	}
	var best *mdPiece
	score := len(v.liveSource) + 1
	for i := anchor.pieceStart; i < anchor.pieceEnd; i++ {
		piece := &v.pieces[i]
		if piece.source == 0 {
			continue
		}
		from := int(piece.source) - 1
		to := from + int(piece.plainHi-piece.plainLo)
		distance := max(from-offset, offset-to, 0)
		if best == nil || distance < score || distance == 0 && from == offset {
			best, score = piece, distance
		}
	}
	if score != 0 {
		for _, cell := range v.tableCells[anchor.cellStart:anchor.cellEnd] {
			if offset >= cell.TextStart && offset <= cell.TextEnd && cell.TextStart == cell.TextEnd {
				bounds := cell.bounds
				return gfx.Rect{X: v.paintX + bounds.X + markdownCellPadX, Y: v.paintY + bounds.Y + markdownCellPadY,
					Width: 1, Height: max(1, bounds.Height-2*markdownCellPadY)}, true
			}
		}
	}
	if best == nil {
		return gfx.Rect{X: v.paintX + anchor.editX, Y: v.paintY + anchor.Top,
			Width: 1, Height: max(1, anchor.Bottom-anchor.Top)}, true
	}
	from := int(best.source) - 1
	length := int(best.plainHi - best.plainLo)
	advance := v.caretAdvance(best, min(max(offset-from, 0), length))
	if end := from + length; offset > end && offset <= len(v.liveSource) {
		if blanks := v.liveSource[end:offset]; strings.Trim(blanks, " \t") == "" {
			advance += v.measure.TextWidthWeight(blanks, best.size, best.weight)
		}
	}
	return gfx.Rect{X: v.paintX + best.x + advance, Y: v.paintY + best.y, Width: 1, Height: best.h}, true
}

func (v *MarkdownView) paintComposition(canvas *gfx.Canvas, paint MarkdownPaint) {
	for i := range v.pieces {
		piece := &v.pieces[i]
		if piece.source == 0 {
			continue
		}
		base := int(piece.source) - 1
		from := max(base, paint.Composition.Anchor)
		to := min(base+int(piece.plainHi-piece.plainLo), paint.Composition.Focus)
		if from >= to {
			continue
		}
		left, right := v.caretAdvance(piece, from-base), v.caretAdvance(piece, to-base)
		canvas.Fill(gfx.Rect{X: paint.X + piece.x + left, Y: paint.Y + piece.y + piece.h - 2,
			Width: max(1, right-left), Height: 1}, paint.Look.Text)
	}
}
