package markdown

import (
	"sort"
	"strings"
)

// ReplacePlain updates a text run within a paragraph after a source edit.
// Editing delimiters, line breaks or inline objects uses the normal parser.
func (d *Document) ReplacePlain(before, after string, start, end, inserted int) (int, bool) {
	index := sort.Search(len(d.Blocks), func(i int) bool { return d.Blocks[i].End >= end })
	if index == len(d.Blocks) {
		return 0, false
	}
	block := &d.Blocks[index]
	if block.Kind != Paragraph || block.Quote != 0 || block.Level != 0 || start < block.Start {
		return 0, false
	}
	for i := index + 1; i < len(d.Blocks); i++ {
		if d.Blocks[i].Kind == Columns {
			return 0, false
		}
	}
	const delimiters = "\r\n<>&[]!|*_~`#=:+-.\\"
	if strings.ContainsAny(after[start:start+inserted], delimiters) {
		return 0, false
	}
	run := -1
	for i := int(block.lo); i < int(block.hi); i++ {
		span := &d.spans[i]
		at := int(span.Source) - 1
		limit := at + len(span.Text)
		if at < block.Start || limit > block.End || span.Text != before[at:limit] ||
			span.Link != "" || span.Image != "" || span.LinkSource != 0 || span.ImageSource != 0 ||
			span.Style&Mono != 0 || strings.ContainsAny(span.Text, "\r\n") {
			return 0, false
		}
		// Keep the characters next to inline delimiters untouched. They
		// determine whether the delimiter can open or close a styled span.
		wholeParagraph := block.hi-block.lo == 1 && span.Style == 0 && at == block.Start && limit == block.End
		if (wholeParagraph && start >= at && end <= limit || start > at && end < limit) &&
			!strings.ContainsAny(span.Text, delimiters) {
			run = i
		}
	}
	if run < 0 {
		return 0, false
	}
	delta := len(after) - len(before)
	newEnd := block.End + delta
	if newEnd <= block.Start {
		return 0, false
	}
	next := after[block.Start:newEnd]
	if _, _, item := listItem(next); item || strings.TrimSpace(next) != next {
		return 0, false
	}

	oldEnd := block.End
	block.End = newEnd
	d.shiftEdit(before, after, index, run, oldEnd, end)
	return index, true
}

// ExpandGap preserves the parsed blocks when Enter adds an empty line
// inside an existing paragraph separator. Columns have nested source offsets.
func (d *Document) ExpandGap(before, after string, at int) (int, bool) {
	index := sort.Search(len(d.Blocks), func(i int) bool { return d.Blocks[i].End >= at })
	if index == 0 || index == len(d.Blocks) || len(after) != len(before)+1 || at < 1 || at >= len(before) ||
		before[at-1] != '\n' || after[at] != '\n' {
		return 0, false
	}
	prev, next := &d.Blocks[index-1], &d.Blocks[index]
	if next.Start < at || next.Start-prev.End < 2 || (prev.Kind != Paragraph && prev.Kind != Heading) || next.Kind != Paragraph ||
		prev.Quote != 0 || next.Quote != 0 || (prev.Kind == Paragraph && prev.Level != 0) || next.Level != 0 ||
		strings.Trim(before[prev.End:next.Start], "\n") != "" {
		return 0, false
	}
	for i := index; i < len(d.Blocks); i++ {
		if d.Blocks[i].Kind == Columns {
			return 0, false
		}
	}
	d.shiftEdit(before, after, index-1, -1, prev.End, at)
	return index, true
}

func (d *Document) shiftEdit(before, after string, index, run, oldEnd, end int) {
	delta := len(after) - len(before)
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
		if i == run {
			part := &d.spans[i]
			at := int(part.Source) - 1
			part.Text = after[at : at+len(part.Text)+delta]
			continue
		}
		part := &d.spans[i]
		if part.Source > 0 {
			at := int(part.Source) - 1
			limit := at + len(part.Text)
			if limit <= len(before) && before[at:limit] == part.Text {
				if at >= end {
					at += delta
				}
				part.Text = after[at : at+len(part.Text)]
			}
			if int(part.Source)-1 >= end {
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
}
