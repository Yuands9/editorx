package editor

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
)

type tableCell struct{ row, column int }

type delimitedRow struct {
	values []string
	starts []int
	end    int
}

type delimitedTable struct {
	source    string
	separator rune
	rows      []delimitedRow
	columns   int
	issue     error
}

func readDelimitedTable(source string, separator rune) *delimitedTable {
	return readDelimitedTableContext(context.Background(), source, separator)
}

func readDelimitedTableContext(ctx context.Context, source string, separator rune) *delimitedTable {
	table := &delimitedTable{source: source, separator: separator}
	reader := csv.NewReader(strings.NewReader(source))
	reader.Comma, reader.FieldsPerRecord = separator, -1
	line, offset := 1, 0
	for {
		if err := ctx.Err(); err != nil {
			table.issue = err
			return table
		}
		values, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return table
		}
		if err != nil {
			table.issue = err
			return table
		}
		row := delimitedRow{values: values, starts: make([]int, len(values)), end: int(reader.InputOffset())}
		if row.end > 0 && source[row.end-1] == '\n' {
			row.end--
			if row.end > 0 && source[row.end-1] == '\r' {
				row.end--
			}
		}
		for column := range values {
			fieldLine, fieldColumn := reader.FieldPos(column)
			for line < fieldLine {
				offset += strings.IndexByte(source[offset:], '\n') + 1
				line++
			}
			row.starts[column] = offset + fieldColumn - 1
		}
		table.rows = append(table.rows, row)
		table.columns = max(table.columns, len(values))
	}
}

func (table *delimitedTable) cell(position tableCell) string {
	if position.row < len(table.rows) && position.column < len(table.rows[position.row].values) {
		return table.rows[position.row].values[position.column]
	}
	return ""
}

func (table *delimitedTable) replace(editor *text.Editor, first tableCell, values [][]string) error {
	if table.issue != nil {
		return table.issue
	}
	if editor.CommittedString() != table.source {
		return errors.New(uiText("表格内容已变化，请重试"))
	}
	var edits []text.Replacement
	lastByte, lastRune := 0, 0
	appendEdit := func(start, end int, value string) {
		startRune := lastRune + utf8.RuneCountInString(table.source[lastByte:start])
		endRune := startRune + utf8.RuneCountInString(table.source[start:end])
		edits = append(edits, text.Replacement{Range: text.Range{Start: startRune, End: endRune}, Text: value})
		lastByte, lastRune = end, endRune
	}
	var appended strings.Builder
	nextRow := len(table.rows)
	for index, incoming := range values {
		if len(incoming) == 0 {
			continue
		}
		rowIndex := first.row + index
		if rowIndex >= len(table.rows) {
			if appended.Len() == 0 && table.source != "" && !strings.HasSuffix(table.source, "\n") {
				appended.WriteByte('\n')
			}
			for nextRow < rowIndex {
				appended.WriteString("\"\"\n")
				nextRow++
			}
			nextRow++
			fields := make([]string, first.column+len(incoming))
			copy(fields[first.column:], incoming)
			appended.WriteString(writeTableRecord(fields, table.separator))
			appended.WriteByte('\n')
			continue
		}
		row := table.rows[rowIndex]
		var updated strings.Builder
		for column := range max(len(row.values), first.column+len(incoming)) {
			if column > 0 {
				updated.WriteRune(table.separator)
			}
			index := column - first.column
			if column < len(row.values) && (index < 0 || index >= len(incoming) || incoming[index] == row.values[column]) {
				end := row.end
				if column+1 < len(row.starts) {
					end = row.starts[column+1] - 1
				}
				updated.WriteString(table.source[row.starts[column]:end])
			} else if index >= 0 && index < len(incoming) {
				updated.WriteString(writeTableRecord([]string{incoming[index]}, table.separator))
			}
		}
		start := row.starts[0]
		if value := updated.String(); value != table.source[start:row.end] {
			appendEdit(start, row.end, value)
		}
	}
	if appended.Len() > 0 {
		appendEdit(len(table.source), len(table.source), appended.String())
	}
	return editor.ReplaceRanges(edits)
}

func writeTableRecord(values []string, separator rune) string {
	if len(values) == 1 && values[0] == "" {
		return "\"\""
	}
	var result strings.Builder
	writer := csv.NewWriter(&result)
	writer.Comma = separator
	_ = writer.Write(values)
	writer.Flush()
	return strings.TrimSuffix(result.String(), "\n")
}

func tableClipboardRows(value string) ([][]string, error) {
	if !strings.ContainsAny(value, "\t\r\n") {
		return [][]string{{value}}, nil
	}
	reader := csv.NewReader(strings.NewReader(value))
	reader.Comma, reader.FieldsPerRecord = '\t', -1
	return reader.ReadAll()
}
