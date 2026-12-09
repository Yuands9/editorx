package editor

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestMarkdownWikiFileBacklinks(t *testing.T) {
	workspace := t.TempDir()
	root := filepath.Join(workspace, "one")
	target := putBacklinkFixture(t, root, "docs/目标.markdown", "# 目标\n\n[[目标]]\n")
	duplicate := putBacklinkFixture(t, root, "other/目标.md", "# 同名\n")
	putBacklinkFixture(t, root, "docs/local.md", "中文 [[目标]] [[目标.markdown]]\n")
	putBacklinkFixture(t, root, "other/local.md", "[[目标]] [[../docs/目标#标题|指定路径]]\n")
	putBacklinkFixture(t, root, "guide.md", "[[目标]] [[docs/目标]]\n\n- **[[docs/目标|别名]]**\n\n"+
		"\x60[[docs/目标]]\x60 \\[[docs/目标]] ![[docs/目标]] [[#目标]] [[../two/目标]]\n\n"+
		"\x60\x60\x60md\n[[docs/目标]]\n\x60\x60\x60\n\n[文字 [[docs/目标]]](https://example.com)\n\n"+
		"[[docs/目标]](https://example.com)\n")
	putBacklinkFixture(t, filepath.Join(workspace, "two"), "目标.md", "# 别的项目\n")

	result, err := scanMarkdownBacklinks(context.Background(), root, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.links) != 5 {
		t.Fatalf("expected five wiki file backlinks, got %+v", result.links)
	}
	for index, want := range []struct {
		path         string
		line, column int
	}{
		{"docs/local.md", 1, 4},
		{"docs/local.md", 1, 11},
		{"guide.md", 1, 8},
		{"guide.md", 3, 5},
		{"other/local.md", 1, 8},
	} {
		if link := result.links[index]; link.relative != want.path || link.line != want.line || link.column != want.column {
			t.Fatalf("link %d = %+v, want %+v", index, link, want)
		}
	}
	result, err = scanMarkdownBacklinks(context.Background(), root, duplicate, nil, nil)
	if err != nil || len(result.links) != 1 || result.links[0].relative != "other/local.md" || result.links[0].column != 1 {
		t.Fatalf("the same-directory wiki link must resolve to its own copy: %+v, %v", result, err)
	}
}

func TestMarkdownPreviewOpensWikiFileAndBacklink(t *testing.T) {
	root := t.TempDir()
	entry := putBacklinkFixture(t, root, "guide.md", "# 导航\n")
	const draft = "# 导航\n\n[[使用说明]]\n\n[[使用说明#定位章节|章节入口]]\n\n[[重名]] [[缺失]]\n"
	const targetText = "# 使用说明\n\n正文\n\n## 定位章节\n"
	target := putBacklinkFixture(t, root, "手册/使用说明.markdown", targetText)
	putBacklinkFixture(t, root, "one/重名.md", "")
	putBacklinkFixture(t, root, "two/重名.md", "")
	m := newEditorApp()
	m.showOutline = false
	m.addProjects(root)
	m.load(entry)
	tab := m.active
	tab.source.replace(draft)
	tab.markdownMode = "预览"
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wait := func(condition func() bool) {
		t.Helper()
		check(s.WaitFor(func(app.Snapshot) bool { return condition() }, 4*time.Second))
	}

	check(clickMarkdownLinkWithControl(s, "重名"))
	wait(func() bool { return m.wikiOpen == nil && strings.Contains(m.status, "有多个") })
	check(clickMarkdownLinkWithControl(s, "缺失"))
	wait(func() bool { return m.wikiOpen == nil && strings.Contains(m.status, "缺失") })
	if m.active != tab {
		t.Fatal("the ambiguous or missing file link changed the active tab")
	}

	check(clickMarkdownLinkWithControl(s, "使用说明"))
	wait(func() bool { return m.active != nil && m.active.doc.path == target })
	m.load(entry)
	check(s.Frame())
	check(clickMarkdownLinkWithControl(s, "章节入口"))
	wait(func() bool { return m.active != nil && m.active.doc.path == target })
	editor := m.active.source.text
	if got := editor.ByteOffset(editor.Caret()); got != strings.Index(targetText, "## 定位章节") {
		t.Fatalf("wiki heading link moved to byte %d", got)
	}

	check(s.ClickLabel("button:更多"))
	check(s.ClickLabel("menuitem:反向链接"))
	wait(func() bool {
		return m.backlinks != nil && m.backlinks.request == nil && len(m.backlinks.result.links) == 2
	})
	check(s.ClickLabel("guide.md:5:1"))
	if m.active != tab || tab.markdownMode != "分屏" {
		t.Fatal("the backlink did not reveal the referring draft in source view")
	}
	editor = tab.source.text
	if got := editor.ByteOffset(editor.Caret()); got != strings.Index(draft, "[[使用说明#") {
		t.Fatalf("wiki backlink moved to byte %d", got)
	}
}
