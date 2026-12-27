package editor

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/text/find"
)

func (m *editorApp) replaceMarkdownPreview(tab *editorTab, all bool) {
	s, live := &tab.search, &tab.markdownInput.live
	p, editor := &s.markdown, tab.source.text
	tab.flushPreviewSearch()
	if !s.open || !s.replacing || !live.available() || s.composing() || editor.CompositionActive() ||
		len(p.matches) == 0 || !all && p.current < 0 || p.current >= len(p.matches) || p.pattern != s.query.String() || p.options != s.options {
		return
	}
	source := editor.CommittedString()
	if p.source != source {
		return
	}
	query := p.compiled
	if query == nil {
		return
	}
	template := s.replacementTextFor(query)
	var current text.Span
	if !all {
		current = p.matches[p.current]
	}
	if !all && (p.blocked || current.End > tab.markdown.View.TextLen()) {
		p.reveal = true
		p.message = uiText("请先定位到匹配位置再替换")
		return
	}
	var replacements []find.Edit
	if all {
		replacements = query.Replacements(nil, p.text, template)
	} else {
		replacements = []find.Edit{{Start: current.Start, End: current.End,
			Text: query.Replacement(p.text, current, template)}}
	}
	matches := make([]text.Span, len(replacements))
	for index, edit := range replacements {
		matches[index] = text.Span{Start: edit.Start, End: edit.End}
	}
	view := &tab.markdown.View
	if p.full != nil {
		view = p.full
	}
	ranges := view.SourceRunsForText(matches)
	doc := live.document()
	edits := make([]find.Edit, 0, len(replacements))
	skipped, tooShort := 0, 0
	nextAfter := current.End
	for index, item := range replacements {
		if len(ranges[index]) == 0 {
			skipped++
			continue
		}
		if p.text[item.Start:item.End] == item.Text {
			continue
		}
		edit, short, ok := markdownPreviewSourceEdit(doc, source, ranges[index], item.Text)
		if short {
			tooShort++
		}
		if !ok || len(edits) > 0 && (edit.Start < edits[len(edits)-1].End || edit.Start == edits[len(edits)-1].Start) ||
			!live.validSourceEdit(source, edit.Start, edit.End, edit.Text) {
			skipped++
			continue
		}
		edits = append(edits, edit)
		nextAfter = item.Start + len(item.Text)
	}
	if len(edits) > 0 {
		if err := editor.ReplaceRanges(searchReplacementRanges(editor, edits)); err != nil {
			m.fail(err)
			return
		}
		live.changed()
		if !all {
			p.nextAfter, p.advance = nextAfter, true
		}
	} else if !all {
		tab.stepMarkdownPreviewSearch(1)
	}
	switch {
	case tooShort > 0 && tooShort == skipped:
		p.message = fmt.Sprintf(uiText("已替换 %d 处，%d 处替换文字太短，无法保留全部格式"), len(edits), tooShort)
	case skipped > 0 && len(edits) > 0:
		p.message = fmt.Sprintf(uiText("已替换 %d 处，跳过 %d 处，请在源码中替换"), len(edits), skipped)
	case skipped > 0:
		p.message = fmt.Sprintf(uiText("%d 处需要在 Markdown 源码中替换"), skipped)
	case len(edits) > 0:
		p.message = fmt.Sprintf(uiText("已替换 %d 处"), len(edits))
	default:
		p.message = uiText("没有需要替换的内容")
	}
	s.replaceFocus = true
}

func markdownPreviewSourceEdit(doc *markdown.Document, source string, runs []text.Span, value string) (edit find.Edit, short, ok bool) {
	first, last := runs[0], runs[len(runs)-1]
	content := markdownContentDocument(doc, first.Start)
	block := markdownLiveBlock(content, first.Start)
	if len(runs) == 1 {
		if block != nil && block.Kind == markdown.Table {
			value = markdownLiveTableText(value)
		}
		if value == "" && first.Start < first.End && block != nil {
			first = markdownPreviewDeleteRange(content, block, source, first)
		}
		return find.Edit{Start: first.Start, End: first.End, Text: value}, false, true
	}
	if block == nil || last.End > block.End || strings.ContainsRune(value, '\n') {
		return find.Edit{}, false, false
	}
	spans := content.Spans(block)
	lineStart, lineEnd := markdownLiveLine(source, first.Start)
	if block.Kind == markdown.Table {
		cell, _, found := markdownLiveCell(content, block, first.Start)
		if !found || last.End > cell.RawEnd {
			return find.Edit{}, false, false
		}
		spans = content.CellSpans(cell)
		lineStart, lineEnd = cell.Start, cell.End
	}
	if value == "" && last.End <= lineEnd {
		var enclosing find.Edit
		for _, format := range markdown.InlineFormats(source[lineStart:lineEnd]) {
			if lineStart+format.TextStart == first.Start && lineStart+format.TextEnd == last.End {
				enclosing = find.Edit{Start: lineStart + format.Start, End: lineStart + format.End}
			}
		}
		if enclosing.End > enclosing.Start {
			bounds := markdownPreviewDeleteRange(content, block, source, text.Span{Start: enclosing.Start, End: enclosing.End})
			return find.Edit{Start: bounds.Start, End: bounds.End}, false, true
		}
	}
	formats := make([]markdown.Span, len(runs))
	for index, run := range runs {
		for _, span := range spans {
			at := int(span.Source) - 1
			if at <= run.Start && run.End <= at+len(span.Text) {
				formats[index] = span
				break
			}
		}
	}
	parts, fits := markdownPreviewReplacementParts(source, runs, formats, value)
	if !fits {
		return find.Edit{}, true, false
	}

	var result strings.Builder
	start, end := first.Start, first.Start
	for index, run := range runs {
		part := parts[index]
		if index > 0 && source[runs[index-1].End:run.Start] == "\\" {
			run.Start--
		}
		extended := run
		format := formats[index]
		leading, trailing := 0, len(part)
		if part == "" {
			extended = markdownPreviewDeleteRange(content, block, source, run)
		} else if format.Style != 0 && format.Style&markdown.Mono == 0 && strings.TrimSpace(part) != part {
			full := text.Span{Start: int(format.Source) - 1, End: int(format.Source) - 1 + len(format.Text)}
			wrapped := markdownPreviewDeleteRange(content, block, source, full)
			if run.Start == full.Start && wrapped.Start < run.Start {
				leading = len(part) - len(strings.TrimLeftFunc(part, unicode.IsSpace))
				if leading > 0 {
					extended.Start = wrapped.Start
				}
			}
			if run.End == full.End && wrapped.End > run.End {
				trailing = max(leading, len(strings.TrimRightFunc(part, unicode.IsSpace)))
				if trailing < len(part) {
					extended.End = wrapped.End
				}
			}
		}
		if index == 0 {
			start, end = extended.Start, extended.Start
		}
		if extended.Start < end {
			return find.Edit{}, false, false
		}
		result.WriteString(source[end:extended.Start])
		result.WriteString(part[:leading])
		if leading < trailing {
			literal := part[leading:trailing]
			if format.Style&markdown.Mono != 0 {
				if strings.ContainsRune(literal, '\x60') {
					return find.Edit{}, false, false
				}
			} else {
				literal = markdownPreviewInlineLiteral.Replace(literal)
			}
			result.WriteString(source[extended.Start:run.Start])
			result.WriteString(literal)
			result.WriteString(source[run.End:extended.End])
		}
		result.WriteString(part[trailing:])
		end = extended.End
	}
	replacement := result.String()
	if block.Kind == markdown.Table {
		replacement = markdownLiveTableText(replacement)
	}
	return find.Edit{Start: start, End: end, Text: replacement}, false, true
}

var markdownPreviewInlineLiteral = strings.NewReplacer(
	"\\", "\\\\", "*", "\\*", "_", "\\_", "~", "\\~", "=", "\\=",
	"[", "\\[", "]", "\\]", "<", "\\<", "\x60", "\\\x60",
)

// Keep the distribution close to the original run lengths, with at least one
// grapheme for each styled or linked run when the replacement has visible text.
func markdownPreviewReplacementParts(source string, runs []text.Span, formats []markdown.Span, value string) ([]string, bool) {
	offsets := []int{0}
	var spaces []int
	nonSpace := 0
	inSpace := false
	for at := 0; at < len(value); {
		next := text.NextGraphemeBoundary(value, at)
		space := strings.TrimSpace(value[at:next]) == ""
		if space && !inSpace {
			spaces = append(spaces, len(offsets)-1)
		}
		if !space {
			nonSpace++
		}
		inSpace = space
		offsets = append(offsets, next)
		at = next
	}
	count := len(offsets) - 1
	minimum := make([]int, len(runs))
	width := make([]int, len(runs))
	separators := make([]bool, len(runs))
	required, total := 0, 0
	for i, run := range runs {
		part := source[run.Start:run.End]
		for at := 0; at < len(part); width[i]++ {
			at = text.NextGraphemeBoundary(part, at)
		}
		total += width[i]
		format := formats[i]
		styled := format.Style != 0 || format.LinkSource != 0 || format.Link != ""
		separators[i] = !styled && strings.TrimSpace(part) == ""
		if nonSpace > 0 && styled {
			minimum[i] = 1
			required++
		}
	}
	if nonSpace < required {
		return nil, false
	}

	parts := make([]string, len(runs))
	start, used := 0, 0
	for i := range parts {
		used += width[i]
		required -= minimum[i]
		low, high := start+minimum[i], count-required
		end := min(high, max(low, (used*count+total/2)/total))
		if separators[i] && i+1 < len(parts) {
			through := start
			for through < high && strings.TrimSpace(value[offsets[through]:offsets[through+1]]) == "" {
				through++
			}
			if through > start {
				end = through
			}
		} else if i+1 < len(parts) && separators[i+1] {
			index := sort.SearchInts(spaces, end)
			if index < len(spaces) && spaces[index] <= high {
				end = spaces[index]
			} else if index > 0 && spaces[index-1] >= low {
				end = spaces[index-1]
			}
		}
		parts[i] = value[offsets[start]:offsets[end]]
		if minimum[i] > 0 && strings.TrimSpace(parts[i]) == "" {
			return nil, false
		}
		start = end
	}
	return parts, true
}

// Remove delimiters when a replacement deletes the entire formatted run.
func markdownPreviewDeleteRange(doc *markdown.Document, block *markdown.Block, source string, bounds text.Span) text.Span {
	spans := doc.Spans(block)
	if block.Kind == markdown.Table {
		if cell, _, ok := markdownLiveCell(doc, block, bounds.Start); ok {
			spans = doc.CellSpans(cell)
		}
	}
	for _, span := range spans {
		if int(span.Source)-1 != bounds.Start || len(span.Text) != bounds.End-bounds.Start {
			continue
		}
		for _, pair := range [...]struct {
			open, close string
			style       markdown.Style
		}{
			{"***", "***", markdown.Bold | markdown.Italic},
			{"___", "___", markdown.Bold | markdown.Italic},
			{"**", "**", markdown.Bold}, {"__", "__", markdown.Bold},
			{"*", "*", markdown.Italic}, {"_", "_", markdown.Italic},
			{"~~", "~~", markdown.Strike}, {"==", "==", markdown.Highlight},
			{"<u>", "</u>", markdown.Underline}, {"<sup>", "</sup>", markdown.Superscript},
			{"<sub>", "</sub>", markdown.Subscript}, {"`", "`", markdown.Mono},
		} {
			if span.Style&pair.style == pair.style && markdownWrappedBy(source, bounds.Start, bounds.End, pair.open, pair.close) {
				bounds.Start -= len(pair.open)
				bounds.End += len(pair.close)
			}
		}
		if _, _, _, colored := span.Style.TextColor(); colored && strings.HasPrefix(source[bounds.End:], markdown.TextColorClose) {
			if open := strings.LastIndex(source[:bounds.Start], markdown.TextColorOpen); open >= 0 {
				if _, width := markdown.ParseTextColor(source[open:]); width > 0 && open+width == bounds.Start {
					bounds.Start, bounds.End = open, bounds.End+len(markdown.TextColorClose)
				}
			}
		}
		break
	}
	link := doc.InlineObjectAt(bounds.Start)
	if !link.Image && link.Start < bounds.Start && link.End > bounds.End && link.TextStart == bounds.Start &&
		source[link.Start] == '[' && strings.HasPrefix(source[bounds.End:link.End], "](") {
		return text.Span{Start: link.Start, End: link.End}
	}
	return bounds
}
