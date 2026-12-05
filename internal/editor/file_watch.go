package editor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type diskChangeState struct {
	path                                                     string
	followRequested                                          bool
	pending, changed, missing, ignoredMissing, confirmReload bool
	ignored, digest                                          [32]byte
	problem                                                  string
	request                                                  *ui.EffectState[diskReadResult, int]
	action                                                   string
	before                                                   string
	beforeFormat                                             document
	beforeRevision                                           *largeEditRevision
	beforeResult                                             uint64
	beforeOffice                                             *officeDocument
	beforeOfficeRevision                                     int
	beforePage                                               int64
	refreshAt                                                time.Time
}
type diskReadResult struct {
	digest     [32]byte
	missing    bool
	reloaded   bool
	page       *largeTextPage
	lines      largeLineIndex
	followBase os.FileInfo
	file       openedEditorFile
	comparison *localHistoryComparison
}

func (m *editorApp) closeFileWatches() {
	for _, watch := range m.fileWatches {
		if watch != nil {
			watch.Close()
		}
	}
	m.fileWatches = nil
}

func watchedTextTab(tab *editorTab) bool {
	return tab != nil && tab.pendingText == nil && tab.protection == nil && tab.doc.path != "" && tab.office == nil && tab.picture == nil && tab.preview == nil
}

func (m *editorApp) updateFileWatches(c ui.C) {
	if m.windowClosed {
		return
	}
	if m.watchFiles {
		m.collectFileWatchChanges()
	}
	for _, tab := range m.tabs {
		s := tab.diskChange
		if tab.refreshSeconds > 0 && watchedTextTab(tab) && (s == nil || s.path != tab.doc.path) {
			s = &diskChangeState{path: tab.doc.path}
			tab.diskChange = s
		}
		if s == nil {
			continue
		}
		s.pending = s.pending || m.watchFiles && m.checkFiles && watchedTextTab(tab)
		if s.request != nil {
			if result, err, ready := s.request.Take(); ready {
				s.request = nil
				m.acceptDiskRead(tab, s, result, err)
				s.before, s.beforeFormat, s.beforeRevision, s.beforeOffice = "", document{}, nil, nil
			}
		}
		if tab.refreshSeconds > 0 && watchedTextTab(tab) {
			now := time.Now()
			if !now.Before(s.refreshAt) {
				s.refreshAt = now.Add(time.Duration(tab.refreshSeconds) * time.Second)
				if s.request == nil && !tab.modified() && !tab.hasResultDraft() {
					m.refreshFileFromDisk(tab, false)
				}
			}
			if canvas := c.Canvas(); canvas != nil {
				canvas.RequestFrameIn(max(time.Millisecond, time.Until(s.refreshAt)))
			}
		}
		if m.watchFiles && watchedTextTab(tab) && s.request == nil && s.pending && tab.savingText == nil && (tab.largeText == nil || !tab.largeText.busyEditing()) {
			action := "check"
			if s.followRequested || tab.largeText != nil && tab.largeText.following {
				action = "follow"
			}
			m.startDiskRead(tab, action)
		}
		if s.request != nil {
			ui.Effect(c.Part("read").KeyInt(tab.id), s.request, 0)
		}
	}
	m.checkFiles = false
}

var fileRefreshIntervals = []int{0, 1, 3, 5, 10, 30, 60}

func (m *editorApp) refreshFileFromDisk(tab *editorTab, manual bool) {
	if !watchedTextTab(tab) || tab.largeText != nil && tab.largeText.editing != nil {
		return
	}
	if tab.diskChange == nil || tab.diskChange.path != tab.doc.path {
		tab.diskChange = &diskChangeState{path: tab.doc.path}
	}
	if tab.hasResultDraft() {
		if manual {
			m.status = uiText("请先处理未保存的预览修改，再刷新文件")
		}
		return
	}
	if tab.modified() {
		if manual {
			tab.diskChange.confirmReload = true
			m.invalidator.Invalidate()
		}
		return
	}
	action := "refresh"
	if tab.largeText != nil {
		action = "refresh-page"
		if tab.largeText.following {
			action = "follow"
		}
	} else if manual {
		action = "reload"
	}
	if manual && tab.refreshSeconds > 0 {
		tab.diskChange.refreshAt = time.Now().Add(time.Duration(tab.refreshSeconds) * time.Second)
	}
	m.startDiskRead(tab, action)
}

func (m *editorApp) fileRefreshControls(c ui.C, tab *editorTab, blocked bool) {
	if !watchedTextTab(tab) || tab.largeText != nil && tab.largeText.editing != nil {
		return
	}
	if blocked {
		tab.refreshMenu = false
	}
	state := tab.diskChange
	ui.Row(c).Shrink(0).Gap(1).Items(ui.Center).Children(func() {
		if ui.Button(c.Part("refresh"), uiText("刷新文件")).Icon(refreshIcon).IconOnly().Ghost().Size(24, 24).
			Tooltip(uiText("从磁盘刷新文件")).Disabled(blocked).Clicked() {
			c.After(func() {
				if state := tab.diskChange; state != nil && state.request != nil {
					m.status = uiText("正在读取文件…")
					return
				}
				m.refreshFileFromDisk(tab, true)
			})
		}
		label, hint := uiText("自动刷新"), uiText("设置当前文件的自动刷新")
		on := tab.refreshSeconds > 0
		if on {
			hint = fmt.Sprintf(uiText("自动刷新间隔为 %d 秒"), tab.refreshSeconds)
			if tab.modified() || tab.hasResultDraft() {
				label, hint = uiText("暂停"), uiText("刷新已暂停")
			} else {
				remaining := time.Duration(tab.refreshSeconds) * time.Second
				if state != nil && !state.refreshAt.IsZero() {
					remaining = max(time.Millisecond, time.Until(state.refreshAt))
				}
				seconds := int((remaining-1)/time.Second) + 1
				label = fmt.Sprintf(uiText("%d 秒"), seconds)
				if canvas := c.Canvas(); canvas != nil {
					canvas.RequestFrameIn(max(time.Millisecond, remaining-time.Duration(seconds-1)*time.Second))
				}
			}
		}
		menu := ui.Button(c.Part("interval"), label).Icon(chevronDownIcon).Ghost().Height(24).FontSize(11).
			Tooltip(hint).Disabled(blocked)
		if on {
			menu.Secondary().Width(72).PadX(6)
		} else {
			menu.IconOnly().Size(19, 24)
		}
		if menu.Clicked() {
			tab.refreshMenu = !tab.refreshMenu
		}
		ui.Menu(c, menu, &tab.refreshMenu, func(items *ui.MenuItems) {
			for _, seconds := range fileRefreshIntervals {
				text := uiText("关闭自动刷新")
				if seconds > 0 {
					text = fmt.Sprintf(uiText("每 %d 秒刷新"), seconds)
				}
				if items.Item(text).Checked(tab.refreshSeconds == seconds).Clicked() {
					c.After(func() {
						tab.refreshSeconds = seconds
						if tab.diskChange != nil {
							tab.diskChange.refreshAt = time.Now().Add(time.Duration(seconds) * time.Second)
						}
						m.invalidator.Invalidate()
					})
				}
			}
		})
	})
}

func (m *editorApp) collectFileWatchChanges() {
	if m.fileWatches == nil {
		m.fileWatches = map[string]*app.DirectoryWatch{}
	}
	directories := map[string]bool{}
	for _, tab := range m.tabs {
		if !watchedTextTab(tab) {
			continue
		}
		if tab.diskChange == nil || tab.diskChange.path != tab.doc.path {
			tab.diskChange = &diskChangeState{path: tab.doc.path, pending: true}
		}
		directory := filepath.Dir(tab.doc.path)
		directories[directory] = true
		if _, exists := m.fileWatches[directory]; !exists || m.checkFiles && m.fileWatches[directory] == nil {
			watch, _ := app.WatchDirectory(directory, m.invalidator.Invalidate)
			m.fileWatches[directory] = watch // Retry unavailable directories on activation, not on every frame.
		}
	}
	for directory, watch := range m.fileWatches {
		if !directories[directory] {
			if watch != nil {
				watch.Close()
			}
			delete(m.fileWatches, directory)
			continue
		}
		if watch == nil {
			continue
		}
		changes := watch.Changes(nil)
		if !changes.Resync && len(changes.Names) == 0 {
			continue
		}
		for _, tab := range m.tabs {
			if tab.diskChange == nil || filepath.Dir(tab.doc.path) != directory {
				continue
			}
			changed := changes.Resync
			for _, name := range changes.Names {
				if strings.EqualFold(name, filepath.Base(tab.doc.path)) {
					changed = true
					break
				}
			}
			tab.diskChange.pending = tab.diskChange.pending || changed
		}
		if changes.Resync {
			watch.Close()
			m.fileWatches[directory] = nil
		}
	}
}

func inspectDiskFile(ctx context.Context, path string) (diskReadResult, error) {
	file, err := openSharedTextFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return diskReadResult{missing: true}, nil
	}
	if err != nil {
		return diskReadResult{}, err
	}
	defer file.Close()
	digest := sha256.New()
	_, err = io.Copy(digest, largeEditContextReader{ctx: ctx, Reader: file})
	result := diskReadResult{}
	copy(result.digest[:], digest.Sum(nil))
	return result, err
}

func (m *editorApp) startDiskRead(tab *editorTab, action string) {
	officeReload := action == "reload-save-conflict" && tab.office != nil
	if !watchedTextTab(tab) && !officeReload || tab.jsonComposing() || tab.savingText != nil ||
		tab.largeText != nil && tab.largeText.busyEditing() {
		return
	}
	if tab.diskChange == nil {
		tab.diskChange = &diskChangeState{path: tab.doc.path}
	}
	s := tab.diskChange
	if s.request != nil && action != "reload-save-conflict" && (s.action != "check" || action != "compare") {
		return
	}
	s.pending, s.action, s.problem = false, action, ""
	s.before, s.beforeFormat = tab.source.text.CommittedString(), tab.doc
	s.beforeRevision, s.beforeOffice = nil, nil
	if action == "reload-save-conflict" {
		s.beforeResult = tab.result.text.TrackEdits()
		if tab.office != nil {
			s.beforeOffice, s.beforeOfficeRevision = tab.office, tab.office.revision
		}
	}
	path, enc, large, ignored := tab.doc.path, tab.doc.encoding, tab.largeText, s.ignored
	var largeFile os.FileInfo
	var largeLines largeLineIndex
	var revision *largeEditRevision
	if large != nil {
		largeFile = large.file
		largeLines = large.lines
		s.beforePage = large.index
		if large.editing != nil {
			revision = large.editing.revision
			s.beforeRevision = revision
		}
	}
	current := tab.doc
	current.saved = s.before
	var history *localHistoryStore
	autoReload := (action == "refresh" || m.ide != nil && action == "check" && tab.autoSaveDocument()) &&
		!tab.modified() && !tab.hasResultDraft()
	if autoReload {
		history = m.documentHistory()
	}
	pageIndex := s.beforePage
	s.request = ui.NewEffect[diskReadResult, int](func(ctx context.Context) (diskReadResult, error) {
		switch action {
		case "refresh-page":
			page, err := readLargeTextPage(path, pageIndex, -1, "", enc)
			return diskReadResult{page: &page, missing: errors.Is(err, os.ErrNotExist)}, err
		case "follow":
			page, lines, err := readLargeLogTail(ctx, path, enc, largeLines)
			return diskReadResult{page: &page, lines: lines, followBase: largeLines.file, missing: errors.Is(err, os.ErrNotExist)}, err
		case "reload", "reload-save-conflict":
			file, err := readEditorFile(path, enc)
			return diskReadResult{file: file}, err
		case "compare":
			doc, err := readHistoryCurrentFile(ctx, path)
			if err != nil {
				return diskReadResult{}, err
			}
			if revision != nil {
				if revision.size > localHistoryFileSizeLimit {
					return diskReadResult{}, errHistoryCompareBytes
				}
				current.saved, err = revision.read(0, revision.size)
				if err != nil {
					return diskReadResult{}, err
				}
				if current.eol != "混合" {
					current.saved = strings.ReplaceAll(current.saved, "\r\n", "\n")
				}
			}
			if err := historyCompareSize(current.saved); err != nil {
				return diskReadResult{}, err
			}
			comparison := &localHistoryComparison{old: doc, current: current, fromEditor: true}
			comparison.compareLines()
			return diskReadResult{comparison: comparison}, ctx.Err()
		default:
			if large != nil {
				info, err := os.Stat(path)
				if errors.Is(err, os.ErrNotExist) {
					return diskReadResult{missing: true}, nil
				}
				if err != nil {
					return diskReadResult{}, err
				}
				// Large-file browsing checks metadata; no full-file hashing on each append.
				if sameTextFile(largeFile, info) {
					return diskReadResult{}, nil
				}
				return diskReadResult{digest: sha256.Sum256([]byte(info.ModTime().String() + historySize(info.Size())))}, nil
			}
			result, err := inspectDiskFile(ctx, path)
			if err != nil || !autoReload || result.missing || result.digest == current.diskHash || result.digest == ignored {
				return result, err
			}
			file, err := readEditorFile(path, enc)
			if err != nil || file.protected || file.office != nil || file.preview != nil || file.picture != nil {
				return result, nil
			}
			if file.largeText == nil && file.doc.diskHash == current.diskHash {
				result.digest = current.diskHash
				return result, nil
			}
			if history != nil && ctx.Err() == nil {
				history.noteProblem(history.recordExternalChange(ctx, current))
			}
			result.file, result.reloaded = file, true
			return result, ctx.Err()
		}
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) acceptDiskRead(tab *editorTab, s *diskChangeState, result diskReadResult, err error) {
	if !m.hasTab(tab) || s != tab.diskChange || s.path != tab.doc.path {
		return
	}
	if err != nil {
		if s.action == "follow" && tab.largeText == nil {
			s.followRequested = false
		}
		s.problem = uiText("无法读取磁盘文件：") + err.Error()
		if s.action == "reload-save-conflict" || s.action == "compare" {
			m.fail(errors.New(s.problem))
		}
		return
	}
	if (s.action == "check" || s.action == "refresh") && result.reloaded {
		s.digest, s.missing, s.changed = result.digest, false, true
		if tab.modified() || tab.hasResultDraft() {
			return
		}
		s.action = "reload-external"
	}
	switch s.action {
	case "refresh-page":
		if tab.largeText != nil && tab.largeText.editing == nil && !tab.largeText.following && tab.largeText.index == s.beforePage && tab.doc == s.beforeFormat {
			if sameTextFile(tab.largeText.file, result.page.file) {
				return
			}
			caret, scroll := tab.source.text.Caret(), &gfx.Point{X: tab.source.view.Code.ScrollX(), Y: tab.source.view.Code.ScrollY()}
			tab.applyLargeTextPage(*result.page)
			tab.source.text.MoveTo(min(caret, tab.source.text.RuneCount()), false)
			tab.source.restoreScroll = scroll
			s.changed, s.missing = false, false
		}
	case "compare":
		m.openTextComparison(*result.comparison, tab, tab.tabTitle()+" · 磁盘内容")
	case "reload", "reload-save-conflict", "reload-external":
		if result.file.protected {
			s.problem = uiText("磁盘上的文件已变为受保护文件，请重新打开。")
			return
		}
		var revision *largeEditRevision
		if tab.largeText != nil && tab.largeText.editing != nil {
			revision = tab.largeText.editing.revision
		}
		resultChanged := tab.hasResultDraft()
		if s.action == "reload-save-conflict" {
			resultChanged = s.beforeResult != tab.result.text.TrackEdits()
		}
		if tab.source.text.CommittedString() != s.before || tab.doc != s.beforeFormat || resultChanged || tab.jsonComposing() ||
			revision != s.beforeRevision || tab.savingText != nil || tab.largeText != nil && tab.largeText.busyEditing() ||
			tab.office != s.beforeOffice || tab.office != nil && (tab.office.revision != s.beforeOfficeRevision || tab.office.pending != nil) {
			s.problem = uiText("读取期间编辑内容发生变化，请确认后重新读取。")
			if s.action == "reload-save-conflict" {
				m.fail(errors.New(s.problem))
			}
			return
		}
		caret := tab.source.text.Caret()
		if s.action == "reload" && !tab.modified() && tab.largeText == nil && result.file.largeText == nil &&
			result.file.doc.diskHash == tab.doc.diskHash {
			s.changed, s.missing, s.confirmReload, s.problem = false, false, false, ""
			return
		}
		if s.action != "reload-save-conflict" && result.file.largeText == nil && tab.source.restoreScroll == nil {
			tab.source.restoreScroll = &gfx.Point{X: tab.source.view.Code.ScrollX(), Y: tab.source.view.Code.ScrollY()}
		}
		tab.doc = result.file.doc
		tab.source.setResult(tab.doc.saved)
		if tab.office != nil {
			tab.office.close()
			tab.office = result.file.office
		}
		wasLarge := tab.largeText != nil
		if wasLarge {
			tab.largeText.close()
			tab.largeText = nil
		}
		if result.file.largeText != nil {
			tab.startLargeText(*result.file.largeText)
			if revision != nil {
				m.startLargeTextEdit(tab, tab.doc.encoding)
			}
		} else if wasLarge {
			tab.source.readOnly, tab.source.view.Snapshot.ReadOnly = false, false
			tab.source.view.Pointer, tab.source.view.Scroll = tab.source.pointer, nil
			tab.applyEditorPreferences(m.editorPrefs)
		}
		tab.source.text.MoveTo(min(caret, tab.source.text.RuneCount()), false)
		if s.action == "reload-save-conflict" {
			tab.result.setResult("")
			tab.resultOutput = ""
		}
		tab.resultReady, tab.resultDraft, tab.diffReady = false, false, false
		s.changed, s.missing, s.confirmReload, s.ignoredMissing = false, false, false, false
		if s.action != "reload-external" {
			m.status = uiText("已重新读取 ") + filepath.Base(tab.doc.path)
		} else if tab.html.view != nil {
			m.refreshHTML(tab)
		}
		s.ignored, s.problem = [32]byte{}, ""
	case "follow":
		if s.followRequested {
			s.followRequested = false
			if tab.source.text.CommittedString() != s.before || tab.doc != s.beforeFormat || tab.source.text.CompositionActive() {
				s.problem = uiText("读取期间编辑内容变化，未开启日志跟随")
				return
			}
			if tab.largeText == nil {
				tab.startLargeText(*result.page)
				tab.doc.saved = ""
			}
			tab.largeText.following = true
			tab.largeText.search, tab.largeText.allMatches = nil, nil
		}
		if tab.largeText == nil || !tab.largeText.following {
			return
		}
		previousLines := tab.largeText.lines
		tab.applyLargeTextPage(*result.page)
		if result.lines.file != nil {
			tab.largeText.lines = result.lines
			tab.largeText.indexError = ""
		} else if previousLines.tail != nil && !sameTextFile(previousLines.file, result.followBase) &&
			growingLargeLog(previousLines.file, result.page.file) {
			// A background seed completed after this read started.
			tab.largeText.lines = previousLines
			s.pending = true
		}
		tab.source.text.MoveTo(tab.source.text.RuneCount(), false)
		tab.source.view.Code.Reveal(len(result.page.value))
		s.changed, s.problem = false, ""
	default:
		s.digest, s.missing = result.digest, result.missing
		if !result.missing {
			s.ignoredMissing = false
		}
		s.changed = result.missing && !s.ignoredMissing || !result.missing && result.digest != tab.doc.diskHash && result.digest != s.ignored
	}
}

func (m *editorApp) toggleLogFollow(tab *editorTab) {
	if !watchedTextTab(tab) || tab.modified() || tab.hasResultDraft() || tab.source.text.CompositionActive() {
		m.status = uiText("请先保存文件，再跟随日志")
		return
	}
	if tab.diskChange != nil && tab.diskChange.followRequested {
		tab.diskChange.followRequested = false
		m.status = uiText("已暂停跟随")
		return
	}
	if tab.largeText != nil && tab.largeText.following {
		tab.largeText.following = false
		m.status = uiText("已暂停跟随")
		return
	}
	if tab.largeText != nil && (tab.largeText.editing != nil || tab.largeText.busyEditing()) {
		m.status = uiText("请先退出完整编辑模式")
		return
	}
	if tab.largeText != nil {
		tab.largeText.pageTurn = nil
	}
	if tab.diskChange == nil {
		tab.diskChange = &diskChangeState{path: tab.doc.path}
	}
	tab.diskChange.followRequested = true
	m.startDiskRead(tab, "follow")
	if tab.diskChange != nil {
		tab.diskChange.pending = true
	}
	m.status = uiText("正在跟随日志 · 向上翻页暂停")
}

func (m *editorApp) fileChangeBar(c ui.C, tab *editorTab, blocked bool) {
	s := tab.diskChange
	if s == nil || !s.changed && !s.confirmReload && s.problem == "" {
		return
	}
	ink, surface := m.diskWarningColors()
	ui.Column(c).FillWidth().Shrink(0).MarginX(5).MarginY(4).Pad(8).Gap(5).Radius(9).
		Background(surface).Border(1, ink).Children(func() {
		message := "磁盘文件已变化，编辑内容已保留"
		if s.missing {
			message = "磁盘文件已删除或移动，编辑内容已保留"
		}
		if s.problem != "" {
			message = s.problem
		}
		if s.confirmReload {
			message = "重新读取会替换未保存内容，确认继续？"
		}
		ui.Row(c).FillWidth().Gap(7).Items(ui.Center).Children(func() {
			ui.Icon(c, diskWarningIcon).Size(17, 17).Shrink(0).Color(ink)
			ui.Wrap(c, uiText(message)).FontSize(13).Bold().Color(ink).Grow(1).MinWidth(0)
		})
		ui.Flow(c).FillWidth().Gap(5).LineGap(4).Items(ui.Center).Justify(ui.End).Children(func() {
			busy := blocked || s.request != nil || tab.source.text.CompositionActive() || m.macro != nil
			if ui.Button(c, uiText("比对磁盘内容")).Ghost().FontSize(12).Height(28).Disabled(busy || s.missing || !historyEditableTab(tab)).Clicked() {
				c.After(func() { m.startDiskRead(tab, "compare") })
			}
			label := "重新读取"
			if s.confirmReload {
				label = "确认重新读取"
			}
			if ui.Button(c, uiText(label)).Outline().FontSize(12).Height(28).Disabled(busy || s.missing || tab.hasResultDraft() || tab.largeText != nil && tab.largeText.editing != nil).Clicked() {
				c.After(func() {
					if tab.modified() && !s.confirmReload {
						s.confirmReload = true
						return
					}
					m.startDiskRead(tab, "reload")
				})
			}
			if ui.Button(c, uiText("保留编辑内容")).Ghost().FontSize(12).Height(28).Disabled(busy).Clicked() {
				c.After(func() {
					s.ignored, s.ignoredMissing = s.digest, s.missing
					s.changed, s.confirmReload, s.problem = false, false, ""
				})
			}
		})
	})
}

func (m *editorApp) fileStatus(tab *editorTab, label string, color gfx.Color) (string, gfx.Color) {
	if tab.diskChange == nil || !tab.diskChange.changed {
		return label, color
	}
	ink, _ := m.diskWarningColors()
	return uiText("磁盘文件已变化"), ink
}
