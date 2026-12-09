package exporthtml

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/markdown"
	"github.com/yuin/goldmark/ast"
)

const columnsAttribute = "editorx-column-markup"

// Recognize complete groups among top-level blocks. Marker-like text in a
// fence, list, or incomplete group keeps the default raw Markdown behavior.
func markMarkdownColumns(root ast.Node, source []byte) {
	var opener, middle ast.Node
	percent := 0
	for node := root.FirstChild(); node != nil; node = node.NextSibling() {
		block, ok := node.(*ast.HTMLBlock)
		if !ok || block.Lines().Len() != 1 {
			continue
		}
		segment := block.Lines().At(0)
		line := strings.TrimRight(string(segment.Value(source)), "\r\n")
		if ratio, ok := markdown.ColumnPercent(line); ok {
			opener, middle, percent = node, nil, ratio
			continue
		}
		switch line {
		case markdown.ColumnsMiddle:
			if opener != nil && middle == nil {
				middle = node
			} else {
				opener, middle = nil, nil
			}
		case markdown.ColumnsClose:
			if opener != nil && middle != nil {
				opener.SetAttributeString(columnsAttribute, strconv.Itoa(percent))
				middle.SetAttributeString(columnsAttribute, "middle")
				node.SetAttributeString(columnsAttribute, "end")
			}
			opener, middle = nil, nil
		}
	}
}

func markdownColumnsMarkup(block *ast.HTMLBlock) (string, bool) {
	value, ok := block.AttributeString(columnsAttribute)
	if !ok {
		return "", false
	}
	switch tag := value.(string); tag {
	case "middle":
		return "</div>\n<div class=\"editorx-column\">\n", true
	case "end":
		return "</div>\n</div>\n", true
	default:
		percent, err := strconv.Atoi(tag)
		if err != nil || percent < markdown.ColumnsMinPercent || percent > markdown.ColumnsMaxPercent {
			return "", false
		}
		return "<div class=\"editorx-columns\" data-columns-percent=\"" + tag + "\">\n<div class=\"editorx-column\">\n", true
	}
}
