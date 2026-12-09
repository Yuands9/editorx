package markdown

import "strings"

// readDetails recognizes a Markdown disclosure with an explicit summary and
// an inline-formatted body. The entire disclosure remains one source block.
func (d *Document) readDetails(source string, start, next int) (Block, int, bool) {
	summaryLine, _, ok := strings.Cut(source[next:], "\n")
	summary, hasOpen := strings.CutPrefix(strings.TrimSpace(summaryLine), "<summary>")
	summary, hasClose := strings.CutSuffix(summary, "</summary>")
	if !ok || !hasOpen || !hasClose || summary == "" {
		return Block{}, next, false
	}
	bodyStart := next + len(summaryLine) + 1
	bodyEnd := bodyStart
	for {
		line, tail, more := strings.Cut(source[bodyEnd:], "\n")
		trimmed := strings.TrimSpace(line)
		if trimmed == "</details>" {
			end := bodyEnd + len(strings.TrimSuffix(line, "\r"))
			through := end
			if more {
				through = len(source) - len(tail)
			}
			summaryStart := next + strings.Index(summaryLine, "<summary>") + len("<summary>")
			block := Block{Kind: Details, Start: start, End: end, SummaryStart: summaryStart,
				SummaryEnd: summaryStart + len(summary), BodyStart: bodyStart, BodyEnd: bodyEnd,
				lo: int32(len(d.spans))}
			d.inline(summary, summaryStart, 0, "", 0, 0)
			block.summaryHi = int32(len(d.spans))
			body := strings.TrimSuffix(strings.TrimSuffix(source[bodyStart:bodyEnd], "\n"), "\r")
			block.BodyEnd = bodyStart + len(body)
			at := bodyStart
			for i, paragraph := range strings.Split(body, "\n") {
				if i != 0 {
					d.spans = append(d.spans, Span{Text: Newline})
				}
				d.inline(strings.TrimSuffix(paragraph, "\r"), at, 0, "", 0, 0)
				at += len(paragraph) + 1
			}
			block.hi = int32(len(d.spans))
			return block, through, true
		}
		if !more || trimmed == "<details>" || trimmed == "<details open>" {
			return Block{}, next, false
		}
		bodyEnd = len(source) - len(tail)
	}
}

func (d *Document) DetailSpans(block *Block) (summary, body []Span) {
	return d.spans[block.lo:block.summaryHi], d.spans[block.summaryHi:block.hi]
}
