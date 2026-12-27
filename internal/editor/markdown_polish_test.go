package editor

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yuands9/editorx/internal/markdownoutput/exportpdf"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	uimarkdown "github.com/vivaui/viva/ui/markdown"
)

func TestMarkdownPolishExportReferences(t *testing.T) {
	root := t.TempDir()
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 8, 6))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sample image.png"), pngBytes.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	const source = "# Release Notes\n\n[This page](#release-notes)\n\n[TOC]\n\n" +
		"## 重复\n\n## 重复\n\n[第二节](#%E9%87%8D%E5%A4%8D-1)\n\n[缺少的目标](#missing)\n\n" +
		"![A](sample%20image.png)\n\n![B](./sample%20image.png)\n"
	loads := 0
	html, err := renderMarkdownExport("HTML", source, func(destination string) ([]byte, error) {
		loads++
		return readMarkdownImage(filepath.Join(root, "sample.md"), root, destination)
	}, exportpdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"href=\"#release-notes\"", "id=\"release-notes\"", "href=\"#重复-1\"", "id=\"重复-1\"", "markstack-toc-inline",
	} {
		if !bytes.Contains(html, []byte(expected)) {
			t.Errorf("export is missing %s", expected)
		}
	}
	if bytes.Contains(html, []byte("href=\"#missing\"")) || bytes.Count(html, []byte("data:image/png;base64,")) != 2 || loads != 1 {
		t.Fatalf("bad fragment or image normalization, loader calls=%d", loads)
	}
}

func TestMarkdownPolishCopyAndOutlineSearch(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const fence = "\x60\x60\x60"
	source := "# 上层\n\n## 可检索子标题\n\n" + fence + "sql\nselect 1;\n" + fence + "\n"
	m := newEditorApp()
	m.showOutline = true
	tab := m.addTab(document{saved: source, eol: "LF"}, "example.md")
	tab.markdownMode = "预览"
	s := openTestSession(t, m)
	check(s.ClickLabel("button:复制代码块"))
	if value := s.Driver().Clipboard(); value != "select 1;" {
		t.Fatalf("copied %q", value)
	}
	check(s.ClickLabel("button:折叠章节 上层"))
	tab.source.text.ReplaceRange(text.Range{}, "新正文\n\n")
	check(s.Frame())
	check(s.WaitFor(func(app.Snapshot) bool { return len(tab.headings) > 0 && tab.headings[0].offset > 0 }, 2*time.Second))
	if !tab.outlineCollapsed[tab.headings[0].offset] {
		t.Fatal("editing the body lost the folded heading")
	}
	check(s.ClickLabel("textfield:搜索标题"))
	check(s.Type("可检索"))
	if _, err := s.Locate("button:可检索子标题"); err != nil {
		t.Fatalf("search did not find a folded child heading: %v", err)
	}
}

func TestMarkdownPolishImageStatusFollowsTheCurrentSource(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "preview.md")
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 8, 6))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "image.png"), pngBytes.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	const loaded = "![正常](./image.png)"
	source := loaded + "\n\n![缺少](missing.png)\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := readDocument(path)
	if err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	tab := m.addTab(doc, "preview.md")
	tab.markdownMode = "预览"
	s := openTestSession(t, m)
	if err := s.WaitFor(func(app.Snapshot) bool {
		return tab.markdownImages.entries["image.png"].Width == 8 && s.HasText("1 张图片不可用")
	}, 4*time.Second); err != nil {
		t.Fatal(err)
	}
	before := tab.markdownImages.entries["image.png"].ID
	editor := tab.source.text
	editor.ReplaceRange(text.Range{Start: editor.RuneIndex(len(loaded)), End: editor.RuneCount()}, "")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if s.HasText("1 张图片不可用") || tab.markdownImages.entries["image.png"].ID != before {
		t.Fatal("changing the source kept an obsolete image warning or discarded the loaded image")
	}
	tab.source.replace("移除图片引用")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if tab.markdownImages.bytes != 0 || len(tab.markdownImages.entries) != 0 {
		t.Fatal("removed images still occupy the preview cache")
	}
	if _, err := os.Stat(filepath.Join(root, "image.png")); err != nil {
		t.Fatal(err)
	}
}

func TestMarkdownPolishCellNavigationAndPDFOptions(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	m := newEditorApp()
	tab := m.addTab(document{saved: "# 标题\n\n| A | B |\n| --- | --- |\n| 左边 | 右边 |\n", eol: "LF"}, "options.md")
	tab.markdownMode = "预览"
	s := openTestSession(t, m)
	rendered := tab.markdown.View.SelectedText(uimarkdown.Selection{Focus: tab.markdown.TextLen()})
	rect, ok := tab.markdown.CaretAt(strings.Index(rendered, "左边"))
	if !ok {
		t.Fatal("left cell was not rendered")
	}
	check(s.RightClick(rect.X+2, rect.Y+rect.Height/2))
	check(s.ClickLabel("menuitem:编辑单元格…"))
	check(s.ClickLabel("textfield:单元格内容"))
	m.markdownCell.field.SetText("改过")
	check(s.Driver().Key(gfx.KeyTab, 0))
	if m.markdownCell == nil || m.markdownCell.field.Text() != "右边" ||
		!strings.Contains(tab.source.text.CommittedString(), "| 改过 | 右边 |") {
		t.Fatal("Tab did not commit and advance to the next cell")
	}
	check(s.Driver().Key(gfx.KeyTab, gfx.ModifierShift))
	if m.markdownCell == nil || m.markdownCell.field.Text() != "改过" {
		t.Fatal("Shift+Tab did not return to the previous cell")
	}
	check(s.ClickLabel("button:取消"))
	check(s.ClickLabel("button:更多"))
	check(s.ClickLabel("menuitem:导出"))
	check(s.ClickLabel("menuitem:PDF 导出选项…"))
	if m.markdownPDF == nil || m.markdownPDF.options.IncludeTOC {
		t.Fatal("the short document should start with its automatic TOC disabled")
	}
	check(s.ClickLabel("checkbox:自动生成正文目录"))
	if !m.markdownPDF.options.IncludeTOC {
		t.Fatal("the PDF options did not accept an explicit TOC setting")
	}
	output := filepath.Join(t.TempDir(), "options.pdf")
	check(s.Driver().QueueSaveFile(output, nil))
	check(s.ClickLabel("button:导出 PDF"))
	check(s.WaitFor(func(app.Snapshot) bool { return m.markdownExport == nil }, 6*time.Second))
	data, err := os.ReadFile(output)
	check(err)
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Fatal("the export options did not produce a PDF")
	}
}
