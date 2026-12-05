package editor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestMarkdownBacklinksScanProjectLinks(t *testing.T) {
	workspace := t.TempDir()
	root := filepath.Join(workspace, "one")
	target := putBacklinkFixture(t, root, "docs/目标 (一).md", "# 目标\n\n[自身](目标%20%28一%29.md)\n")
	const destination = "../docs/%E7%9B%AE%E6%A0%87%20%28%E4%B8%80%29.md"
	const reference = "中文 [第一处](" + destination + "#heading) [第二处](" + destination + ")"
	const fence = "\x60\x60\x60"
	putBacklinkFixture(t, root, "guide/links.md", "\ufeff# 指南\r\n\r\n"+reference+
		"\r\n\r\n"+fence+"markdown\r\n[代码]("+destination+")\r\n"+fence+
		"\r\n\r\n\x60[行内代码]("+destination+")\x60\r\n\r\n![图片]("+destination+")\r\n")
	putBacklinkFixture(t, root, "reference.markdown", "[引用][guide]\n\n[guide]: <docs/目标 (一).md>\n")
	putBacklinkFixture(t, root, ".git/example.md", "[内部]("+destination+")\n")
	putBacklinkFixture(t, root, "guide/ignore.txt", "[普通文本]("+destination+")\n")
	putBacklinkFixture(t, filepath.Join(workspace, "two"), "sibling.md", "[另一个项目](../one/docs/目标%20%28一%29.md)\n")

	result, err := scanMarkdownBacklinks(context.Background(), root, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.partial || result.skipped != 0 || len(result.links) != 3 {
		t.Fatalf("unexpected backlinks: %+v", result)
	}
	first, second, third := result.links[0], result.links[1], result.links[2]
	if first.relative != "guide/links.md" || first.line != 3 || first.column != 4 || first.excerpt != reference ||
		second.relative != first.relative || second.line != 3 || second.column != 20+len(destination) ||
		third.relative != "reference.markdown" || third.line != 1 || third.column != 1 {
		t.Fatalf("incorrect backlink positions: %+v", result.links)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = scanMarkdownBacklinks(ctx, root, target, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled scan returned %v", err)
	}
}

func TestMarkdownBacklinksUsesDraftAndJumpsToSource(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	target := putBacklinkFixture(t, root, "target.md", "# 目标\n")
	source := putBacklinkFixture(t, root, "guide/links.md", "# 使用说明\n")
	m := newEditorApp()
	m.addProjects(root)
	m.load(source)
	referringTab := m.active
	referringTab.markdownMode = "预览"
	const draft = "# 草稿\n\n中文 [导航](../target.md#目标)\n"
	referringTab.source.replace(draft)
	m.load(target)
	s := openTestSession(t, m)
	if m.backlinks != nil {
		t.Fatal("backlinks should wait for a user action")
	}
	check(s.ClickLabel("button:更多"))
	check(s.ClickLabel("menuitem:反向链接"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.backlinks != nil && m.backlinks.request == nil && len(m.backlinks.result.links) == 1
	}, 4*time.Second))
	check(s.ClickLabel("guide/links.md:3:4"))
	if m.active != referringTab || referringTab.markdownMode != "分屏" || m.backlinks != nil {
		t.Fatal("the backlink did not open the referring source")
	}
	editor := referringTab.source.text
	if got, want := editor.ByteOffset(editor.Caret()), strings.Index(draft, "[导航]"); got != want {
		t.Fatalf("jumped to byte %d, want %d", got, want)
	}
	data, err := os.ReadFile(source)
	check(err)
	if string(data) != "# 使用说明\n" {
		t.Fatal("scanning or jumping wrote an unsaved draft")
	}

	m.load(target)
	check(s.Frame())
	check(s.ClickLabel("button:更多"))
	check(s.ClickLabel("menuitem:反向链接"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.backlinks != nil && m.backlinks.request == nil && len(m.backlinks.result.links) == 1
	}, 4*time.Second))
	referringTab.source.replace("# 引用已删除\n")
	check(s.ClickLabel("guide/links.md:3:4"))
	if m.status != "引用文件已变化，请重新扫描反向链接" {
		t.Fatalf("stale backlink should have been rejected, status=%q", m.status)
	}

	const unopenedText = "# 入口\n\n- [目标](target.md)\n"
	unopened := putBacklinkFixture(t, root, "unopened.md", unopenedText)
	m.load(target)
	check(s.Resize(900, 560))
	check(s.Frame())
	check(s.ClickLabel("button:更多"))
	check(s.ClickLabel("menuitem:反向链接"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.backlinks != nil && m.backlinks.request == nil && len(m.backlinks.result.links) == 1
	}, 4*time.Second))
	check(s.ClickLabel("unopened.md:3:3"))
	if m.active == nil || m.active.doc.path != unopened {
		t.Fatal("the backlink did not open the previously unopened file")
	}
	editor = m.active.source.text
	if got, want := editor.ByteOffset(editor.Caret()), strings.Index(unopenedText, "[目标]"); got != want {
		t.Fatalf("jumped to byte %d, want %d", got, want)
	}
}

func putBacklinkFixture(t *testing.T, root, relative, source string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
