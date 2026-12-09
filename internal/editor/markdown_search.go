package editor

import (
	"fmt"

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
	matches                []text.Span
	current                int
	nextAfter              int
	advance                bool
	dirty, reveal          bool
	truncated              bool
}

func (t *editorTab) usesMarkdownPreviewSearch() bool {
	return t.format() == "Markdown" && t.markdownMode == "预览" && t.protection == nil && !t.showingDocumentTranslation()
}

func (t *editorTab) closeDocumentSearch() {
	t.search.close()
	if t.usesMarkdownPreviewSearch() {
		t.source.focus = false
		t.markdownInput.focus = true
	}
}

func (p *markdownPreviewFind) refresh(view *components.MarkdownView, layout uint64, pattern string, options searchOptions) {
	if p.layout == layout && p.pattern == pattern && p.options == options {
		return
	}
	last := 0
	if p.current >= 0 && p.current < len(p.matches) {
		last = p.matches[p.current].Start
	}
	queryChanged := p.pattern != pattern || p.options != options
	if queryChanged {
		p.message = ""
	}
	if layout != p.layout {
		p.text = view.SelectedText(components.MarkdownSelection{Focus: view.TextLen()})
	}
	p.layout, p.pattern, p.options = layout, pattern, options
	p.problem, p.current, p.truncated = "", -1, false
	p.matches = p.matches[:0]
	query, err := options.compile(pattern)
	if err != nil {
		p.problem = uiText("正则表达式无效：") + err.Error()
	} else {
		p.matches, p.truncated = query.Matches(p.matches, p.text, find.DefaultLimit)
		if queryChanged {
			last = 0
		} else if p.advance {
			last = p.nextAfter
		}
		p.current = find.Next(p.matches, last)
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
	disabled := inputBlocked || len(p.matches) == 0
	matched := p.pattern != "" && p.problem == ""
	counter := ""
	if matched {
		counter = fmt.Sprintf("%d/%d", p.current+1, len(p.matches))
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
						Tooltip(uiText("替换当前匹配 · Enter")).Disabled(disabled).Clicked() {
						c.After(func() { m.replaceMarkdownPreview(tab, false) })
					}
					if ui.Button(c.Part("replace-all"), uiText("全部替换")).Outline().Height(28).FontSize(12).PadX(8).
						Disabled(disabled).Clicked() {
						c.After(func() { m.replaceMarkdownPreview(tab, true) })
					}
				})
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

func (t *editorTab) markdownSearchHighlights(theme gfx.Theme) func(*components.MarkdownView, uint64) components.MarkdownSearchHighlights {
	s := &t.search
	return func(view *components.MarkdownView, revision uint64) components.MarkdownSearchHighlights {
		p := &s.markdown
		if !s.composing() {
			p.refresh(view, revision, s.query.String(), s.options)
			p.source = t.markdown.Source
		}
		color, active := theme.Chart[3], theme.Chart[3]
		color.Alpha *= .28
		active.Alpha *= .66
		return components.MarkdownSearchHighlights{Matches: p.matches, Current: p.current, Color: color, CurrentColor: active}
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
	p.reveal = false
	first, found := t.markdown.View.CaretAt(p.matches[p.current].Start)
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
	if s.composing() || len(p.matches) == 0 {
		return
	}
	next := p.current + direction
	if !s.wrap && (next < 0 || next >= len(p.matches)) {
		return
	}
	p.current = (next + len(p.matches)) % len(p.matches)
	p.message = ""
	p.reveal = true
}
