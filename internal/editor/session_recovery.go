package editor

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type recoveryRecord struct {
	path, label string
	info        os.FileInfo
}

func inspectRecoveryRecord(directory, folder, name string, info os.FileInfo) (recoveryRecord, bool) {
	stem, ok := strings.CutSuffix(name, ".recovery.json")
	if !ok || !info.Mode().IsRegular() {
		return recoveryRecord{}, false
	}
	owner, digest, ok := strings.Cut(stem, "-")
	if !ok {
		return recoveryRecord{}, false
	}
	if _, ok := historyDigest(owner); !ok {
		return recoveryRecord{}, false
	}
	if _, ok := historyDigest(digest); !ok {
		return recoveryRecord{}, false
	}
	record := recoveryRecord{path: filepath.Join(directory, folder, name), info: info}
	_, tab, err := record.read()
	if err != nil {
		return recoveryRecord{}, false
	}
	record.label = tab.Name
	if tab.DisplayName != "" {
		record.label = tab.DisplayName
	}
	if tab.Path != "" {
		record.label = tab.Path
	}
	return record, true
}

// Export and removal must operate on the same entry the storage page displayed.
func (record recoveryRecord) read() ([]byte, tabSession, error) {
	var tab tabSession
	resolved, err := filepath.EvalSymlinks(record.path)
	if err != nil {
		return nil, tab, err
	}
	if !editorPathsEqual(resolved, record.path) || !sessionFileUnchanged(record.path, record.info) {
		return nil, tab, errors.New(uiText("恢复记录已变化，请重新扫描"))
	}
	raw, err := os.ReadFile(record.path)
	if err != nil {
		return nil, tab, err
	}
	if err = json.Unmarshal(raw, &tab); err != nil {
		return nil, tab, err
	}
	expected := fmt.Sprintf("%s-%x.recovery.json", localHistoryFileID(tab.Path), sha256.Sum256(raw))
	if tab.Protected || expected != filepath.Base(record.path) || tab.Path != "" && registeredProtectedPath(tab.Path) {
		return nil, tab, os.ErrInvalid
	}
	return raw, tab, nil
}

func (record recoveryRecord) export(destination string) error {
	raw, tab, err := record.read()
	if err != nil {
		return err
	}
	folder := filepath.Dir(record.path)
	if gitPathWithin(folder, destination) {
		return errors.New(uiText("请选择恢复目录以外的位置"))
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
				return os.ErrInvalid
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
				return os.ErrInvalid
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
			c.After(func() {
				if m.store != nil {
					if err := m.store.save(); err != nil {
						m.fail(err)
						return
					}
				}
				m.showSettings(settingsStorage)
				m.appSettings.history.overview.manageRecoveries = true
			})
		}
		if ui.Button(c.Part("close"), uiText("关闭提示")).Ghost().Disabled(blocked).Clicked() {
			c.After(func() { m.closeTab(t) })
		}
	})
}

func (m *editorApp) recoveryStorage(c ui.C, state *storageOverview) {
	if settingsAction(c.Part("back"), uiText("返回存储管理")).Icon(chevronLeftIcon).Clicked() {
		c.After(func() { state.manageRecoveries, state.removeRecovery = false, "" })
	}
	ui.Wrap(c, uiText("导出的 ZIP 包含原记录和仍存在的正文副本，可能含未保存的私密内容。请先核对再移除，未被会话引用的正文将在后续保存时清理。")).Muted()
	if state.notice != "" {
		ui.Text(c, state.notice).Color(m.theme.Success)
	}
	if state.problem != "" {
		ui.Wrap(c, state.problem).Color(m.theme.Danger)
	}
	if state.request != nil {
		return
	}
	if len(state.recoveries) == 0 {
		ui.Text(c, uiText("没有可用的恢复记录")).Muted()
	}
	for _, record := range state.recoveries {
		part := c.Key(record.path)
		detail := record.info.ModTime().Format("2006-01-02 15:04:05") + " · " + historySize(record.info.Size())
		m.applicationSetting(part, record.label, detail, func() {
			if state.removeRecovery == record.path {
				if ui.Button(part.Part("cancel"), uiText("取消")).Ghost().Clicked() {
					state.removeRecovery = ""
				}
				if ui.Button(part.Part("confirm"), uiText("确认移到回收站")).Destructive().Clicked() {
					c.After(func() {
						state.removeRecovery = ""
						_, _, err := record.read()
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
			if settingsAction(part.Part("open"), uiText("打开目录")).Icon(folderOpenIcon).Clicked() {
				c.After(func() { m.openExplorerFolder(filepath.Dir(record.path)) })
			}
			if settingsAction(part.Part("export"), uiText("导出副本")).Clicked() {
				c.After(func() {
					dest, err := app.SaveFile(app.SaveFileOptions{Title: uiText("导出副本"), SuggestedName: "EditorX-recovery-" + record.info.ModTime().Format("20060102-150405") + ".zip", DefaultExtension: "zip"})
					if errors.Is(err, app.ErrCanceled) {
						return
					}
					if err == nil {
						err = record.export(dest)
					}
					state.problem, state.notice = "", ""
					if err != nil {
						state.problem = err.Error()
						return
					}
					state.notice = uiText("已导出恢复记录")
				})
			}
			if settingsAction(part.Part("remove"), uiText("移除…")).Clicked() {
				state.removeRecovery = record.path
			}
		})
	}
}
