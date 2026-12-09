package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
)

func TestMarkdownBlockHandleTarget(t *testing.T) {
	const original = "# 编辑手册\n\n第一段正文\n\n第二段正文\n\n第三段正文"
	m := newEditorApp()
	tab := m.addTab(document{saved: original}, "文档手册.md")
	tab.markdownMode = "分屏"
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	click := func(label string) {
		t.Helper()
		check(session.ClickLabel(label))
	}
	point := func(fragment string) gfx.Point {
		t.Helper()
		source := tab.source.text.CommittedString()
		at := strings.Index(source, fragment)
		if at < 0 {
			t.Fatalf("missing fixture text %q in %q", fragment, source)
		}
		caret, ok := tab.markdown.View.CaretAtSource(at)
		if !ok {
			t.Fatalf("no caret for %q", fragment)
		}
		return gfx.Point{X: caret.X + 4, Y: caret.Y + caret.Height/2}
	}
	openBlock := func(fragment string) {
		t.Helper()
		p := point(fragment)
		before := roundedMarkdownBounds(tab.markdownInput.bounds)
		check(session.Driver().Move(p.X, p.Y))
		check(session.Frame())
		if after := roundedMarkdownBounds(tab.markdownInput.bounds); before != after {
			t.Fatalf("preview moved with handle: %v -> %v", before, after)
		}
		if id, ok := session.Driver().HitTest(p.X, p.Y); !ok || id != tab.markdownInput.id {
			t.Fatalf("block handle covered the writing surface at %+v", p)
		}
		handle, err := session.Locate("button:块操作")
		check(err)
		if handle.Bounds != tab.markdownInput.blockControls.handle {
			t.Fatalf("block handle hit %v, expected %v", handle.Bounds, tab.markdownInput.blockControls.handle)
		}
		centerY := handle.Bounds.Y + handle.Bounds.Height/2
		if centerY < p.Y-1 || centerY > p.Y+1 {
			t.Fatalf("block handle center %v does not align with line center %v", centerY, p.Y)
		}
		check(session.Driver().Move(handle.Bounds.X+handle.Bounds.Width/2, centerY))
		check(session.Frame())
		click("button:块操作")
		if !tab.markdownInput.blockControls.open {
			t.Fatalf("block menu closed during click, handle %v, active tab %v", handle.Bounds, m.active == tab)
		}
	}
	expect := func(want string) {
		t.Helper()
		if got := tab.source.text.CommittedString(); got != want {
			t.Fatalf("Markdown = %q, want %q", got, want)
		}
	}
	openBlock("第二段正文")
	click("menuitem:转换为")
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(session.Screenshot(filepath.Join(preview, "markdown-block-menu.png")))
	}
	click("menuitem:标题 2")
	expect(strings.Replace(original, "第二段正文", "## 第二段正文", 1))

	openBlock("第二段正文")
	click("menuitem:转换为")
	click("menuitem:标题 4")
	heading := strings.Replace(original, "第二段正文", "#### 第二段正文", 1)
	expect(heading)

	openBlock("第二段正文")
	click("menuitem:在下方添加")
	click("menuitem:任务清单")
	withTask := strings.Replace(heading, "第二段正文", "第二段正文\n\n- [ ] 任务", 1)
	expect(withTask)
	check(session.Type("待确认"))
	withTask = strings.Replace(withTask, "任务", "待确认", 1)
	expect(withTask)

	openBlock("待确认")
	click("menuitem:删除块")
	expect(heading)
	check(session.Driver().Key(gfx.KeyEscape, 0))
	_, err := session.Driver().ShortcutChord(gfx.ModifierControl, 'z')
	check(err)
	expect(withTask)
}

func TestMarkdownBlockHandleReordersPlainDocument(t *testing.T) {
	const original = "第一段 **加粗**\n\n第二段\n\n第三段"
	m := newEditorApp()
	tab := m.addTab(document{saved: original}, "段落顺序.md")
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	hover, ok := tab.markdown.View.CaretAtSource(0)
	if !ok {
		t.Fatal("cannot locate first paragraph")
	}
	check(session.Driver().Move(hover.X+4, hover.Y+hover.Height/2))
	check(session.Frame())
	handle, err := session.Locate("button:块操作")
	check(err)

	last := tab.markdown.View.Anchors()[2]
	x := tab.markdownInput.bounds.X + 50
	y := tab.markdownInput.bounds.Y + last.Bottom - tab.markdown.Offset - 1
	drag := func(cancel bool) {
		t.Helper()
		check(session.Driver().Press(handle.Bounds.X+10, handle.Bounds.Y+10, gfx.PointerButtonPrimary))
		check(session.Driver().Move(x, y))
		if !tab.markdownInput.blockControls.drag.started || tab.source.text.CommittedString() != original {
			t.Fatal("drag should leave the source untouched until drop")
		}
		if cancel {
			check(session.Driver().Key(gfx.KeyEscape, 0))
		}
		check(session.Driver().Release(x, y, gfx.PointerButtonPrimary))
	}
	drag(true)
	if got := tab.source.text.CommittedString(); got != original {
		t.Fatalf("cancelling drag changed the document to %q", got)
	}

	check(session.Driver().Move(hover.X+4, hover.Y+hover.Height/2))
	check(session.Frame())
	drag(false)
	if got := tab.source.text.CommittedString(); got != "第二段\n\n第三段\n\n第一段 **加粗**" {
		t.Fatalf("reordered document = %q", got)
	}
	_, err = session.Driver().ShortcutChord(gfx.ModifierControl, 'z')
	check(err)
	if got := tab.source.text.CommittedString(); got != original {
		t.Fatalf("undo restored %q, want %q", got, original)
	}
}

func TestMarkdownCommonBlockActionsAtNarrowWidth(t *testing.T) {
	m := newEditorApp()
	m.showFiles, m.showOutline = false, false
	tab := m.addTab(document{saved: "排版测试"}, "常用块.md")
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(session.Resize(1440, 760))
	if _, err := session.Locate("button:更多格式"); err == nil {
		t.Fatal("wide formatting toolbar showed an empty more menu")
	}
	check(session.Resize(640, 560))
	markdownLiveClick(t, session, tab, 0)
	if err := session.ClickLabel("button:任务清单"); err != nil {
		t.Fatalf("toolbar width %.0f: %v", tab.markdownInput.toolbarBounds.Width, err)
	}
	if got := tab.source.text.CommittedString(); got != "- [ ] 排版测试" {
		t.Fatalf("task button produced %q", got)
	}
	check(session.ClickLabel("button:更多格式"))
	check(session.ClickLabel("menuitem:引用"))
	if got := tab.source.text.CommittedString(); got != "> 排版测试" {
		t.Fatalf("quote from more menu produced %q", got)
	}
	check(session.ClickLabel("button:更多格式"))
	check(session.ClickLabel("menuitem:引用"))
	if got := tab.source.text.CommittedString(); got != "排版测试" {
		t.Fatalf("clicking quote again in the compact menu produced %q", got)
	}
	check(session.ClickLabel("button:更多格式"))
	check(session.ClickLabel("menuitem:分隔线"))
	if got := tab.source.text.CommittedString(); got != "排版测试\n\n---" {
		t.Fatalf("divider from more menu produced %q", got)
	}
}

func TestMarkdownBlockStylesToggleAndKeepSelection(t *testing.T) {
	for _, test := range []struct {
		label, prefix string
	}{
		{"任务清单", "- [ ] "},
		{"无序列表", "- "},
		{"有序列表", "1. "},
		{"引用", "> "},
	} {
		t.Run(test.label, func(t *testing.T) {
			const source = "前文\n\n待办事项\n\n后文"
			m := newEditorApp()
			tab := m.addTab(document{saved: source}, "块样式切换.md")
			session := openTestSession(t, m)
			editor := tab.source.text
			markdownLiveClick(t, session, tab, strings.Index(source, "待办事项")+len("待办"))
			if err := session.Driver().Key(gfx.KeyLeft, gfx.ModifierShift); err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{strings.Replace(source, "待办事项", test.prefix+"待办事项", 1), source} {
				if err := session.ClickLabel("button:" + test.label); err != nil {
					t.Fatal(err)
				}
				selection := editor.Selection()
				selected := editor.CommittedString()[editor.ByteOffset(selection.Start):editor.ByteOffset(selection.End)]
				if got := editor.CommittedString(); got != want || selected != "办" || editor.Caret() != selection.Start {
					t.Fatalf("got source %q and selected %q, want %q with original backward selection", got, selected, want)
				}
			}
		})
	}
}

func TestMarkdownQuoteToggleAcrossSourceLines(t *testing.T) {
	const source = "一行\n另一行"
	m := newEditorApp()
	tab := m.addTab(document{saved: source}, "多行引用.md")
	s := openTestSession(t, m)
	markdownLiveClick(t, s, tab, 0)
	if _, err := s.Driver().ShortcutChord(gfx.ModifierControl, 'a'); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"> 一行\n> 另一行", source} {
		if err := s.ClickLabel("button:引用"); err != nil {
			t.Fatal(err)
		}
		editor := tab.source.text
		selected := editor.Selection()
		if got := editor.CommittedString(); got != want || selected.Start == selected.End || editor.ByteOffset(selected.End) != len(want) {
			t.Fatalf("quote toggle = %q, selection %+v, want %q with whole text selected", got, selected, want)
		}
	}
}

func TestMarkdownCancelsCheckedTaskBetweenListItems(t *testing.T) {
	const source = "- [ ] 上一项\n- [x] 已处理\n- [ ] 下一项"
	m := newEditorApp()
	tab := m.addTab(document{saved: source}, "已勾选任务.md")
	session := openTestSession(t, m)
	markdownLiveClick(t, session, tab, strings.Index(source, "已处理")+len("已"))
	if err := session.ClickLabel("button:任务清单"); err != nil {
		t.Fatal(err)
	}
	if got := tab.source.text.CommittedString(); got != "- [ ] 上一项\n\n已处理\n\n- [ ] 下一项" {
		t.Fatalf("cancelling the checked task changed neighboring items: %q", got)
	}
	if err := session.Keys("Ctrl+Z"); err != nil {
		t.Fatal(err)
	}
	if got := tab.source.text.CommittedString(); got != source {
		t.Fatalf("undo did not restore the checked marker: %q", got)
	}
}

func TestMarkdownClearInlineFormattingKeepsTextAndUnselectedStyle(t *testing.T) {
	const red = "<span style=\"color:#D65059\">"
	const blue = "<span style=\"color:#315588\">"
	const close = "</span>"
	for _, test := range []struct {
		name, source, start, end, want string
	}{
		{"partial color", "说明 " + red + "后续将用于接口签名验证" + close, "将用于", "接口", "说明 " + red + "后续" + close + "将用于" + red + "接口签名验证" + close},
		{"nested partial", "**" + red + "前中后" + close + "**", "中", "后", "**" + red + "前" + close + "**中**" + red + "后" + close + "**"},
		{"across formats", "说明 " + red + "前后" + close + "与 **示例**", "后", "例**", "说明 " + red + "前" + close + "后与 示例"},
		{"legacy colored tag", "说明 </span>接" + red + "口签名" + close, "</span>", "签名", "说明 接口" + red + "签名" + close},
		{"nested color", red + "前" + blue + "中" + close + "后" + close, "中", "后</span>", red + "前" + close + "中后"},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := newEditorApp()
			tab := m.addTab(document{saved: test.source, eol: "LF"}, "清除格式.md")
			session := openTestSession(t, m)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			start := strings.Index(test.source, test.start)
			end := strings.Index(test.source, test.end)
			if strings.HasSuffix(test.end, "</span>") || strings.HasSuffix(test.end, "**") {
				end += len(strings.TrimSuffix(strings.TrimSuffix(test.end, "</span>"), "**"))
			}
			markdownLiveClick(t, session, tab, start)
			editor := tab.source.text
			editor.SetSelection(text.Range{Start: editor.RuneIndex(end), End: editor.RuneIndex(start)})
			check(session.Frame())
			check(session.ClickLabel("button:清除格式"))
			if got := editor.CommittedString(); got != test.want {
				t.Fatalf("clearing format got %q, want %q", got, test.want)
			}
			selection := editor.Selection()
			if selection.Start == selection.End || editor.Caret() != selection.Start {
				t.Fatalf("clearing format lost the original backward selection: %v", selection)
			}
			check(session.Keys(testPrimaryKeys("Ctrl+Z")))
			if got := editor.CommittedString(); got != test.source {
				t.Fatalf("undo restored %q, want %q", got, test.source)
			}
		})
	}
}

func TestMarkdownDefaultColorClearsOnlyTheSelectedColor(t *testing.T) {
	const red = "<span style=\"color:#D65059\">"
	const source = "**" + red + "甲乙丙</span>**"
	const want = "**" + red + "甲</span>乙" + red + "丙</span>**"
	m := newEditorApp()
	m.showFiles, m.showOutline = false, false
	tab := m.addTab(document{saved: source, eol: "LF"}, "颜色.md")
	s := openTestSession(t, m)
	editor := tab.source.text
	start := strings.Index(source, "乙")
	markdownLiveClick(t, s, tab, start)
	editor.SetSelection(text.Range{Start: editor.RuneIndex(start), End: editor.RuneIndex(start + len("乙"))})
	for _, label := range []string{"button:文字颜色", "button:默认颜色"} {
		if err := s.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	if got := editor.CommittedString(); got != want {
		t.Fatalf("default color got %q, want %q", got, want)
	}
}

func TestMarkdownToolbarInlineFormattingAndHistory(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "编辑示例\n\n- 第一项\n- 第二项"}, "排版.md")
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	click := func(label string) {
		t.Helper()
		check(session.ClickLabel(label))
	}
	markdownLiveClick(t, session, tab, 0)
	for range 4 {
		check(session.Driver().Key(gfx.KeyRight, gfx.ModifierShift))
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(session.Screenshot(filepath.Join(preview, "markdown-toolbar.png")))
	}
	click("button:下划线")
	if got := tab.source.text.CommittedString(); !strings.HasPrefix(got, "<u>编辑示例</u>\n") {
		t.Fatalf("underline source = %q", got)
	}
	doc := tab.markdown.ParsedDocument()
	if spans := doc.Spans(&doc.Blocks[0]); len(spans) != 1 || spans[0].Text != "编辑示例" || spans[0].Style&markdown.Underline == 0 {
		t.Fatalf("underline preview spans = %+v", spans)
	}
	click("button:清除格式")
	if got := tab.source.text.CommittedString(); !strings.HasPrefix(got, "编辑示例\n") {
		t.Fatalf("clear formatting source = %q", got)
	}
	click("button:撤销")
	if got := tab.source.text.CommittedString(); !strings.HasPrefix(got, "<u>编辑示例</u>\n") {
		t.Fatalf("toolbar undo source = %q", got)
	}
	click("button:重做")
	if got := tab.source.text.CommittedString(); !strings.HasPrefix(got, "编辑示例\n") {
		t.Fatalf("toolbar redo source = %q", got)
	}
	markdownLiveClick(t, session, tab, strings.Index(tab.source.text.CommittedString(), "第二项")+len("第"))
	click("button:增加缩进")
	if got := tab.source.text.CommittedString(); !strings.Contains(got, "\n  - 第二项") {
		t.Fatalf("indent source = %q", got)
	}
	click("button:减少缩进")
	if got := tab.source.text.CommittedString(); !strings.HasSuffix(got, "\n- 第二项") {
		t.Fatalf("outdent source = %q", got)
	}
}

func TestMarkdownDisclosureAndColumnsFromInsertMenu(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "正文说明"}, "块模板.md")
	s := openTestSession(t, m)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	click := func(label string) {
		t.Helper()
		if err := s.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	click("button:插入内容")
	if err := s.Type("折叠"); err != nil {
		t.Fatal(err)
	}
	if err := s.Driver().Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := tab.source.text.CommittedString(); !strings.Contains(got, "<details>\n<summary>折叠内容</summary>\n\n正文\n\n</details>") {
		t.Fatalf("inserted disclosure = %q", got)
	}
	if err := s.Type("可折叠正文"); err != nil {
		t.Fatal(err)
	}
	if got := tab.source.text.CommittedString(); !strings.Contains(got, "\n\n可折叠正文\n\n</details>") {
		t.Fatalf("editing disclosure changed its markup: %q", got)
	}
	markdownLiveClick(t, s, tab, len("正文说明"))
	if err := s.Type("修改后"); err != nil {
		t.Fatal(err)
	}
	before := tab.source.text.CommittedString()
	if details := tab.markdown.View.Details(); len(details) != 1 || details[0].Start != strings.Index(before, "<details>") {
		t.Fatalf("editing the preceding paragraph did not move the disclosure: %+v", details)
	}
	height := tab.markdown.Height()
	click("button:收起折叠块")
	if tab.markdown.Height() >= height || s.HasText("可折叠正文") || tab.source.text.CommittedString() != before {
		t.Fatal("collapsing a disclosure did not hide only its body")
	}
	click("button:展开折叠块")
	if !s.HasText("可折叠正文") {
		t.Fatal("expanding a disclosure did not show its body")
	}
	click("button:插入内容")
	if err := s.Type("分栏"); err != nil {
		t.Fatal(err)
	}
	if err := s.Driver().Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := tab.source.text.CommittedString(); !strings.Contains(got, "\n\n"+markdownColumnsPrefix+markdownColumnsSuffix+"\n\n<details>") {
		t.Fatalf("column insertion = %q", got)
	}
	tab.setMarkdownEditingClosed(true)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	click("button:收起折叠块")
	if s.HasText("可折叠正文") {
		t.Fatal("disclosure could not be collapsed in reading mode")
	}
}

func TestMarkdownToolbarTextColorAndParagraphAlignment(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "段落文字\n\n另一段"}, "颜色与对齐.md")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Frame())
	markdownLiveClick(t, s, tab, 0)
	for range 4 {
		check(s.Driver().Key(gfx.KeyRight, gfx.ModifierShift))
	}
	check(s.ClickLabel("button:文字颜色"))
	check(s.ClickLabel("radio:红色"))
	const red = "<span style=\"color:#D65059\">段落文字</span>"
	if got := tab.source.text.CommittedString(); !strings.HasPrefix(got, red) {
		t.Fatalf("red source = %q", got)
	}
	check(s.ClickLabel("button:文字颜色"))
	check(s.ClickLabel("radio:蓝色"))
	const blue = "<span style=\"color:#327DCC\">段落文字</span>"
	if got := tab.source.text.CommittedString(); !strings.HasPrefix(got, blue) || strings.Contains(got, "D65059") {
		t.Fatalf("color replacement = %q", got)
	}
	doc := tab.markdown.ParsedDocument()
	if _, _, b, ok := doc.Spans(&doc.Blocks[0])[0].Style.TextColor(); !ok || b != 0xCC {
		t.Fatal("color was not rendered by the preview")
	}
	before, _ := tab.markdown.View.CaretAtSource(len(blue) - len(markdown.TextColorClose))
	check(s.ClickLabel("button:段落对齐"))
	check(s.ClickLabel("button:右对齐"))
	source := tab.source.text.CommittedString()
	if !strings.Contains(source, blue+" "+markdown.AlignmentMarker(markdown.AlignRight)+"\n") {
		t.Fatalf("right alignment source = %q", source)
	}
	after, _ := tab.markdown.View.CaretAtSource(len(blue) - len(markdown.TextColorClose))
	if after.X <= before.X+100 {
		t.Fatalf("right alignment did not move the painted text: %v -> %v", before, after)
	}
	check(s.ClickLabel("button:段落对齐"))
	check(s.ClickLabel("button:左对齐"))
	if got := tab.source.text.CommittedString(); got != blue+"\n\n另一段" {
		t.Fatalf("reset alignment source = %q", got)
	}
}

func TestMarkdownCustomColorAndRecentPaletteInNarrowWindow(t *testing.T) {
	m := newEditorApp()
	m.showFiles, m.showOutline = false, false
	tab := m.addTab(document{saved: "同色两段\n\n另一段"}, "自定义文字颜色.md")
	s := openTestSession(t, m)
	editor := tab.source.text
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(580, 560))
	markdownLiveClick(t, s, tab, 0)
	editor.SetSelection(text.Range{End: 4})
	check(s.Frame())
	openPalette := func() {
		t.Helper()
		check(s.ClickLabel("button:更多格式"))
		check(s.ClickLabel("menuitem:文字颜色"))
	}
	openPalette()
	check(s.ClickLabel("button:更多颜色"))
	check(s.Type("#6a55bb"))
	check(s.Driver().Key(gfx.KeyEnter, 0))
	const colored = "<span style=\"color:#6A55BB\">同色两段</span>\n\n另一段"
	if got := editor.CommittedString(); got != colored || m.markdownRecentColors[0] != "6A55BB" {
		t.Fatalf("custom color source = %q, recent = %v", got, m.markdownRecentColors)
	}
	from := editor.RuneIndex(strings.Index(colored, "另一段"))
	editor.SetSelection(text.Range{Start: from, End: editor.RuneCount()})
	check(s.Frame())
	openPalette()
	check(s.ClickLabel("radio:最近使用的颜色 #6A55BB"))
	if got := editor.CommittedString(); got != strings.Replace(colored, "另一段", "<span style=\"color:#6A55BB\">另一段</span>", 1) {
		t.Fatalf("recent color was not applied: %q", got)
	}
	if m.markdownRecentColors[1] == "6A55BB" {
		t.Fatal("reapplying a color duplicated its recent entry")
	}
}

func TestMarkdownFormatBrushAppliesOneUndoableEdit(t *testing.T) {
	const source = "**样式**\n\n目标文字"
	m := newEditorApp()
	tab := m.addTab(document{saved: source}, "格式刷.md")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	markdownLiveClick(t, s, tab, len("**样"))
	check(s.ClickLabel("button:格式刷"))
	if tab.markdownInput.formatBrush&markdown.Bold == 0 {
		t.Fatal("format brush did not pick up bold")
	}
	at := strings.Index(source, "目标文字")
	start, _ := tab.markdown.View.CaretAtSource(at)
	end, _ := tab.markdown.View.CaretAtSource(len(source))
	y := start.Y + start.Height/2
	check(s.Driver().Press(start.X+.1, y, gfx.PointerButtonPrimary))
	check(s.Driver().Move(end.X+.1, y))
	check(s.Driver().Release(end.X+.1, y, gfx.PointerButtonPrimary))
	if got := tab.source.text.CommittedString(); got != "**样式**\n\n**目标文字**" || tab.markdownInput.formatBrush != 0 {
		t.Fatalf("format brush = %q", got)
	}
	_, err := s.Driver().ShortcutChord(gfx.ModifierControl, 'z')
	check(err)
	if got := tab.source.text.CommittedString(); got != source {
		t.Fatalf("undo format brush = %q", got)
	}
}
