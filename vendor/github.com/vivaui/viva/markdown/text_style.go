package markdown

import (
	"strconv"
	"strings"
)

const TextColorOpen = "<span style=\"color:#"
const TextColorClose = "</span>"

// ParseTextColor recognizes the formatting EditorX stores in normal Markdown.
func ParseTextColor(value string) (rgb uint32, width int) {
	hex, ok := strings.CutPrefix(value, TextColorOpen)
	if !ok || len(hex) < 8 || hex[6:8] != "\">" {
		return 0, 0
	}
	for _, digit := range hex[:6] {
		if !strings.ContainsRune("0123456789ABCDEFabcdef", digit) {
			return 0, 0
		}
	}
	parsed, _ := strconv.ParseUint(hex[:6], 16, 24)
	return uint32(parsed), len(TextColorOpen) + 8
}

const (
	centerMarker = "<!-- editorx:align=center -->"
	rightMarker  = "<!-- editorx:align=right -->"
)

func AlignmentMarker(align Align) string {
	switch align {
	case AlignCenter:
		return centerMarker
	case AlignRight:
		return rightMarker
	default:
		return ""
	}
}

// BlockAlignment recognizes a trailing alignment marker and returns its offset.
func BlockAlignment(source string) (align Align, offset int, ok bool) {
	source = strings.TrimRight(source, " \t\r")
	for _, candidate := range []struct {
		marker string
		align  Align
	}{
		{centerMarker, AlignCenter}, {rightMarker, AlignRight},
		{"<!-- markstack:heading-center -->", AlignCenter},
	} {
		if strings.HasSuffix(source, candidate.marker) {
			return candidate.align, len(source) - len(candidate.marker), true
		}
	}
	return AlignLeft, len(source), false
}

func (style Style) TextColor() (r, g, b uint8, ok bool) {
	return uint8(style >> 32), uint8(style >> 24), uint8(style >> 16), style&coloredText != 0
}
