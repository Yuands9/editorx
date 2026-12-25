package editor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
)

func TestMarkdownRichClipboardFromPreview(t *testing.T) {
	m := newEditorApp()
	const source = "# 中文标题\n\n这里有 **粗体文字**。\n\n| 项 | 值 |\n| --- | --- |\n| 一 | 二 |\n"
	tab := m.addTab(document{saved: source, eol: "LF"}, "clipboard.md")
	tab.markdownMode = "预览"
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.RightClickLabel("Markdown 预览"))
	check(s.ClickLabel("menuitem:复制整篇为富文本"))
	check(s.WaitFor(func(app.Snapshot) bool { return m.markdownCopy == nil && s.Driver().ClipboardHTML() != "" }, 4*time.Second))
	markup := s.Driver().ClipboardHTML()
	if !strings.Contains(markup, "<h1") || !strings.Contains(markup, "<strong>粗体文字</strong>") ||
		!strings.Contains(markup, "border-collapse:collapse") || !strings.Contains(s.Driver().Clipboard(), "中文标题") {
		t.Fatal("clipboard lost rich HTML or plain text")
	}
	plain := tab.markdown.View.SelectedText(components.MarkdownSelection{Focus: tab.markdown.TextLen()})
	start := strings.Index(plain, "粗体文字")
	tab.markdownInput.selection.Select(components.TextPoint{Offset: start}, components.TextPoint{Offset: start + len("粗体")})
	tab.markdown.Selection = tab.markdownInput.selection.In(0)
	check(s.Frame())
	check(s.RightClickLabel("Markdown 预览"))
	check(s.ClickLabel("menuitem:复制选区为富文本"))
	if s.Driver().Clipboard() != "粗体" || !strings.Contains(s.Driver().ClipboardHTML(), "<strong>粗体</strong>") {
		t.Fatalf("partial rich copy = %q / %q", s.Driver().Clipboard(), s.Driver().ClipboardHTML())
	}
}

func TestMarkdownTableAddsRowsAndColumns(t *testing.T) {
	m := newEditorApp()
	const source = "前文\n\n| 项目 | 状态 |\n| :--- | ---: |\n| A\\|B | 待办 |\n\n后文\n"
	tab := m.addTab(document{saved: source, eol: "LF"}, "table.md")
	tab.markdownMode = "预览"
	s := openTestSession(t, m)
	start := strings.Index(source, "| 项目")
	cell := components.MarkdownTableCell{SourceStart: start, Row: 1, Column: 1}
	m.openMarkdownCell(tab, cell)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if m.markdownCell == nil {
		t.Fatal("cell editor did not open")
	}
	m.markdownCell.field.SetText("完成")
	if err := s.Driver().Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	if got := tab.source.text.CommittedString(); !strings.Contains(got, "| A\\|B | 完成 |\n|   |   |\n\n后文") {
		t.Fatalf("Tab changed text outside the row or failed to append: %q", got)
	}
	if m.markdownCell == nil || m.markdownCell.cell.Row != 2 || m.markdownCell.cell.Column != 0 {
		t.Fatal("Tab did not focus the first cell of the appended row")
	}
	if !tab.source.text.Undo() || tab.source.text.CommittedString() != source {
		t.Fatal("editing and adding the row were not one undo step")
	}
	next, destination, ok := changeMarkdownTable(source, components.MarkdownTableCell{SourceStart: start}, markdownTableColumnRight, 1)
	if !ok || destination.Column != 1 || !strings.Contains(next, "| :--- | --- | ---: |") ||
		!strings.Contains(next, "| A\\|B |   | 待办 |") || !strings.HasSuffix(next, "\n\n后文\n") {
		t.Fatalf("column insertion lost source syntax: %q", next)
	}
}

func TestMarkdownBacklinksSidebarFollowsActiveTab(t *testing.T) {
	root := t.TempDir()
	first := putBacklinkFixture(t, root, "first.md", "# First\n")
	second := putBacklinkFixture(t, root, "second.md", "# Second\n")
	putBacklinkFixture(t, root, "links.md", "[[first]]\n[[second]]\n")
	m := newEditorApp()
	m.addProjects(root)
	m.load(first)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.ClickLabel("button:更多"))
	check(s.ClickLabel("menuitem:反向链接"))
	check(s.ClickLabel("button:固定到侧栏"))
	waitFor := func(target string, line int) {
		t.Helper()
		err := s.WaitFor(func(app.Snapshot) bool {
			panel := m.backlinks
			return m.backlinksPinned && panel != nil && panel.target == target &&
				len(panel.result.links) == 1 && panel.result.links[0].line == line
		}, 4*time.Second)
		if err != nil {
			t.Fatalf("target=%q active=%q pinned=%v outline=%v blocked=%v panel=%+v: %v",
				target, m.active.doc.path, m.backlinksPinned, m.backlinksShowOutline, m.interactionBlocked(), m.backlinks, err)
		}
	}
	waitFor(first, 1)
	m.load(second)
	check(s.Frame())
	waitFor(second, 2)
	check(s.ClickLabel("links.md:2:1"))
	if !m.backlinksPinned || filepath.Base(m.active.doc.path) != "links.md" {
		t.Fatalf("backlink did not open its source with the sidebar pinned")
	}
}

func TestMarkdownImageAuditUsesDraftsAndCatalog(t *testing.T) {
	root := t.TempDir()
	image := putBacklinkFixture(t, root, "assets/已有 图片.png", "image bytes")
	putBacklinkFixture(t, root, "assets/未使用.png", "small")
	doc := putBacklinkFixture(t, root, "docs/说明.md", "![旧](../assets/旧.png)")
	linked := putBacklinkFixture(t, root, "其他.md", "[图片](assets/已有%20图片.png)\n")
	draft := "<img src='../assets/已有%20图片.png'>\n\n![缺失][missing]\n\n[missing]: ../assets/缺失.png\n\n`![代码](../assets/代码.png)`\n"
	catalog := newProjectFileCatalog(root)
	result, err := auditMarkdownImages(t.Context(), root, catalog, map[string]string{strings.ToLower(doc): draft})
	if err != nil || result.skipped != 0 || len(result.rows) != 3 {
		t.Fatalf("image audit = %+v, %v", result, err)
	}
	if row := result.rows[0]; !row.missing || row.label != "assets/缺失.png" || !slices.Equal(row.documents, []string{doc}) {
		t.Fatalf("missing reference = %+v", row)
	}
	for _, row := range result.rows[1:] {
		if row.path == image && (row.missing || len(row.documents) != 2 || !slices.Contains(row.documents, linked) || !slices.Contains(row.documents, doc)) {
			t.Fatalf("image references = %+v", row)
		}
		if row.path != image && (row.missing || len(row.documents) != 0) {
			t.Fatalf("unreferenced image = %+v", row)
		}
	}
	m := newEditorApp()
	m.addProjects(root)
	m.load(doc)
	m.active.source.replace(draft)
	m.load(linked)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.ClickLabel("button:更多"))
	check(s.ClickLabel("menuitem:图片资产"))
	check(s.WaitFor(func(app.Snapshot) bool {
		panel := m.markdownImageAudit
		return panel != nil && panel.request == nil && len(panel.result.rows) == 3
	}, 4*time.Second))
	check(s.ClickLabel("checkbox:大图优先"))
	panel := m.markdownImageAudit
	if len(panel.filtered) != 3 || panel.filtered[0].path != image || panel.filtered[0].bytes != 11 {
		t.Fatal("wrong image size or ordering", panel.filtered)
	}
	panel.search.SetText("已有")
	check(s.Frame())
	if len(panel.filtered) != 1 {
		t.Fatal("image name filter did not narrow the results")
	}
	check(s.ClickLabel("button:查看引用"))
	if panel.references == nil || len(panel.references.documents) != 2 {
		t.Fatal("not all referring documents were listed")
	}
	check(s.ClickLabel("button:返回图片列表"))
	panel.search.SetText("")
	check(s.Frame())
	check(s.ClickLabel("assets/缺失.png"))
	if m.markdownImageAudit != nil || m.active.doc.path != doc || m.active.source.text.CommittedString() != draft {
		t.Fatal("opening the missing image did not return to its referring draft")
	}
}

func TestMarkdownImageAuditLocalURLs(t *testing.T) {
	root := t.TempDir()
	image := putBacklinkFixture(t, root, "assets/图 #1.png", "image")
	const target = "assets/图%20%231.png"
	putBacklinkFixture(t, root, "note.md", "![图]("+target+"?v=2#preview)")
	putBacklinkFixture(t, root, "page.html", "<img src='"+target+"#photo'>")
	putBacklinkFixture(t, root, "orig.md", "[原图]("+fileURL(image)+")")
	putBacklinkFixture(t, root, "large.htm", "<picture><source srcset='remote.png 1x, "+target+" 2x'></picture>")
	putBacklinkFixture(t, root, "link.html", "<a href='"+target+"'>下载</a>")
	putBacklinkFixture(t, root, "other.md", "![外部](https://example.test/"+target+")")
	result, err := auditMarkdownImages(t.Context(), root, nil, nil)
	if err != nil || result.skipped != 0 {
		t.Fatal(err, result.skipped)
	}
	for _, row := range result.rows {
		if row.path == image && !row.missing && len(row.documents) == 5 {
			return
		}
	}
	t.Fatalf("expected five local references, got %+v", result.rows)
}

func TestMarkdownImageRecycleRechecksSavedReferences(t *testing.T) {
	root := t.TempDir()
	image := putBacklinkFixture(t, root, "assets/shared.png", "test image")
	doc := putBacklinkFixture(t, root, "note.md", "![shared](assets/shared.png)")
	m := newEditorApp()
	m.load(doc)
	m.active.source.replace("Temporary draft removed the image.")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.ClickLabel("button:更多"))
	check(s.ClickLabel("menuitem:图片资产"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.markdownImageAudit != nil && m.markdownImageAudit.request == nil
	}, 3*time.Second))
	check(s.ClickLabel("button:移到回收站…"))
	if _, err := os.Stat(image); err != nil {
		t.Fatal("opening confirmation changed the file", err)
	}
	check(s.ClickLabel("button:确认移到回收站"))
	check(s.WaitFor(func(app.Snapshot) bool { return m.markdownImageAudit.warning != "" }, 3*time.Second))
	if _, err := os.Stat(image); err != nil {
		t.Fatal("recycling removed an image referenced by the saved document", err)
	}
	if os.Getenv("EDITORX_TEST_IMAGE_RECYCLE") != "1" {
		return
	}
	check(os.WriteFile(doc, []byte("Image was removed and the document was saved."), 0600))
	check(s.ClickLabel("button:移到回收站…"))
	check(os.WriteFile(image, []byte("replacement while confirmation was open"), 0600))
	check(s.ClickLabel("button:确认移到回收站"))
	check(s.WaitFor(func(app.Snapshot) bool { return m.markdownImageAudit.warning != "" }, 3*time.Second))
	if _, err := os.Stat(image); err != nil {
		t.Fatal("recycled a file replaced while awaiting confirmation", err)
	}
	m.active.source.replace("![草稿](assets/shared.png?v=1)")
	check(s.ClickLabel("button:移到回收站…"))
	check(s.ClickLabel("button:确认移到回收站"))
	check(s.WaitFor(func(app.Snapshot) bool { return m.markdownImageAudit.warning != "" }, 3*time.Second))
	if _, err := os.Stat(image); err != nil {
		t.Fatal("recycled a file referenced by an unsaved draft", err)
	}
	m.active.source.replace("No more references.")
	check(s.ClickLabel("button:移到回收站…"))
	check(s.ClickLabel("button:确认移到回收站"))
	check(s.WaitFor(func(app.Snapshot) bool {
		_, err := os.Stat(image)
		return os.IsNotExist(err) || m.markdownImageAudit.warning != ""
	}, 3*time.Second))
	if m.markdownImageAudit.warning != "" {
		t.Fatal(m.markdownImageAudit.warning)
	}
}

func TestMarkdownCatalogRefreshesWikiNames(t *testing.T) {
	root := t.TempDir()
	source := putBacklinkFixture(t, root, "guide/source.md", "")
	target := putBacklinkFixture(t, root, "docs/topic.md", "")
	catalog := newProjectFileCatalog(root)
	project := markdownWikiProject{root: root, source: source, catalog: catalog}
	match, err := resolveProjectMarkdownWiki(t.Context(), project, "topic")
	if err != nil || match.path != target {
		t.Fatalf("initial catalog match = %+v, %v", match, err)
	}
	putBacklinkFixture(t, root, "other/topic.md", "")
	catalog.note(app.DirectoryChanges{Names: []string{"other"}})
	match, err = resolveProjectMarkdownWiki(t.Context(), project, "topic")
	if err != nil || !match.ambiguous || match.path != "" {
		t.Fatalf("catalog missed the new duplicate = %+v, %v", match, err)
	}
}

func TestMarkdownLongPreviewCoalescesEditsAndRefreshesOutline(t *testing.T) {
	source := "# Before\n\n" + strings.Repeat("Long paragraph for the preview.\n\n", 4600)
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "long.md")
	tab.markdownMode = "分屏"
	s := openTestSession(t, m)
	if tab.markdown.Source != source {
		t.Fatal("initial layout did not render the full source")
	}
	tab.source.replace(strings.Replace(source, "Before", "After", 1))
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if tab.markdown.Source != source || tab.markdownPreviewAt == 0 {
		t.Fatal("large preview reparsed before its next scheduled frame")
	}
	if err := s.Driver().Advance(markdownPreviewFrameInterval + time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tab.markdown.Source, "# After\n") || len(tab.headings) != 1 || tab.headings[0].title != "After" {
		t.Fatal("scheduled refresh did not update preview and outline together")
	}
}
