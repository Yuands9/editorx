package exporthtml

import (
	"bytes"

	htmlnode "golang.org/x/net/html"
)

const maxClipboardHTMLBytes = 8 << 20

// RenderClipboardMarkdown uses the same sanitizer as HTML export and writes
// styles inline so they travel with the pasted fragment.
func RenderClipboardMarkdown(source []byte, loadImage func(string) ([]byte, error)) ([]byte, error) {
	output, _, err := renderMarkdownDocument(source, loadImage, maxClipboardHTMLBytes, false, true)
	return output, err
}

func renderClipboardFragment(fragment *htmlnode.Node, limit int) ([]byte, error) {
	fragment.Attr = append(fragment.Attr, htmlnode.Attribute{Key: "style", Val: "font-family:Segoe UI,Arial,sans-serif;line-height:1.65;color:#293238"})
	clipboardStyles(fragment)
	var output bytes.Buffer
	if err := htmlnode.Render(&output, fragment); err != nil {
		return nil, err
	}
	if output.Len() > limit {
		return nil, ErrTooLarge
	}
	return output.Bytes(), nil
}

func clipboardStyles(parent *htmlnode.Node) {
	for child := parent.FirstChild; child != nil; child = child.NextSibling {
		style := ""
		switch child.Data {
		case "table":
			style = "border-collapse:collapse"
		case "td":
			style = "border:1px solid #d1d5db;padding:6px 10px"
		case "th":
			style = "border:1px solid #d1d5db;padding:6px 10px;background-color:#f3f5f6"
		case "pre":
			style = "background-color:#f3f5f6;padding:12px;white-space:pre-wrap"
		case "code":
			style = "font-family:Consolas,monospace"
		case "blockquote":
			style = "border-left:3px solid #76a2b6;margin-left:0;padding-left:12px"
		case "img":
			style = "max-width:100%;height:auto"
		}
		if child.Type == htmlnode.ElementNode && style != "" {
			child.Attr = append(child.Attr, htmlnode.Attribute{Key: "style", Val: style})
		}
		clipboardStyles(child)
	}
}
