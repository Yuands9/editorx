package exporthtml

import (
	"html"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"
)

// disclosureMarkup allows exactly the disclosure wrapper EditorX writes.
// Everything inside the summary is escaped before it enters the HTML stream.
func disclosureMarkup(block *ast.HTMLBlock, source []byte) (string, bool) {
	if block.HasClosure() {
		return "", false
	}
	lines := block.Lines()
	if lines.Len() == 1 {
		line := lines.At(0)
		if strings.TrimSpace(string(line.Value(source))) == "</details>" {
			return "</details>\n", true
		}
	}
	if lines.Len() != 2 {
		return "", false
	}
	first, second := lines.At(0), lines.At(1)
	open := strings.TrimSpace(string(first.Value(source)))
	if open != "<details>" && open != "<details open>" {
		return "", false
	}
	value := strings.TrimSpace(string(second.Value(source)))
	summary, starts := strings.CutPrefix(value, "<summary>")
	summary, ends := strings.CutSuffix(summary, "</summary>")
	if !starts || !ends || summary == "" {
		return "", false
	}
	return open + "\n<summary>" + html.EscapeString(summary) + "</summary>\n", true
}

func renderDisclosure(writer util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	block := node.(*ast.HTMLBlock)
	if !entering && !block.HasClosure() {
		return ast.WalkContinue, nil
	}
	value := "<!-- raw HTML omitted -->\n"
	if entering {
		if markup, ok := markdownColumnsMarkup(block); ok {
			value = markup
		} else if markup, ok := disclosureMarkup(block, source); ok {
			value = markup
		}
	}
	_, err := writer.WriteString(value)
	return ast.WalkContinue, err
}
