package markdown

import (
	"strconv"
	"strings"
)

const (
	ColumnsOpen       = "<!-- editorx:columns "
	ColumnsMiddle     = "<!-- editorx:column -->"
	ColumnsClose      = "<!-- editorx:end-columns -->"
	ColumnsMinPercent = 20
	ColumnsMaxPercent = 80
)

type ColumnContent struct {
	Start, End int
	Document   Document
}

type ColumnGroup struct {
	Percent  int
	Contents [2]ColumnContent
}

func (group *ColumnGroup) ContentAt(offset int) (*ColumnContent, bool) {
	for i := range group.Contents {
		content := &group.Contents[i]
		if content.Start <= offset && offset <= content.End {
			return content, true
		}
	}
	return nil, false
}

func ColumnPercent(line string) (int, bool) {
	ratio, found := strings.CutPrefix(line, ColumnsOpen)
	if !found || len(ratio) != len("050 -->") || !strings.HasSuffix(ratio, " -->") ||
		ratio[0] < '0' || ratio[0] > '9' || ratio[1] < '0' || ratio[1] > '9' || ratio[2] < '0' || ratio[2] > '9' {
		return 0, false
	}
	value, _ := strconv.Atoi(ratio[:3])
	return value, value >= ColumnsMinPercent && value <= ColumnsMaxPercent
}

func IsColumnMarker(line string) bool {
	if _, ok := ColumnPercent(line); ok {
		return true
	}
	return line == ColumnsMiddle || line == ColumnsClose
}

// readColumns stores two real Markdown documents with absolute source ranges.
// Reserved marker lines keep the range stable even when either side is empty.
func (d *Document) readColumns(source string, start, next, percent int) (Block, int, bool) {
	group := &ColumnGroup{Percent: percent}
	first, lane := next, 0
	for lineStart := next; lineStart < len(source); {
		raw, rest, more := strings.Cut(source[lineStart:], "\n")
		line := strings.TrimSuffix(raw, "\r")
		end := lineStart + len(line)
		through := len(source) - len(rest)
		switch line {
		case ColumnsMiddle, ColumnsClose:
			if line == ColumnsMiddle && (!more || lane != 0) || line == ColumnsClose && lane != 1 {
				return Block{}, next, false
			}
			bodyStart, bodyEnd := first, lineStart
			// Consume only the wrapper's own blank lines. Empty content and
			// extra newlines typed inside either column remain addressable.
			bodyStart += newlineSize(source[bodyStart:bodyEnd])
			if bodyEnd > bodyStart && source[bodyEnd-1] == '\n' {
				bodyEnd--
				if bodyEnd > bodyStart && source[bodyEnd-1] == '\r' {
					bodyEnd--
				}
			}
			if bodyEnd > bodyStart && source[bodyEnd-1] == '\n' {
				bodyEnd--
				if bodyEnd > bodyStart && source[bodyEnd-1] == '\r' {
					bodyEnd--
				}
			}
			group.Contents[lane].Start, group.Contents[lane].End = bodyStart, bodyEnd
			if line == ColumnsClose {
				for i := range group.Contents {
					part := &group.Contents[i]
					part.Document = Document{
						WikiHeadingLinks: d.WikiHeadingLinks, WikiFileLink: d.WikiFileLink,
						LocalLink: d.LocalLink, EditBlankQuotes: d.EditBlankQuotes,
					}
					part.Document.Parse(source[part.Start:part.End])
					part.Document.offsetSources(part.Start)
				}
				return Block{Kind: Columns, Start: start, End: end, ColumnGroup: group}, through, true
			}
			first, lane = through, 1
		default:
			if _, nested := ColumnPercent(line); nested {
				return Block{}, next, false
			}
		}
		if !more {
			break
		}
		lineStart = through
	}
	return Block{}, next, false
}

func newlineSize(source string) int {
	if strings.HasPrefix(source, "\r\n") {
		return 2
	}
	if strings.HasPrefix(source, "\n") {
		return 1
	}
	return 0
}

func (d *Document) offsetSources(delta int) {
	for i := range d.Blocks {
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
		span := &d.spans[i]
		if span.Source > 0 {
			span.Source += int32(delta)
		}
		if span.LinkSource > 0 {
			span.LinkSource += int32(delta)
		}
		if span.ImageSource > 0 {
			span.ImageSource += int32(delta)
		}
	}
	for i := range d.objects {
		object := &d.objects[i]
		object.Start, object.End, object.TextStart = object.Start+delta, object.End+delta, object.TextStart+delta
	}
	for i := range d.cells {
		cell := &d.cells[i]
		if cell.Start >= 0 {
			cell.Start, cell.End = cell.Start+delta, cell.End+delta
			cell.RawStart, cell.RawEnd = cell.RawStart+delta, cell.RawEnd+delta
		}
	}
}
