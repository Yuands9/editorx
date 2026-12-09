package exporthtml

import (
	"bytes"
	"testing"
)

func TestMarkdownDisclosureExport(t *testing.T) {
	const input = "<details>\n<summary>信息 <script>不要执行</script></summary>\n\n正文 **内容**\n\n</details>\n\n<iframe src=\"https://example.com\"></iframe>"
	html, err := RenderMarkdown([]byte(input), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{
		"<details>\n<summary>信息 &lt;script&gt;不要执行&lt;/script&gt;</summary>",
		"正文 <strong>内容</strong>", "</details>", "&lt;iframe",
	} {
		if !bytes.Contains(html, []byte(content)) {
			t.Fatalf("disclosure export missing %q", content)
		}
	}
	if bytes.Contains(html, []byte("<script>")) || bytes.Contains(html, []byte("<iframe")) {
		t.Fatal("export emitted arbitrary HTML")
	}
}

func TestMarkdownColorAndAlignmentExport(t *testing.T) {
	const source = "<span style=\"color:#327DCC\">彩色</span> <!-- editorx:align=right -->\n\n普通段落"
	html, err := RenderMarkdown([]byte(source), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(html, []byte("<p class=\"editorx-align-right\"><span style=\"color:#327DCC\">彩色</span></p>")) {
		t.Fatalf("missing safe color and alignment in export:\n%s", html)
	}
}
