package exporthtml

import (
	"bytes"
	"testing"
)

func TestMarkdownColumnsHTMLAndTextExport(t *testing.T) {
	const source = "<!-- editorx:columns 067 -->\n\n### 左边\n\n<!-- editorx:column -->\n\n**右边**\n\n<!-- editorx:end-columns -->"
	html, err := RenderMarkdown([]byte(source), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"class=\"editorx-columns\"", "--editorx-left:67fr;--editorx-right:33fr", ">左边</h3>", "<strong>右边</strong>"} {
		if !bytes.Contains(html, []byte(content)) {
			t.Fatalf("column export missing %q:\n%s", content, html)
		}
	}
	if bytes.Contains(html, []byte("editorx:end-columns")) {
		t.Fatal("column marker leaked into the export")
	}
	fragment, err := MarkdownFragment([]byte(source))
	if err != nil || !bytes.Contains(fragment, []byte("左边")) || !bytes.Contains(fragment, []byte("右边")) {
		t.Fatalf("column contents were not exported to the document fragment: %s, %v", fragment, err)
	}
}
