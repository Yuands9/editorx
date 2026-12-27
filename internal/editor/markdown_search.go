package editor

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/text/find"
	"github.com/vivaui/viva/ui"
)

type markdownPreviewFind struct {
	text, pattern, problem string
	message, source        string
	options                searchOptions
	layout                 uint64
	searchPage
	compiled                   *find.Query
	patchedSource              string
	pendingLayout              uint64
	refreshAt, refreshDeadline time.Duration
	blocked                    bool
	blockedLine                int
	nextAfter                  int
	advance                    bool
	dirty, reveal              bool
	full                       *components.MarkdownView
}

func (t *editorTab) usesMarkdownPreviewSearch() bool {
	return t.format() == "Markdown" && t.markdownMode == "预览" && t.protection == nil && !t.showingDocumentTranslation()
}

func (t *editorTab) closeDocumentSearch() {
	t.clearMarkdownSearchJump()
	t.search.close()
	if t.usesMarkdownPreviewSearch() {
		t.source.focus = false
		t.markdownInput.focus = true
	}
}

func (t *editorTab) clearMarkdownSearchJump() {
	p := &t.search.markdown
	if p.blocked || p.reveal {
		t.previewJump, t.previewDelta = -1, 0
	}
	if p.blocked {
		t.previewBlocked = -1
		p.blocked = false
		if m := t.markdownInput.live.app; m != nil && (m.status == uiText("目标超出预览上限，点击上方按钮定位源码") || m.status == uiText("目标超出预览上限，请先退出阅读模式")) {
			m.status = uiText("就绪")
		}
	}
}

func (t *editorTab) flushPreviewSearch() {
	p := &t.search.markdown
	if p.pendingLayout != 0 {
		p.refresh(t, &t.markdown.View, p.pendingLayout, t.search.query.String(), t.search.options)
	}
}

func (p *markdownPreviewFind) refresh(tab *editorTab, view *components.MarkdownView, layout uint64, pattern string, options searchOptions) {
	if p.layout == layout && p.pattern == pattern && p.options == options {
		return
	}
	last := 0
	if p.current >= 0 && p.current < len(p.matches) {
		last = p.matches[p.current].Start
	}
	queryChanged := p.pattern != pattern || p.options != options
	stopped := !queryChanged && p.current < 0 && len(p.matches) > 0 && p.source == tab.markdown.Source
	if queryChanged {
		p.message = ""
		tab.clearMarkdownSearchJump()
	}
	if layout != p.layout || p.pattern == "" || pattern == "" {
		if pattern == "" {
			p.text, p.full = "", nil
		} else if _, partial := view.Partial(); partial {
			if p.full == nil {
				p.full = components.MarkdownSearchView(tab.markdown.ParsedDocument(), tab.markdown.Style)
			} else if p.patchedSource == "" || p.patchedSource != tab.markdown.Source || len(tab.markdownInput.collapsedDetails) > 0 {
				p.full.ResetSearch(tab.markdown.ParsedDocument(), tab.markdown.Style)
			}
			p.text = p.full.SelectedText(components.MarkdownSelection{Focus: p.full.TextLen()})
		} else {
			p.full = nil
			p.text = view.SelectedText(components.MarkdownSelection{Focus: view.TextLen()})
		}
	}
	p.refreshAt, p.refreshDeadline, p.pendingLayout, p.patchedSource = 0, 0, 0, ""
	p.source = tab.markdown.Source
	p.layout, p.pattern, p.options = layout, pattern, options
	p.reset()
	p.problem = ""
	query := p.compiled
	var err error
	if queryChanged || query == nil {
		query, err = options.compile(pattern)
		p.compiled = query
	}
	if err != nil {
		p.problem = uiText("正则表达式无效：") + err.Error()
	} else {
		if queryChanged {
			last = 0
		} else if p.advance {
			last = p.nextAfter
		}
		p.load(query, p.text, text.Span{End: len(p.text)}, last, 0)
		if !tab.search.wrap && (stopped || !queryChanged && p.advance && p.current >= 0 && p.matches[p.current].Start < last) {
			p.current = -1
			p.message = uiText("已到达文档边界")
		}
	}
	p.reveal = (p.reveal || queryChanged || p.advance) && p.current >= 0
	p.advance = false
	p.dirty = true
}

func (m *editorApp) markdownPreviewSearchBar(c ui.C, tab *editorTab, blocked bool) {
	s := &tab.search
	p := &s.markdown
	canReplace := !tab.source.readOnly && tab.markdownTextEdit == nil
	replacing := s.replacing && canReplace
	inputBlocked := blocked || s.composing()
	disabled := inputBlocked || len(p.matches) == 0 && p.pendingLayout == 0
	matched := p.pattern != "" && p.problem == ""
	counter := ""
	if p.pendingLayout != 0 {
		counter = "…"
	} else if matched {
		counter = fmt.Sprintf("%d/%d", p.base+p.current+1, p.base+len(p.matches))
		if p.current < 0 && len(p.matches) > 0 {
			counter = fmt.Sprintf("–/%d", p.base+len(p.matches))
		}
		if p.truncated {
			counter += "+"
		}
	}
	ui.Row(c).FillWidth().MarginX(8).MarginY(4).Justify(ui.End).Children(func() {
		m.workbenchFrame(ui.Column(c.Part("preview-find")).Width(610).MinWidth(0).Shrink(1).
			Pad(5).Gap(4), 7).Background(m.theme.Card).Children(func() {
			ui.Row(c.Part("find-row")).FillWidth().Items(ui.Center).Gap(4).Children(func() {
				if canReplace {
					toggle := ui.Button(c.Part("toggle-replace"), uiText("查找与替换")).Icon(chevronRightIcon).
						IconOnly().Ghost().Size(26, 28).Tooltip(m.shortcutHint(uiText("替换"), shortcutReplace)).
						Disabled(inputBlocked)
					if replacing {
						toggle.Icon(chevronDownIcon).Secondary()
					}
					if toggle.Clicked() {
						c.After(func() {
							s.replacing = !replacing
							s.replaceFocus = s.replacing && s.query.String() != ""
							s.focus = !s.replaceFocus
							p.message = ""
						})
					}
				}
				ui.Column(c.Part("field")).Grow(1).MinWidth(0).Children(func() {
					m.ideSearchInput(c.Part("input"), s, blocked)
				})
				wrap := ui.Button(c.Part("wrap"), uiText("循环查找")).Icon(refreshIcon).IconOnly().Ghost().
					Size(26, 28).Tooltip(uiText("循环查找")).Disabled(inputBlocked)
				if s.wrap {
					wrap.Secondary()
				}
				if wrap.Clicked() {
					s.wrap = !s.wrap
				}
				ui.Text(c.Part("matches"), counter).MinWidth(44).PadX(3).TextCenter().Muted().FontSize(12)
				for _, item := range []struct {
					direction int
					label     string
					icon      gfx.Icon
					shortcut  editorShortcut
				}{
					{-1, "上一个匹配", historyUpIcon, shortcutFindPrevious},
					{1, "下一个匹配", historyDownIcon, shortcutFindNext},
				} {
					if ui.Button(c.Key(item.label), uiText(item.label)).Icon(item.icon).IconOnly().Ghost().Size(27, 28).
						Tooltip(m.shortcutHint(uiText(item.label), item.shortcut)).Disabled(disabled).Clicked() {
						c.After(func() {
							m.stepSearch(tab, item.direction)
							s.replaceFocus, s.focus = false, true
						})
					}
				}
				if ui.Button(c.Part("close"), uiText("关闭搜索")).Icon(closeIcon).IconOnly().Ghost().Size(27, 28).
					Tooltip(uiText("关闭 · Esc")).Disabled(blocked).Clicked() {
					c.After(tab.closeDocumentSearch)
				}
			})
			if replacing {
				ui.Row(c.Part("replace-row")).FillWidth().PadLeft(30).Items(ui.Center).Gap(4).Children(func() {
					field := ui.TextArea(c.Part("replacement"), &s.replaceField, uiText("替换为"), uiText("替换为（留空删除）")).
						Grow(1).MinWidth(0).MinHeight(28).Height(28).PadX(8).PadY(3).Radius(5).Border(1, m.workbenchEdge()).
						OnKey(s.inputKey).Disabled(blocked)
					if s.replaceFocus && !blocked {
						field.AutoFocus()
						s.replaceFocus = false
					}
					if ui.Button(c.Part("replace"), uiText("替换")).Outline().Height(28).FontSize(12).PadX(8).
						Tooltip(uiText("替换当前匹配 · Enter")).Disabled(disabled || p.blocked || p.current < 0 && p.pendingLayout == 0).Clicked() {
						c.After(func() { m.replaceMarkdownPreview(tab, false) })
					}
					if ui.Button(c.Part("replace-all"), uiText("全部替换")).Outline().Height(28).FontSize(12).PadX(8).
						Disabled(disabled).Clicked() {
						c.After(func() { m.replaceMarkdownPreview(tab, true) })
					}
				})
			}
			if p.full != nil && matched {
				label := uiText("查找范围：全部预览正文")
				if p.blocked && tab.previewBlocked >= 0 {
					label = uiText("匹配超出预览上限，可转到源码定位")
					if tab.markdownInput.editingClosed {
						label = uiText("目标超出预览上限，请先退出阅读模式")
					}
					label = fmt.Sprintf(uiText("第 %d 行 · %s"), p.blockedLine, label)
				}
				ui.Text(c.Part("scope"), label).FillWidth().PadX(5).Muted().Ellipsis().FontSize(12)
			}
			switch {
			case p.problem != "":
				ui.Text(c.Part("problem"), p.problem).FillWidth().PadX(5).Ellipsis().Color(m.theme.Danger).FontSize(12)
			case p.message != "":
				ui.Text(c.Part("message"), p.message).FillWidth().PadX(5).Ellipsis().Muted().FontSize(12)
			case matched && len(p.matches) == 0:
				ui.Text(c.Part("no-match"), uiText("没有找到匹配内容")).FillWidth().PadX(5).Ellipsis().Muted().FontSize(12)
			}
		})
	})
}

func (t *editorTab) markdownSearchHighlights(theme gfx.Theme, canvas *gfx.Canvas) func(*components.MarkdownView, uint64) components.MarkdownSearchHighlights {
	s := &t.search
	return func(view *components.MarkdownView, revision uint64) components.MarkdownSearchHighlights {
		p := &s.markdown
		if !s.composing() {
			// Text and source runs already track each plain edit. Coalesce the
			// immutable string copy and match scan during rapid typing.
			if canvas != nil && canvas.HasClock() && p.patchedSource != "" && p.patchedSource == t.markdown.Source &&
				!p.reveal && !p.advance && p.pattern == s.query.String() && p.options == s.options {
				now := canvas.Now()
				if p.refreshDeadline == 0 {
					p.refreshDeadline = now + 4*markdownPreviewFrameInterval
				}
				if p.pendingLayout != revision {
					interval := markdownPreviewFrameInterval
					if len(t.markdown.Source) >= markdownPreviewThrottleBytes {
						interval *= 2
					}
					p.refreshAt = min(now+interval, p.refreshDeadline)
				}
				if delay := p.refreshAt - now; delay > 0 {
					p.pendingLayout = revision
					canvas.RequestFrameIn(delay)
					return components.MarkdownSearchHighlights{}
				}
			}
			p.refresh(t, view, revision, s.query.String(), s.options)
		}
		color, active := theme.Chart[3], theme.Chart[3]
		color.Alpha *= .28
		active.Alpha *= .66
		matches := p.matches
		if p.full != nil {
			n := sort.Search(len(matches), func(i int) bool { return matches[i].End > view.TextLen() })
			matches = matches[:n]
		}
		return components.MarkdownSearchHighlights{Matches: matches, Current: p.current, Color: color, CurrentColor: active}
	}
}

func (t *editorTab) revealMarkdownSearch(d *ui.DrawContext, offset float32) float32 {
	p := &t.search.markdown
	if t.markdown.Search == nil {
		return offset
	}
	if p.dirty {
		p.dirty = false
		d.Canvas.RequestFrame()
	}
	if !p.reveal || p.current < 0 || p.current >= len(p.matches) {
		return offset
	}
	match := p.matches[p.current]
	if limit, partial := t.markdown.View.Partial(); partial && p.full != nil {
		at := p.full.TextSource(match.Start)
		if at > limit || match.End > t.markdown.View.TextLen() {
			t.previewJump, t.previewDelta = at, 0
			if t.markdown.View.AtLimit() {
				p.reveal = false
				p.blocked = true
				p.blockedLine = 1 + strings.Count(p.source[:min(at, len(p.source))], "\n")
			}
			return offset
		}
	}
	t.clearMarkdownSearchJump()
	t.previewBlocked = -1
	p.reveal = false
	first, found := t.markdown.View.CaretAt(match.Start)
	if found && (first.Y < d.Rect.Y || first.Bottom() > d.Rect.Bottom()) {
		offset += first.Y - d.Rect.Y - min(24, d.Rect.Height/6)
	}
	return offset
}

func (t *editorTab) stepMarkdownPreviewSearch(direction int) {
	s := &t.search
	if !s.open {
		if s.query.String() != "" {
			s.open = true
		}
		return
	}
	p := &s.markdown
	if s.composing() {
		return
	}
	t.flushPreviewSearch()
	if !p.move(p.compiled, p.text, text.Span{End: len(p.text)}, direction, s.wrap) {
		p.message = uiText("已到达文档边界")
		return
	}
	t.clearMarkdownSearchJump()
	p.message = ""
	p.reveal = true
}
