package editor

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/markdown"
)

func (live *markdownLiveInput) pasteMarkdownTableCells(source string, cell components.MarkdownTableCell, value string) bool {
	const maxPasteBytes = 256 << 10
	if len(value) > maxPasteBytes || strings.ContainsRune(value, 0) {
		live.app.status = uiText("表格粘贴超出大小限制或包含无效字符")
		return true
	}
	reader := csv.NewReader(strings.NewReader(value))
	reader.Comma = '\t'
	reader.LazyQuotes = true
	reader.FieldsPerRecord = -1
	var pasted [][]string
	pastedWidth := 0
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return false
		}
		pastedWidth = max(pastedWidth, len(record))
		pasted = append(pasted, record)
		if len(pasted) > markdownTableMaxInsert {
			live.app.status = fmt.Sprintf(uiText("单次最多粘贴 %d 行"), markdownTableMaxInsert)
			return true
		}
	}
	if pastedWidth < 2 {
		return false
	}
	rows, width := simpleMarkdownTable(source, cell.SourceStart)
	if width == 0 {
		return false
	}
	nextWidth := max(width, cell.Column+pastedWidth)
	if nextWidth > markdown.MaxTableColumns {
		live.app.status = fmt.Sprintf(uiText("粘贴后表格最多允许 %d 列"), markdown.MaxTableColumns)
		return true
	}
	nextRows := max(len(rows), cell.Row+len(pasted)+1)
	var result strings.Builder
	start, end := rows[0].lineStart, rows[len(rows)-1].end
	for index := range nextRows {
		if index > 0 {
			result.WriteByte('\n')
		}
		pastedRow := index - cell.Row
		if index > 0 {
			pastedRow-- // The delimiter row is never a cell target.
		}
		isTarget := index != 1 && pastedRow >= 0 && pastedRow < len(pasted)
		if index < len(rows) {
			row := rows[index]
			if !isTarget && nextWidth == width {
				result.WriteString(source[row.lineStart:row.end])
				continue
			}
			result.WriteString(source[row.lineStart:row.start])
		} else {
			last := rows[len(rows)-1]
			result.WriteString(source[last.lineStart:last.start])
		}
		values := make([]string, nextWidth)
		if index < len(rows) {
			copy(values, rows[index].values(source, width))
		}
		if index == 1 {
			for c := width; c < nextWidth; c++ {
				values[c] = "---"
			}
		} else if isTarget {
			for column, field := range pasted[pastedRow] {
				field = markdownLiveTableText(strings.ReplaceAll(strings.TrimSpace(field), "\r", " "))
				// An unmatched trailing backslash would escape the cell delimiter.
				if (len(field)-len(strings.TrimRight(field, "\\")))%2 != 0 {
					field += "\\"
				}
				values[cell.Column+column] = field
			}
		}
		result.WriteString(markdownTableLine(values))
	}
	next := source[:start] + result.String() + source[end:]
	from, to, _, ok := markdownTableCellRange(next, cell)
	if !ok || !markdownLiveNeighborsSafe(live.document(), source, start, end, result.String()) {
		live.reject()
		return true
	}
	live.replaceWithSelection(start, end, result.String(), from, to)
	return true
}
