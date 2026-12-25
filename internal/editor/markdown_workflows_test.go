package editor

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	uimarkdown "github.com/vivaui/viva/ui/markdown"
)

func TestMarkdownClipboardImageAndLocalPreview(t *testing.T) {
	for _, mode := range []string{"预览", "分屏"} {
		t.Run(mode, func(t *testing.T) { testMarkdownClipboardImage(t, mode) })
	}
}

func testMarkdownClipboardImage(t *testing.T, mode string) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	path := filepath.Join(root, "截图.md")
	check(os.WriteFile(path, []byte("# 截图\n\n"), 0600))
	doc, err := readDocument(path)
	check(err)
	m := newEditorApp()
	tab := m.addTab(doc, filepath.Base(path))
	tab.markdownMode = mode
	s := openTestSession(t, m)
	if mode == "预览" {
		markdownLiveClick(t, s, tab, len(doc.saved))
	} else {
		check(s.ClickLabel("textfield:代码编辑区"))
		tab.source.text.MoveTo(tab.source.text.RuneCount(), false)
	}
	var raw bytes.Buffer
	check(png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 18, 12))))
	check(s.Driver().SetClipboardImage(raw.Bytes()))
	handled, err := s.Driver().ShortcutChord(gfx.ModifierControl, 'v')
	check(err)
	if !handled {
		t.Fatal("the editor did not receive the image clipboard")
	}
	value := tab.source.text.CommittedString()
	link, ok := strings.CutPrefix(value, "# 截图\n\n![](")
	if !ok || !strings.HasSuffix(link, ")") {
		t.Fatalf("unexpected pasted Markdown %q", value)
	}
	link = strings.TrimSuffix(link, ")")
	imageBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(link)))
	check(err)
	if !bytes.Equal(imageBytes, raw.Bytes()) {
		t.Fatal("pasted image bytes differ")
	}
	check(s.WaitFor(func(app.Snapshot) bool {
		bitmap, ok := tab.markdownImages.entries[link]
		return ok && bitmap.Width == 18 && bitmap.Height == 12
	}, 3*time.Second))
	if !s.HasText("图片已保存到 " + link) {
		t.Fatal("pasted image location is missing")
	}
	if _, err := s.Locate("button:打开图片所在目录"); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(root, "新 目录")
	check(os.Mkdir(destination, 0700))
	check(s.Driver().QueueOpenDirectory(destination, nil))
	check(s.ClickLabel("button:更改图片位置…"))
	movedPath := filepath.Join(destination, filepath.Base(link))
	for _, file := range []string{movedPath, filepath.Join(root, filepath.FromSlash(link))} {
		data, err := os.ReadFile(file)
		check(err)
		if !bytes.Equal(data, raw.Bytes()) {
			t.Fatalf("image changed at %s", file)
		}
	}
	if !strings.Contains(tab.source.text.CommittedString(), "%20") ||
		!tab.source.text.Undo() || tab.source.text.CommittedString() != value {
		t.Fatal("copied image reference did not undo in one step")
	}
	check(s.WaitFor(func(app.Snapshot) bool {
		anchors := tab.markdown.View.Anchors()
		if len(anchors) < 2 || tab.markdown.Source != value {
			return false
		}
		point := gfx.Point{X: tab.markdownInput.bounds.X + 7, Y: tab.markdownInput.bounds.Y + anchors[1].Top + 6}
		_, ok := tab.markdown.View.ImageSourceAt(point)
		return ok
	}, 3*time.Second))
	anchor := tab.markdown.View.Anchors()[1]
	check(s.RightClick(tab.markdownInput.bounds.X+7, tab.markdownInput.bounds.Y+anchor.Top+6))
	if _, err := s.Locate("menuitem:更改图片位置…"); err != nil {
		t.Fatal(err)
	}
	check(s.Keys("escape"))
	windowsPath := `.` + strings.ReplaceAll("/"+link, "/", `\`)
	windowsImage, err := readMarkdownImage(path, root, windowsPath)
	check(err)
	if !bytes.Equal(windowsImage, raw.Bytes()) {
		t.Fatal("image with a Windows relative path differs")
	}
	for _, destination := range []string{"../outside.png", `..\outside.png`, `\assets\image.png`,
		`\\server\share\image.png`, `C:\assets\image.png`, "https://example.com/image.png", "file:///image.png"} {
		if _, err := readMarkdownImage(path, root, destination); err == nil {
			t.Errorf("image loader allowed %q", destination)
		}
	}
	if !tab.source.text.Undo() || tab.source.text.CommittedString() != doc.saved {
		t.Fatal("pasted link did not undo in one step")
	}
	s.Driver().SetClipboard("普通文本")
	_, err = s.Driver().ShortcutChord(gfx.ModifierControl, 'v')
	check(err)
	if value := tab.source.text.CommittedString(); value != doc.saved+"普通文本" {
		t.Fatalf("text paste changed with Markdown image support: %q", value)
	}
}

func TestMarkdownImageNoticeTracksEditsInColumn(t *testing.T) {
	root := t.TempDir()
	const link = "![图片](assets/a.png \"说明\")"
	path := putBacklinkFixture(t, root, "test.md", markdownColumnsPrefix+link+markdownColumnsSuffix)
	putBacklinkFixture(t, root, "assets/a.png", "image")
	directory := filepath.Join(root, "other")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	m.load(path)
	tab := m.active
	s := openTestSession(t, m)
	m.setMarkdownImageNotice(tab, "assets/a.png", len(markdownColumnsPrefix), len(markdownColumnsPrefix+link))
	tab.source.text.ReplaceRange(text.Range{}, "前言\n\n"+link+"\n\n")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.Driver().QueueOpenDirectory(directory, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:更改图片位置…"); err != nil {
		t.Fatal(err)
	}
	want := "前言\n\n" + link + "\n\n" + markdownColumnsPrefix + "![图片](other/a.png \"说明\")" + markdownColumnsSuffix
	if got := tab.source.text.CommittedString(); got != want {
		t.Fatalf("wrong image or title after change: %s", got)
	}
	if !tab.source.text.Undo() {
		t.Fatal("could not undo image change")
	}
	if err := s.Frame(); err != nil || m.markdownImageNotice != nil {
		t.Fatal("undo left a stale image location", err)
	}
}

func TestMarkdownRemotePreviewImages(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/image.png", http.StatusFound)
		case "/flaky.png":
			if requests.Add(1) == 1 {
				conn, _, err := http.NewResponseController(w).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				conn.Close()
				return
			}
			w.Write(applicationIconPNG)
		case "/image.png":
			if r.Referer() != "" {
				t.Error("image request sent a referer during redirect")
			}
			w.Header().Set("Content-Type", "image/png")
			w.Write(applicationIconPNG)
		case "/large.png":
			w.Header().Set("Content-Length", strconv.Itoa(maxMarkdownImageBytes+1))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := server.Client()
	client.CheckRedirect = markdownImageHTTP.CheckRedirect
	address, err := linkedFileURL(server.URL + "/flaky.png")
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"/flaky.png", "/redirect"} {
		address.Path = route
		if got, err := readMarkdownRemoteImage(context.Background(), client, address); err != nil || !bytes.Equal(got, applicationIconPNG) {
			t.Fatalf("remote preview image %s = %d bytes, err = %v", route, len(got), err)
		}
	}

	for _, route := range []string{"/missing.png", "/large.png"} {
		address.Path = route
		if _, err := readMarkdownRemoteImage(context.Background(), client, address); !errors.Is(err, os.ErrInvalid) {
			t.Fatalf("remote image %s: %v, want invalid data", route, err)
		}
	}
	address.Path = "/image.png"
	if _, err := readMarkdownRemoteImage(context.Background(), markdownImageHTTP, address); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("automatic image request reached the local server: %v", err)
	}
}

func TestMarkdownRenderedTableCellIMEAndUndo(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const source = "# 标题\r\n\r\n| 字段 | 值 |\r\n| :--- | ---: |\r\n| 状态 | 待定 |\r\n\r\n保留 \x60未编辑\x60。\r\n"
	path := filepath.Join(t.TempDir(), "table.md")
	check(os.WriteFile(path, []byte("\ufeff"+source), 0600))
	doc, err := readDocument(path)
	check(err)
	m := newEditorApp()
	tab := m.addTab(doc, "table.md")
	tab.markdownMode = "预览"
	s := openTestSession(t, m)
	rendered := tab.markdown.View.SelectedText(uimarkdown.Selection{Focus: tab.markdown.TextLen()})
	offset := strings.Index(rendered, "待定")
	rect, found := tab.markdown.CaretAt(offset)
	if offset < 0 || !found {
		t.Fatal("cannot locate rendered table cell")
	}
	check(s.RightClick(rect.X+2, rect.Y+rect.Height/2))
	check(s.ClickLabel("menuitem:编辑单元格…"))
	edit := m.markdownCell
	if edit == nil || edit.field.Text() != "待定" {
		t.Fatal("the preview opened the wrong source cell")
	}
	check(s.ClickLabel("textfield:单元格内容"))
	edit.field.SetText("")
	check(s.Compose("quer"))
	if tab.source.text.CommittedString() != doc.saved {
		t.Fatal("IME preedit reached the Markdown source")
	}
	check(s.Type("确认"))
	check(s.ClickLabel("button:应用"))
	want := strings.Replace(doc.saved, "待定", "确认", 1)
	if m.markdownCell != nil || tab.source.text.CommittedString() != want {
		t.Fatalf("source after table edit = %q", tab.source.text.CommittedString())
	}
	if !tab.source.text.Undo() || tab.source.text.CommittedString() != doc.saved {
		t.Fatal("table edit did not undo in one step")
	}
	if !tab.source.text.Redo() || tab.source.text.CommittedString() != want {
		t.Fatal("table edit did not redo in one step")
	}
	m.saveTextTabWithCallback(tab, false, nil)
	data, err := os.ReadFile(path)
	check(err)
	if string(data) != "\ufeff"+strings.Replace(source, "待定", "确认", 1) {
		t.Fatalf("saved Markdown lost source bytes: %q", data)
	}
	edit.source = tab.source.text.CommittedString()
	if err := edit.apply("破坏|结构"); err == nil {
		t.Fatal("accepted an edit that adds a column separator")
	}
	check(edit.apply(""))
}

func TestMarkdownMermaidAndExportMenu(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	path := filepath.Join(root, "方案.md")
	const fence = "\x60\x60\x60"
	source := "# 技术方案\n\n## 流程\n\n![图片](图.png)\n\n" +
		fence + "mermaid\nflowchart LR\n A[开始] --> B[完成]\n" + fence + "\n\n" +
		fence + "mermaid\nsequenceDiagram\n A->>B: 中文\n" + fence + "\n\n" +
		fence + "mermaid\npie\n \"X\": 4\n" + fence + "\n"
	check(os.WriteFile(path, []byte(source), 0600))
	file, err := os.Create(filepath.Join(root, "图.png"))
	check(err)
	check(png.Encode(file, image.NewRGBA(image.Rect(0, 0, 20, 12))))
	check(file.Close())
	doc, err := readDocument(path)
	check(err)
	m := newEditorApp()
	tab := m.addTab(doc, "方案.md")
	tab.markdownMode = "预览"
	tab.source.text.ReplaceRange(text.Range{Start: 2, End: 2}, "未保存的")
	s := openTestSession(t, m)
	codes := tab.markdown.View.Codes()
	if len(codes) != 1 || !strings.Contains(codes[0].Text, "pie") {
		t.Fatalf("unexpected Mermaid fallback blocks: %+v", codes)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "markdown-workflows.png")))
	}
	for _, format := range []string{"HTML", "PDF", "DOCX"} {
		destination := filepath.Join(root, "output."+strings.ToLower(format))
		check(s.Driver().QueueSaveFile(destination, nil))
		check(s.ClickLabel("button:更多"))
		check(s.ClickLabel("menuitem:导出"))
		check(s.ClickLabel("menuitem:" + format))
		check(s.WaitFor(func(app.Snapshot) bool { return m.markdownExport == nil }, 8*time.Second))
		data, err := os.ReadFile(destination)
		check(err)
		switch format {
		case "HTML":
			if !bytes.Contains(data, []byte("未保存的技术方案")) || !bytes.Contains(data, []byte("data:image/png;base64,")) ||
				bytes.Count(data, []byte("<svg ")) != 2 {
				t.Fatal("HTML lost draft content, embedded image, or Mermaid")
			}
		case "PDF":
			if !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.Contains(data, []byte("/Outlines")) {
				t.Fatal("PDF is missing its header or outline")
			}
		case "DOCX":
			archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			check(err)
			document, err := archive.Open("word/document.xml")
			check(err)
			xml, err := io.ReadAll(document)
			check(err)
			check(document.Close())
			if !bytes.Contains(xml, []byte("未保存的技术方案")) || !bytes.Contains(xml, []byte("Heading1")) ||
				!bytes.Contains(xml, []byte("<w:drawing>")) {
				t.Fatal("DOCX lost the draft heading or embedded image")
			}
		}
	}
	data, err := os.ReadFile(path)
	check(err)
	if string(data) != source || !tab.modified() {
		t.Fatal("export altered the source file or its dirty state")
	}
}
