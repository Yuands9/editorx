package editor

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestMarkdownWikiHeadingCompletionUsesCurrentDraft(t *testing.T) {
	const source = "# **项目概览**\n\n## 安装指南\n\n```md\n# 代码示例\n```\n\n## 安装指南\n\n## 100% 配置\n\n"
	m := newEditorApp()
	m.showOutline = false
	tab := m.addTab(document{}, "未保存.md")
	tab.markdownMode = "编辑"
	s := openTestSession(t, m)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.ClickLabel("代码编辑区"))
	tab.source.replace(source + "]] 后文")
	tab.source.text.MoveTo(utf8.RuneCountInString(source), false)
	must(s.Frame())
	must(s.Type("[["))
	must(s.Type("#"))
	waitForWikiHeadingLabels(t, s, tab, "项目概览", "安装指南", "安装指南 · 安装指南-1", "100% 配置")
	must(s.Type("安装"))
	waitForWikiHeadingLabels(t, s, tab, "安装指南", "安装指南 · 安装指南-1")
	must(s.Driver().Key(gfx.KeyDown, 0))
	must(s.Driver().Key(gfx.KeyDown, 0))
	must(s.Driver().Key(gfx.KeyEnter, 0))
	if got := tab.source.text.CommittedString(); got != source+"[[#安装指南-1]] 后文" {
		t.Fatalf("completion did not insert the selected duplicate heading: %q", got)
	}
	tab.markdownMode = "预览"
	must(s.Frame())
	must(clickMarkdownLinkWithControl(s, "安装指南-1"))
	editor := tab.source.text
	if got, want := editor.ByteOffset(editor.Caret()), strings.LastIndex(source, "## 安装指南"); got != want {
		t.Fatalf("completed link jumped to byte %d, want %d", got, want)
	}
	tab.markdownMode = "编辑"
	must(s.Frame())
	must(s.ClickLabel("代码编辑区"))
	tab.source.replace(source + "[[|转到配置]]")
	tab.source.text.MoveTo(utf8.RuneCountInString(source)+2, false)
	must(s.Frame())
	must(s.Type("#100%"))
	waitForWikiHeadingLabels(t, s, tab, "100% 配置")
	must(s.Driver().Key(gfx.KeyDown, 0))
	must(s.Driver().Key(gfx.KeyEnter, 0))
	if got := tab.source.text.CommittedString(); got != source+"[[#100-配置|转到配置]]" {
		t.Fatalf("heading completion changed an existing wiki alias: %q", got)
	}
}

func TestMarkdownWikiHeadingCompletionReadsTargetFiles(t *testing.T) {
	root := t.TempDir()
	entry := putBacklinkFixture(t, root, "入口.md", "# 导航\n\n")
	manual := putBacklinkFixture(t, root, "notes/手册.md", "# 磁盘旧标题\n")
	cold := putBacklinkFixture(t, root, "冷文档.markdown", "\ufeff# 已保存标题\r\n")
	putBacklinkFixture(t, root, "notes/重名.md", "# 重名候选一\n")
	putBacklinkFixture(t, root, "other/重名.md", "# 重名候选二\n")
	m := newEditorApp()
	m.showOutline = false
	m.addProjects(root)
	m.load(manual)
	manualTab := m.active
	const draft = "# 草稿简介\n\n## 草稿发布\n"
	manualTab.source.replace(draft)
	m.load(entry)
	tab := m.active
	tab.markdownMode = "编辑"
	s := openTestSession(t, m)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	reset := func() {
		t.Helper()
		tab.source.replace("# 导航\n\n")
		tab.source.text.MoveTo(tab.source.text.RuneCount(), false)
		must(s.Frame())
	}
	must(s.ClickLabel("代码编辑区"))
	reset()
	must(s.Type("[[冷文档#"))
	waitForWikiHeadingLabels(t, s, tab, "已保存标题")
	if m.tabAtPath(cold) != nil {
		t.Fatal("listing headings opened a previously unopened file")
	}
	reset()
	must(s.Type("[[重名#"))
	waitForWikiHeadingLabels(t, s, tab)
	if tab.source.completion.wiki.problem != errWikiHeadingAmbiguous {
		t.Fatal("ambiguous link should ask for a path")
	}
	reset()
	must(s.Type("[[notes/手册"))
	must(s.Type("#"))
	waitForWikiHeadingLabels(t, s, tab, "草稿简介", "草稿发布")
	must(s.Driver().Key(gfx.KeyBackspace, 0))
	must(s.WaitFor(func(app.Snapshot) bool {
		current := tab.source.completion
		return current != nil && current.wiki != nil && !current.wiki.heading &&
			slices.Equal(current.wiki.labels, []string{"notes/手册.md"})
	}, 4*time.Second))
	must(s.Type("#"))
	must(s.Type("发布"))
	waitForWikiHeadingLabels(t, s, tab, "草稿发布")
	must(s.Driver().Key(gfx.KeyDown, 0))
	must(s.Driver().Key(gfx.KeyEnter, 0))
	if got := tab.source.text.CommittedString(); got != "# 导航\n\n[[notes/手册#草稿发布]]" {
		t.Fatalf("completion changed the target file or inserted the wrong heading: %q", got)
	}
	tab.markdownMode = "预览"
	must(s.Frame())
	must(clickMarkdownLinkWithControl(s, "notes/手册#草稿发布"))
	must(s.WaitFor(func(app.Snapshot) bool { return m.active == manualTab }, 4*time.Second))
	editor := manualTab.source.text
	if got, want := editor.ByteOffset(editor.Caret()), strings.Index(draft, "## 草稿发布"); got != want {
		t.Fatalf("completed link jumped to byte %d, want %d", got, want)
	}
}

func waitForWikiHeadingLabels(t *testing.T, s *headless.Session, tab *editorTab, labels ...string) {
	t.Helper()
	err := s.WaitFor(func(app.Snapshot) bool {
		current := tab.source.completion
		return current != nil && current.wiki != nil && current.wiki.heading &&
			current.wiki.request == nil && slices.Equal(current.wiki.labels, labels)
	}, 4*time.Second)
	if err != nil {
		popup := tab.source.completion
		var current []string
		if popup != nil && popup.wiki != nil {
			current = popup.wiki.labels
		}
		t.Fatalf("heading candidates %v, want %v, source %q: %v", current, labels, tab.source.text.CommittedString(), err)
	}
}
