package editor

import (
	"fmt"
	"github.com/vivaui/viva/keymap"
	"net/url"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	uimarkdown "github.com/vivaui/viva/ui/markdown"
)

type heading struct {
	title, slug   string
	level, offset int
	children      bool
}

type markdownPreviewInput struct {
	id        gfx.ID
	preview   *uimarkdown.State
	source    string
	link      func(gfx.PointerEvent) gfx.EventResult
	blocked   bool
	selection components.TextSelection
	press     gfx.Point
	dragged   bool
	menu      bool
	menuAt    gfx.Point
}

func (t *editorTab) updateOutline() {
	source := t.source.text.String()
	t.markdown.Source = source
	if t.outlineSource == source {
		return
	}
	t.outlineSource = source
	t.headings = nil
	t.outlineCollapsed = map[int]bool{}
	parsed := markdown.Document{WikiHeadingLinks: true}
	parsed.Parse(source)
	slugs := make(map[string]bool)
	nextSuffix := make(map[string]int)
	for i := range parsed.Blocks {
		block := &parsed.Blocks[i]
		if block.Kind != markdown.Heading {
			continue
		}
		var title strings.Builder
		for _, span := range parsed.Spans(block) {
			title.WriteString(span.Text)
		}
		base := markdownHeadingSlug(title.String())
		slug := base
		for slugs[slug] {
			nextSuffix[base]++
			slug = fmt.Sprintf("%s-%d", base, nextSuffix[base])
		}
		slugs[slug] = true
		t.headings = append(t.headings, heading{title: title.String(), slug: slug, level: block.Level, offset: block.Start})
	}
	for i := 0; i+1 < len(t.headings); i++ {
		t.headings[i].children = t.headings[i+1].level > t.headings[i].level
	}
}

func (t *editorTab) jumpHeading(h heading) {
	t.source.text.MoveTo(t.source.text.RuneIndex(h.offset), false)
	t.source.focus = t.markdownMode != "预览"
	t.previewJump = h.offset
}

func (input *markdownPreviewInput) pointer(event gfx.PointerEvent) gfx.EventResult {
	if input.blocked {
		return gfx.EventResult{}
	}
	point := gfx.Point{X: event.X, Y: event.Y}
	if event.Button == gfx.PointerButtonSecondary {
		if event.Kind == gfx.PointerDown && !input.selection.Empty() {
			input.menu, input.menuAt = true, point
			return gfx.EventResult{Handled: true, Focus: input.id, Repaint: true}
		}
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary {
		input.press, input.dragged = point, false
	} else if input.selection.Dragging() && (event.Kind == gfx.PointerMove || event.Kind == gfx.PointerUp) {
		dx, dy := point.X-input.press.X, point.Y-input.press.Y
		input.dragged = input.dragged || dx*dx+dy*dy >= 16
	}
	selection := input.selection.Pointer(event, func(point gfx.Point) (components.TextPoint, bool) {
		offset, ok := input.preview.OffsetAt(point)
		return components.TextPoint{Offset: offset}, ok
	})
	if event.Kind == gfx.PointerUp && event.ClickCount == 2 && selection.Handled && !input.dragged {
		if offset, ok := input.preview.OffsetAt(point); ok {
			rendered := input.preview.View.SelectedText(uimarkdown.Selection{Focus: input.preview.TextLen()})
			selectPreviewWord(&input.selection, rendered, offset)
		}
	}
	input.preview.Selection = input.selection.In(0)
	if input.link != nil && event.Kind == gfx.PointerUp && selection.Handled && input.selection.Empty() && !input.dragged {
		if result := input.link(event); result.Handled {
			return result
		}
	}
	result := gfx.EventResult{Handled: selection.Handled, Repaint: selection.Changed}
	if selection.Handled && event.Kind == gfx.PointerDown {
		result.Focus = input.id
	}
	return result
}

func selectPreviewWord(selection *components.TextSelection, value string, offset int) {
	offset = max(0, min(offset, len(value)))
	lineStart := strings.LastIndexByte(value[:offset], '\n') + 1
	line, _, _ := strings.Cut(value[lineStart:], "\n")
	word := text.WordRange(line, utf8.RuneCountInString(value[lineStart:offset]))
	first, last := len(line), len(line)
	index := 0
	for i := range line {
		if index == word.Start {
			first = i
		}
		if index == word.End {
			last = i
			break
		}
		index++
	}
	selection.Select(components.TextPoint{Offset: lineStart + first}, components.TextPoint{Offset: lineStart + last})
}

func (m *editorApp) selectableMarkdown(c ui.C, label string, state *uimarkdown.State, input *markdownPreviewInput, blocked bool) ui.Box {
	if input.preview != state || input.source != state.Source {
		input.preview, input.source = state, state.Source
		input.selection.Clear()
		input.menu = false
		state.Selection = uimarkdown.Selection{}
	}
	if state.Pointer == nil {
		state.Pointer = input.pointer
	}
	input.blocked = blocked
	label = uiText(label)
	box := uimarkdown.View(c, label, state)
	input.id = box.N().ID
	box.HitWith(input.id, label, gfx.HitOptions{Role: gfx.RoleGroup, Cursor: gfx.PointerCursorText, Disabled: blocked})
	if blocked || input.selection.Empty() {
		return box
	}
	copySelection := func() {
		if value := state.SelectedText(); value != "" {
			if err := app.SetClipboardText(value); err != nil {
				m.fail(err)
			}
		}
	}
	if box.Shortcut(keymap.Primary, "c") {
		c.After(copySelection)
	}
	ui.ContextMenuAt(c, box, &input.menu, input.menuAt, func(menu *ui.MenuItems) {
		if menu.Item(m.menuText("复制")).Icon(copyIcon).Clicked() {
			c.After(copySelection)
		}
	})
	return box
}

func (m *editorApp) followMarkdownHeadingLink(t *editorTab, event gfx.PointerEvent) gfx.EventResult {
	if event.Kind != gfx.PointerUp || event.Button != gfx.PointerButtonPrimary {
		return gfx.EventResult{}
	}
	index, ok := t.markdown.LinkIndex(event.Target)
	if !ok {
		return gfx.EventResult{}
	}
	destination := t.markdown.Link(index)
	anchor, local := strings.CutPrefix(destination, "#")
	if local {
		if decoded, err := url.PathUnescape(anchor); err == nil {
			anchor = decoded
		}
		m.jumpMarkdownAnchor(t, anchor)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	link := markdownRelativeLink(destination)
	if link == nil {
		return gfx.EventResult{}
	}
	if t.doc.path == "" {
		m.status = uiText("请先保存当前 Markdown 文件")
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	path := filepath.Join(filepath.Dir(t.doc.path), filepath.FromSlash(link.Path))
	m.loadTextFile(path, "", func(target *editorTab) {
		if link.Fragment != "" && target.format() == "Markdown" && target.protection == nil {
			m.jumpMarkdownAnchor(target, link.Fragment)
		}
	})
	return gfx.EventResult{Handled: true, Repaint: true}
}

func markdownRelativeLink(destination string) *url.URL {
	link, err := url.Parse(destination)
	if err != nil || link.IsAbs() || link.Host != "" || link.Path == "" ||
		strings.HasPrefix(link.Path, "/") || strings.ContainsAny(link.Path, "\\:\x00") || documentFormat(link.Path) != "Markdown" {
		return nil
	}
	return link
}

func markdownHeadingSlug(title string) string {
	var slug strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		switch {
		case unicode.IsSpace(r):
			slug.WriteByte('-')
		case unicode.IsLetter(r), unicode.IsNumber(r), unicode.IsMark(r), r == '-', r == '_':
			slug.WriteRune(r)
		}
	}
	return slug.String()
}

func (m *editorApp) jumpMarkdownAnchor(tab *editorTab, anchor string) {
	tab.updateOutline()
	for _, section := range tab.headings {
		if strings.EqualFold(strings.TrimSpace(section.title), anchor) || section.slug == anchor {
			tab.jumpHeading(section)
			m.status = fmt.Sprintf(uiText("已跳转到 %s"), section.title)
			return
		}
	}
	m.status = fmt.Sprintf(uiText("未找到 Markdown 标题：%s"), anchor)
}

func (m *editorApp) markdownOutlineFloating(tab *editorTab) bool {
	return m.ai.open || m.activeAssetSplit() != nil || tab.showingDocumentTranslation()
}

func (m *editorApp) toggleMarkdownOutline() {
	if tab := m.active; tab != nil && m.markdownOutlineFloating(tab) {
		m.outlinePopup = !m.outlinePopup
		return
	}
	m.showOutline = !m.showOutline
	m.focusActiveSource()
}

func (m *editorApp) markdownOutlineControl(c ui.C, t *editorTab, blocked bool) {
	floating := m.markdownOutlineFloating(t)
	label, open := "展开大纲", m.showOutline
	if floating {
		label, open = "文档大纲", m.outlinePopup
	} else if open {
		label = "收起大纲"
	}
	toggle := ui.Button(c, uiText(label)).Icon(leftPanelIcon).Ghost().Height(28).FontSize(12).
		Disabled(blocked).Tooltip(m.shortcutHint(label, shortcutOutline))
	if open {
		toggle.Secondary()
	}
	if toggle.Clicked() {
		c.After(m.toggleMarkdownOutline)
	}
	if floating {
		ui.PopoverWith(c, toggle, ui.PopoverSpec{Width: 288, Align: ui.Start, Padding: 6, Instant: true}, &m.outlinePopup, func() {
			t.updateOutline()
			height := float32(60 + 34*max(2, len(t.headings)))
			ui.Column(c.Part("outline-popup")).FillWidth().Height(min(height, 380, c.Bounds().Height-140)).Clip().
				Children(func() { m.outlinePanel(c, t) })
		})
	}
}

func (m *editorApp) outlinePanel(c ui.C, t *editorTab) {
	t.updateOutline()
	ui.Row(c).FillWidth().Height(48).PadX(18).Items(ui.Center).Children(func() {
		ui.Text(c, uiText("文档大纲")).FontSize(14).Grow(1)
		if ui.Button(c, uiText("全部展开")).Icon(expandIcon).IconOnly().Ghost().Width(26).Height(28).Tooltip(uiText("展开全部标题")).Clicked() {
			clear(t.outlineCollapsed)
		}
		if ui.Button(c, uiText("全部折叠")).Icon(collapseIcon).IconOnly().Ghost().Width(26).Height(28).Tooltip(uiText("折叠全部标题")).Clicked() {
			for _, h := range t.headings {
				if h.children {
					t.outlineCollapsed[h.offset] = true
				}
			}
		}
	})
	ui.Slot(c).FillWidth().Height(1).Background(m.theme.Border)
	ui.Slot(c).Height(12)
	if len(t.headings) == 0 {
		ui.Text(c, uiText("添加 Markdown 标题后显示目录")).Muted().FontSize(12).Pad(12).FillWidth()
		return
	}
	ui.Scroll(c).FillWidth().Grow(1).Scrollbars().Children(func() {
		hiddenLevel := 0
		for index, h := range t.headings {
			if hiddenLevel > 0 && h.level > hiddenLevel {
				continue
			}
			hiddenLevel = 0
			ui.Row(c.KeyInt(index)).FillWidth().Height(34).PadLeft(8 + float32(h.level-1)*12).Items(ui.Center).Children(func() {
				if h.children {
					chevron, label := chevronDownIcon, "折叠章节 "+h.title
					if t.outlineCollapsed[h.offset] {
						chevron, label = chevronRightIcon, "展开章节 "+h.title
					}
					if ui.Button(c, label).Icon(chevron).IconOnly().Ghost().Width(22).Tooltip(label).Clicked() {
						t.outlineCollapsed[h.offset] = !t.outlineCollapsed[h.offset]
					}
				} else {
					ui.Slot(c).Width(22)
				}
				target := ui.Row(c).Grow(1).MinWidth(0).Height(30).Radius(6).PadX(4).Items(ui.Center).Clip()
				target.HitWith(ui.ID(c), h.title, gfx.HitOptions{Role: gfx.RoleButton}).Tooltip(h.title).Hover(ui.Look{}.Background(m.theme.Hover))
				target.Children(func() { ui.Text(c, h.title).FontSize(14).Grow(1).MinWidth(0).Ellipsis() })
				if target.Clicked() {
					c.After(func() {
						t.jumpHeading(h)
						m.outlinePopup = false
					})
				}
			})
			if t.outlineCollapsed[h.offset] {
				hiddenLevel = h.level
			}
		}
	})
}

func (m *editorApp) markdownPreview(c ui.C, t *editorTab, blocked bool) {
	t.markdown.Source = t.source.text.String()
	ui.Column(c).FillHeight().Grow(1).MinWidth(0).PadX(24).Children(func() {
		ui.Text(c, uiText("阅读预览")).Muted().FontSize(12).Height(36).PadY(9)
		m.selectableMarkdown(c.Part("preview"), "Markdown 预览", &t.markdown, &t.markdownInput, blocked).
			FillWidth().Grow(1).DrawOver(func(d *ui.DrawContext) {
			t.previewHeight = d.Rect.Height
			offset := t.markdown.Offset
			if t.previewJump >= 0 {
				if y, ok := t.markdown.View.YAtSource(t.markdown.Source, t.previewJump); ok {
					offset = y
				}
				t.previewJump = -1
			}
			offset = max(0, min(offset, max(0, t.markdown.Height()-t.previewHeight)))
			if offset != t.markdown.Offset {
				t.markdown.Offset = offset
				d.Canvas.RequestFrame()
			}
		})
	})
}
