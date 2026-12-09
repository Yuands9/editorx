package markdown

import (
	"sort"
	"strings"
)

// ReplacePlain updates a single unstyled paragraph after a source edit.
// Editing punctuation, line breaks or a structured span uses the normal parser.
func (d *Document) ReplacePlain(before, after string, start, end, inserted int) (int, bool) {
	index := sort.Search(len(d.Blocks), func(i int) bool { return d.Blocks[i].End >= end })
	if index == len(d.Blocks) {
		return 0, false
	}
	block := &d.Blocks[index]
	if block.Kind != Paragraph || block.Quote != 0 || block.Level != 0 || start < block.Start || block.hi-block.lo != 1 {
		return 0, false
	}
	for i := index + 1; i < len(d.Blocks); i++ {
		if d.Blocks[i].Kind == Columns {
			return 0, false
		}
	}
	span := &d.spans[block.lo]
	if span.Source != int32(block.Start+1) || span.Style != 0 || span.LinkSource != 0 || span.ImageSource != 0 ||
		span.Text != before[block.Start:block.End] || strings.ContainsAny(span.Text, "\r\n<>&[]!|*_~`#=:+-.\\") ||
		strings.ContainsAny(after[start:start+inserted], "\r\n<>&[]!|*_~`#=:+-.\\") {
		return 0, false
	}
	delta := len(after) - len(before)
	newEnd := block.End + delta
	if newEnd <= block.Start {
		return 0, false
	}
	next := after[block.Start:newEnd]
	if strings.TrimSpace(next) != next {
		return 0, false
	}

	oldEnd := block.End
	block.End = newEnd
	span.Text = next
	for i := index + 1; i < len(d.Blocks); i++ {
		b := &d.Blocks[i]
		b.Start, b.End = b.Start+delta, b.End+delta
		if b.HeadingTextEnd > 0 {
			b.HeadingTextEnd += delta
		}
		if b.Kind == Item {
			b.ItemTextStart += delta
		}
		if b.Task != NotTask {
			b.TaskOffset += delta
		}
		if b.Kind == Code && b.FenceClose >= 0 {
			b.FenceClose += delta
		}
		if b.Kind == Details {
			b.SummaryStart, b.SummaryEnd = b.SummaryStart+delta, b.SummaryEnd+delta
			b.BodyStart, b.BodyEnd = b.BodyStart+delta, b.BodyEnd+delta
		}
	}
	for i := range d.spans {
		if i == int(block.lo) {
			continue
		}
		part := &d.spans[i]
		if part.Source > 0 {
			at := int(part.Source) - 1
			limit := at + len(part.Text)
			if limit <= len(before) && before[at:limit] == part.Text {
				if at > oldEnd {
					at += delta
				}
				part.Text = after[at : at+len(part.Text)]
			}
			if part.Source > int32(oldEnd+1) {
				part.Source += int32(delta)
			}
		}
		if part.LinkSource > int32(oldEnd+1) {
			part.LinkSource += int32(delta)
		}
		if part.ImageSource > int32(oldEnd+1) {
			part.ImageSource += int32(delta)
		}
	}
	for i := range d.objects {
		object := &d.objects[i]
		if object.Start > oldEnd {
			object.Start, object.End, object.TextStart = object.Start+delta, object.End+delta, object.TextStart+delta
		}
	}
	for i := range d.cells {
		cell := &d.cells[i]
		if cell.Start > oldEnd {
			cell.Start, cell.End = cell.Start+delta, cell.End+delta
			cell.RawStart, cell.RawEnd = cell.RawStart+delta, cell.RawEnd+delta
		}
	}
	return index, true
}
