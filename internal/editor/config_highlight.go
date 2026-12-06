package editor

import (
	"sort"
	"strconv"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

type syntaxPalette struct {
	key, value, number, literal, comment gfx.Color
	keyword, symbol, punctuation, alert  gfx.Color
	call, annotation, warning, metadata  gfx.Color
}

func syntaxColors(light bool) syntaxPalette {
	if light {
		return syntaxPalette{
			key: gfx.RGB(37, 83, 147), value: gfx.RGB(39, 106, 66), number: gfx.RGB(151, 68, 40),
			literal: gfx.RGB(134, 52, 112), comment: gfx.RGB(98, 108, 122), keyword: gfx.RGB(102, 60, 161),
			symbol: gfx.RGB(22, 105, 113), punctuation: gfx.RGB(94, 108, 128), alert: gfx.RGB(176, 41, 65),
			call: gfx.RGB(0, 94, 154), annotation: gfx.RGB(125, 86, 24),
			warning: gfx.RGB(133, 83, 6), metadata: gfx.RGB(84, 106, 127),
		}
	}
	return syntaxPalette{
		key: gfx.RGB(153, 187, 233), value: gfx.RGB(166, 205, 146), number: gfx.RGB(234, 174, 143),
		literal: gfx.RGB(229, 155, 192), comment: gfx.RGB(147, 157, 174), keyword: gfx.RGB(199, 171, 242),
		symbol: gfx.RGB(131, 203, 199), punctuation: gfx.RGB(148, 161, 182), alert: gfx.RGB(246, 142, 155),
		call: gfx.RGB(134, 198, 243), annotation: gfx.RGB(217, 191, 139),
		warning: gfx.RGB(236, 196, 116), metadata: gfx.RGB(148, 171, 195),
	}
}

type syntaxLine struct {
	syntaxPalette
	runs   []components.CodeEditorRun
	offset int
}

func (h *syntaxLine) add(start, end int, color gfx.Color) {
	if start < end && color.Alpha > 0 {
		h.runs = append(h.runs, components.CodeEditorRun{Start: h.offset + start, End: h.offset + end, Color: color, Italic: color == h.comment})
	}
}

func (h *syntaxLine) scalar(value string) gfx.Color {
	if h.value.Alpha == 0 {
		return h.value
	}
	value = strings.TrimSpace(value)
	switch value {
	case "true", "True", "TRUE", "false", "False", "FALSE", "null", "Null", "NULL", "~":
		return h.literal
	case ".inf", ".Inf", ".INF", "+.inf", "-.inf", ".nan", ".NaN", ".NAN":
		return h.number
	}
	if value != "" && strings.ContainsRune("+-.0123456789", rune(value[0])) {
		if _, err := strconv.ParseFloat(value, 64); err == nil {
			return h.number
		}
		if _, err := strconv.ParseInt(value, 0, 64); err == nil {
			return h.number
		}
	}
	return h.value
}

const syntaxWhitespace = " \t\r\f"

func syntaxSpace(value byte) bool {
	return value == ' ' || value == '\t' || value == '\r' || value == '\f'
}

type configLineState struct {
	offset int
	state  configLexState
}

type configLexState struct {
	xmlMode              xmlHighlightMode
	htmlRawTag           uint8
	vueLanguageAttribute bool
	vueTypeScript        bool
	properties           propertyHighlightMode
	quote                byte
	xmlValue             bool
	xmlName              bool
	blockIndentKnown     bool
	codeRegion           codeRegion
	codeCSSValue         bool
	markdownMode         markdownHighlightMode
	markdownFence        byte
	markdownFenceSyntax  uint8
	markdownFenceDepth   uint32
	markdownFenceLength  uint32
	depth                int
	blockIndent          int
}

// Cache the lexical state at each reached line. Edits invalidate the suffix
// starting at the first changed line, so typing and scrolling don't re-scan the prefix.
type configHighlight struct {
	editor           *text.Editor
	language, source string
	revision         uint64
	composing        bool
	lines            []configLineState
	edits            []text.Edit
}

func (cache *configHighlight) prepare(editor *text.Editor, language, source string, composing bool) {
	if cache.editor != editor || cache.language != language {
		cache.editor, cache.language, cache.source = editor, language, source
		cache.revision, cache.composing = editor.TrackEdits(), composing
		cache.lines = append(cache.lines[:0], configLineState{})
		return
	}
	if cache.source == source {
		return
	}
	edits, revision, ok := editor.EditsSince(cache.revision, cache.edits)
	keep := 1
	if ok && len(edits) > 0 && !cache.composing && !composing {
		firstChanged := len(source)
		for _, edit := range edits {
			firstChanged = min(firstChanged, edit.Start)
		}
		keep = sort.Search(len(cache.lines), func(i int) bool { return cache.lines[i].offset > firstChanged })
	}
	cache.lines = cache.lines[:keep]
	cache.source, cache.edits, cache.revision, cache.composing = source, edits, revision, composing
}

func (p *editorPane) highlightConfigLine(language string, index int, line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	cache := &p.configHighlight
	for len(cache.lines) <= index {
		last := cache.lines[len(cache.lines)-1]
		previous, _, newline := strings.Cut(cache.source[last.offset:], "\n")
		if !newline {
			return dst
		}
		var stateOnly syntaxLine
		next := stateOnly.scan(language, previous, last.state)
		cache.lines = append(cache.lines, configLineState{offset: last.offset + len(previous) + 1, state: next})
	}
	entry := cache.lines[index]
	highlight := syntaxLine{syntaxPalette: editorSyntaxColors(p.syntaxScheme, p.light), runs: dst}
	next := highlight.scan(language, line, entry.state)
	end := entry.offset + len(line)
	if index == len(cache.lines)-1 && end < len(cache.source) && cache.source[end] == '\n' {
		cache.lines = append(cache.lines, configLineState{offset: end + 1, state: next})
	}
	return highlight.runs
}

func (h *syntaxLine) scanSegment(language, line string, state configLexState, offset int) configLexState {
	h.offset += offset
	state = h.scan(language, line, state)
	h.offset -= offset
	return state
}

func (h *syntaxLine) scan(language, line string, state configLexState) configLexState {
	if syntax := codeSyntaxByName[language]; syntax != nil {
		return h.code(line, state, syntax)
	}
	switch language {
	case "JSON", "JSON Lines":
		if h.value.Alpha > 0 {
			h.json(line)
		}
	case "日志":
		if h.value.Alpha > 0 {
			h.log(line)
		}
	case "CSV":
		return h.delimited(line, state, ',')
	case "TSV":
		return h.delimited(line, state, '\t')
	case "XML", "HTML", "Vue":
		return h.markup(line, state, language != "XML", language == "Vue")
	case "YAML":
		return h.yaml(line, state)
	case "Markdown":
		return h.markdown(line, state)
	case "Properties":
		return h.propertyLine(line, state)
	case "INI":
		h.ini(line)
	case "TOML":
		return h.toml(line, state)
	case "ENV":
		return h.dotenv(line, state)
	}
	return state
}
