package markdown

import (
	"strings"
	"unicode"
)

// InlineFormat records the original delimiters and text of an inline style.
type InlineFormat struct {
	Start, BodyStart, BodyEnd, End int
	TextStart, TextEnd             int
}

// InlineFormats inspects the style boundaries in one line of Markdown.
func InlineFormats(value string) []InlineFormat {
	var formats []InlineFormat
	doc := Document{formats: &formats}
	doc.inline(value, 0, 0, "", 0, 0)
	return formats
}

func (d *Document) recordInlineFormat(from, start, end, through, firstSpan int) {
	if d.formats == nil || firstSpan == len(d.spans) {
		return
	}
	first := d.spans[firstSpan]
	last := d.spans[len(d.spans)-1]
	*d.formats = append(*d.formats, InlineFormat{
		Start: from, BodyStart: start, BodyEnd: end, End: through,
		TextStart: int(first.Source) - 1, TextEnd: int(last.Source) - 1 + len(last.Text),
	})
}

// inline parses the inline formatting of s and appends its spans. style and
// link are what the surrounding text already has.
func (d *Document) inline(s string, start int, style Style, link string, linkSource int32, depth int) {
	if depth == 0 {
		// Every search below spends from this budget, so a line made of nothing
		// but unmatched delimiters costs time proportional to its length.
		d.work = 32*len(s) + 4096
	}
	text := 0 // where the plain text not yet emitted begins
	for i := 0; i < len(s); {
		switch c := s[i]; c {
		case '\\':
			if i+1 < len(s) && isPunct(s[i+1]) {
				d.emit(s[text:i], style, link, linkSource, start+text)
				text = i + 1
				i += 2
				continue
			}
		case '`':
			n := run(s, i, '`')
			if end := d.findCodeEnd(s, i+n, n); end >= 0 {
				d.emit(s[text:i], style, link, linkSource, start+text)
				codeStart := i + n
				code := s[codeStart:end]
				if len(code) >= 2 && code[0] == ' ' && code[len(code)-1] == ' ' && strings.Trim(code, " ") != "" {
					code = code[1 : len(code)-1]
					codeStart++
				}
				if code != "" {
					firstSpan := len(d.spans)
					d.spans = append(d.spans, Span{Text: code, Style: style | Mono, Link: link, LinkSource: linkSource, Source: int32(start + codeStart + 1)})
					d.recordInlineFormat(start+i, start+codeStart, start+codeStart+len(code), start+end+n, firstSpan)
				}
				i = end + n
				text = i
				continue
			}
			i += n
			continue
		case '*', '_':
			n := run(s, i, c)
			if n <= 3 && depth < maxNesting {
				if end := d.findEmphasisEnd(s, i, n, c); end >= 0 {
					d.emit(s[text:i], style, link, linkSource, start+text)
					firstSpan := len(d.spans)
					d.inline(s[i+n:end], start+i+n, style|emphasisStyle(n), link, linkSource, depth+1)
					d.recordInlineFormat(start+i, start+i+n, start+end, start+end+n, firstSpan)
					i = end + n
					text = i
					continue
				}
			}
			i += n
			continue
		case '~':
			n := run(s, i, '~')
			if n == 2 && depth < maxNesting {
				if end := d.findEmphasisEnd(s, i, n, c); end >= 0 {
					d.emit(s[text:i], style, link, linkSource, start+text)
					firstSpan := len(d.spans)
					d.inline(s[i+2:end], start+i+2, style|Strike, link, linkSource, depth+1)
					d.recordInlineFormat(start+i, start+i+2, start+end, start+end+2, firstSpan)
					i = end + 2
					text = i
					continue
				}
			}
			i += n
			continue
		case '=':
			n := run(s, i, c)
			if n == 2 && depth < maxNesting {
				if end := d.findEmphasisEnd(s, i, n, c); end >= 0 {
					d.emit(s[text:i], style, link, linkSource, start+text)
					firstSpan := len(d.spans)
					d.inline(s[i+n:end], start+i+n, style|Highlight, link, linkSource, depth+1)
					d.recordInlineFormat(start+i, start+i+2, start+end, start+end+2, firstSpan)
					i = end + n
					text = i
					continue
				}
			}
			i += n
			continue
		case '<':
			if depth < maxNesting {
				color, width := ParseTextColor(s[i:])
				mark, close := Style(color)<<16|coloredText, TextColorClose
				switch {
				case strings.HasPrefix(s[i:], "<u>"):
					width, mark, close = len("<u>"), Underline, "</u>"
				case strings.HasPrefix(s[i:], "<sup>"):
					width, mark, close = len("<sup>"), Superscript, "</sup>"
				case strings.HasPrefix(s[i:], "<sub>"):
					width, mark, close = len("<sub>"), Subscript, "</sub>"
				}
				if width > 0 {
					from := i + width
					if end := d.inlineTagEnd(s, from, s[i:from], close); end > from {
						d.emit(s[text:i], style, link, linkSource, start+text)
						next := style | mark
						if mark&coloredText != 0 {
							next = style&0xffff | mark
						}
						firstSpan := len(d.spans)
						d.inline(s[from:end], start+from, next, link, linkSource, depth+1)
						d.recordInlineFormat(start+i, start+from, start+end, start+end+len(close), firstSpan)
						i = end + len(close) - 1
						text = i + 1
					}
				}
			}
		case '!':
			if i+1 < len(s) && s[i+1] == '[' {
				if image := d.findLink(s, i+1); image.End != 0 {
					d.objects = append(d.objects, InlineObject{Start: start + i, End: start + image.End, TextStart: start + image.LabelStart, Image: true})
					d.emit(s[text:i], style, link, linkSource, start+text)
					d.spans = append(d.spans, Span{
						Text: s[image.LabelStart:image.LabelEnd], Style: style, Link: link, LinkSource: linkSource,
						Image: image.Destination(s), ImageSource: int32(start + i + 1), Source: int32(start + image.LabelStart + 1),
					})
					i = image.End
					text = i
					continue
				}
			}
		case '[':
			if linkSource == 0 && depth < maxNesting {
				if target := d.findLink(s, i); target.End != 0 {
					d.emit(s[text:i], style, link, linkSource, start+text)
					dest := target.Destination(s)
					if !safeLink(dest) && (d.LocalLink == nil || !d.LocalLink(dest)) {
						dest = ""
					}
					d.objects = append(d.objects, InlineObject{Start: start + i, End: start + target.End, TextStart: start + target.LabelStart, Destination: dest})
					part := int32(start + i + 1)
					before := len(d.spans)
					d.inline(s[target.LabelStart:target.LabelEnd], start+target.LabelStart, style, dest, part, depth+1)
					if before == len(d.spans) {
						d.spans = append(d.spans, Span{Style: style, Link: dest, LinkSource: part, Source: int32(start + target.LabelStart + 1)})
					}
					i = target.End
					text = i
					continue
				}
				if (d.WikiHeadingLinks || d.WikiFileLink != nil) && i+1 < len(s) && s[i+1] == '[' {
					label, target, end := ParseWikiLink(s, i)
					if target != "" {
						if target[0] == '#' {
							if !d.WikiHeadingLinks {
								target = ""
							}
						} else if d.WikiFileLink != nil {
							target = d.WikiFileLink(target)
						} else {
							target = ""
						}
					}
					if target != "" {
						d.emit(s[text:i], style, link, linkSource, start+text)
						labelAt := i + 2 + max(0, strings.LastIndex(s[i+2:end-2], label))
						d.objects = append(d.objects, InlineObject{Start: start + i, End: start + end, TextStart: start + labelAt, Destination: target})
						d.emit(label, style, target, int32(start+i+1), start+labelAt)
						i = end
						text = i
						continue
					}
				}
			}
		case 'h':
			if linkSource == 0 && (i == 0 || !isWord(s[i-1])) {
				if end := autolinkEnd(s, i); end > 0 {
					d.emit(s[text:i], style, link, linkSource, start+text)
					d.spans = append(d.spans, Span{Text: s[i:end], Style: style, Link: s[i:end], Source: int32(start + i + 1)})
					i = end
					text = i
					continue
				}
			}
		}
		i++
	}
	d.emit(s[text:], style, link, linkSource, start+text)
}

func (d *Document) emit(text string, style Style, link string, linkSource int32, start int) {
	if text != "" {
		d.spans = append(d.spans, Span{Text: text, Style: style, Link: link, LinkSource: linkSource, Source: int32(start + 1)})
	}
}

func (d *Document) inlineTagEnd(source string, from int, open, close string) int {
	depth := 1
	for i := from; i < len(source) && d.spend(1); i++ {
		if source[i] == '\\' {
			i++
			continue
		}
		if source[i] == '\x60' {
			n := run(source, i, '\x60')
			if end := d.findCodeEnd(source, i+n, n); end >= 0 {
				i = end + n - 1
				continue
			}
		}
		if strings.HasPrefix(source[i:], close) {
			depth--
			if depth == 0 {
				return i
			}
			i += len(close) - 1
			continue
		}
		width := 0
		if close == TextColorClose {
			_, width = ParseTextColor(source[i:])
		} else if strings.HasPrefix(source[i:], open) {
			width = len(open)
		}
		if width > 0 {
			depth++
			i += width - 1
		}
	}
	return -1
}

func emphasisStyle(n int) Style {
	switch n {
	case 1:
		return Italic
	case 2:
		return Bold
	}
	return Bold | Italic
}

// run counts the repeats of c at the start of s[i:].
func run(s string, i int, c byte) int {
	n := 0
	for i+n < len(s) && s[i+n] == c {
		n++
	}
	return n
}

// spend takes n from the scanning budget and reports whether any is left.
func (d *Document) spend(n int) bool {
	d.work -= n
	return d.work > 0
}

// findCodeEnd finds the run of exactly n backticks that closes a code span whose
// content starts at from, and returns where it starts, or -1.
func (d *Document) findCodeEnd(s string, from, n int) int {
	for j := from; j < len(s); {
		if !d.spend(1) {
			return -1
		}
		if s[j] != '`' {
			j++
			continue
		}
		m := run(s, j, '`')
		if m == n {
			return j
		}
		j += m
	}
	return -1
}

// findEmphasisEnd finds the closing delimiter of an emphasis that opens at i
// with n characters c, and returns where it starts, or -1. The opener must be
// followed by text and the closer preceded by text; "_" does not open or close
// inside a word, so snake_case stays as it is.
func (d *Document) findEmphasisEnd(s string, i, n int, c byte) int {
	if i+n >= len(s) || isSpace(s[i+n]) {
		return -1
	}
	if c == '_' && i > 0 && isWord(s[i-1]) {
		return -1
	}
	for j := i + n; j < len(s); {
		if !d.spend(1) {
			return -1
		}
		switch s[j] {
		case '\\':
			j += 2
		case '`':
			m := run(s, j, '`')
			if end := d.findCodeEnd(s, j+m, m); end >= 0 {
				j = end + m
			} else {
				j += m
			}
		case c:
			m := run(s, j, c)
			if m == n && j > i+n && !isSpace(s[j-1]) && (c != '_' || j+m >= len(s) || !isWord(s[j+m])) {
				return j
			}
			j += m
		default:
			j++
		}
	}
	return -1
}

// findLink recognizes [label](destination) at s[i]. It returns where the label
// ends (the index of "]"), the destination, and where the whole link ends; end
// is -1 when s[i:] is not a link.
// InlineObject is a source-backed link or image that can reveal its syntax.
type InlineObject struct {
	Start, End, TextStart int
	Image                 bool
	Destination           string
}

// InlineObjectAt returns the innermost object touched by a source caret.
func (d *Document) InlineObjectAt(at int) InlineObject {
	var result InlineObject
	for _, object := range d.objects {
		if object.Start > at {
			break
		}
		if at <= object.End {
			result = object
		}
	}
	return result
}

// InlineLink gives the byte ranges of an inline Markdown link or image.
// TargetStart and TargetEnd exclude optional angle brackets; End is exclusive.
type InlineLink struct {
	LabelStart, LabelEnd   int
	TargetStart, TargetEnd int
	End                    int
	Angle                  bool
}

// InlineImageTarget returns the destination range of a source-backed inline image.
func InlineImageTarget(source string, object InlineObject) (start, end int, destination string, ok bool) {
	if !object.Image || object.Start < 0 || object.End > len(source) || object.End-object.Start < 5 ||
		source[object.Start:object.Start+2] != "![" {
		return 0, 0, "", false
	}
	syntax := source[object.Start:object.End]
	parser := Document{work: 32*len(syntax) + 4096}
	link := parser.findLink(syntax, 1)
	if link.End != len(syntax) {
		return 0, 0, "", false
	}
	return object.Start + link.TargetStart, object.Start + link.TargetEnd, link.Destination(syntax), true
}

func (d *Document) findLink(s string, i int) InlineLink {
	depth := 0
	j := i
	for ; j < len(s) && j-i <= 1000; j++ {
		if !d.spend(1) || s[j] == '\n' || s[j] == '\r' {
			return InlineLink{}
		}
		switch s[j] {
		case '\\':
			j++
		case '[':
			depth++
		case ']':
			depth--
		}
		if depth == 0 {
			break
		}
	}
	if depth != 0 || j+1 >= len(s) || s[j+1] != '(' {
		return InlineLink{}
	}
	s = s[:min(len(s), j+2+maxLink+400)]
	space := func(at int) int {
		return at + len(s[at:]) - len(strings.TrimLeft(s[at:], " \t"))
	}
	k := space(j + 2)
	if k == len(s) {
		return InlineLink{}
	}
	link := InlineLink{LabelStart: i + 1, LabelEnd: j, TargetStart: k, Angle: s[k] == '<'}
	if link.Angle {
		k++
		link.TargetStart = k
		for k < len(s) && s[k] != '>' {
			if !d.spend(1) || s[k] == '\n' || s[k] == '\r' || s[k] == '<' {
				return InlineLink{}
			}
			if s[k] == '\\' && k+1 < len(s) && isPunct(s[k+1]) {
				k++
			}
			k++
		}
		if k == len(s) {
			return InlineLink{}
		}
		link.TargetEnd = k
		k++
	} else {
		parens := 0
		for ; k < len(s) && !isSpace(s[k]); k++ {
			if !d.spend(1) {
				return InlineLink{}
			}
			if s[k] == ')' && parens == 0 {
				break
			}
			switch s[k] {
			case '\\':
				if k+1 < len(s) && isPunct(s[k+1]) {
					k++
				}
			case '(':
				parens++
			case ')':
				parens--
			}
		}
		if parens != 0 {
			return InlineLink{}
		}
		link.TargetEnd = k
	}
	after := space(k)
	if after >= len(s) {
		return InlineLink{}
	}
	if s[after] != ')' {
		if after == k {
			return InlineLink{}
		}
		quote := s[after]
		switch quote {
		case '"', '\'':
		case '(':
			quote = ')'
		default:
			return InlineLink{}
		}
		after++
		for after < len(s) && s[after] != quote {
			if !d.spend(1) || s[after] == '\r' || s[after] == '\n' {
				return InlineLink{}
			}
			if s[after] == '\\' && after+1 < len(s) && isPunct(s[after+1]) {
				after++
			}
			after++
		}
		if after == len(s) {
			return InlineLink{}
		}
		after = space(after + 1)
		if after == len(s) || s[after] != ')' {
			return InlineLink{}
		}
	}
	link.End = after + 1
	return link
}

// Destination returns the destination without Markdown escapes.
func (link InlineLink) Destination(s string) string {
	dest := s[link.TargetStart:link.TargetEnd]
	if !strings.ContainsRune(dest, '\\') {
		return dest
	}
	var result strings.Builder
	for i := 0; i < len(dest); i++ {
		if dest[i] == '\\' && i+1 < len(dest) && isPunct(dest[i+1]) {
			i++
		}
		result.WriteByte(dest[i])
	}
	return result.String()
}

// ParseWikiLink reads a [[target|label]] at a known unescaped bracket and
// returns the first byte after it. The caller handles Markdown code and escapes.
func ParseWikiLink(s string, start int) (label, target string, end int) {
	if !strings.HasPrefix(s[start:], "[[") || start > 0 && (s[start-1] == '!' || s[start-1] == '[') {
		return "", "", -1
	}
	from := start + 2
	for i := from; i+1 < len(s) && i-from <= maxLink; i++ {
		if s[i] == '[' || s[i] == '\n' || s[i] == '\r' {
			break
		}
		if s[i] != ']' {
			continue
		}
		if s[i+1] != ']' || i+2 < len(s) && s[i+2] == '(' {
			break
		}
		target, alias, aliased := strings.Cut(s[from:i], "|")
		if aliased {
			target = strings.TrimSuffix(target, "\\")
		}
		target = strings.TrimSpace(target)
		title := target
		if strings.HasPrefix(target, "#") {
			title = strings.TrimSpace(target[1:])
			target = "#" + title
		}
		if title == "" || title[0] == '#' || title[0] == '^' {
			break
		}
		label = strings.TrimSpace(alias)
		if label == "" {
			label = title
		}
		return label, target, i + 2
	}
	return "", "", -1
}

// safeLink reports whether dest is a destination worth making clickable.
func safeLink(dest string) bool {
	if dest == "" || len(dest) > maxLink {
		return false
	}
	for i := 0; i < len(dest); i++ {
		if dest[i] <= ' ' || dest[i] == 0x7f {
			return false
		}
	}
	lower := dest
	if len(lower) > 8 {
		lower = lower[:8]
	}
	lower = strings.ToLower(lower)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "mailto:")
}

// autolinkEnd returns where the bare http(s) address starting at s[i] ends, or 0
// if there is none.
func autolinkEnd(s string, i int) int {
	rest := s[i:]
	switch {
	case strings.HasPrefix(rest, "http://"):
		i += 7
	case strings.HasPrefix(rest, "https://"):
		i += 8
	default:
		return 0
	}
	start := i
	for i < len(s) && urlByte(s[i]) && i-start < maxLink-8 {
		i++
	}
	// Trailing punctuation belongs to the sentence, and so does a closing
	// bracket nobody opened.
	for i > start {
		c := s[i-1]
		if strings.IndexByte(".,;:!?'*_~", c) >= 0 {
			i--
			continue
		}
		if c == ')' && strings.Count(s[start:i], "(") < strings.Count(s[start:i], ")") {
			i--
			continue
		}
		if c == ']' && strings.Count(s[start:i], "[") < strings.Count(s[start:i], "]") {
			i--
			continue
		}
		break
	}
	if i <= start {
		return 0
	}
	return i
}

func urlByte(c byte) bool {
	return c > ' ' && c < 0x7f && c != '<' && c != '>' && c != '"' && c != '`' && c != '\\' && c != '|'
}

func isPunct(c byte) bool {
	return c > ' ' && c < 0x7f && !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z')
}

func isWord(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// tableSeparator reports how many columns the line at the start of rest declares
// if it is the "---|:---:" line under a table header, and 0 if it is not.
func tableSeparator(rest string) int {
	end := strings.IndexByte(rest, '\n')
	if end < 0 {
		end = len(rest)
	}
	_, line := stripQuote(strings.TrimSuffix(rest[:end], "\r"))
	trimmed, _ := trimIndent(line)
	if strings.IndexByte(trimmed, '|') < 0 {
		return 0
	}
	columns := 0
	ok := true
	eachCell(trimmed, func(cell string, _ int) {
		columns++
		cell = strings.TrimSpace(cell)
		cell = strings.TrimSuffix(strings.TrimPrefix(cell, ":"), ":")
		if cell == "" || strings.Trim(cell, "-") != "" {
			ok = false
		}
	})
	if !ok || columns == 0 || columns > MaxTableColumns {
		return 0
	}
	return columns
}

// eachCell calls fn with the text of every cell of a table row.
func eachCell(row string, fn func(cell string, start int)) {
	trimmed := strings.TrimLeftFunc(row, unicode.IsSpace)
	body := strings.TrimPrefix(trimmed, "|")
	offset := len(row) - len(body)
	row = strings.TrimRightFunc(body, unicode.IsSpace)
	start := 0
	for i := 0; i < len(row); i++ {
		switch row[i] {
		case '\\':
			i++
		case '|':
			fn(row[start:i], offset+start)
			start = i + 1
		}
	}
	if strings.TrimSpace(row[start:]) != "" {
		fn(row[start:], offset+start)
	}
}

// table reads the table whose header is header and whose separator line starts
// at pos, and returns where the text after it begins.
func (d *Document) table(header, src string, headerStart, pos, quote, columns int) int {
	var aligns [MaxTableColumns]Align
	count := 0
	sepEnd := strings.IndexByte(src[pos:], '\n')
	if sepEnd < 0 {
		sepEnd = len(src) - pos
	}
	_, sep := stripQuote(strings.TrimSuffix(src[pos:pos+sepEnd], "\r"))
	eachCell(sep, func(cell string, _ int) {
		cell = strings.TrimSpace(cell)
		left, right := strings.HasPrefix(cell, ":"), strings.HasSuffix(cell, ":")
		if count >= MaxTableColumns {
			return
		}
		switch {
		case left && right:
			aligns[count] = AlignCenter
		case right:
			aligns[count] = AlignRight
		}
		count++
	})
	pos += sepEnd
	if pos < len(src) {
		pos++
	}
	first := int32(len(d.cells))
	row := func(text string, start int) {
		column := 0
		eachCell(text, func(cell string, offset int) {
			if column >= columns {
				return
			}
			lo := int32(len(d.spans))
			value := strings.TrimLeftFunc(cell, unicode.IsSpace)
			from := start + offset + len(cell) - len(value)
			value = strings.TrimRightFunc(value, unicode.IsSpace)
			d.inline(value, from, 0, "", 0, 0)
			d.cells = append(d.cells, Cell{Align: aligns[column], lo: lo, hi: int32(len(d.spans)), Start: from, End: from + len(value), RawStart: start + offset, RawEnd: start + offset + len(cell)})
			column++
		})
		for ; column < columns; column++ {
			at := int32(len(d.spans))
			d.cells = append(d.cells, Cell{Align: aligns[column], lo: at, hi: at, Start: -1})
		}
	}
	row(header, headerStart)
	for pos < len(src) {
		end := strings.IndexByte(src[pos:], '\n')
		next := len(src)
		if end < 0 {
			end = len(src)
		} else {
			end += pos
			next = end + 1
		}
		raw := strings.TrimSuffix(src[pos:end], "\r")
		_, line := stripQuote(raw)
		trimmed, _ := trimIndent(line)
		if trimmed == "" || strings.IndexByte(trimmed, '|') < 0 {
			break
		}
		row(trimmed, pos+len(raw)-len(strings.TrimLeft(line, " \t")))
		pos = next
	}
	d.Blocks = append(d.Blocks, Block{Kind: Table, Quote: quote, Columns: columns, lo: first, hi: int32(len(d.cells))})
	return pos
}
