package editor

import (
	"context"
	"errors"
	"html"
	"net/url"
	"strings"

	"github.com/Yuands9/editorx/internal/markdownoutput/exporthtml"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/ui"
)

type markdownClipboard struct {
	html, plain string
}

func (m *editorApp) copyMarkdownRichSelection(view *components.MarkdownView, selection components.MarkdownSelection) {
	plain := view.SelectedText(selection)
	if len(plain) > 1<<20 {
		m.fail(errors.New(uiText("选区过大，无法复制为富文本")))
		return
	}
	var output strings.Builder
	output.WriteString(`<div style="white-space:pre-wrap">`)
	for _, run := range view.SelectionRuns(selection) {
		value := html.EscapeString(strings.ReplaceAll(run.Text, "\x00", ""))
		if run.Code {
			value = "<code>" + value + "</code>"
		}
		if run.Bold {
			value = "<strong>" + value + "</strong>"
		}
		if run.Italic {
			value = "<em>" + value + "</em>"
		}
		if run.Strike {
			value = "<del>" + value + "</del>"
		}
		if link, err := url.Parse(run.Link); err == nil && (link.Scheme == "https" || link.Scheme == "http" || link.Scheme == "mailto") {
			value = `<a href="` + html.EscapeString(run.Link) + `">` + value + "</a>"
		}
		output.WriteString(value)
	}
	output.WriteString("</div>")
	m.markdownCopy = nil
	if err := app.SetClipboardHTML(output.String(), strings.ReplaceAll(plain, "\x00", "")); err != nil {
		m.fail(err)
		return
	}
	m.status = uiText("已复制为富文本")
}

func (m *editorApp) copyMarkdownRich(tab *editorTab, source, plain string) {
	if tab != m.active || tab.protection != nil || tab.source.text.CompositionActive() || source == "" {
		return
	}
	path := tab.doc.path
	root := m.projectRoot(path)
	if plain == "" {
		plain = source
	}
	m.markdownCopy = ui.NewEffect[markdownClipboard, int](func(ctx context.Context) (markdownClipboard, error) {
		html, err := exporthtml.RenderClipboardMarkdown([]byte(source), func(destination string) ([]byte, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return readMarkdownImage(path, root, destination)
		})
		return markdownClipboard{html: strings.ReplaceAll(string(html), "\x00", ""), plain: strings.ReplaceAll(plain, "\x00", "")}, err
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) updateMarkdownRichCopy(c ui.C) {
	if m.markdownCopy == nil {
		return
	}
	ui.Effect(c, m.markdownCopy, 0)
	data, err, done := m.markdownCopy.Take()
	if !done {
		return
	}
	m.markdownCopy = nil
	if err == nil {
		err = app.SetClipboardHTML(data.html, data.plain)
	}
	if err != nil {
		m.fail(err)
		return
	}
	m.status = uiText("已复制为富文本")
}
