package markdown

import (
	"encoding/json"
	"strings"
)

const tableLayoutPrefix = "<!-- editorx:table "

// TableLayout contains the optional display settings of a Markdown pipe table.
// The comment is part of the block so it moves and is removed with the table.
type TableLayout struct {
	Widths        []int       `json:"widths,omitempty"`
	Heights       map[int]int `json:"heights,omitempty"`
	Fit           bool        `json:"fit,omitempty"`
	PlainHeader   bool        `json:"plainHeader,omitempty"`
	HeaderCol     bool        `json:"headerColumn,omitempty"`
	Accent        uint8       `json:"accent,omitempty"`
	contentLength int
}

// Comment returns the trailing source line, or an empty string for the default layout.
func (layout TableLayout) Comment() string {
	if len(layout.Widths) == 0 && len(layout.Heights) == 0 && !layout.Fit && !layout.PlainHeader && !layout.HeaderCol && layout.Accent == 0 {
		return ""
	}
	encoded, _ := json.Marshal(layout)
	return tableLayoutPrefix + string(encoded) + " -->"
}

// TableContentEnd is the end of the table's rows before its layout comment.
func (b *Block) TableContentEnd() int {
	if b.TableLayout != nil {
		return b.Start + b.TableLayout.contentLength
	}
	return b.End
}

// IsTableLayoutComment reports whether a line is a valid EditorX table setting.
func IsTableLayoutComment(line string) bool {
	_, ok := parseTableLayoutComment(strings.TrimSpace(line))
	return ok
}

func parseTableLayoutComment(line string) (TableLayout, bool) {
	payload, prefixed := strings.CutPrefix(line, tableLayoutPrefix)
	data, suffixed := strings.CutSuffix(payload, " -->")
	var layout TableLayout
	valid := prefixed && suffixed && len(data) > 0 && data[0] == '{' && len(data) <= 256<<10 && json.Unmarshal([]byte(data), &layout) == nil
	return layout, valid
}

func (b *Block) readTableLayout(source string, pos int) int {
	line, remaining, _ := strings.Cut(source[pos:], "\n")
	line = strings.TrimSuffix(line, "\r")
	quote, marker := stripQuote(line)
	if quote != b.Quote {
		return pos
	}
	layout, ok := parseTableLayoutComment(marker)
	if !ok {
		return pos
	}
	layout.contentLength = b.End - b.Start
	b.TableLayout, b.End = &layout, pos+len(line)
	return len(source) - len(remaining)
}
