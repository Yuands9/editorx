package components

import (
	"sort"
	"strings"

	"github.com/vivaui/viva/markdown"
)

// MarkdownSearchView projects the full document to the same plain text and
// source runs as Layout, without measuring lines, drawing or loading images.
func MarkdownSearchView(doc *markdown.Document, style MarkdownStyle) *MarkdownView {
	view := &MarkdownView{}
	view.ResetSearch(doc, style)
	return view
}

// ResetSearch reuses only the buffers of a search projection, never a painted view.
func (view *MarkdownView) ResetSearch(doc *markdown.Document, style MarkdownStyle) {
	view.liveSource = style.Source
	view.plain = view.plain[:0]
	view.sourceText = view.sourceText[:0]
	if cap(view.plain) < len(style.Source) || cap(view.plain) > max(4*len(style.Source), 1<<20) {
		view.plain = make([]byte, 0, len(style.Source))
	}
	if cap(view.sourceText) < len(doc.Blocks) || cap(view.sourceText) > max(4*len(doc.Blocks), 16384) {
		view.sourceText = make([]markdownSourceText, 0, len(doc.Blocks))
	}
	layout := mdLayout{v: view, style: style}
	layout.searchBlocks(doc)
}

// ReplaceSearchPlain mirrors an edit already accepted by Document.ReplacePlain.
// Both source and display offsets after the run shift by the same byte count.
func (v *MarkdownView) ReplaceSearchPlain(before, after string, start, end, inserted int) bool {
	if v.liveSource != before {
		return false
	}
	i := sort.Search(len(v.sourceText), func(i int) bool {
		run := v.sourceText[i]
		return run.end+run.shift >= end
	})
	if i == len(v.sourceText) {
		return false
	}
	run := &v.sourceText[i]
	from, to := start-run.shift, end-run.shift
	if from < run.start || to > run.end || string(v.plain[run.start:run.end]) != before[run.start+run.shift:run.end+run.shift] {
		return false
	}
	delta := inserted - (end - start)
	old := len(v.plain)
	if delta > 0 {
		v.plain = append(v.plain, make([]byte, delta)...)
	}
	copy(v.plain[from+inserted:], v.plain[to:old])
	v.plain = v.plain[:old+delta]
	copy(v.plain[from:], after[start:start+inserted])
	run.end += delta
	if delta != 0 {
		for j := i + 1; j < len(v.sourceText); j++ {
			v.sourceText[j].start += delta
			v.sourceText[j].end += delta
		}
	}
	v.liveSource = after
	return true
}

func (l *mdLayout) searchBlocks(doc *markdown.Document) {
	v := l.v
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		l.blockBreak()
		switch b.Kind {
		case markdown.Paragraph, markdown.Heading, markdown.Item:
			l.appendSpans(doc.Spans(b))
		case markdown.Table:
			for j, cell := range doc.Cells(b) {
				if b.Columns <= 0 {
					break
				}
				if j%b.Columns != 0 {
					v.plain = append(v.plain, ' ')
				} else {
					l.blockBreak()
				}
				l.appendSpans(doc.CellSpans(cell))
			}
		case markdown.Columns:
			for j := range b.ColumnGroup.Contents {
				l.searchBlocks(&b.ColumnGroup.Contents[j].Document)
			}
		case markdown.Details:
			summary, body := doc.DetailSpans(b)
			l.appendSpans(summary)
			if l.style.DetailsCollapsed == nil || !l.style.DetailsCollapsed(b.Start) {
				l.blockBreak()
				l.appendSpans(body)
			}
		case markdown.Code:
			position := l.blockEditStart(b)
			opening, _, _ := strings.Cut(v.liveSource[min(b.Start, len(v.liveSource)):], "\n")
			opening = opening[markdown.QuotePrefixUpTo(opening, b.Quote):]
			indent := len(opening) - len(strings.TrimLeft(opening, " "))
			for rest := b.Text; ; {
				line, tail, more := cutLine(rest)
				start := len(v.plain)
				v.plain = append(v.plain, line...)
				if position < len(v.liveSource) {
					raw, _, _ := strings.Cut(v.liveSource[position:], "\n")
					quote := markdown.QuotePrefixUpTo(raw, b.Quote)
					body := raw[quote:]
					at := position + quote + min(indent, len(body)-len(strings.TrimLeft(body, " ")))
					v.appendSourceText(start, len(v.plain), at+1)
					position += len(raw) + 1
				}
				if !more {
					break
				}
				v.plain = append(v.plain, '\n')
				rest = tail
			}
		}
	}
}

// TextSource returns the source offset of a match or the next mapped run.
func (v *MarkdownView) TextSource(at int) int {
	i := sort.Search(len(v.sourceText), func(i int) bool { return v.sourceText[i].end > at })
	if i == len(v.sourceText) {
		return len(v.liveSource)
	}
	run := v.sourceText[i]
	return min(len(v.liveSource), max(at, run.start)+run.shift)
}
