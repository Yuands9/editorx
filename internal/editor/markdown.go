package editor

import (
	"fmt"
	"github.com/vivaui/viva/keymap"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Yuands9/editorx/internal/markdownoutput/markdownsyntax"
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

const (
	markdownPreviewThrottleBytes = 96 << 10
	markdownPreviewFrameInterval = 80 * time.Millisecond
)

type markdownPreviewInput struct {
	selectionToolbar gfx.Rect
	selectionActions [4]gfx.ID
	toolbarActions   []gfx.ID
	scrollGeometry   components.ScrollAreaGeometry
	scrollPart       gfx.ID
	scrollGrab       float32
	scrollDragging   bool

	id            gfx.ID
	bounds        gfx.Rect
	preview       *uimarkdown.State
	source        string
	link          func(gfx.PointerEvent) gfx.EventResult
	blocked       bool
	selection     components.TextSelection
	press         gfx.Point
	dragged       bool
	menu          bool
	menuAt        gfx.Point
	menuCell      components.MarkdownTableCell
	hasMenuCell   bool
	menuImage     markdown.InlineObject
	editCell      func(components.MarkdownTableCell)
	copyCode      func(string)
	copyRich      func(string, string)
	actionPressed gfx.ID
	toggleTask    func(components.MarkdownTask)

	live             markdownLiveInput
	editTextBlock    func(int) bool
	editingClosed    bool
	toolbarBounds    gfx.Rect
	toolbarMenus     [markdownToolbarMenuCount]bool
	insertPicker     markdownInsertPicker
	tablePicker      markdownTablePicker
	tableStyleOpen   bool
	tableMenuOpen    bool
	tableToolbar     gfx.Rect
	tableToolbarAt   int
	tableBorders     []markdownTableBorder
	tableDrag        markdownTableDrag
	customColorOpen  bool
	customColorHex   ui.Field
	lineSpacing      float32
	paintedOffset    float32
	blockControls    markdownBlockControls
	collapsedDetails map[int]bool
	formatBrush      markdown.Style
	columnDrag       markdownColumnDrag
	menuBlock        int
	menuSource       int
	focus            bool
}

func (t *editorTab) updateOutline() {
	source := t.source.text.CommittedString()
	t.markdown.Source = source
	t.markdownPreviewAt = 0
	t.updatePresentedOutline()
}

func (t *editorTab) updateMarkdownPresentation(canvas *gfx.Canvas) {
	live := &t.markdownInput.live
	if canvas != nil && canvas.HasClock() {
		live.frameTime = canvas.Now()
		if live.batch && live.available() && t.markdownMode == "预览" && live.continueAt == t.source.text.Caret() {
			_, edit := t.source.text.PendingInsertion()
			if delay := live.nextPaint - live.frameTime; delay > 0 && edit.Text != "" {
				canvas.RequestFrameIn(delay)
				return
			}
		}
	}
	live.flushTyping()
	value := t.source.text.String()
	if t.markdown.Source == value {
		t.markdownPreviewAt = 0
		return
	}
	t.previewBlocked = -1
	if canvas != nil && canvas.HasClock() && t.markdownMode == "分屏" && !t.markdownInput.live.ownsComposition() &&
		len(value) >= markdownPreviewThrottleBytes && t.markdown.Source != "" {
		now := canvas.Now()
		if t.markdownPreviewAt == 0 {
			interval := markdownPreviewFrameInterval
			if t.previewUpdateCost > 0 {
				interval = max(48*time.Millisecond, min(96*time.Millisecond, 5*t.previewUpdateCost))
			}
			t.markdownPreviewAt = now + interval
		}
		if delay := t.markdownPreviewAt - now; delay > 0 {
			canvas.RequestFrameIn(delay)
			return
		}
	}
	t.markdownPreviewAt = 0
	if t.markdownMode == "分屏" && len(value) >= markdownPreviewThrottleBytes && !t.source.text.CompositionActive() {
		started := time.Now()
		before := t.markdown.Source
		// Compare unchanged UTF-8 regions in chunks, then refine the two
		// boundaries. No rune conversion or duplicate snapshot is needed.
		const chunk = 4096
		start := 0
		for start+chunk <= min(len(before), len(value)) && before[start:start+chunk] == value[start:start+chunk] {
			start += chunk
		}
		for start < min(len(before), len(value)) && before[start] == value[start] {
			start++
		}
		for start > 0 && start < len(before) && !utf8.RuneStart(before[start]) {
			start--
		}
		end, nextEnd := len(before), len(value)
		for min(end, nextEnd)-start >= chunk && before[end-chunk:end] == value[nextEnd-chunk:nextEnd] {
			end -= chunk
			nextEnd -= chunk
		}
		for end > start && nextEnd > start && before[end-1] == value[nextEnd-1] {
			end--
			nextEnd--
		}
		for end < len(before) && !utf8.RuneStart(before[end]) {
			end++
			nextEnd++
		}
		t.markdown.ReplacePlain(before, value, start, end, nextEnd-start)
		if t.markdown.Source == value {
			t.previewUpdateCost = time.Since(started)
		} else {
			t.previewUpdateCost = 0
		}
	}
	t.markdown.Source = value
}

func (t *editorTab) updatePresentedOutline() {
	source := t.markdown.Source
	if t.outlineSource == source {
		return
	}
	oldOffsets := t.outlineCollapsed
	folded := make(map[string]bool)
	for _, item := range t.headings {
		if oldOffsets[item.offset] {
			folded[item.slug] = true
		}
	}
	restoring := t.outlineSource == "" && len(t.headings) == 0
	t.outlineSource = source
	t.headings = markdownHeadings(t.markdown.ParsedDocument())
	t.outlineCollapsed = map[int]bool{}
	for _, section := range t.headings {
		if folded[section.slug] || restoring && oldOffsets[section.offset] {
			t.outlineCollapsed[section.offset] = true
		}
	}
}

func parseMarkdownHeadings(source string) []heading {
	parsed := markdown.Document{WikiHeadingLinks: true, WikiFileLink: markdownWikiDestination}
	parsed.Parse(source)
	return markdownHeadings(&parsed)
}

func markdownHeadings(parsed *markdown.Document) []heading {
	var anchors markdownsyntax.HeadingAnchors
	var headings []heading
	var collect func(*markdown.Document)
	collect = func(doc *markdown.Document) {
		for i := range doc.Blocks {
			block := &doc.Blocks[i]
			switch block.Kind {
			case markdown.Columns:
				for side := range block.ColumnGroup.Contents {
					collect(&block.ColumnGroup.Contents[side].Document)
				}
			case markdown.Heading:
				var title strings.Builder
				for _, span := range doc.Spans(block) {
					title.WriteString(span.Text)
				}
				name := title.String()
				headings = append(headings, heading{title: name, slug: anchors.Add(name), level: block.Level, offset: block.Start})
			}
		}
	}
	collect(parsed)
	for i := 0; i+1 < len(headings); i++ {
		headings[i].children = headings[i+1].level > headings[i].level
	}
	return headings
}

func (t *editorTab) jumpHeading(h heading) {
	t.source.text.MoveTo(t.source.text.RuneIndex(h.offset), false)
	t.source.focus = t.markdownMode != "预览"
	t.previewJump, t.previewDelta, t.previewRestoreY, t.previewBlocked = h.offset, 0, 0, -1
	t.search.markdown.reveal = false
	t.search.markdown.blocked = false
}

type markdownReadingPosition struct {
	Source int
	Delta  float32
}

func (t *editorTab) readingPosition() *markdownReadingPosition {
	if t.markdownMode == "" || t.markdownMode == "编辑" && t.markdown.Height() == 0 && t.markdown.Offset == 0 {
		return nil
	}
	if t.previewJump >= 0 {
		return &markdownReadingPosition{Source: t.previewJump, Delta: t.previewDelta}
	}
	if t.markdown.Offset <= 0 || t.markdown.Height() == 0 {
		return nil
	}
	at, ok := t.markdown.View.SourceAtY(t.markdown.Source, t.markdown.Offset)
	if !ok {
		return nil
	}
	y, ok := t.markdown.View.YAtSource(t.markdown.Source, at)
	if !ok {
		return nil
	}
	return &markdownReadingPosition{Source: at, Delta: t.markdown.Offset - y}
}

func (input *markdownPreviewInput) actionAt(target gfx.ID) func() {
	if index, ok := input.preview.TaskPartIndex(target); ok && input.toggleTask != nil {
		return func() { input.toggleTask(input.preview.View.Tasks()[index]) }
	}
	if index, ok := input.preview.CodePartIndex(target); ok && input.copyCode != nil {
		return func() { input.copyCode(input.preview.Codes()[index].Text) }
	}
	return input.markdownDetailAction(target)
}

func (input *markdownPreviewInput) actionKey(event gfx.KeyEvent) gfx.EventResult {
	if input.blocked || event.Release {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEscape && !input.tableDrag.border.id.IsZero() {
		input.cancelTableDrag()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Modifiers != 0 || event.Key != gfx.KeyEnter && event.Key != gfx.KeySpace {
		return input.live.key(event)
	}
	if action := input.actionAt(event.Target); action != nil {
		action()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return input.live.key(event)
}

func (input *markdownPreviewInput) pointer(event gfx.PointerEvent) gfx.EventResult {
	if input.blocked {
		return gfx.EventResult{}
	}
	if result := input.columnDividerPointer(event); result.Handled {
		return result
	}
	if result := input.tableBorderPointer(event); result.Handled {
		return result
	}
	if result := input.scrollbarPointer(event); result.Handled {
		return result
	}
	if event.Button == gfx.PointerButtonPrimary && (event.Kind == gfx.PointerDown || event.Kind == gfx.PointerUp) {
		pressed := input.actionPressed
		input.actionPressed = gfx.ID{}
		if action := input.actionAt(event.Target); action != nil {
			if event.Kind == gfx.PointerDown {
				input.actionPressed = event.Target
				return gfx.EventResult{Handled: true, Focus: event.Target, Repaint: true}
			}
			if pressed == event.Target {
				action()
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if !pressed.IsZero() && event.Kind == gfx.PointerUp {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if input.live.enabled && event.Button != gfx.PointerButtonSecondary {
		if input.link != nil && event.Button == gfx.PointerButtonPrimary && event.Modifiers&gfx.ModifierControl != 0 {
			_, link := input.preview.LinkIndex(event.Target)
			revealed := input.preview.Style.Reveal
			if !link && revealed.Destination != "" {
				at, ok := input.live.OffsetAt(gfx.Point{X: event.X, Y: event.Y})
				link = ok && revealed.Start <= at && at < revealed.End
			}
			if link {
				if event.Kind == gfx.PointerUp {
					if _, ok := input.preview.LinkIndex(event.Target); ok {
						return input.link(event)
					}
					return input.live.app.followMarkdownDestination(input.live.tab, revealed.Destination)
				}
				return gfx.EventResult{Handled: true}
			}
		}
		return input.live.place(event)
	}
	point := gfx.Point{X: event.X, Y: event.Y}
	if event.Button == gfx.PointerButtonSecondary {
		if event.Kind == gfx.PointerDown {
			input.hasMenuCell = false
			input.menuImage = markdown.InlineObject{}
			if at, ok := input.preview.View.ImageSourceAt(point); ok {
				input.menuImage = markdownContentDocument(input.preview.ParsedDocument(), at).InlineObjectAt(at)
			}
			input.menuBlock = input.textBlockAt(point)
			input.menuSource = -1
			if input.live.enabled && input.bounds.X <= point.X && point.X < input.bounds.Right() {
				if at, ok := input.live.OffsetAt(point); ok {
					input.menuSource = at
				} else if at, ok := input.preview.View.SourceAtY(input.source, point.Y-input.bounds.Y+input.preview.Offset); ok {
					input.menuSource = at
				}
			}
			if input.editCell != nil {
				input.menuCell, input.hasMenuCell = input.preview.View.TableCellAt(point)
			}
		}
		if event.Kind == gfx.PointerDown && (!input.selection.Empty() || input.hasMenuCell || input.copyRich != nil || input.menuBlock >= 0) {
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
		clear(input.collapsedDetails)
		input.actionPressed = gfx.ID{}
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
	if input.live.tab != nil {
		focused := input.menu || input.formattingMenuOpen() || c.Canvas() != nil && input.selectionFocused(c.Canvas().Focused())
		input.live.update(focused)
	}
	if input.live.enabled {
		box.HitWith(input.id, label, gfx.HitOptions{
			Role: gfx.RoleTextField, Value: state.Source, Cursor: gfx.PointerCursorText,
			Multiline: true, TextSize: state.Style.Size, HideNativeOverlays: true,
			Placement: &input.live, NavigationKeys: true,
		})
	} else {
		box.HitWith(input.id, label, gfx.HitOptions{Role: gfx.RoleGroup, Cursor: gfx.PointerCursorText, Disabled: blocked})
	}
	if blocked {
		return box
	}
	if input.focus {
		box.AutoFocus()
		input.focus = false
	}
	copySelection := func() {
		if value := state.SelectedText(); value != "" {
			if err := app.SetClipboardText(value); err != nil {
				m.fail(err)
			}
		}
	}
	if !input.selection.Empty() && box.Shortcut(keymap.Primary, "c") {
		c.After(copySelection)
	}
	ui.ContextMenuAt(c, box, &input.menu, input.menuAt, func(menu *ui.MenuItems) {
		if tab := input.live.tab; tab != nil && input.menuImage.Image {
			image, source := input.menuImage, input.source
			_, _, destination, inline := markdown.InlineImageTarget(source, image)
			if path, _, err := m.markdownLocalImagePath(tab, destination); err == nil {
				if menu.Item(uiText("打开图片所在目录")).Icon(folderOpenIcon).Clicked() {
					c.After(func() { m.openExplorerFolder(filepath.Dir(path)) })
				}
				if input.live.enabled && inline && menu.Item(uiText("更改图片位置…")).Icon(folderIcon).Clicked() {
					c.After(func() { m.changeMarkdownImageLocation(tab, source, image) })
				}
				menu.Separator()
			}
		}
		if at := input.menuSource; input.live.enabled && at >= 0 && menu.Item(uiText("在 Markdown 源码中定位")).Clicked() {
			c.After(func() { input.live.jumpSource(at) })
		}
		if index := input.menuBlock; index >= 0 && input.editTextBlock != nil {
			blocks := state.ParsedDocument().Blocks
			if index < len(blocks) {
				label, _ := markdownTextLabels(blocks[index])
				if menu.Item(uiText(label)).Clicked() {
					c.After(func() { input.editTextBlock(index) })
				}
			}
		}
		if input.hasMenuCell && input.live.enabled {
			m.markdownTableMenu(c, menu, input.live.tab, input.menuCell)
		}
		if !input.selection.Empty() && menu.Item(m.menuText("复制")).Icon(copyIcon).Clicked() {
			c.After(copySelection)
		}
		if input.copyRich != nil {
			if !input.selection.Empty() && menu.Item(uiText("复制选区为富文本")).Clicked() {
				selection := state.Selection
				if start, end, ok := state.View.SourceForWholeBlockSelection(selection); ok && end <= len(state.Source) {
					source, plain := state.Source[start:end], state.SelectedText()
					c.After(func() { input.copyRich(source, plain) })
				} else {
					c.After(func() { m.copyMarkdownRichSelection(&state.View, selection) })
				}
			}
			if menu.Item(uiText("复制整篇为富文本")).Clicked() {
				source := state.Source
				plain := state.View.SelectedText(uimarkdown.Selection{Focus: state.TextLen()})
				c.After(func() { input.copyRich(source, plain) })
			}
		}
	})
	return box
}

func (m *editorApp) followMarkdownLink(t *editorTab, event gfx.PointerEvent) gfx.EventResult {
	if event.Kind != gfx.PointerUp || event.Button != gfx.PointerButtonPrimary {
		return gfx.EventResult{}
	}
	index, ok := t.markdown.LinkIndex(event.Target)
	if !ok {
		return gfx.EventResult{}
	}
	return m.followMarkdownDestination(t, t.markdown.Link(index))
}

func (m *editorApp) followMarkdownDestination(t *editorTab, destination string) gfx.EventResult {
	if target, wiki := strings.CutPrefix(destination, markdownWikiPrefix); wiki {
		m.openMarkdownWikiLink(t, target)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	anchor, local := markdownsyntax.HeadingFragment(destination)
	if local {
		m.jumpMarkdownAnchor(t, anchor)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if external, err := url.Parse(destination); err == nil {
		switch strings.ToLower(external.Scheme) {
		case "https", "http", "mailto":
			if err := app.OpenURL(destination); err != nil {
				m.fail(err)
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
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

func (m *editorApp) jumpMarkdownAnchor(tab *editorTab, anchor string) {
	tab.updateOutline()
	for _, section := range tab.headings {
		if strings.EqualFold(strings.TrimSpace(section.title), anchor) || strings.EqualFold(section.slug, anchor) {
			tab.jumpHeading(section)
			m.status = fmt.Sprintf(uiText("已跳转到 %s"), section.title)
			return
		}
	}
	m.status = fmt.Sprintf(uiText("未找到 Markdown 标题：%s"), anchor)
}

func (m *editorApp) markdownOutlineFloating(tab *editorTab) bool {
	return m.ai.open || m.activeAssetSplit() != nil || tab.showingDocumentTranslation() || m.compactMarkdown && tab.markdownMode == "分屏"
}

func (m *editorApp) markdownOutlineVisible(tab *editorTab) bool {
	if !m.showOutline || tab == nil {
		return false
	}
	tab.updatePresentedOutline()
	// Keep the document and its toolbar in place when editing the last heading.
	if len(tab.headings) != 0 {
		tab.emptyOutlineOpen = true
	}
	return tab.emptyOutlineOpen
}

func (m *editorApp) toggleMarkdownOutline() {
	if tab := m.active; tab != nil && m.markdownOutlineFloating(tab) {
		m.outlinePopup = !m.outlinePopup
		return
	}
	if m.backlinksPinned {
		m.backlinksShowOutline = !m.backlinksShowOutline
		return
	}
	m.showOutline = !m.markdownOutlineVisible(m.active)
	if m.active != nil {
		m.active.emptyOutlineOpen = m.showOutline
	}
	m.focusActiveSource()
}

func (m *editorApp) markdownOutlineControl(c ui.C, t *editorTab, blocked bool) {
	floating := m.markdownOutlineFloating(t)
	label, open := "展开大纲", !floating && m.markdownOutlineVisible(t)
	if floating {
		label, open = "文档大纲", m.outlinePopup
	} else if open {
		label = "收起大纲"
	}
	if !floating && m.backlinksPinned {
		label, open = "文档大纲", m.backlinksShowOutline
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
			t.updatePresentedOutline()
			height := float32(60 + 34*max(2, len(t.headings)))
			if len(t.headings) > 0 {
				height += 40
			}
			ui.Column(c.Part("outline-popup")).FillWidth().Height(min(height, 380, c.Bounds().Height-140)).Clip().
				Children(func() { m.outlinePanel(c, t) })
		})
	}
}

func (m *editorApp) outlinePanel(c ui.C, t *editorTab) {
	t.updatePresentedOutline()
	query := strings.ToLower(strings.TrimSpace(t.outlineFilter.Text()))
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
	ui.Slot(c).FillWidth().Height(1).Background(m.workbenchEdge())
	ui.Slot(c).Height(12)
	if len(t.headings) == 0 {
		ui.Text(c, uiText("添加 Markdown 标题后显示目录")).Muted().FontSize(12).Pad(12).FillWidth()
		return
	}
	ui.Row(c).FillWidth().PadX(12).PadBottom(8).Children(func() {
		ui.TextField(c, &t.outlineFilter, uiText("搜索标题"), uiText("搜索标题")).FillWidth().Height(32)
	})
	ui.Scroll(c).FillWidth().Grow(1).Scrollbars().Children(func() {
		hiddenLevel := 0
		found := false
		for index, h := range t.headings {
			if query != "" && !strings.Contains(strings.ToLower(h.title), query) ||
				query == "" && hiddenLevel > 0 && h.level > hiddenLevel {
				continue
			}
			found = true
			hiddenLevel = 0
			ui.Row(c.KeyInt(index)).FillWidth().Height(34).PadLeft(8 + float32(h.level-1)*12).Items(ui.Center).Children(func() {
				if h.children && query == "" {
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
						if t.outlineSource == t.source.text.CommittedString() {
							t.jumpHeading(h)
						} else {
							m.jumpMarkdownAnchor(t, h.slug)
						}
						m.outlinePopup = false
					})
				}
			})
			if query == "" && t.outlineCollapsed[h.offset] {
				hiddenLevel = h.level
			}
		}
		if !found {
			ui.Text(c, uiText("没有匹配的标题")).Muted().FontSize(12).Pad(12)
		}
	})
}

func (m *editorApp) markdownMoreMenu(c ui.C, tab *editorTab, blocked, showTranslation bool) {
	more := ui.Button(c, uiText("更多")).Icon(chevronDownIcon).Ghost().Height(28).FontSize(12).Disabled(blocked)
	if more.Clicked() {
		tab.markdownMenu = !tab.markdownMenu
		if panel := m.backlinks; panel != nil && panel.tab == tab && (!m.backlinksPinned || m.markdownOutlineFloating(tab)) {
			panel.open = false
		}
	}
	root, target := m.projectRoot(tab.doc.path), tab.doc.path
	backlinksAvailable := !blocked && root != "" && documentFormat(target) == "Markdown" &&
		tab == m.active && tab.protection == nil
	ui.Menu(c.Part("actions"), more, &tab.markdownMenu, func(menu *ui.MenuItems) {
		closed := tab.markdownInput.editingClosed
		if menu.Item(uiText("关闭编辑")).Checked(closed).Disabled(tab.protection != nil || tab.source.readOnly && !closed).Clicked() {
			c.After(func() {
				if tab.source.text.CompositionActive() {
					return
				}
				if err := m.commitMarkdownTextEdit(tab); err != nil {
					m.fail(err)
					return
				}
				if showTranslation {
					m.closeDocumentTranslation(tab)
				}
				tab.setMarkdownEditingClosed(!closed)
			})
		}
		menu.Separator()
		m.markdownExportMenu(c, tab, menu)
		if menu.Item(uiText("反向链接")).Disabled(!backlinksAvailable).Clicked() {
			c.After(func() {
				if m.backlinksPinned && !m.markdownOutlineFloating(tab) {
					m.backlinksShowOutline = false
				} else {
					m.openMarkdownBacklinks(tab, root, target)
				}
			})
		}
		if menu.Item(uiText("图片资产")).Disabled(tab.doc.path == "").Clicked() {
			c.After(func() { m.openMarkdownImageAudit(tab) })
		}
		if !showTranslation {
			menu.Separator()
			if tab.markdownMode != "编辑" && strings.Contains(tab.source.text.CommittedString(), "![") &&
				menu.Item(uiText("刷新图片")).Clicked() {
				c.After(tab.refreshMarkdownImages)
			}
			if menu.Item(uiText("同步滚动")).Checked(tab.scroll.enabled).Clicked() {
				tab.scroll.enabled, tab.scroll.ready = !tab.scroll.enabled, false
			}
		}
	})
	m.markdownBacklinksPopover(c.Part("markdown-backlinks"), tab, more, root, backlinksAvailable)
}

func (m *editorApp) markdownPreview(c ui.C, t *editorTab, blocked bool) {
	root := m.projectRoot(t.doc.path)
	if t.markdownImages.path != t.doc.path || t.markdownImages.root != root || t.markdownImages.owner != m {
		t.markdownImages = markdownImageCache{path: t.doc.path, root: root, owner: m}
		t.markdown.Style.Image = t.markdownImages.image
		t.markdown.Relayout()
	}
	t.syncMarkdownImages()
	t.updateMarkdownImages(c.Part("markdown-images"))
	t.markdown.Style.CodePreview = markdownMermaidPreview
	t.markdown.Style.CodeHeader = markdownCodeHeader
	t.markdown.Style.TableCells = !t.source.readOnly
	t.markdown.Style.ColumnWidth = t.markdownInput.previewColumnWidth
	t.markdown.Style.TableLayout = t.markdownInput.previewTableLayout
	if t.markdown.Style.DetailsCollapsed == nil {
		t.markdown.Style.DetailsCollapsed = func(start int) bool { return t.markdownInput.collapsedDetails[start] }
	}
	spacing := t.markdownInput.lineSpacing
	if spacing == 0 {
		spacing = 1.65
	}
	t.markdown.Style.LineHeight = t.markdown.Style.Size * spacing
	live := &t.markdownInput.live
	live.app, live.tab = m, t
	live.enabled = !blocked && !t.source.readOnly && t.protection == nil && t.markdownTextEdit == nil
	t.markdown.Key = t.markdownInput.actionKey
	t.markdown.Text = live.native
	t.markdown.Search = nil
	if !blocked && t.search.open && t.usesMarkdownPreviewSearch() {
		t.markdown.Search = t.markdownSearchHighlights(m.theme, c.Canvas())
	}
	t.markdownInput.copyRich = func(source, plain string) { m.copyMarkdownRich(t, source, plain) }
	t.markdownInput.copyCode = func(value string) {
		if err := app.SetClipboardText(value); err != nil {
			m.fail(err)
			return
		}
		m.status = uiText("已复制 Markdown 代码块")
	}
	t.markdownInput.editCell, t.markdownInput.editTextBlock = nil, nil
	t.markdownInput.toggleTask = nil
	if !t.source.readOnly {
		t.markdownInput.editCell = func(cell components.MarkdownTableCell) { m.openMarkdownCell(t, cell) }
		t.markdownInput.editTextBlock = func(index int) bool { return m.openMarkdownTextEdit(t, index) }
		if t.protection == nil {
			t.markdownInput.toggleTask = func(task components.MarkdownTask) { m.toggleMarkdownTask(t, task) }
		}
	}
	t.markdownInput.toolbarActions = t.markdownInput.toolbarActions[:0]
	ui.Column(c).FillHeight().Grow(1).MinWidth(0).PadX(24).Children(func() {
		if t.source.readOnly {
			ui.Row(c).FillWidth().Height(28).Items(ui.Center).Gap(5).Children(func() {
				ui.Text(c, uiText("阅读预览")).Muted().FontSize(12)
				if t.usesMarkdownPreviewSearch() && !t.search.open && ui.Button(c.Part("preview-find"), uiText("查找")).
					Icon(searchIcon).IconOnly().Ghost().Size(26, 26).Tooltip(m.shortcutHint(uiText("查找"), shortcutFind)).
					Disabled(blocked).Clicked() {
					c.After(t.openSearch)
				}
			})
		} else {
			ui.Row(c).FillWidth().Height(37).DrawOver(func(d *ui.DrawContext) {
				bounds := roundedMarkdownBounds(d.Rect)
				if bounds != t.markdownInput.toolbarBounds {
					t.markdownInput.toolbarBounds = bounds
					d.Canvas.RequestFrame()
				}
			})
		}
		if count := len(t.markdownImages.missing); count > 0 || t.markdownImages.full {
			ui.Row(c.Part("image-status")).FillWidth().Items(ui.Center).Gap(6).Children(func() {
				label := fmt.Sprintf(uiText("%d 张图片不可用"), count)
				if t.markdownImages.full {
					label = uiText("图片缓存已满")
				}
				ui.Text(c, label).Muted().FontSize(12).Ellipsis()
				if ui.Button(c, uiText("重新加载当前区域")).Ghost().Height(24).FontSize(12).Disabled(blocked).Clicked() {
					c.After(t.reloadVisibleMarkdownImages)
				}
			})
		}
		table, cell, wholeTable := t.markdownInput.currentMarkdownTableSelection()
		box := m.selectableMarkdown(c.Part("preview"), "Markdown 预览", &t.markdown, &t.markdownInput, blocked).
			FillWidth().Grow(1).DrawOver(func(d *ui.DrawContext) {
			t.markdownInput.drawCodeActions(d)
			t.markdownInput.drawTaskActions(d)
			t.markdownInput.drawMarkdownDetails(d)
			t.markdownInput.drawMarkdownColumns(d)
			if live.enabled && table != nil {
				t.markdownInput.drawMarkdownTableSelection(d, cell, wholeTable)
			}
			live.draw(d)
			t.markdownInput.drawMarkdownTableBorders(d, table, cell)
			if t.markdownInput.bounds != d.Rect && t.markdownTextEdit != nil {
				d.Canvas.RequestFrame()
			}
			t.markdownInput.bounds = d.Rect
			t.previewHeight = d.Rect.Height
			offset := t.markdown.Offset
			t.markdownInput.paintedOffset = offset
			limit, partial := t.markdown.View.Partial()
			atLimit := t.markdown.View.AtLimit()
			if partial != t.previewPartial || atLimit != t.previewAtLimit {
				t.previewPartial, t.previewAtLimit = partial, atLimit
				d.Canvas.RequestFrame()
			}
			offset = t.revealMarkdownSearch(d, offset)
			pendingJump := partial && t.previewJump > limit
			if partial && (pendingJump || t.previewRestoreY > t.markdown.Height()-d.Rect.Height ||
				offset+2*d.Rect.Height >= t.markdown.Height() ||
				live.follow && t.source.text.ByteOffset(t.source.text.Caret()) > limit) && t.markdown.View.Extend(t.markdown.ParsedDocument(), t.previewJump) {
				t.markdown.Relayout()
				d.Canvas.RequestFrame()
			}
			if t.previewRestoreY > 0 {
				offset = t.previewRestoreY
				if !partial || atLimit || offset <= t.markdown.Height()-d.Rect.Height {
					t.previewRestoreY = 0
				}
			}
			if pendingJump && atLimit {
				t.previewBlocked, t.previewJump, t.previewDelta = t.previewJump, -1, 0
				m.status = uiText("目标超出预览上限，点击上方按钮定位源码")
				if t.markdownInput.editingClosed {
					m.status = uiText("目标超出预览上限，请先退出阅读模式")
				}
				d.Canvas.RequestFrame()
			} else if t.previewJump >= 0 && !pendingJump {
				if y, ok := t.markdown.View.YAtSource(t.markdown.Source, t.previewJump); ok {
					offset = y + t.previewDelta
				}
				t.previewJump, t.previewDelta, t.previewBlocked = -1, 0, -1
			}
			offset = max(0, min(offset, max(0, t.markdown.Height()-t.previewHeight)))
			if offset != t.markdown.Offset {
				t.markdown.Offset = offset
				d.Canvas.RequestFrame()
			}
			t.markdownInput.drawScrollbar(d)
			t.markdownInput.placeSelectionToolbar(d, table != nil)
			t.markdownInput.placeTableToolbar(d, table, cell)
			t.markdownInput.drawMarkdownBlockControls(d)
		})
		if live.enabled {
			if table != nil && box.Shortcut(keymap.Primary, "enter") {
				c.After(func() { live.continueAfterTable(table.Start) })
			}
			for level := range 7 {
				if box.Shortcut(ui.Ctrl|ui.Alt, strconv.Itoa(level)) {
					c.After(func() { live.formatMarkdownSelection(level) })
				}
			}
			if box.Shortcut(ui.Ctrl|ui.Alt, "enter") {
				c.After(t.markdownInput.openInsertPicker)
			}
			if box.Shortcut(keymap.Primary, "b") {
				c.After(func() { live.formatInline("**") })
			}
			if box.Shortcut(keymap.Primary, "i") {
				c.After(func() { live.formatInline("*") })
			}
			if box.Shortcut(keymap.Primary, "k") {
				c.After(live.openLinkForm)
			}
		}
		if !blocked && !t.source.readOnly && t.markdownTextEdit == nil {
			if box.Shortcut(ui.Ctrl, "z") {
				c.After(func() {
					if live.enabled {
						live.undo(true)
					} else {
						t.source.text.Undo()
					}
				})
			}
			if box.Shortcut(ui.Ctrl|ui.Shift, "z") || box.Shortcut(ui.Ctrl, "y") {
				c.After(func() {
					if live.enabled {
						live.undo(false)
					} else {
						t.source.text.Redo()
					}
				})
			}
		}
		if !t.source.readOnly && t.markdownInput.toolbarBounds.Width > 0 {
			ui.Overlay(c.Part("markdown-toolbar"), ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: t.markdownInput.toolbarBounds}).Children(func() {
				m.markdownFormatting(c.Part("formatting-controls"), t, !live.enabled)
			})
		}
		if !blocked {
			if live.enabled {
				m.markdownSelectionToolbar(c, &t.markdownInput)
				m.markdownBlockHandle(c, &t.markdownInput)
				m.markdownTableTools(c.Part("table-tools"), t, table, cell, wholeTable)
			}
			m.markdownTextEditor(c, t)
		}
	})
}
