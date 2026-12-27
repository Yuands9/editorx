// Package markdown parses the Markdown that chat assistants and release notes
// are written in: headings, paragraphs, bulleted and numbered lists, block
// quotes, fenced code, rules and pipe tables, with bold, italic, strike,
// inline code and links inside them.
//
// It is a reader for display, not a CommonMark implementation. The result is a
// flat list of blocks (lists and quotes are a depth on a block, not a tree)
// whose text is sliced from the source, so parsing builds no strings except for
// the rare fenced block that sits inside a list or a quote. A Document keeps its
// storage between calls to Parse: re-parsing a message that grows by a few
// words allocates nothing once the Document is warm.
//
// A newline inside a paragraph is a line break, as it is in chat. Text that is
// not closed (a "**" with no partner, a fence nobody ended yet) stays as typed,
// so half a message that is still arriving reads sensibly. Links are kept only
// when they point to http, https or mailto by default. Applications can opt
// into same-document wiki links. Other destinations are shown as plain text. HTML, footnotes and indented code are not interpreted; an image is a
// Span whose Image is its destination.
package markdown

import "strings"

// Kind says what a Block is.
type Kind uint8

const (
	// Paragraph is running text.
	Paragraph Kind = iota
	// Heading is a line that begins with one to six "#".
	Heading
	// Item is one list item. A line that continues it belongs to the same Item.
	Item
	// Code is a fenced block of code.
	Code
	// Rule is a horizontal rule.
	Rule
	// Table is a pipe table; its first row is the header.
	Table
	// Details is a disclosure with a summary and an inline-formatted body.
	Details
	// Columns holds two side-by-side editable Markdown documents.
	Columns
)

// Style is the inline formatting of a Span.
type Style uint64

const (
	Bold Style = 1 << iota
	Italic
	Strike
	// Mono marks inline code.
	Mono
	Underline
	Highlight
	coloredText
	Superscript
	Subscript
)

// Span is a run of inline text with one style and at most one link.
type Span struct {
	Text  string
	Style Style
	// Link is the destination when the text is a link, and empty otherwise.
	// HTTP, HTTPS and mailto destinations are supported. Same-document heading
	// fragments are available when WikiHeadingLinks is set.
	Link string
	// Image is the destination of an image (![alt](destination)) as written,
	// whatever its scheme, and empty for text; Text is then the alt text. The
	// package never reads it: a view asks the application for the bitmap.
	Image string
	// Source fields are byte offsets plus one. Zero means no inline object.
	Source, LinkSource, ImageSource int32
}

// Newline is the Text of the Span that separates two lines of a block.
const Newline = "\n"

// Align is the horizontal alignment of a table column.
type Align uint8

const (
	AlignLeft Align = iota
	AlignCenter
	AlignRight
)

// Cell is one cell of a Table. Read its text with Document.CellSpans.
type Cell struct {
	Align Align
	// Start and End are the cell text range, excluding the surrounding padding.
	// Start is -1 for a cell synthesized to pad a short row.
	Start, End       int
	RawStart, RawEnd int
	lo, hi           int32
}

// TaskState is the state of an item's optional task marker.
type TaskState uint8

const (
	NotTask TaskState = iota
	TaskUnchecked
	TaskChecked
)

// Block is one block of a Document, in reading order.
type Block struct {
	Kind Kind
	// Level is the heading level (1 to 6) of a Heading and the nesting depth of
	// an Item, 0 for the outermost list. For a Paragraph it is how many list
	// levels the paragraph sits inside: 0 for ordinary text, 1 for a paragraph
	// indented under an outermost item.
	Level int
	// Quote is how many block quotes the block is inside.
	Quote int
	// Alert names a GitHub-style Markdown callout inside a quote.
	Alert string
	Align Align
	// HeadingTextEnd is the end of the title text for a Setext heading.
	HeadingTextEnd           int
	SummaryStart, SummaryEnd int
	BodyStart, BodyEnd       int
	summaryHi                int32
	// Number is the value of an ordered Item's marker, and 0 for a bullet.
	Number int
	// ItemTextStart is the source byte where an Item's inline text begins.
	ItemTextStart int
	Task          TaskState
	// TaskOffset is the byte inside the brackets when Task is not NotTask.
	TaskOffset int
	// Info is the text after the opening fence of a Code block: usually a
	// language name.
	Info string
	// Text is the content of a Code block, without the final line break.
	Text string
	// FenceClose is the source byte at the start of a Code block's closing
	// fence line, or -1 if the fence is unclosed.
	FenceClose int
	// Columns is the number of columns of a Table.
	Columns     int
	ColumnGroup *ColumnGroup
	TableLayout *TableLayout
	// Start and End are the byte range of the block in the text given to
	// Document.Parse: from the first byte of its first line to the end of its
	// last line, not counting that line's break. Both lie on line boundaries,
	// which are character boundaries whatever the text, and the ranges of
	// consecutive blocks do not overlap. For a Code block they include the
	// fences; for a quoted or indented block, the quote markers and the indent.
	Start, End int

	lo, hi int32 // inline spans, or table cells
}

// Document is a parsed text. The zero value is empty and ready for Parse.
type Document struct {
	Blocks []Block
	// WikiHeadingLinks enables [[#Heading]] and [[#Heading|label]].
	WikiHeadingLinks bool
	// WikiFileLink maps a [[file]] target to an application destination.
	WikiFileLink func(string) string
	// LocalLink optionally recognizes application-specific destinations.
	LocalLink func(string) bool
	// EditBlankQuotes keeps quote markers on otherwise empty, editable lines.
	EditBlankQuotes bool

	spans   []Span
	formats *[]InlineFormat
	objects []InlineObject
	cells   []Cell
	stack   []int // marker indents of the open list levels
	code    []byte
	work    int // inline scanning left, see inline.go
}

// Spans returns the inline content of a Paragraph, Heading or Item. It is valid
// until the next call to Parse.
func (d *Document) Spans(b *Block) []Span {
	if b.Kind == Table || b.Kind == Code || b.Kind == Rule {
		return nil
	}
	return d.spans[b.lo:b.hi]
}

// Cells returns the cells of a Table, row by row: Columns cells make a row and
// the first row is the header.
func (d *Document) Cells(b *Block) []Cell {
	if b.Kind != Table {
		return nil
	}
	return d.cells[b.lo:b.hi]
}

// CellSpans returns the inline content of a table cell.
func (d *Document) CellSpans(c Cell) []Span { return d.spans[c.lo:c.hi] }

// VisitImages includes inline images in tables and nested column documents.
func (d *Document) VisitImages(visit func(Span)) {
	for i := range d.spans {
		if d.spans[i].Image != "" {
			visit(d.spans[i])
		}
	}
	for i := range d.Blocks {
		if group := d.Blocks[i].ColumnGroup; group != nil {
			for j := range group.Contents {
				group.Contents[j].Document.VisitImages(visit)
			}
		}
	}
}

// Limits that keep a hostile text from costing more than a linear amount of work.
const (
	maxQuote   = 8
	maxLevel   = 16
	maxLink    = 2048
	maxNesting = 6
)

// MaxTableColumns is the largest number of columns supported by a pipe table.
const MaxTableColumns = 24

// Parse replaces the content of d with the blocks of src.
func (d *Document) Parse(src string) {
	d.Blocks = d.Blocks[:0]
	d.spans = d.spans[:0]
	d.objects = d.objects[:0]
	d.cells = d.cells[:0]
	d.stack = d.stack[:0]

	var (
		code       bool // inside a fenced block
		raw        bool // its text is a slice of src; otherwise it is collected in d.code
		fence      byte
		fenceLen   int
		fenceQuote int
		fenceInd   int
		codeStart  int
		codeEnd    int
		codeLines  int
		// open is the block that the next line continues if it is plain text: the
		// paragraph or item just before it, with no blank line between. -1 if none.
		open = -1
	)
	finishCode := func() {
		block := &d.Blocks[len(d.Blocks)-1]
		if raw {
			block.Text = src[codeStart:max(codeEnd, codeStart)]
		} else {
			block.Text = string(d.code)
		}
		code = false
	}
	for pos := 0; pos < len(src); {
		lineStart := pos
		end := strings.IndexByte(src[pos:], '\n')
		if end < 0 {
			end = len(src)
			pos = len(src)
		} else {
			end += pos
			pos = end + 1
		}
		line := strings.TrimSuffix(src[lineStart:end], "\r")
		lineEnd := lineStart + len(line)

		if code {
			body := line
			if fenceQuote > 0 {
				_, body = stripQuoteUpTo(line, fenceQuote)
			}
			d.Blocks[len(d.Blocks)-1].End = lineEnd
			if trimmed, indent := trimIndent(body); indent <= 3 && closesFence(trimmed, fence, fenceLen) {
				d.Blocks[len(d.Blocks)-1].FenceClose = lineStart
				finishCode()
				continue
			}
			if raw {
				codeEnd = lineStart + len(line)
			} else {
				if codeLines > 0 {
					d.code = append(d.code, '\n')
				}
				d.code = append(d.code, cutIndent(body, fenceInd)...)
			}
			codeLines++
			continue
		}

		if percent, ok := ColumnPercent(line); ok {
			if block, through, valid := d.readColumns(src, lineStart, pos, percent); valid {
				d.Blocks = append(d.Blocks, block)
				d.stack = d.stack[:0]
				open, pos = -1, through
				continue
			}
		}
		if line == "<details>" || line == "<details open>" {
			if block, through, ok := d.readDetails(src, lineStart, pos); ok {
				d.Blocks = append(d.Blocks, block)
				d.stack = d.stack[:0]
				open, pos = -1, through
				continue
			}
		}

		quote, line := stripQuote(line)
		trimmed, indent := trimIndent(line)
		trimmedStart := lineEnd - len(strings.TrimLeft(line, " \t"))
		if trimmed == "" {
			if quote > 0 && d.EditBlankQuotes {
				at := int32(len(d.spans))
				d.Blocks = append(d.Blocks, Block{Kind: Paragraph, Quote: quote, Start: lineStart, End: lineEnd, lo: at, hi: at})
			}
			open = -1
			continue
		}
		align, textEnd, aligned := BlockAlignment(trimmed)
		if indent <= 3 {
			if ch, n, info, ok := opensFence(trimmed); ok {
				code, fence, fenceLen, fenceQuote, fenceInd, codeLines = true, ch, n, quote, indent, 0
				raw = quote == 0 && indent == 0
				codeStart, codeEnd = pos, pos
				d.code = d.code[:0]
				d.Blocks = append(d.Blocks, Block{Kind: Code, Quote: quote, Info: info, FenceClose: -1, Start: lineStart, End: lineEnd})
				d.stack = d.stack[:0]
				open = -1
				continue
			}
			if open >= 0 {
				title := &d.Blocks[open]
				marker := strings.TrimSpace(trimmed[:textEnd])
				if title.Kind == Paragraph && title.Quote == quote && title.Level == 0 && title.Alert == "" && marker != "" {
					level := 0
					if strings.Trim(marker, "=") == "" {
						level = 1
					} else if strings.Trim(marker, "-") == "" {
						level = 2
					}
					if level > 0 {
						title.Kind, title.Level, title.HeadingTextEnd, title.End = Heading, level, title.End, lineEnd
						if aligned {
							title.Align = align
						}
						open = -1
						continue
					}
				}
			}
			if isRule(trimmed) {
				d.Blocks = append(d.Blocks, Block{Kind: Rule, Quote: quote, Start: lineStart, End: lineEnd})
				d.stack = d.stack[:0]
				open = -1
				continue
			}
			headingText := strings.TrimRight(trimmed[:textEnd], " \t")
			if level, text, ok := heading(headingText); ok {
				lo := int32(len(d.spans))
				d.inline(text, trimmedStart+level+strings.Index(trimmed[level:], text), 0, "", 0, 0)
				d.Blocks = append(d.Blocks, Block{Kind: Heading, Level: level, Quote: quote, Align: align, Start: lineStart, End: lineEnd, lo: lo, hi: int32(len(d.spans))})
				d.stack = d.stack[:0]
				open = -1
				continue
			}
		}
		if number, markerEnd, ok := listItem(trimmed); ok {
			// The levels of a list are told apart by how far its markers are indented.
			for len(d.stack) > 0 && d.stack[len(d.stack)-1] > indent {
				d.stack = d.stack[:len(d.stack)-1]
			}
			if len(d.stack) == 0 || d.stack[len(d.stack)-1] < indent {
				d.stack = append(d.stack, indent)
			}
			block := Block{
				Kind: Item, Level: min(len(d.stack)-1, maxLevel), Quote: quote, Number: number,
				Start: lineStart, End: lineEnd, lo: int32(len(d.spans)), ItemTextStart: lineEnd,
			}
			text := strings.TrimSpace(trimmed[markerEnd:])
			if text != "" {
				block.ItemTextStart = trimmedStart + markerEnd +
					strings.Index(trimmed[markerEnd:], text)
			}
			if len(text) >= 3 && text[0] == '[' && text[2] == ']' &&
				(len(text) == 3 || text[3] == ' ' || text[3] == '\t') {
				switch text[1] {
				case ' ':
					block.Task = TaskUnchecked
				case 'x', 'X':
					block.Task = TaskChecked
				}
				if block.Task != NotTask {
					block.TaskOffset = block.ItemTextStart + 1
					body := strings.TrimLeft(text[3:], " \t")
					block.ItemTextStart += len(text) - len(body)
					if body == "" {
						block.ItemTextStart = lineEnd
					}
					text = body
				}
			}
			d.inline(text, block.ItemTextStart, 0, "", 0, 0)
			block.hi = int32(len(d.spans))
			d.Blocks = append(d.Blocks, block)
			open = len(d.Blocks) - 1
			continue
		}
		if pos < len(src) && strings.IndexByte(trimmed, '|') >= 0 {
			if columns := tableSeparator(src[pos:]); columns > 0 {
				pos = d.table(trimmed, src, trimmedStart, pos, quote, columns)
				// The table ends where its last row does, before that row's break.
				table := &d.Blocks[len(d.Blocks)-1]
				table.Start, table.End = lineStart, pos
				if table.End > lineStart && src[table.End-1] == '\n' {
					table.End--
				}
				if table.End > lineStart && src[table.End-1] == '\r' {
					table.End--
				}
				pos = table.readTableLayout(src, pos)
				d.stack = d.stack[:0]
				open = -1
				continue
			}
		}
		if aligned && (open < 0 || d.Blocks[open].Kind == Paragraph) {
			trimmed = strings.TrimRight(trimmed[:textEnd], " \t")
		}
		if open >= 0 && d.Blocks[open].Quote == quote {
			// Another line of the same paragraph or item.
			if aligned && d.Blocks[open].Kind == Paragraph {
				d.Blocks[open].Align = align
			}
			d.spans = append(d.spans, Span{Text: Newline})
			d.inline(trimmed, trimmedStart, 0, "", 0, 0)
			d.Blocks[open].hi = int32(len(d.spans))
			d.Blocks[open].End = lineEnd
			continue
		}
		// Running text. Indented under a list item it belongs to that item.
		level := 0
		for _, marker := range d.stack {
			if marker < indent {
				level++
			}
		}
		if level == 0 {
			d.stack = d.stack[:0]
		}
		lo := int32(len(d.spans))
		alert := ""
		if quote > 0 && strings.HasPrefix(trimmed, "[!") {
			if name, suffix, found := strings.Cut(trimmed[2:], "]"); found &&
				(suffix == "" || strings.HasPrefix(suffix, " ")) {
				switch strings.ToUpper(name) {
				case "NOTE", "TIP", "IMPORTANT", "WARNING", "CAUTION":
					alert = name
					d.emit(name, Bold, "", 0, trimmedStart+2)
					if suffix != "" {
						d.inline(suffix, trimmedStart+len(name)+3, 0, "", 0, 0)
					}
				}
			}
		}
		if alert == "" {
			d.inline(trimmed, trimmedStart, 0, "", 0, 0)
		}
		d.Blocks = append(d.Blocks, Block{Kind: Paragraph, Level: min(level, maxLevel), Quote: quote, Alert: alert, Align: align, Start: lineStart, End: lineEnd, lo: lo, hi: int32(len(d.spans))})
		open = len(d.Blocks) - 1
	}
	if code {
		finishCode()
	}
}

// stripQuote removes the block quote markers at the start of line and counts them.
// QuotePrefix returns the byte length of the leading quote markers on a line.
func QuotePrefix(line string) int {
	return QuotePrefixUpTo(line, maxQuote)
}

// QuotePrefixUpTo returns the byte length of up to depth leading quote
// markers, leaving any further '>' characters in the content.
func QuotePrefixUpTo(line string, depth int) int {
	_, rest := stripQuoteUpTo(line, depth)
	return len(line) - len(rest)
}

func stripQuote(line string) (depth int, rest string) {
	return stripQuoteUpTo(line, maxQuote)
}

func stripQuoteUpTo(line string, limit int) (depth int, rest string) {
	for depth < limit {
		trimmed, indent := trimIndent(line)
		if indent > 3 || trimmed == "" || trimmed[0] != '>' {
			break
		}
		line = strings.TrimPrefix(strings.TrimLeft(line, " \t")[1:], " ")
		depth++
	}
	return depth, line
}

// trimIndent cuts the blanks off both ends of line and counts those at the start
// (a tab counts as four).
func trimIndent(line string) (trimmed string, indent int) {
	i := 0
scan:
	for ; i < len(line); i++ {
		switch line[i] {
		case ' ':
			indent++
		case '\t':
			indent += 4
		default:
			break scan
		}
	}
	return strings.TrimRight(line[i:], " \t"), indent
}

// cutIndent removes up to n leading blanks from line.
func cutIndent(line string, n int) string {
	i := 0
	for i < len(line) && i < n && line[i] == ' ' {
		i++
	}
	return line[i:]
}

// opensFence recognizes ``` or ~~~ (three or more) with an optional info string.
func opensFence(trimmed string) (ch byte, n int, info string, ok bool) {
	if trimmed == "" || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, 0, "", false
	}
	ch = trimmed[0]
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, "", false
	}
	info = strings.TrimSpace(trimmed[n:])
	if ch == '`' && strings.IndexByte(info, '`') >= 0 {
		return 0, 0, "", false // ```code``` on one line is inline code
	}
	if i := strings.IndexAny(info, " \t"); i >= 0 {
		info = info[:i]
	}
	return ch, n, info, true
}

// closesFence reports whether trimmed ends a block opened with n fence characters.
func closesFence(trimmed string, ch byte, n int) bool {
	count := 0
	for count < len(trimmed) && trimmed[count] == ch {
		count++
	}
	return count >= n && count == len(trimmed)
}

// isRule recognizes three or more of "-", "*" or "_", with blanks allowed between.
func isRule(trimmed string) bool {
	ch := trimmed[0]
	if ch != '-' && ch != '*' && ch != '_' {
		return false
	}
	count := 0
	for i := 0; i < len(trimmed); i++ {
		switch trimmed[i] {
		case ch:
			count++
		case ' ', '\t':
		default:
			return false
		}
	}
	return count >= 3
}

// heading recognizes one to six "#" followed by a blank or the end of the line.
func heading(trimmed string) (level int, text string, ok bool) {
	for level < len(trimmed) && trimmed[level] == '#' {
		level++
	}
	if level == 0 || level > 6 || (level < len(trimmed) && trimmed[level] != ' ' && trimmed[level] != '\t') {
		return 0, "", false
	}
	text = strings.TrimSpace(trimmed[level:])
	// A closing run of "#" is decoration.
	if cut := strings.TrimRight(text, "#"); cut != text && (cut == "" || cut[len(cut)-1] == ' ') {
		text = strings.TrimSpace(cut)
	}
	return level, text, true
}

// listItem recognizes "- ", "* ", "+ " and "1. " or "1) " markers.
func listItem(trimmed string) (number, markerEnd int, ok bool) {
	markerEnd = 1
	switch trimmed[0] {
	case '-', '*', '+':
	default:
		digits := 0
		for digits < len(trimmed) && digits < 9 && trimmed[digits] >= '0' && trimmed[digits] <= '9' {
			number = number*10 + int(trimmed[digits]-'0')
			digits++
		}
		if digits == 0 || digits >= len(trimmed) || (trimmed[digits] != '.' && trimmed[digits] != ')') {
			return 0, 0, false
		}
		markerEnd = digits + 1
	}
	if markerEnd < len(trimmed) && trimmed[markerEnd] != ' ' && trimmed[markerEnd] != '\t' {
		return 0, 0, false
	}
	return number, markerEnd, true
}
