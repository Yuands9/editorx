package editor

import (
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/vivaui/viva/markdown"
)

type markdownFormatChange struct {
	start, end  int
	close, open string
}

func (live *markdownLiveInput) clearInlineFormatting() {
	live.clearInlineStyles(false)
}

func (live *markdownLiveInput) clearInlineStyles(colorOnly bool) {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	editor := live.tab.source.text
	source, selection := editor.CommittedString(), editor.Selection()
	from, to := editor.ByteOffset(selection.Start), editor.ByteOffset(selection.End)
	if from == to {
		return
	}
	defer func() { live.tab.markdownInput.focus = true }()
	doc := live.document()
	var changes []markdownFormatChange
	for current := from; current < to; {
		lineStart, lineEnd := markdownLiveLine(source, current)
		content := markdownContentDocument(doc, current)
		block := markdownLiveBlock(content, current)
		if block != nil {
			switch block.Kind {
			case markdown.Code, markdown.Rule:
			case markdown.Table:
				for _, cell := range content.Cells(block) {
					if cell.Start >= lineStart && cell.End <= lineEnd && cell.Start < to && cell.End > from {
						changes = markdownClearInlineChanges(changes, source, cell.Start, cell.End, from, to, colorOnly)
					}
				}
			default:
				start := max(lineStart, markdownLiveBodyStart(source, block, current))
				if start < lineEnd {
					changes = markdownClearInlineChanges(changes, source, start, lineEnd, from, to, colorOnly)
				}
			}
		}
		current = lineEnd + 1
	}
	if len(changes) == 0 {
		return
	}

	changes = append(changes, markdownFormatChange{start: from, end: from}, markdownFormatChange{start: to, end: to})
	sort.SliceStable(changes, func(i, j int) bool { return changes[i].start < changes[j].start })
	first, last := changes[0].start, changes[0].end
	var replacement strings.Builder
	nextFrom, nextTo := from, to
	for start := 0; start < len(changes); {
		at := changes[start].start
		if last < at {
			replacement.WriteString(source[last:at])
			last = at
		}
		end := start
		for end < len(changes) && changes[end].start == at {
			change := changes[end]
			replacement.WriteString(change.close)
			last = max(last, change.end)
			end++
		}
		if at == from {
			nextFrom = first + replacement.Len()
		}
		if at == to {
			nextTo = first + replacement.Len()
		}
		for i := end - 1; i >= start; i-- {
			replacement.WriteString(changes[i].open)
		}
		start = end
	}
	value := replacement.String()
	if source[first:last] != value && live.canReplace(source, first, last, value) {
		live.replaceWithSelection(first, last, value, nextFrom, nextTo)
	}
}

func markdownClearInlineChanges(changes []markdownFormatChange, source string, start, end, from, to int, colorOnly bool) []markdownFormatChange {
	line := source[start:end]
	formats := markdown.InlineFormats(line)
	from, to = max(from-start, 0), min(to-start, len(line))
	if from >= to {
		return changes
	}
	for _, format := range formats {
		if format.TextStart >= to || format.TextEnd <= from ||
			colorOnly && !strings.HasPrefix(line[format.Start:format.BodyStart], markdown.TextColorOpen) {
			continue
		}
		if from <= format.TextStart {
			changes = append(changes, markdownFormatChange{start: start + format.Start, end: start + format.BodyStart})
		} else {
			cut := len(strings.TrimRightFunc(line[:from], unicode.IsSpace))
			changes = append(changes, markdownFormatChange{start: start + cut, end: start + cut,
				close: line[format.BodyEnd:format.End]})
		}
		if to >= format.TextEnd {
			changes = append(changes, markdownFormatChange{start: start + format.BodyEnd, end: start + format.End})
		} else {
			cut := len(line) - len(strings.TrimLeftFunc(line[to:], unicode.IsSpace))
			changes = append(changes, markdownFormatChange{start: start + cut, end: start + cut,
				open: line[format.Start:format.BodyStart]})
		}
	}
	return markdownClearOrphanColorTags(changes, formats, line, start, from, to)
}

func markdownClearOrphanColorTags(changes []markdownFormatChange, formats []markdown.InlineFormat, line string, start, from, to int) []markdownFormatChange {
	if !strings.Contains(line, markdown.TextColorOpen) && line[from:to] != markdown.TextColorClose {
		return changes
	}
	for at := strings.Index(line, "<span"); at >= 0; {
		_, width := markdown.ParseTextColor(line[at:])
		if width == 0 {
			return changes
		}
		next := strings.Index(line[at+width:], "<span")
		if next < 0 {
			break
		}
		at += width + next
	}
	for at := from; at < to; at++ {
		_, width := markdown.ParseTextColor(line[at:])
		if strings.HasPrefix(line[at:], markdown.TextColorClose) {
			width = len(markdown.TextColorClose)
		}
		if width == 0 || at+width > to || at > 0 && line[at-1] == '\\' {
			continue
		}
		paired := slices.ContainsFunc(formats, func(format markdown.InlineFormat) bool {
			return at == format.Start || at == format.BodyEnd || line[format.Start] == '\x60' && at > format.Start && at < format.End
		})
		if !paired {
			changes = append(changes, markdownFormatChange{start: start + at, end: start + at + width})
		}
		at += width - 1
	}
	return changes
}
