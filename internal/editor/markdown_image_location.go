package editor

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/Yuands9/editorx/internal/markdownoutput/markdownsyntax"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type markdownImageNotice struct {
	tab                      *editorTab
	document, path, relative string
	start, end               int
	revision                 uint64
}

func (m *editorApp) markdownImageScope(tab *editorTab) string {
	if root := m.projectRoot(tab.doc.path); root != "" {
		return root
	}
	return filepath.Dir(tab.doc.path)
}

func (m *editorApp) markdownLocalImagePath(tab *editorTab, destination string) (path, scope string, err error) {
	local, valid := markdownsyntax.LocalImagePath(destination)
	if tab.doc.path == "" || !valid || filepath.IsAbs(filepath.FromSlash(local)) {
		return "", "", os.ErrInvalid
	}
	scope = m.markdownImageScope(tab)
	path = filepath.Join(filepath.Dir(tab.doc.path), filepath.FromSlash(local))
	if relative, err := filepath.Rel(scope, path); err != nil || !filepath.IsLocal(relative) {
		return "", "", os.ErrInvalid
	}
	return path, scope, nil
}

func (m *editorApp) setMarkdownImageNotice(tab *editorTab, relative string, start, end int) {
	path, _, err := m.markdownLocalImagePath(tab, relative)
	if err != nil {
		return
	}
	relative, err = filepath.Rel(filepath.Dir(tab.doc.path), path)
	if err != nil {
		return
	}
	relative = filepath.ToSlash(relative)
	m.markdownImageNotice = &markdownImageNotice{
		tab: tab, document: tab.doc.path, path: path, relative: relative,
		start: start, end: end, revision: tab.source.text.TrackEdits(),
	}
	m.status = fmt.Sprintf(uiText("图片已保存到 %s"), relative)
}

func (m *editorApp) markdownImageLocationNotice(c ui.C, tab *editorTab, blocked bool) {
	notice := m.markdownImageNotice
	if notice == nil || notice.tab != tab {
		return
	}
	// Follow this occurrence even if another copy of the same link is pasted
	// before it. Retire the notice when the link itself is edited or undone.
	var buffer [8]text.Edit
	edits, revision, ok := tab.source.text.EditsSince(notice.revision, buffer[:0])
	if !ok || notice.document != tab.doc.path {
		m.markdownImageNotice = nil
		return
	}
	for _, edit := range edits {
		if edit.Start+edit.Removed <= notice.start {
			notice.start += edit.Inserted - edit.Removed
			notice.end += edit.Inserted - edit.Removed
		} else if edit.Start < notice.end {
			m.markdownImageNotice = nil
			return
		}
	}
	notice.revision = revision
	ui.Flow(c).FillWidth().Gap(6).PadX(12).Items(ui.Center).Children(func() {
		label := fmt.Sprintf(uiText("图片已保存到 %s"), notice.relative)
		ui.Text(c, label).FontSize(12).MaxWidth(380).Ellipsis()
		if ui.Button(c.Part("folder"), uiText("打开图片所在目录")).Ghost().Height(26).Tooltip(notice.path).Disabled(blocked).Clicked() {
			c.After(func() { m.openExplorerFolder(filepath.Dir(notice.path)) })
		}
		if ui.Button(c.Part("change"), uiText("更改图片位置…")).Ghost().Height(26).
			Disabled(blocked || tab.source.readOnly || tab.source.text.CompositionActive()).Clicked() {
			c.After(func() {
				source := tab.source.text.CommittedString()
				tab.updateOutline()
				doc := markdownContentDocument(tab.markdown.ParsedDocument(), notice.start)
				image := doc.InlineObjectAt(notice.start)
				if image.Start != notice.start || image.End != notice.end {
					m.fail(errors.New(uiText("图片引用已变化，请重新选择图片")))
					return
				}
				m.changeMarkdownImageLocation(tab, source, image)
			})
		}
		if ui.Button(c.Part("close"), uiText("关闭图片位置提示")).Icon(closeIcon).IconOnly().Ghost().Size(24, 24).Clicked() {
			c.After(func() { m.markdownImageNotice = nil })
		}
	})
}

func (m *editorApp) changeMarkdownImageLocation(tab *editorTab, source string, image markdown.InlineObject) {
	start, end, previous, inline := markdown.InlineImageTarget(source, image)
	path, scope, err := m.markdownLocalImagePath(tab, previous)
	if !inline || err != nil || !m.markdownImageTargetCurrent(tab, source) {
		m.fail(errors.New(uiText("图片引用已变化，请重新选择图片")))
		return
	}
	directory, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: uiText("选择图片存放目录，会保留原文件")})
	if errors.Is(err, app.ErrCanceled) || err == nil && directory == "" {
		return
	}
	if err != nil {
		m.fail(err)
		return
	}
	if !m.markdownImageTargetCurrent(tab, source) {
		m.fail(errors.New(uiText("图片引用已变化，请重新选择图片")))
		return
	}
	target := filepath.Join(directory, filepath.Base(path))
	localTarget, targetErr := filepath.Rel(scope, target)
	if targetErr != nil || !filepath.IsLocal(localTarget) {
		m.fail(errors.New(uiText("请选择项目内的目录；未打开项目时请选择文档所在目录或其子目录")))
		return
	}
	if editorPathKey(target) == editorPathKey(path) {
		return
	}
	localSource, err := filepath.Rel(scope, path)
	if err != nil {
		m.fail(err)
		return
	}
	root, err := os.OpenRoot(scope)
	if err != nil {
		m.fail(err)
		return
	}
	defer root.Close()
	raw, err := readMarkdownAsset(root, localSource)
	if err != nil {
		m.fail(err)
		return
	}
	relative, err := filepath.Rel(filepath.Dir(tab.doc.path), target)
	if err != nil {
		m.fail(err)
		return
	}
	if err := writeMarkdownImage(root, localTarget, raw); err != nil {
		m.fail(fmt.Errorf(uiText("无法更改图片位置：%w"), err))
		return
	}
	destination := (&url.URL{Path: filepath.ToSlash(relative)}).EscapedPath()
	destination = strings.NewReplacer("(", "%28", ")", "%29").Replace(destination)
	editor := tab.source.text
	editor.BreakUndoGroup()
	editor.ReplaceRange(text.Range{Start: editor.RuneIndex(start), End: editor.RuneIndex(end)}, destination)
	editor.BreakUndoGroup()
	tab.refreshMarkdownImages()
	m.setMarkdownImageNotice(tab, destination, image.Start, image.End+len(destination)-(end-start))
}

func (m *editorApp) markdownImageTargetCurrent(tab *editorTab, source string) bool {
	return m.active == tab && tab.format() == "Markdown" && tab.protection == nil && !tab.source.readOnly &&
		!tab.source.text.CompositionActive() && tab.source.text.CommittedString() == source
}
