package editor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/Yuands9/editorx/internal/markdownoutput/exportdocx"
	"github.com/Yuands9/editorx/internal/markdownoutput/exporthtml"
	"github.com/Yuands9/editorx/internal/markdownoutput/exportpdf"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type markdownPDFDialog struct {
	tab     *editorTab
	options exportpdf.Options
	open    bool
}

func (m *editorApp) markdownExportMenu(c ui.C, tab *editorTab, menu *ui.MenuItems) {
	menu.Sub(uiText("导出"), func(items *ui.MenuItems) {
		for _, format := range []string{"HTML", "PDF", "DOCX"} {
			if items.Item(format).Clicked() {
				c.After(func() { m.startMarkdownExport(tab, format, nil) })
			}
		}
		items.Separator()
		if items.Item(uiText("PDF 导出选项…")).Clicked() {
			c.After(func() {
				if m.active == tab && !m.interactionBlocked() {
					m.markdownPDF = &markdownPDFDialog{tab: tab, options: tab.defaultMarkdownPDFOptions(), open: true}
				}
			})
		}
	}).Disabled(m.markdownExport != nil || m.interactionBlocked() || m.appSettings.open)
}

func (tab *editorTab) defaultMarkdownPDFOptions() exportpdf.Options {
	tab.updateOutline()
	name := filepath.Base(tab.title())
	return exportpdf.Options{
		Title: strings.TrimSuffix(name, filepath.Ext(name)), Preset: "standard",
		IncludeTOC: len(tab.headings) >= 3, FooterPageNumbers: true,
	}
}

func (m *editorApp) markdownPDFDialog(c ui.C) {
	state := m.markdownPDF
	if state == nil {
		return
	}
	if m.active != state.tab {
		m.markdownPDF = nil
		return
	}
	ui.ModalWith(c, &state.open, uiText("PDF 导出选项"), ui.ModalSpec{Width: 380}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Select(c, &state.options.Preset, []string{"standard", "compact", "academic"}, func(preset string) string {
				switch preset {
				case "compact":
					return uiText("紧凑")
				case "academic":
					return uiText("正式")
				default:
					return uiText("标准")
				}
			}).Label(uiText("页面版式")).FillWidth()
			ui.Checkbox(c, &state.options.IncludeTOC, uiText("自动生成正文目录"))
			ui.Checkbox(c, &state.options.Header, uiText("页眉显示文档标题"))
			ui.Checkbox(c, &state.options.FooterPageNumbers, uiText("页脚显示页码"))
		})
	}, func() {
		if ui.Button(c, uiText("取消")).Ghost().Clicked() {
			state.open = false
		}
		if ui.Button(c, uiText("导出 PDF")).Clicked() {
			c.After(func() {
				m.markdownPDF = nil
				m.startMarkdownExport(state.tab, "PDF", &state.options)
			})
		}
	})
	if !state.open {
		m.markdownPDF = nil
	}
}

func (m *editorApp) startMarkdownExport(tab *editorTab, format string, options *exportpdf.Options) {
	if tab != m.active || m.markdownExport != nil || m.interactionBlocked() ||
		tab.format() != "Markdown" || tab.protection != nil || tab.source.text.CompositionActive() {
		return
	}
	source := tab.source.text.CommittedString()
	documentPath, root := tab.doc.path, m.projectRoot(tab.doc.path)
	var pdfOptions exportpdf.Options
	if options != nil {
		pdfOptions = *options
	} else if format == "PDF" {
		pdfOptions = tab.defaultMarkdownPDFOptions()
	}
	extension := "." + strings.ToLower(format)
	name := filepath.Base(tab.title())
	name = strings.TrimSuffix(name, filepath.Ext(name))
	path, err := app.SaveFile(app.SaveFileOptions{
		Title: fmt.Sprintf(uiText("导出 Markdown 为 %s"), format), SuggestedName: name + extension,
		DefaultExtension: extension[1:], Filters: []app.FileFilter{{Name: format, Pattern: "*" + extension}},
	})
	if errors.Is(err, app.ErrCanceled) || err == nil && path == "" {
		return
	}
	if err != nil {
		m.fail(err)
		return
	}
	if filepath.Ext(path) == "" {
		path += extension
	}
	if !strings.EqualFold(filepath.Ext(path), extension) {
		m.fail(fmt.Errorf(uiText("请选择以 %s 结尾的文件名"), extension))
		return
	}
	if m.tabAtPath(path) != nil || strings.EqualFold(filepath.Clean(path), filepath.Clean(documentPath)) || sameMarkdownExportFile(documentPath, path) {
		m.fail(errors.New(uiText("导出目标与正在编辑的文件相同，请选择其他位置")))
		return
	}
	if format == "PDF" && externalDocumentComponents {
		archive, err := m.documentComponent(doccomponents.PDFFont)
		if err == nil {
			m.queueMarkdownExport(format, source, documentPath, root, path, pdfOptions, func() ([]byte, error) { return documentPDFFont(archive) })
			return
		}
		original, statErr := os.Stat(path)
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			m.fail(statErr)
			return
		}
		m.requestDocumentComponent(doccomponents.PDFFont, err, func() {
			installed := m.documentResources[doccomponents.PDFFont]
			if installed == nil || m.windowClosed {
				return
			}
			current, currentErr := os.Stat(path)
			if !(errors.Is(statErr, os.ErrNotExist) && errors.Is(currentErr, os.ErrNotExist)) &&
				(currentErr != nil || !sameTextFile(original, current)) {
				m.fail(errors.New(uiText("等待下载期间导出目标已变化，请重新导出。")))
				return
			}
			m.queueMarkdownExport(format, source, documentPath, root, path, pdfOptions, func() ([]byte, error) { return documentPDFFont(installed) })
		}, func() {})
		return
	}
	m.queueMarkdownExport(format, source, documentPath, root, path, pdfOptions, exportpdf.BundledFont)
}

func (m *editorApp) queueMarkdownExport(format, source, documentPath, root, path string, pdfOptions exportpdf.Options, loadFont func() ([]byte, error)) {
	m.markdownExport = ui.NewEffect[string, int](func(ctx context.Context) (string, error) {
		data, err := renderMarkdownExportWithFont(format, source, func(destination string) ([]byte, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return readMarkdownImage(documentPath, root, destination)
		}, pdfOptions, loadFont)
		if err != nil {
			return "", err
		}
		if err := writeFileAtomically(path, func(output io.Writer) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if _, err := output.Write(data); err != nil {
				return err
			}
			return ctx.Err()
		}); err != nil {
			return "", err
		}
		return filepath.Base(path), nil
	})
	m.status = fmt.Sprintf(uiText("正在导出 Markdown 为 %s…"), format)
	m.invalidator.Invalidate()
}

func sameMarkdownExportFile(source, destination string) bool {
	left, leftErr := os.Stat(source)
	right, rightErr := os.Stat(destination)
	return leftErr == nil && rightErr == nil && os.SameFile(left, right)
}

func renderMarkdownExport(format, source string, loadImage func(string) ([]byte, error), pdfOptions exportpdf.Options) ([]byte, error) {
	return renderMarkdownExportWithFont(format, source, loadImage, pdfOptions, exportpdf.BundledFont)
}

func renderMarkdownExportWithFont(format, source string, loadImage func(string) ([]byte, error), pdfOptions exportpdf.Options, loadFont func() ([]byte, error)) ([]byte, error) {
	switch format {
	case "HTML":
		return exporthtml.RenderMarkdown([]byte(source), loadImage)
	case "PDF":
		font, err := loadFont()
		if err != nil {
			return nil, err
		}
		return exportpdf.RenderMarkdownWithOptions([]byte(source), loadImage, font, pdfOptions)
	case "DOCX":
		return exportdocx.RenderMarkdown([]byte(source), loadImage)
	default:
		return nil, os.ErrInvalid
	}
}

func (m *editorApp) updateMarkdownExport(c ui.C) {
	if m.markdownExport == nil {
		return
	}
	ui.Effect(c, m.markdownExport, 0)
	name, err, done := m.markdownExport.Take()
	if !done {
		return
	}
	m.markdownExport = nil
	if err != nil {
		m.fail(fmt.Errorf(uiText("Markdown 导出失败：%w"), err))
		return
	}
	m.status = uiText("已导出 Markdown · ") + name
}
