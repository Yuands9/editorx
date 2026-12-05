package editor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"regexp"
	"regexp/syntax"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/text/find"
)

type largeEditQuery struct {
	query                 *find.Query
	expression, continued *regexp.Regexp
	foldedLiteral         []byte
	lineRegexp            bool
	normalizeCRLF         bool
	scope                 text.Span
}

func newLargeEditQuery(query *find.Query) (largeEditQuery, error) {
	result := largeEditQuery{query: query}
	options := query.Options()
	pattern := query.Pattern()
	if query.Empty() || options.CaseSensitive && !options.Regexp && !strings.ContainsRune(pattern, '\r') {
		return result, nil
	}
	if !options.Regexp {
		if !options.CaseSensitive && strings.IndexFunc(pattern, func(ch rune) bool { return ch > unicode.MaxASCII || ch == '\r' }) < 0 {
			result.foldedLiteral = []byte(strings.ToLower(pattern))
		}
		pattern = regexp.QuoteMeta(pattern)
	}
	if !options.CaseSensitive {
		pattern = "(?i)" + pattern
	}
	pattern = "(?m)" + pattern
	var err error
	result.expression, err = regexp.Compile(pattern)
	if err != nil {
		return result, err
	}
	if len(result.foldedLiteral) > 0 {
		return result, nil
	}
	if options.Regexp && result.expression.NumSubexp() <= 8 {
		expression, err := syntax.Parse(pattern, syntax.Perl)
		if err != nil {
			return result, err
		}
		singleLine, consuming := largeRegexpLineShape(expression)
		result.lineRegexp = singleLine && consuming
	}
	// Supply the preceding rune when resuming so ^ and word boundaries see
	// the real context. The first capture is the match after that prefix.
	result.continued, err = regexp.Compile("\\A(?s:..*?)(" + pattern + ")")
	return result, err
}

// The byte-block engine requires a match to consume text and remain within
// one logical line. Document anchors and empty matches use the stream engine.
func largeRegexpLineShape(expression *syntax.Regexp) (singleLine, consuming bool) {
	switch expression.Op {
	case syntax.OpLiteral:
		return !slices.Contains(expression.Rune, '\n'), len(expression.Rune) > 0
	case syntax.OpCharClass:
		for i := 0; i < len(expression.Rune); i += 2 {
			if expression.Rune[i] <= '\n' && expression.Rune[i+1] >= '\n' {
				return false, true
			}
		}
		return true, true
	case syntax.OpAnyCharNotNL:
		return true, true
	case syntax.OpBeginLine, syntax.OpEndLine, syntax.OpWordBoundary, syntax.OpNoWordBoundary, syntax.OpEmptyMatch:
		return true, false
	case syntax.OpCapture, syntax.OpPlus:
		return largeRegexpLineShape(expression.Sub[0])
	case syntax.OpStar, syntax.OpQuest, syntax.OpRepeat:
		line, consumes := largeRegexpLineShape(expression.Sub[0])
		return line, consumes && expression.Op == syntax.OpRepeat && expression.Min > 0
	case syntax.OpConcat, syntax.OpAlternate:
		alternate := expression.Op == syntax.OpAlternate
		consumes := alternate
		for _, child := range expression.Sub {
			line, required := largeRegexpLineShape(child)
			if !line {
				return false, false
			}
			if alternate {
				consumes = consumes && required
			} else {
				consumes = consumes || required
			}
		}
		return true, consumes
	default:
		return false, false
	}
}

func (q largeEditQuery) walk(ctx context.Context, revision *largeEditRevision, from int64, visit func(text.Span, []int) bool) error {
	return q.walkMatches(ctx, revision, from, false, func(span text.Span, groups []int, _ largeEditSearchBlock) bool {
		return visit(span, groups)
	})
}

func (q largeEditQuery) walkMatches(ctx context.Context, revision *largeEditRevision, from int64, keepRaw bool, visit func(text.Span, []int, largeEditSearchBlock) bool) error {
	if q.query.Empty() {
		return nil
	}
	if q.scope.End > 0 {
		scope := q.scope
		section := &largeEditRevision{store: revision.store}
		if err := revision.copyPieces(section, int64(scope.Start), int64(scope.End)); err != nil {
			return err
		}
		q.scope = text.Span{}
		return q.walkMatches(ctx, section, max(0, from-int64(scope.Start)), keepRaw, func(span text.Span, groups []int, block largeEditSearchBlock) bool {
			for i, offset := range groups {
				if offset >= 0 {
					groups[i] += scope.Start
				}
			}
			span.Start += scope.Start
			span.End += scope.Start
			block.start += int64(scope.Start)
			return visit(span, groups, block)
		})
	}
	options := q.query.Options()
	if q.expression == nil || len(q.foldedLiteral) > 0 {
		needle := q.foldedLiteral
		if q.expression == nil {
			needle = []byte(q.query.Pattern())
		}
		return walkLargeEditLiteral(ctx, revision, from, needle, q.expression, options.WholeWord, keepRaw, func(span text.Span, block largeEditSearchBlock) bool {
			return visit(span, nil, block)
		})
	}
	if q.lineRegexp {
		return q.walkLineRegexp(ctx, revision, from, visit)
	}
	return q.walkRegexp(ctx, revision, from, visit)
}

func (q largeEditQuery) walkLineRegexp(ctx context.Context, revision *largeEditRevision, from int64, visit func(text.Span, []int, largeEditSearchBlock) bool) error {
	if from > 0 && from < revision.size {
		// A search resumed inside a line still needs its original context and
		// could begin inside a match. Scan just that line with the stream engine.
		var err error
		from, err = q.walkRegexpLine(ctx, revision, from, visit)
		if err != nil {
			return err
		}
	}
	buffer := make([]byte, largeTextPageBytes/2)
	var normalized []byte
	var crlf []int
	wholeWord := q.query.Options().WholeWord
	literalPrefix, _ := q.expression.LiteralPrefix()
	for from < revision.size {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw := buffer[:min(int64(len(buffer)), revision.size-from)]
		if _, err := revision.ReadAt(raw, from); err != nil {
			return err
		}
		if from+int64(len(raw)) < revision.size {
			end := bytes.LastIndexByte(raw, '\n')
			if end < 0 {
				// No complete line fits the block. Keep unbounded single-line
				// expressions correct without buffering the entire line.
				var err error
				from, err = q.walkRegexpLine(ctx, revision, from, visit)
				if err != nil {
					return err
				}
				continue
			}
			raw = raw[:end+1]
		}
		// Removing CR from CRLF cannot create a match for a prefix that
		// never crosses LF. Leave nonmatching blocks in their original form.
		if literalPrefix != "" && !bytes.Contains(raw, []byte(literalPrefix)) {
			from += int64(len(raw))
			continue
		}
		data := raw
		crlf = crlf[:0]
		if q.normalizeCRLF {
			if first := bytes.Index(raw, []byte("\r\n")); first >= 0 {
				normalized = append(normalized[:0], raw[:first]...)
				for at := first; ; {
					crlf = append(crlf, len(normalized))
					at++
					next := bytes.Index(raw[at:], []byte("\r\n"))
					if next < 0 {
						normalized = append(normalized, raw[at:]...)
						break
					}
					normalized = append(normalized, raw[at:at+next]...)
					at += next
				}
				data = normalized
			}
		}
		block := largeEditSearchBlock{start: from, data: raw}
		for _, groups := range q.expression.FindAllSubmatchIndex(data, -1) {
			if wholeWord && !largeEditWholeWord(data, groups[0], groups[1]) {
				continue
			}
			for i, offset := range groups {
				if offset >= 0 {
					groups[i] = int(from) + offset + sort.SearchInts(crlf, offset)
				}
			}
			if !visit(text.Span{Start: groups[0], End: groups[1]}, groups, block) {
				return nil
			}
		}
		from += int64(len(raw))
	}
	return nil
}

func (q largeEditQuery) walkRegexpLine(ctx context.Context, revision *largeEditRevision, from int64, visit func(text.Span, []int, largeEditSearchBlock) bool) (int64, error) {
	line, err := revision.lineAt(from)
	if err != nil {
		return from, err
	}
	end, err := revision.lineStart(line + 1)
	if err != nil {
		return from, err
	}
	lineRevision := *revision
	lineRevision.size = end
	next := end
	err = q.walkRegexp(ctx, &lineRevision, from, func(span text.Span, groups []int, block largeEditSearchBlock) bool {
		if !visit(span, groups, block) {
			next = revision.size
			return false
		}
		return true
	})
	return next, err
}

func largeEditWholeWord(data []byte, start, end int) bool {
	first, _ := utf8.DecodeRune(data[start:end])
	before, _ := utf8.DecodeLastRune(data[:start])
	last, _ := utf8.DecodeLastRune(data[start:end])
	after, _ := utf8.DecodeRune(data[end:])
	return (!isSearchWordRune(first) || !isSearchWordRune(before)) &&
		(!isSearchWordRune(last) || !isSearchWordRune(after))
}

func (q largeEditQuery) walkRegexp(ctx context.Context, revision *largeEditRevision, from int64, visit func(text.Span, []int, largeEditSearchBlock) bool) error {
	options := q.query.Options()
	reader := largeEditSearchReader{ctx: ctx, revision: revision, buffer: make([]byte, largeTextPageBytes), normalizeCRLF: q.normalizeCRLF}
	previousEnd := -1
	for from <= revision.size {
		reader.position = from
		expression := q.expression
		if from > 0 {
			reader.position -= int64(reader.precedingRuneSize(from))
			expression = q.continued
		}
		base := int(reader.position)
		groups := expression.FindReaderSubmatchIndex(&reader)
		if reader.err != nil {
			return reader.err
		}
		if groups == nil {
			return nil
		}
		if from > 0 {
			groups = groups[2:]
		}
		for i, offset := range groups {
			if offset >= 0 {
				groups[i] = base + offset
			}
		}
		span := text.Span{Start: groups[0], End: groups[1]}
		empty := span.Start == span.End
		word := !options.WholeWord || empty || reader.wholeWord(span)
		block := largeEditSearchBlock{start: reader.start, data: reader.buffer[:reader.end-reader.start]}
		if word && (!empty || span.Start != previousEnd) && !visit(span, groups, block) {
			return reader.err
		}
		previousEnd = span.End
		from = int64(span.End)
		if empty || !word && !options.Regexp {
			_, size := reader.runeAt(int64(span.Start))
			from = int64(span.Start) + int64(max(1, size))
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return reader.err
}

// A view of the current raw scan buffer, valid until the match callback returns.
type largeEditSearchBlock struct {
	start int64
	data  []byte
}

func (b largeEditSearchBlock) bytes(start, end int64) []byte {
	if start < b.start || end > b.start+int64(len(b.data)) {
		return nil
	}
	return b.data[start-b.start : end-b.start]
}

// Literal search uses byte blocks and retains enough bytes for matches and
// word boundaries across block edges. ASCII folding preserves byte offsets.
func walkLargeEditLiteral(ctx context.Context, revision *largeEditRevision, from int64, needle []byte, folded *regexp.Regexp, wholeWord, keepRaw bool, visit func(text.Span, largeEditSearchBlock) bool) error {
	if len(needle) == 0 {
		return nil
	}
	foldKelvin := folded != nil && bytes.ContainsRune(needle, 'k')
	foldLongS := folded != nil && bytes.ContainsRune(needle, 's')
	width := len(needle)
	if foldKelvin || foldLongS {
		// Unicode simple folding also matches Kelvin sign to K and long S to S.
		width *= 3
	}
	contextBytes := 0
	if wholeWord {
		contextBytes = utf8.UTFMax
	}
	buffer := make([]byte, largeTextPageBytes+width-1+2*contextBytes)
	var foldedBuffer []byte
	if keepRaw && folded != nil {
		foldedBuffer = make([]byte, len(buffer))
	}
	for from < revision.size {
		if err := ctx.Err(); err != nil {
			return err
		}
		base := max(0, from-int64(contextBytes))
		limit := min(revision.size, from+largeTextPageBytes)
		end := min(revision.size, limit+int64(width-1+contextBytes))
		block := buffer[:end-base]
		if _, err := revision.ReadAt(block, base); err != nil {
			return err
		}
		raw := largeEditSearchBlock{start: base, data: block}
		unicodeFold := foldKelvin && bytes.Contains(block, []byte("K")) || foldLongS && bytes.Contains(block, []byte("ſ"))
		if folded != nil && !unicodeFold {
			if keepRaw {
				copy(foldedBuffer, block)
				block = foldedBuffer[:len(block)]
			}
			for i, ch := range block {
				if ch >= 'A' && ch <= 'Z' {
					block[i] = ch + ('a' - 'A')
				}
			}
		}
		cursor := int(from - base)
		for base+int64(cursor) < limit {
			var start, end int
			if unicodeFold {
				span := folded.FindIndex(block[cursor:])
				if span == nil {
					break
				}
				start, end = cursor+span[0], cursor+span[1]
			} else {
				index := bytes.Index(block[cursor:], needle)
				if index < 0 {
					break
				}
				start = cursor + index
				end = start + len(needle)
			}
			if base+int64(start) >= limit {
				break
			}
			if wholeWord {
				if !largeEditWholeWord(block, start, end) {
					_, size := utf8.DecodeRune(block[start:end])
					cursor = start + size
					continue
				}
			}
			if !visit(text.Span{Start: int(base) + start, End: int(base) + end}, raw) {
				return nil
			}
			cursor = end
		}
		from = max(limit, base+int64(cursor))
	}
	return nil
}

type largeEditSearchReader struct {
	ctx                  context.Context
	revision             *largeEditRevision
	buffer               []byte
	start, end, position int64
	err                  error
	normalizeCRLF        bool
}

func (r *largeEditSearchReader) at(offset int64) []byte {
	if r.err != nil || offset >= r.revision.size {
		return nil
	}
	if offset < r.start || r.end-offset < min(utf8.UTFMax, r.revision.size-offset) {
		r.start = max(0, offset-utf8.UTFMax)
		r.end = min(r.revision.size, r.start+int64(len(r.buffer)))
		r.err = r.ctx.Err()
		if r.err == nil {
			_, r.err = r.revision.ReadAt(r.buffer[:r.end-r.start], r.start)
		}
		if r.err != nil {
			return nil
		}
	}
	return r.buffer[offset-r.start : r.end-r.start]
}

func (r *largeEditSearchReader) runeAt(offset int64) (rune, int) {
	value := r.at(offset)
	if r.normalizeCRLF && len(value) >= 2 && value[0] == '\r' && value[1] == '\n' {
		// Present the editor's newline while keeping the original byte span.
		return '\n', 2
	}
	return utf8.DecodeRune(value)
}

func (r *largeEditSearchReader) ReadRune() (rune, int, error) {
	ch, size := r.runeAt(r.position)
	if r.err != nil {
		return 0, 0, r.err
	}
	if size == 0 {
		return 0, 0, io.EOF
	}
	r.position += int64(size)
	return ch, size, nil
}

func (r *largeEditSearchReader) precedingRuneSize(offset int64) int {
	start := max(0, offset-utf8.UTFMax)
	value := r.at(start)
	if r.err != nil {
		return 0
	}
	prefix := value[:offset-start]
	if r.normalizeCRLF && len(prefix) >= 2 && prefix[len(prefix)-2] == '\r' && prefix[len(prefix)-1] == '\n' {
		return 2
	}
	_, size := utf8.DecodeLastRune(prefix)
	return size
}

func isSearchWordRune(ch rune) bool {
	return ch == '_' || unicode.IsLetter(ch) || unicode.IsDigit(ch)
}

func (r *largeEditSearchReader) wholeWord(span text.Span) bool {
	start, end := int64(span.Start), int64(span.End)
	first, _ := r.runeAt(start)
	if start > 0 && isSearchWordRune(first) {
		previous, _ := r.runeAt(start - int64(r.precedingRuneSize(start)))
		if isSearchWordRune(previous) {
			return false
		}
	}
	last, _ := r.runeAt(end - int64(r.precedingRuneSize(end)))
	next, _ := r.runeAt(end)
	return !isSearchWordRune(last) || !isSearchWordRune(next)
}

func (q largeEditQuery) replacement(revision *largeEditRevision, span text.Span, groups []int, template string) (string, error) {
	if q.expression == nil || !q.query.Options().Regexp || !strings.Contains(template, "$") {
		return template, nil
	}
	value, err := revision.read(int64(span.Start), int64(span.End))
	if err != nil {
		return "", fmt.Errorf(uiText("读取正则匹配内容失败：%w"), err)
	}
	for i, offset := range groups {
		if offset >= 0 {
			groups[i] = offset - span.Start
		}
	}
	return string(q.expression.ExpandString(nil, template, value, groups)), nil
}
