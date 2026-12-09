package editor

import (
	"sort"
	"strings"

	"github.com/Yuands9/editorx/internal/markdownoutput/markdownsyntax"
	"github.com/vivaui/viva/markdown"
)

type markdownBlockScope struct {
	start, end int
	side       int
}

func markdownBlockAtStart(doc *markdown.Document, start int) *markdown.Block {
	i := sort.Search(len(doc.Blocks), func(i int) bool { return doc.Blocks[i].Start >= start })
	if i < len(doc.Blocks) && doc.Blocks[i].Start == start {
		return &doc.Blocks[i]
	}
	return nil
}

func markdownBlockEditScope(doc *markdown.Document, start, length int) markdownBlockScope {
	if group := markdownLiveBlock(doc, start); group != nil && group.Kind == markdown.Columns {
		for side := range group.ColumnGroup.Contents {
			part := &group.ColumnGroup.Contents[side]
			if part.Start <= start && start <= part.End {
				return markdownBlockScope{start: part.Start, end: part.End, side: side}
			}
		}
	}
	return markdownBlockScope{end: length, side: -1}
}

func markdownBlockRemoval(source string, block *markdown.Block, scope markdownBlockScope) (from, to int) {
	from, to = block.Start, block.End
	if to < scope.end && source[to] == '\n' {
		to++
		if to < scope.end && source[to] == '\n' {
			to++
		}
	} else {
		for range 2 {
			if from > scope.start && source[from-1] == '\n' {
				from--
			}
		}
	}
	return from, to
}

func markdownBlockPadding(source string, at int, scope markdownBlockScope) (before, after string) {
	if at > scope.start {
		left := source[scope.start:at]
		before = strings.Repeat("\n", max(0, 2-(len(left)-len(strings.TrimRight(left, "\n")))))
	}
	if at < scope.end {
		right := source[at:scope.end]
		after = strings.Repeat("\n", max(0, 2-(len(right)-len(strings.TrimLeft(right, "\n")))))
	}
	return before, after
}

func (live *markdownLiveInput) moveMarkdownBlock(start, to int, scope markdownBlockScope, expected string) {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	source := live.tab.source.text.CommittedString()
	if source != expected {
		return
	}
	doc := live.document()
	block := markdownBlockAtStart(markdownContentDocument(doc, start), start)
	if block == nil || !markdownBlockDraggable(block) || scope.start > to || to > scope.end || scope.end > len(source) {
		return
	}
	if metadata, ok := markdownsyntax.Metadata(source); ok && (start < metadata.End || to < metadata.End) {
		return
	}
	from, through := markdownBlockRemoval(source, block, markdownBlockEditScope(doc, start, len(source)))
	if from <= to && to <= through {
		return
	}
	blockText := source[block.Start:block.End]
	adjust := func(offset int) int {
		return offset - min(through-from, max(0, offset-from))
	}
	to, scope.start, scope.end = adjust(to), adjust(scope.start), adjust(scope.end)
	remaining := source[:from] + source[through:]
	before, after := markdownBlockPadding(remaining, to, scope)
	movedStart := to + len(before)
	next := remaining[:to] + before + blockText + after + remaining[to:]
	if next == source {
		return
	}
	// Confirm that the original block still parses at its drop point and that
	// its enclosing column markers survived both edits.
	var parsed markdown.Document
	parsed.Parse(next)
	moved := markdownBlockAtStart(markdownContentDocument(&parsed, movedStart), movedStart)
	if moved == nil || moved.Kind != block.Kind || moved.End != movedStart+len(blockText) ||
		markdownBlockEditScope(&parsed, movedStart, len(next)).side != scope.side ||
		markdownColumnGroupCount(doc) != markdownColumnGroupCount(&parsed) {
		live.reject()
		return
	}
	begin, end, replacement := trimHistoryReplacement(source, 0, len(source), next)
	live.replace(begin, end, replacement, movedStart)
	live.tab.markdownInput.focus = true
}

func markdownColumnGroupCount(doc *markdown.Document) int {
	count := 0
	for i := range doc.Blocks {
		if doc.Blocks[i].Kind == markdown.Columns {
			count++
		}
	}
	return count
}

func (live *markdownLiveInput) unwrapMarkdownColumns(start int) {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	doc := live.document()
	block := markdownBlockAtStart(doc, start)
	if block == nil || block.Kind != markdown.Columns {
		return
	}
	source := live.tab.source.text.CommittedString()
	left, right := block.ColumnGroup.Contents[0], block.ColumnGroup.Contents[1]
	first, second := source[left.Start:left.End], source[right.Start:right.End]
	value := first + second
	if first != "" && second != "" {
		before, after := markdownBlockPadding(value, len(first), markdownBlockScope{end: len(value)})
		// The two sides share one paragraph separator.
		gap := max(0, len(before)+len(after)-2)
		value = first + strings.Repeat("\n", gap) + second
	}
	from, to := block.Start, block.End
	scope := markdownBlockScope{end: len(source)}
	caret := from
	if value == "" {
		from, to = markdownBlockRemoval(source, block, scope)
		caret = from
	} else {
		before, _ := markdownBlockPadding(source, from, scope)
		_, after := markdownBlockPadding(source, to, scope)
		value = before + value + after
		caret = from + len(before)
	}
	live.replace(from, to, value, caret)
	live.tab.markdownInput.focus = true
}
