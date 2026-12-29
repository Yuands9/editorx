package editor

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type recoveryRecord struct {
	path, label     string
	info            os.FileInfo
	damaged         bool
	unavailableText bool
	hasOriginal     bool
}

func recoveryRecordOwner(name string) (string, bool) {
	stem, ok := strings.CutSuffix(name, ".recovery.json")
	if !ok {
		return "", false
	}
	owner, digest, ok := strings.Cut(stem, "-")
	if !ok {
		return "", false
	}
	if _, ok := historyDigest(owner); !ok {
		return "", false
	}
	if _, ok := historyDigest(digest); !ok {
		return "", false
	}
	return owner, true
}

func inspectRecoveryRecord(ctx context.Context, folder, name string, info os.FileInfo) (recoveryRecord, bool) {
	if _, ok := recoveryRecordOwner(name); !ok || !info.Mode().IsRegular() {
		return recoveryRecord{}, false
	}
	record := recoveryRecord{path: filepath.Join(folder, name), info: info}
	_, tab, err := record.read()
	if err != nil {
		if errors.Is(err, errFileProtected) {
			return recoveryRecord{}, false
		}
		record.label, record.damaged = uiText("损坏的恢复索引"), true
		return record, true
	}
	record.label = tab.Name
	if tab.DisplayName != "" {
		record.label = tab.DisplayName
	}
	if tab.Path != "" {
		record.label = tab.Path
		record.hasOriginal = true
	}
	if tab.SourceText != nil {
		record.unavailableText = record.readBody(ctx, tab, io.Discard) != nil
	}
	return record, true
}

func (record recoveryRecord) readBody(ctx context.Context, tab tabSession, out io.Writer) error {
	ref := tab.SourceText
	if ref == nil {
		_, err := io.WriteString(out, tab.Source.Content)
		return err
	}
	if _, ok := historyDigest(ref.Digest); !ok {
		return os.ErrInvalid
	}
	folder := filepath.Dir(record.path)
	info, err := os.Lstat(filepath.Join(folder, ref.filename(tab.Path)))
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return os.ErrInvalid
	}
	_, err = ref.readIntoContext(ctx, folder, tab.Path, out)
	return err
}

func (record recoveryRecord) checkExportDestination(destination, original string) error {
	refuse := errors.New(uiText("请选择其他位置，避免覆盖原文件或恢复记录"))
	destination, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	folder := filepath.Dir(record.path)
	if gitPathWithin(folder, destination) {
		return refuse
	}
	resolved, err := filepath.EvalSymlinks(destination)
	if errors.Is(err, os.ErrNotExist) {
		parent, err := filepath.EvalSymlinks(filepath.Dir(destination))
		if err != nil {
			return err
		}
		resolved = filepath.Join(protectedPathID(parent), filepath.Base(destination))
	} else if err != nil {
		return err
	}
	if gitPathWithin(protectedPathID(folder), protectedPathID(resolved)) {
		return refuse
	}
	if original != "" {
		if editorPathsEqual(original, destination) || protectedPathID(original) == protectedPathID(resolved) {
			return refuse
		}
		originalInfo, originalErr := os.Stat(original)
		destinationInfo, destinationErr := os.Stat(resolved)
		if originalErr == nil && destinationErr == nil && os.SameFile(originalInfo, destinationInfo) {
			return refuse
		}
	} else if record.damaged {
		// The filename still carries the original path identity even if the receipt cannot be decoded.
		owner, _ := recoveryRecordOwner(filepath.Base(record.path))
		if owner == localHistoryFileID(destination) || owner == localHistoryFileID(resolved) {
			return refuse
		}
	}
	return nil
}

func (record recoveryRecord) exportText(ctx context.Context, destination string) error {
	_, tab, err := record.read()
	if err != nil {
		return err
	}
	if err := record.checkExportDestination(destination, tab.Path); err != nil {
		return err
	}
	return writeFileAtomically(destination, func(out io.Writer) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := record.readBody(ctx, tab, out); err != nil {
			return err
		}
		return ctx.Err()
	})
}

// Export and removal must operate on the same entry the storage page displayed.
func (record recoveryRecord) verify() error {
	resolved, err := filepath.EvalSymlinks(record.path)
	if err != nil {
		return err
	}
	if !editorPathsEqual(resolved, record.path) || !sessionFileUnchanged(record.path, record.info) {
		return errors.New(uiText("恢复记录已变化，请重新扫描"))
	}
	return nil
}

func (record recoveryRecord) read() ([]byte, tabSession, error) {
	var tab tabSession
	if err := record.verify(); err != nil {
		return nil, tab, err
	}
	raw, err := os.ReadFile(record.path)
	if err != nil {
		return nil, tab, err
	}
	tab, err = decodeRecoveryRecord(filepath.Base(record.path), raw)
	if err != nil {
		return nil, tab, err
	}
	return raw, tab, nil
}

func decodeRecoveryRecord(name string, raw []byte) (tabSession, error) {
	var tab tabSession
	if err := json.Unmarshal(raw, &tab); err != nil {
		return tabSession{}, err
	}
	expected := fmt.Sprintf("%s-%x.recovery.json", localHistoryFileID(tab.Path), sha256.Sum256(raw))
	if tab.Protected || tab.Path != "" && registeredProtectedPath(tab.Path) {
		return tabSession{}, errFileProtected
	}
	if expected != name {
		return tabSession{}, os.ErrInvalid
	}
	return tab, nil
}

func (record recoveryRecord) export(destination string) error {
	folder := filepath.Dir(record.path)
	var tab tabSession
	var raw []byte
	var err error
	if record.damaged {
		if err := record.verify(); err != nil {
			return err
		}
		raw, err = os.ReadFile(record.path)
		if err == nil {
			if _, check := decodeRecoveryRecord(filepath.Base(record.path), raw); errors.Is(check, errFileProtected) {
				return check
			}
		}
	} else {
		raw, tab, err = record.read()
	}
	if err != nil {
		return err
	}
	if err := record.checkExportDestination(destination, tab.Path); err != nil {
		return err
	}
	return writeFileAtomically(destination, func(out io.Writer) error {
		archive := zip.NewWriter(out)
		entry, err := archive.Create(filepath.Base(record.path))
		if err != nil {
			return err
		}
		if _, err = entry.Write(raw); err != nil {
			return err
		}
		if record.damaged {
			return archive.Close()
		}
		if tab.SourceText == nil {
			draft, err := archive.Create("draft.txt")
			if err != nil {
				return err
			}
			if _, err = io.WriteString(draft, tab.Source.Content); err != nil {
				return err
			}
		}
		// Preserve damaged bytes too. Missing bodies must not prevent exporting the index.
		for _, field := range tab.textFields() {
			ref := *field.ref
			if ref == nil {
				continue
			}
			if _, ok := historyDigest(ref.Digest); !ok {
				continue
			}
			name := ref.filename(tab.Path)
			path := filepath.Join(folder, name)
			info, err := os.Lstat(path)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				continue
			}
			input, err := os.Open(path)
			if err != nil {
				return err
			}
			defer input.Close()
			body, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
			if err != nil {
				return err
			}
			if _, err = io.Copy(body, input); err != nil {
				return err
			}
		}
		return archive.Close()
	})
}

func (m *editorApp) recoveryNoticeView(c ui.C, t *editorTab, blocked bool) {
	ui.Column(c).FillWidth().FillHeight().Justify(ui.Center).Items(ui.Center).PadX(20).Gap(12).Children(func() {
		ui.Text(c, t.displayName).Bold().FontSize(17).Ellipsis()
		ui.Wrap(c, uiText("正文无法恢复。你可以导出原记录和现有的正文副本，关闭提示不会删除记录。")).Muted()
		if ui.Button(c.Part("records"), uiText("管理恢复记录")).Icon(folderOpenIcon).Disabled(blocked).Clicked() {
			c.After(m.openRecoveryCenter)
		}
		if ui.Button(c.Part("close"), uiText("关闭提示")).Ghost().Disabled(blocked).Clicked() {
			c.After(func() { m.closeTab(t) })
		}
	})
}

func (m *editorApp) openRecoveryCenter() {
	var saveErr error
	if m.store != nil {
		saveErr = m.store.save()
	}
	m.showSettings(settingsStorage)
	state := &m.appSettings.history.overview
	state.manageRecoveries = true
	state.startScan(m.dataDirectory, false)
	if saveErr != nil {
		state.problem = fmt.Sprintf(uiText("无法保存最新会话，仍可查看已有的恢复记录：%s"), saveErr)
	}
}

type recoveryDraft struct {
	name, value, eol string
	comparison       *localHistoryComparison
}

func (record recoveryRecord) loadDraft(ctx context.Context, compare bool) (recoveryDraft, error) {
	_, tab, err := record.read()
	if err != nil {
		return recoveryDraft{}, err
	}
	draft := recoveryDraft{name: tab.Name, value: tab.Source.Content, eol: tab.EOL}
	if ref := tab.SourceText; ref != nil {
		if ref.Size > localHistoryFileSizeLimit {
			return draft, errHistoryCompareBytes
		}
		var value strings.Builder
		if err := record.readBody(ctx, tab, &value); err != nil {
			return draft, err
		}
		draft.value = value.String()
	}
	if err := historyCompareSize(draft.value); err != nil {
		return draft, err
	}
	if compare {
		if tab.Path == "" {
			return draft, errors.New(uiText("这份草稿没有原文件，可以先打开副本"))
		}
		original, err := readHistoryCurrentFile(ctx, tab.Path)
		if err != nil {
			return draft, err
		}
		comparison := &localHistoryComparison{old: original, current: document{saved: draft.value, eol: draft.eol}, fromEditor: true}
		comparison.compareLines()
		draft.comparison = comparison
	}
	return draft, ctx.Err()
}

func (m *editorApp) chooseRecoveryExport(state *storageOverview, record recoveryRecord, textOnly bool) {
	title, extension := "导出副本", ".zip"
	if textOnly {
		title, extension = "另存恢复正文", filepath.Ext(record.label)
		if extension == "" {
			extension = ".txt"
		}
	}
	suggested := "EditorX-recovery-" + record.info.ModTime().Format("20060102-150405") + extension
	path, err := app.SaveFile(app.SaveFileOptions{Title: uiText(title), SuggestedName: suggested, DefaultExtension: strings.TrimPrefix(extension, ".")})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	state.problem, state.notice = "", ""
	if err == nil && m.savePathInUse(nil, path) {
		err = errors.New(uiText("另存目标已在编辑器中打开，请选择其他位置"))
	}
	if err != nil {
		state.problem = err.Error()
		return
	}
	state.exportRecovery = ui.NewEffect[struct{}, int](func(ctx context.Context) (struct{}, error) {
		if textOnly {
			return struct{}{}, record.exportText(ctx, path)
		}
		return struct{}{}, record.export(path)
	})
}

func (m *editorApp) liveRecoveryDrafts() []*editorTab {
	var result []*editorTab
	for _, tab := range m.tabs {
		if tab.protection == nil && !tab.recoveryNotice && tab.modified() {
			result = append(result, tab)
		}
	}
	slices.SortStableFunc(result, func(a, b *editorTab) int {
		if a.lastActivated > b.lastActivated {
			return -1
		}
		if a.lastActivated < b.lastActivated {
			return 1
		}
		return 0
	})
	return result
}

func (m *editorApp) recoveryStorage(c ui.C, state *storageOverview) {
	if settingsAction(c.Part("back"), uiText("返回存储管理")).Icon(chevronLeftIcon).Clicked() {
		c.After(func() { state.manageRecoveries, state.removeRecovery = false, "" })
	}
	drafts := m.liveRecoveryDrafts()
	available := 0
	for _, record := range state.recoveries {
		if !record.damaged && !record.unavailableText {
			available++
		}
	}
	ui.Text(c.Part("title"), uiText("草稿与恢复记录")).Bold().FontSize(20)
	if m.recoverySummary != "" {
		ui.Wrap(c.Part("restore-summary"), m.recoverySummary).FillWidth().Muted().FontSize(12)
	}
	ui.Text(c.Part("summary"), fmt.Sprintf(uiText("%d 个正在编辑的草稿 · %d 条可用记录 · %d 条异常记录"),
		len(drafts), available, len(state.recoveries)-available)).Muted()
	ui.Row(c.Part("filters")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		search := ui.TextField(c.Part("query"), &state.recoveryQuery, uiText("搜索草稿与恢复记录"), uiText("搜索文件名或路径")).Grow(1).Height(32)
		filter := ui.Select(c.Part("filter"), &state.recoveryFilter, []string{"", "drafts", "ready", "problem"}, func(value string) string {
			switch value {
			case "drafts":
				return uiText("正在编辑")
			case "ready":
				return uiText("可用记录")
			case "problem":
				return uiText("异常记录")
			default:
				return uiText("全部")
			}
		}).Width(116).Height(32)
		if search.Changed() || filter.Changed() {
			state.removeRecovery, state.recoveryMenu = "", ""
		}
		if ui.Button(c.Part("refresh"), uiText("刷新记录")).Ghost().Height(32).Disabled(state.request != nil).Clicked() {
			c.After(func() { state.startScan(m.dataDirectory, false) })
		}
	})
	if state.loadingRecovery != nil {
		ui.Effect(c.Part("load-draft"), state.loadingRecovery, 0)
		if draft, err, ready := state.loadingRecovery.Take(); ready {
			state.loadingRecovery = nil
			if err != nil {
				state.problem = err.Error()
			} else {
				c.After(func() {
					if !m.appSettings.open || !state.manageRecoveries {
						return
					}
					m.closeSettings()
					tab := m.addTab(document{eol: draft.eol}, m.untitledName(filepath.Ext(draft.name)))
					tab.displayName = uiText("恢复副本") + " · " + draft.name
					tab.source.replace(draft.value)
					if draft.value == "" {
						tab.doc.formatDirty = true
					}
					if draft.comparison != nil {
						m.openTextComparison(*draft.comparison, tab, uiText("当前磁盘文件"))
					}
				})
			}
		}
	}
	if state.exportRecovery != nil {
		ui.Effect(c.Part("export-draft"), state.exportRecovery, 0)
		if _, err, ready := state.exportRecovery.Take(); ready {
			state.exportRecovery = nil
			if err != nil {
				state.problem = err.Error()
			} else {
				state.notice = uiText("已导出恢复记录")
			}
		}
	}
	if state.loadingRecovery != nil || state.exportRecovery != nil {
		ui.Text(c.Part("busy"), uiText("正在读取或导出恢复记录…")).Muted()
	}
	if state.notice != "" {
		ui.Text(c, state.notice).Color(m.theme.Success)
	}
	if state.problem != "" {
		ui.Wrap(c, state.problem).Color(m.theme.Danger)
	}
	query := strings.ToLower(strings.TrimSpace(state.recoveryQuery.Text()))
	found := 0
	if state.recoveryFilter == "" || state.recoveryFilter == "drafts" {
		for _, tab := range drafts {
			if !strings.Contains(strings.ToLower(tab.title()+" "+tab.doc.path), query) {
				continue
			}
			found++
			if found > 6 {
				continue
			}
			part := c.Part("live-draft").KeyInt(tab.id)
			detail := compactRecentPath(tab.doc.path)
			if detail == "" {
				detail = uiText("未命名草稿")
			}
			m.applicationSetting(part, tab.title(), detail, func() {
				if settingsAction(part.Part("jump"), uiText("转到草稿")).Clicked() {
					c.After(func() {
						m.closeSettings()
						m.activate(tab)
						m.focusActiveSource()
					})
				}
			})
		}
		if found > 6 {
			if ui.Button(c.Part("drafts"), fmt.Sprintf(uiText("查看全部 %d 个匹配草稿"), found)).Ghost().Clicked() {
				c.After(func() {
					m.closeSettings()
					m.openTabPalette()
					m.palette.dirtyOnly = true
					m.palette.query.SetText(query)
				})
			}
		}
	}
	if state.recoveryFilter != "drafts" {
		if state.request != nil {
			ui.Text(c.Part("scanning"), uiText("正在扫描恢复记录…")).Muted()
			return
		}
		for _, record := range state.recoveries {
			problem := record.damaged || record.unavailableText
			if state.recoveryFilter == "ready" && problem || state.recoveryFilter == "problem" && !problem ||
				!strings.Contains(strings.ToLower(record.label+" "+record.path), query) {
				continue
			}
			found++
			m.recoveryRecordRow(c.Part("record").Key(record.path), state, record)
		}
	}
	if found == 0 {
		ui.Text(c.Part("nothing"), uiText("没有匹配的草稿或恢复记录")).Muted()
	}
}

func (m *editorApp) recoveryRecordRow(c ui.C, state *storageOverview, record recoveryRecord) {
	detail := record.info.ModTime().Format(time.DateTime) + " · " + historySize(record.info.Size())
	if record.damaged {
		detail += " · " + uiText("索引损坏，可导出原记录")
	} else if record.unavailableText {
		detail += " · " + uiText("正文不可用，可导出现有记录")
	}
	busy := state.loadingRecovery != nil || state.exportRecovery != nil
	usable := !record.damaged && !record.unavailableText
	load := func(compare bool) {
		state.problem = ""
		state.loadingRecovery = ui.NewEffect[recoveryDraft, int](func(ctx context.Context) (recoveryDraft, error) {
			return record.loadDraft(ctx, compare)
		})
	}
	m.applicationSetting(c, record.label, detail, func() {
		if state.removeRecovery == record.path {
			if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
				state.removeRecovery = ""
			}
			if ui.Button(c.Part("confirm"), uiText("确认移到回收站")).Destructive().Disabled(busy).Clicked() {
				c.After(func() {
					state.removeRecovery = ""
					err := record.verify()
					if err == nil {
						err = recycleProjectEntry(record.path)
					}
					if err != nil {
						state.problem = err.Error()
						return
					}
					state.startScan(m.dataDirectory, false)
				})
			}
			return
		}
		if usable {
			if settingsAction(c.Part("preview"), uiText("打开草稿副本")).Disabled(busy).Clicked() {
				load(false)
			}
		} else if settingsAction(c.Part("fallback-export"), uiText("导出副本")).Disabled(busy).Clicked() {
			c.After(func() { m.chooseRecoveryExport(state, record, false) })
		}
		open := state.recoveryMenu == record.path
		button := settingsAction(c.Part("actions"), uiText("更多")).Icon(chevronDownIcon).Disabled(busy)
		if button.Clicked() {
			open = !open
		}
		ui.Menu(c, button, &open, func(menu *ui.MenuItems) {
			if menu.Item(uiText("另存恢复正文")).Disabled(!usable).Clicked() {
				c.After(func() { m.chooseRecoveryExport(state, record, true) })
			}
			if menu.Item(uiText("与原文件对比")).Disabled(!usable || !record.hasOriginal).Clicked() {
				load(true)
			}
			if menu.Item(uiText("导出恢复 ZIP")).Clicked() {
				c.After(func() { m.chooseRecoveryExport(state, record, false) })
			}
			if menu.Item(uiText("打开目录")).Icon(folderOpenIcon).Clicked() {
				c.After(func() { m.openExplorerFolder(filepath.Dir(record.path)) })
			}
			if menu.Item(uiText("移除…")).Clicked() {
				state.removeRecovery = record.path
			}
		})
		if open {
			state.recoveryMenu = record.path
		} else if state.recoveryMenu == record.path {
			state.recoveryMenu = ""
		}
	})
}
