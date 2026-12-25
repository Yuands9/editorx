package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func TestMarkdownClosedPreviewNotRetained(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: strings.Repeat("**text**\n\n", 5000), eol: "LF"}, "small.md")
	openTestSession(t, m)
	if !tab.hasMarkdownPreviewCache() {
		t.Fatal("small preview was not tracked")
	}
	m.closeTab(tab)
	if len(m.backgroundPreviews) != 0 || tab.markdown.Height() != 0 {
		t.Fatal("closed preview retained")
	}
}

func TestMarkdownBackgroundReclaimsImagesAndLayout(t *testing.T) {
	m := newEditorApp()
	source := strings.Repeat("中文内容 **粗体**\n\n", 6200)
	tab := m.addTab(document{saved: source, eol: "LF"}, "large.md")
	s := openTestSession(t, m)
	doc := tab.markdown.ParsedDocument()
	count, height := len(doc.Blocks), tab.markdown.Height()
	if count == 0 || height == 0 || len(source) < markdownPreviewThrottleBytes {
		t.Fatal("expected a large rendered preview")
	}
	tab.markdownImages.bytes = 1024
	m.addTab(document{}, "next.txt")
	m.reclaimBackgroundPreviews(time.Now().Add(2 * backgroundPreviewIdle))
	if tab.markdownImages.bytes != 0 || len(doc.Blocks) != 0 || tab.markdown.Height() != 0 {
		t.Fatal("inactive image and Markdown caches were not released together")
	}
	m.activate(tab)
	if err := s.Frame(); err != nil || len(tab.markdown.ParsedDocument().Blocks) != count || tab.markdown.Height() != height {
		t.Fatal("reactivating the document did not restore its layout", err)
	}
}

func TestBackgroundPreviewReclaimsOldestCache(t *testing.T) {
	m := newEditorApp()
	now := time.Now()
	directory := t.TempDir()
	for index := 0; index <= backgroundPreviewKeep; index++ {
		file, err := createEditorPreviewCache(directory, editorPreviewCachePattern)
		if err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { removeEditorPreviewCache(file.Name()) })
		tab := &editorTab{html: htmlPreview{file: file.Name(), ready: true}}
		m.backgroundPreviews = append(m.backgroundPreviews, backgroundPreview{tab, now.Add(backgroundPreviewIdle + time.Duration(index)*time.Second)})
	}
	oldest := m.backgroundPreviews[0].tab
	oldPath := oldest.html.file
	m.reclaimBackgroundPreviews(now)
	if len(m.backgroundPreviews) != backgroundPreviewKeep || oldest.html.file != "" || oldest.html.ready {
		t.Fatal("preview cap did not clear the oldest entry")
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("the evicted cache was not deleted: %v", err)
	}
	for _, item := range m.backgroundPreviews {
		if _, err := os.Stat(item.tab.html.file); err != nil {
			t.Fatal("a recently used preview was evicted")
		}
	}
}

// 直接用 Viva 离屏渲染，不创建桌面窗口。
func TestRenderPreview(t *testing.T) {
	directory := os.Getenv("VIVA_PREVIEW_DIR")
	if directory == "" {
		t.Skip("preview is opt-in")
	}
	for _, sample := range []struct {
		name          string
		width, height int
		kind          string
	}{
		{"preview-light-json", 1440, 900, "JSON"},
		{"preview-light-md", 1100, 760, "Markdown"},
		{"preview-light-search", 900, 560, "JSONSearch"},
		{"preview-light-results", 1100, 760, "SearchResults"},
		{"preview-light-menu", 900, 560, "Menu"},
		{"preview-light-diff", 1440, 900, "JSONDiff"},
		{"preview-search-results", 1440, 900, "SearchResults"},
		{"preview-search-results-small", 900, 560, "SearchResults"},
		{"preview-search-json", 1440, 900, "JSONSearch"},
		{"preview-search-markdown", 1100, 760, "MarkdownSearch"},
		{"preview-search-small", 900, 560, "PlainSearch"},
		{"preview", 1440, 900, "JSON"},
		{"preview-compact", 1100, 760, "JSON"},
		{"preview-json-folded", 1100, 760, "JSONFolded"},
		{"preview-json-folded-array", 1100, 760, "JSONFoldArray"},
		{"preview-json-folded-root", 1100, 760, "JSONFoldRoot"},
		{"preview-json-diff", 1440, 900, "JSONDiff"},
		{"preview-json-diff-small", 900, 560, "JSONDiff"},
		{"preview-json-form", 1100, 760, "JSONForm"},
		{"preview-json-error", 1100, 760, "JSONError"},
		{"preview-json-hidden", 900, 560, "JSONHidden"},
		{"preview-json-minified", 1100, 760, "Compressed"},
		{"preview-markdown", 1440, 900, "Markdown"},
		{"preview-markdown-compact", 900, 560, "Markdown"},
		{"preview-empty", 1100, 720, ""},
		{"preview-focus", 900, 560, "Focus"},
		{"preview-menu", 1100, 720, "Menu"},
	} {
		t.Run(sample.name, func(t *testing.T) {
			m := newEditorApp()
			if strings.HasPrefix(sample.name, "preview-light") {
				m.setLightMode(true)
			}
			if sample.kind != "" {
				m.addProjects(examplesDirectory)
				m.load(filepath.Join(examplesDirectory, "配置.json"))
				jsonTab := m.active
				m.togglePin(jsonTab)
				m.load(filepath.Join(examplesDirectory, "使用指南.md"))
				if sample.kind == "SearchResults" {
					m.active.markdownMode = "编辑"
				}
				if strings.HasPrefix(sample.kind, "JSON") || sample.kind == "Compressed" {
					m.activate(jsonTab)
					m.jsonAction(jsonTab, "键排序")
				}
				if m.showError {
					t.Fatal(m.errorText)
				}
			}
			if sample.kind == "Focus" {
				m.showFiles, m.showOutline = false, false
			}
			if sample.kind == "JSONDiff" {
				m.showFiles = false
				left, _, err := transformJSON(`{"name":"中文项目","server":{"port":8080,"enabled":true},"tags":["code","json"],"legacy":null}`, "格式化", 2)
				if err != nil {
					t.Fatal(err)
				}
				right, _, err := transformJSON(`{"name":"中文项目","server":{"port":9090,"enabled":"true"},"tags":["code","xml"],"timeout":30}`, "格式化", 2)
				if err != nil {
					t.Fatal(err)
				}
				m.active.source.replace(left)
				m.active.comparison.replace(right)
				m.active.jsonCompare = true
			}
			if sample.kind == "JSONForm" {
				m.jsonAction(m.active, "Form-Data")
			}
			if sample.kind == "JSONError" {
				m.active.source.replace("{\n  \"name\":\"中文配置\",\n  \"enabled\":truX\n}")
			}
			if sample.kind == "JSONHidden" {
				m.showFiles = false
			}
			if strings.HasPrefix(sample.kind, "JSONFold") {
				m.active.source.replace(`{"status":200,"msg":"操作成功","list":[{"name":"示例一","enabled":true},{"name":"示例二","enabled":false},{"name":"示例三","enabled":true}],"timeStamp":1786028229643}`)
				m.active.jsonIndent = 2
				m.jsonAction(m.active, "格式化")
				m.active.source.replace(m.active.result.text.String())
				m.active.updateResult()
				m.active.result.foldAll(true)
				if sample.kind != "JSONFoldRoot" {
					m.active.result.collapsed[0] = false
				}
				if sample.kind == "JSONFolded" {
					m.active.result.collapsed[m.active.result.folds[1].Header] = false
					m.active.result.collapsed[m.active.result.folds[4].Header] = false
				}
			}
			if strings.HasSuffix(sample.kind, "Search") {
				source := m.active.source.text.String()
				if sample.kind == "PlainSearch" {
					source = "# not-a-heading.txt\n\nserver = 中文配置\nport = 8080\n\nbackup = 中文配置\n"
				}
				m.newDocument()
				m.active.source.replace(source)
				switch sample.kind {
				case "JSONSearch":
					m.selectLanguage(m.active, "JSON")
				case "MarkdownSearch":
					m.selectLanguage(m.active, "Markdown")
					m.active.markdownMode = "编辑"
				case "PlainSearch":
					m.active.name = "settings.txt"
				}
				m.showFiles, m.showOutline = false, false
			}
			if strings.HasPrefix(sample.name, "preview-light") {
				m.showFiles = false
			}
			page := ui.NewPage(ui.PageConfig{View: m.page, Theme: &m.theme})
			session, err := headless.Open(ui.Configure(page, app.Config{Title: applicationName, Width: sample.width, Height: sample.height,
				OnShortcut: m.windowShortcut, OnKey: m.functionShortcut}), nil, headless.Options{Scale: 1})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			if strings.HasSuffix(sample.kind, "Search") {
				openSearchForTest(t, session, "中文")
			}
			if sample.kind == "SearchResults" {
				openSearchForTest(t, session, "JSON")
				if err := session.ClickLabel("查找全部已打开文档"); err != nil {
					t.Fatal(err)
				}
			}
			if sample.kind == "Compressed" {
				if err := session.ClickLabel("折叠"); err != nil {
					t.Fatal(err)
				}
				if err := session.ClickLabel("压缩"); err != nil {
					t.Fatal(err)
				}
			}
			if sample.kind == "Menu" {
				if err := session.ClickLabel("主菜单"); err != nil {
					t.Fatal(err)
				}
			}
			if sample.kind == "Menu" {
				if !m.fileMenu {
					t.Fatal("menu did not open")
				}
				if err := session.Advance(250 * time.Millisecond); err != nil {
					t.Fatal(err)
				}
				if !m.fileMenu {
					t.Fatal("menu closed unexpectedly")
				}
				if _, err := session.Locate("快速打开文件…"); err != nil {
					t.Fatal(err)
				}
			}
			if err := session.Screenshot(filepath.Join(directory, sample.name+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
