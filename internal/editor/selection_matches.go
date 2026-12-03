package editor

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/text/find"
)

const selectionMatchBytes = 256

type selectionMatches struct {
	query    *find.Query
	selected text.Span
	spans    []text.Span
}

func (p *editorPane) prepareSelectionMatches(enabled bool) {
	snapshot := &p.view.Snapshot
	snapshot.VisibleMarkLayer = nil
	selection := p.text.Selection()
	if !enabled || selection.Start == selection.End || selection.End-selection.Start > selectionMatchBytes ||
		p.text.SelectionCount() != 1 || p.text.CompositionActive() || len(snapshot.Marks) != 0 {
		p.selectionMatches.query = nil
		return
	}
	start, end := p.text.ByteOffset(selection.Start), p.text.ByteOffset(selection.End)
	value := p.text.String()
	pattern := value[start:end]
	if len(pattern) > selectionMatchBytes || strings.ContainsAny(pattern, "\r\n") || strings.TrimSpace(pattern) == "" {
		p.selectionMatches.query = nil
		return
	}
	first, _ := utf8.DecodeRuneInString(pattern)
	last, _ := utf8.DecodeLastRuneInString(pattern)
	before, _ := utf8.DecodeLastRuneInString(value[:start])
	after, _ := utf8.DecodeRuneInString(value[end:])
	// A whole word stays a whole word. A partial selection matches literally.
	wholeWord := selectionWordRune(first) && selectionWordRune(last) && !selectionWordRune(before) && !selectionWordRune(after)
	options := find.Options{CaseSensitive: true, WholeWord: wholeWord}
	state := &p.selectionMatches
	if state.query == nil || state.query.Pattern() != pattern || state.query.Options() != options {
		state.query, _ = find.Compile(strings.Clone(pattern), options)
	}
	state.selected = text.Span{Start: start, End: end}
	snapshot.VisibleMarkLayer = p.selectionMatchLayer
}

func selectionWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func (p *editorPane) selectionMatchLayer(visible text.Span) components.CodeEditorMarkLayer {
	state := &p.selectionMatches
	value := p.text.String()
	// Include enough text around the row for matches across soft wraps and for
	// the word boundary on either side of a horizontally clipped match.
	padding := len(state.query.Pattern()) - 1 + utf8.UTFMax
	start, end := max(0, visible.Start-padding), min(len(value), visible.End+padding)
	for start > 0 && !utf8.RuneStart(value[start]) {
		start--
	}
	for end < len(value) && !utf8.RuneStart(value[end]) {
		end++
	}
	matches, _ := searchMatchesIn(state.query, state.spans[:0], value, text.Span{Start: start, End: end}, find.DefaultLimit)
	state.spans = matches[:0]
	for _, match := range matches {
		if match.End <= visible.Start || match.Start >= visible.End ||
			match.Start < state.selected.End && match.End > state.selected.Start {
			continue
		}
		state.spans = append(state.spans, match)
	}
	color := gfx.RGBA(73, 199, 168, .28)
	if p.light {
		color = gfx.RGBA(0, 111, 99, .23)
	}
	return components.CodeEditorMarkLayer{Spans: state.spans, Color: color}
}
