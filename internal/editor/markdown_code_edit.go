package editor

import (
	"strings"

	"github.com/vivaui/viva/markdown"
)

type markdownCodeEdit struct {
	closed, finalNewline bool
	quote, indent        int
	prefixes             []string
	continuation         string
}

func markdownCodeRange(source string, block markdown.Block) (start, end int) {
	opening, _, _ := strings.Cut(source[block.Start:block.End], "\n")
	openingEnd := block.Start + len(opening)
	if block.FenceClose >= 0 {
		return openingEnd + 1, block.FenceClose
	}
	// An unclosed fence reaches EOF. Include the opening separator so an
	// edit can add the first code line to an opener at EOF.
	return openingEnd, len(source)
}

func newMarkdownCodeEdit(source string, block markdown.Block, start, end int) (string, *markdownCodeEdit) {
	opening, _, _ := strings.Cut(source[block.Start:block.End], "\n")
	quoteEnd := markdown.QuotePrefix(opening)
	afterQuote := opening[quoteEnd:]
	indent := len(afterQuote) - len(strings.TrimLeft(afterQuote, " "))
	edit := &markdownCodeEdit{
		closed: block.FenceClose >= 0, quote: block.Quote, indent: indent, continuation: opening[:quoteEnd],
		finalNewline: strings.HasSuffix(source[start:end], "\n"),
	}
	if strings.HasSuffix(edit.continuation, ">") {
		edit.continuation += " "
	}
	edit.continuation += afterQuote[:indent]

	body := source[start:end]
	if !edit.closed {
		body = strings.TrimPrefix(body, "\n")
	}
	if body == "" {
		return "", edit
	}
	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	edit.prefixes = make([]string, len(lines))
	for index, line := range lines {
		prefix := edit.linePrefixLength(line)
		edit.prefixes[index], lines[index] = line[:prefix], line[prefix:]
	}
	return strings.Join(lines, "\n"), edit
}

func (edit *markdownCodeEdit) linePrefixLength(line string) int {
	quoteEnd := markdown.QuotePrefixUpTo(line, edit.quote)
	body := line[quoteEnd:]
	return quoteEnd + min(edit.indent, len(body)-len(strings.TrimLeft(body, " ")))
}

func (edit *markdownCodeEdit) sourceText(value string) string {
	if value == "" {
		if !edit.closed && edit.finalNewline {
			return "\n"
		}
		return ""
	}
	lines := strings.Split(value, "\n")
	for index, line := range lines {
		if index < len(edit.prefixes) {
			prefix := edit.prefixes[index]
			original := prefix + line
			if edit.linePrefixLength(original) == len(prefix) {
				lines[index] = original
				continue
			}
		}
		lines[index] = edit.continuation + line
	}
	body := strings.Join(lines, "\n")
	if edit.closed {
		return body + "\n"
	}
	if edit.finalNewline || strings.HasSuffix(value, "\n") {
		body += "\n"
	}
	return "\n" + body
}
