package editor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

const backgroundTextBytes = 1 << 20

type textOpenJob struct {
	path     string
	reuse    *editorTab
	request  *ui.EffectState[openedEditorFile, int]
	complete []func(*editorTab)
}
type textSaveJob struct {
	path      string
	doc       document
	request   *ui.EffectState[textSaveResult, int]
	complete  func(bool)
	finished  func(error)
	automatic bool
	editor    *text.Editor
	revision  uint64
}

type textSaveResult struct {
	doc         document
	formatted   bool
	formatError error
}

func (m *editorApp) loadTextFile(path string, enc textEncoding, complete func(*editorTab)) {
	path, err := filepath.Abs(path)
	if err != nil {
		m.fail(err)
		return
	}
	if tab := m.tabAtPath(path); tab != nil {
		m.activate(tab)
		if enc != "" && tab.protection == nil && tab.canFind() {
			m.reopenTextEncoding(tab, enc)
		}
		m.rememberPath(path, false)
		if complete != nil {
			complete(tab)
		}
		return
	}
	for _, job := range m.textOpens {
		if job.path == path || protectedPathID(job.path) == protectedPathID(path) {
			if complete != nil {
				job.complete = append(job.complete, complete)
			}
			return
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		m.fail(fmt.Errorf(uiText("打开 %s 失败\n%w"), path, err))
		return
	}
	inline := info.Size() < backgroundTextBytes
	if m.nativeWindow != nil || m.desktop != nil {
		// Small documents can still contain costly image or workbook data.
		inline = inline && !isImageFile(path) && officeKind(path) == "" && previewFormat(path) == ""
	} else if !inline && info.Size() >= largeTextThresholdFor(path) && (enc != "" || !delimitedFileName(path)) {
		inline = largeTextFile(path)
	}
	reuse := m.reusableBlankTab()
	if inline && len(m.textOpens) == 0 {
		file, err := readEditorFile(path, enc)
		if err != nil {
			m.fail(fmt.Errorf(uiText("打开 %s 失败\n%w"), path, err))
			return
		}
		tab := m.openLoadedFileInTab(file, reuse)
		if complete != nil {
			complete(tab)
		}
		return
	}
	job := &textOpenJob{path: path, reuse: reuse}
	if complete != nil {
		job.complete = append(job.complete, complete)
	}
	job.request = ui.NewEffect[openedEditorFile, int](func(ctx context.Context) (openedEditorFile, error) {
		if err := ctx.Err(); err != nil {
			return openedEditorFile{}, err
		}
		file, err := readEditorFile(path, enc)
		if err == nil {
			err = ctx.Err()
		}
		return file, err
	})
	m.textOpens = append(m.textOpens, job)
	m.invalidator.Invalidate()
	m.status = uiText("正在打开 ") + filepath.Base(path) + "…"
}

func (m *editorApp) saveTextTabWithCallback(t *editorTab, saveAs bool, complete func(bool)) bool {
	finish := func(ok bool) bool {
		if complete != nil {
			complete(ok)
		}
		return ok
	}
	if t.protection != nil {
		return finish(m.saveProtectedFile(t, saveAs))
	}
	if t.savingText != nil || !m.commitTableCell(t) {
		return finish(false)
	}
	if t.markdownInput.live.ownsComposition() {
		m.status = uiText("请先完成正文中的中文选词")
		return finish(false)
	}
	if err := m.commitMarkdownTextEdit(t); err != nil {
		m.fail(err)
		return finish(false)
	}
	path, ok := m.textSavePath(t, saveAs)
	if !ok {
		return finish(false)
	}
	value := t.source.text.String()
	if m.prepareMarkdownSaveAs(t, path, value, complete) {
		return false
	}
	return m.saveTextSnapshot(t, path, value, nil, complete)
}

func (m *editorApp) saveTextSnapshot(t *editorTab, path, value string, overwrite *[32]byte, complete func(bool)) bool {
	doc, history := t.doc, m.documentHistory()
	if overwrite != nil {
		doc.diskHash, doc.formatDirty = *overwrite, true
	}
	if max(len(value), len(doc.saved)) < backgroundTextBytes && overwrite == nil && m.frontendFormatRoot(t, path, value) == "" {
		rules := t.configForSave(path)
		rules.applyLineEnding(&doc)
		formatted := rules.saveValue(value)
		if err := doc.save(path, formatted, history); err != nil {
			if m.nativeWindow != nil && canElevateSave(doc, path, err) {
				m.queueTextSave(t, path, value, doc, history, complete, false)
				return false
			}
			m.reportSaveError(t, path, err)
			if complete != nil {
				complete(false)
			}
			return false
		}
		if formatted != value {
			putFrontendFormatting(t, formatted)
		}
		t.doc = doc
		m.finishTextSave(t, path, false)
		if complete != nil {
			complete(true)
		}
		return true
	}
	m.queueTextSave(t, path, value, doc, history, complete, false)
	return false
}

func (m *editorApp) queueTextSave(t *editorTab, path, value string, doc document, history *localHistoryStore, complete func(bool), automatic bool) {
	m.queueTextSaveWithAssets(t, path, value, doc, history, complete, automatic, nil)
}

func (m *editorApp) queueTextSaveWithAssets(t *editorTab, path, value string, doc document, history *localHistoryStore, complete func(bool), automatic bool, assets *markdownImageCopies) {
	job := &textSaveJob{path: path, doc: doc, complete: complete, automatic: automatic}
	root := m.frontendFormatRoot(t, path, value)
	data := m.dataDirectory
	manual := !automatic && m.nativeWindow != nil
	rules := t.configForSave(path)
	if root != "" || rules.trimTrailing || rules.finalNewline {
		job.editor, job.revision = t.source.text, t.source.text.TrackEdits()
	}
	job.request = ui.NewEffect[textSaveResult, int](func(ctx context.Context) (textSaveResult, error) {
		result := textSaveResult{doc: doc}
		if assets != nil {
			if err := assets.copy(ctx); err != nil {
				return result, fmt.Errorf(uiText("无法复制 Markdown 图片：%w"), err)
			}
		}
		snapshot := value
		if root != "" {
			formatted, err := formatFrontend(ctx, root, path, value, readIDERuntimeToolPaths(data, root))
			if err == nil {
				snapshot = formatted
			} else if !errors.Is(err, errFrontendToolMissing) {
				result.formatError = err
			}
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
		snapshot = rules.saveValue(snapshot)
		result.formatted = snapshot != value
		rules.applyLineEnding(&result.doc)
		err := result.doc.saveWithHistory(ctx, path, snapshot, history, automatic)
		if manual && canElevateSave(result.doc, path, err) && ctx.Err() == nil {
			err = result.doc.saveElevated(ctx, snapshot, history)
		}
		return result, err
	})
	t.savingText = job
	m.invalidator.Invalidate()
	if !automatic {
		m.status = uiText("正在保存 ") + filepath.Base(path) + "…"
	}
}

func (m *editorApp) finishTextSave(t *editorTab, path string, automatic bool) {
	m.recordDiagnostic("document.save", nil)
	m.markDiskSaved(t)
	m.noteSavedProjectFile(path)
	if filepath.Base(path) == ".editorconfig" {
		dir := filepath.Dir(path)
		for _, tab := range m.tabs {
			if tab.doc.path != "" && gitPathWithin(dir, tab.doc.path) {
				tab.projectConfig = readEditorConfig(tab.doc.path)
				tab.applyEditorPreferences(m.editorPrefs)
			}
		}
	} else if t.projectConfigPath != path {
		t.projectConfig, t.projectConfigPath = readEditorConfig(path), path
		t.applyEditorPreferences(m.editorPrefs)
	}
	if m.ide != nil && strings.EqualFold(filepath.Base(path), "package.json") {
		if root := m.currentToolbarProject(); root != "" && gitPathWithin(root, path) {
			m.ide.projectType.root = ""
			m.ide.build.refresh, m.ide.build.nodeScripts.directory = true, ""
		}
	}
	m.rememberPath(path, false)
	if t.html.view != nil {
		m.refreshHTML(t)
	}
	if !automatic {
		m.status = uiText("已保存 ") + filepath.Base(path)
	}
}

func (m *editorApp) updateTextIO(c ui.C) {
	var completions []func()
	if len(m.textOpens) > 0 {
		job := m.textOpens[0]
		if file, err, done := job.request.Take(); done {
			m.textOpens[0] = nil
			m.textOpens = m.textOpens[1:]
			if err != nil {
				m.fail(fmt.Errorf(uiText("打开 %s 失败\n%w"), job.path, err))
			} else if !m.windowClosed {
				tab := m.tabAtPath(file.doc.path)
				if tab == nil {
					tab = m.openLoadedFileInTab(file, job.reuse)
				} else {
					m.activate(tab)
				}
				for _, complete := range job.complete {
					complete(tab)
				}
			}
		}
	}
	if len(m.textOpens) > 0 {
		ui.Effect(c.Part("open"), m.textOpens[0].request, 0)
	}
	for _, tab := range m.tabs {
		job := tab.savingText
		if job == nil {
			continue
		}
		ui.Effect(c.Part("save").KeyInt(tab.id), job.request, 0)
		if result, err, done := job.request.Take(); done {
			tab.savingText = nil
			doc := result.doc
			if err != nil {
				if errors.Is(err, errElevationCanceled) {
					m.status = uiText("已取消管理员保存，修改仍保留在编辑器中")
				} else if job.automatic {
					m.reportAutoSaveError(tab, job.path, err)
				} else {
					m.reportSaveError(tab, job.path, err)
				}
			} else {
				if result.formatted && tab.source.text == job.editor && tab.source.text.TrackEdits() == job.revision &&
					!tab.source.text.CompositionActive() {
					putFrontendFormatting(tab, doc.saved)
				}
				// Edits made during the write remain dirty against the saved snapshot.
				tab.doc.path, tab.doc.saved, tab.doc.diskHash = doc.path, doc.saved, doc.diskHash
				if job.doc.path != doc.path && tab.format() == "Markdown" {
					tab.refreshMarkdownImages()
				}
				if tab.doc.encoding == job.doc.encoding && tab.doc.bom == job.doc.bom && tab.doc.eol == job.doc.eol {
					tab.doc.eol, tab.doc.formatDirty = doc.eol, false
				}
				m.finishTextSave(tab, job.path, job.automatic)
				if result.formatError != nil {
					m.status = uiText("文件已保存，Prettier 格式化失败") + " · " + result.formatError.Error()
				}
			}
			if job.complete != nil {
				completions = append(completions, func() { job.complete(err == nil && !tab.modified()) })
			}
			if job.finished != nil {
				completions = append(completions, func() { job.finished(err) })
			}
		}
	}
	for _, complete := range completions {
		if m.post != nil {
			m.post(complete)
		} else {
			complete()
		}
	}
}
