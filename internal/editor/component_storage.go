package editor

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/vivaui/viva/ui"
)

type componentStorageItem struct {
	kind, path string
	bytes      int64
	bundled    bool
}

func (item componentStorageItem) storageLabel() string {
	if item.bundled {
		return uiText("安装自带 · 只读")
	}
	label := uiText("已展开")
	version := filepath.Base(item.path)
	if strings.HasSuffix(item.path, ".zip") {
		label = uiText("已下载")
		version = strings.TrimSuffix(version, ".zip")
		version = version[strings.LastIndexByte(version, '-')+1:]
	}
	// 插件运行目录以解压后程序的摘要命名，不能用压缩包的摘要判断版本。
	spec := documentComponents()[item.kind]
	if len(version) == 16 && len(spec.SHA256) == 64 && version != spec.SHA256[:16] {
		label += " · " + uiText("旧版本")
	}
	return label
}

func (scan *editorStorageScan) includeInstallation(exe, data string) {
	if info, err := os.Stat(exe); err == nil && !gitPathWithin(data, exe) {
		scan.programBytes = info.Size()
	}
	folder := bundledComponentDirectory(exe)
	if gitPathWithin(data, folder) {
		// 便携安装和数据共用目录时，组件已在首次扫描中计入。
		if strings.EqualFold(folder, filepath.Join(data, doccomponents.Folder)) {
			for i, item := range scan.components {
				if strings.HasSuffix(item.path, ".zip") {
					scan.components[i].bundled = true
					scan.usage.components -= item.bytes
					scan.bundledBytes += item.bytes
				}
			}
		}
		return
	}
	entries, _ := os.ReadDir(folder)
	for _, entry := range entries {
		item := storedComponent(doccomponents.Folder + "/" + entry.Name())
		if item.path == "" || !entry.Type().IsRegular() {
			continue
		}
		if info, err := entry.Info(); err == nil {
			item.bytes, item.bundled = info.Size(), true
			scan.bundledBytes += item.bytes
			scan.components = append(scan.components, item)
		}
	}
}

func storedComponent(path string) componentStorageItem {
	top, rest, _ := strings.Cut(path, "/")
	if top == doccomponents.Folder && !strings.Contains(rest, "/") {
		name, zip := strings.CutSuffix(rest, ".zip")
		name, prefix := strings.CutPrefix(name, "EditorX-component-")
		index := strings.LastIndexByte(name, '-')
		if zip && prefix && index > 0 && componentStorageDigest(name[index+1:], 16) {
			kind := name[:index]
			switch kind {
			case doccomponents.Excel, doccomponents.PDF, doccomponents.PDFFont, doccomponents.Excalidraw,
				doccomponents.Ctool, doccomponents.Drawio, doccomponents.TheiaWindows:
				return componentStorageItem{kind: kind, path: path}
			}
			if strings.HasPrefix(kind, doccomponents.ExtensionHost+"-") {
				return componentStorageItem{kind: extensionHostKind, path: path}
			}
		}
	}
	if top == "theia" {
		version, _, _ := strings.Cut(rest, "/")
		if componentStorageDigest(version, 16) {
			return componentStorageItem{kind: doccomponents.TheiaWindows, path: top + "/" + version}
		}
	}
	if runtime, ok := strings.CutPrefix(path, "plugins/runtime/"); ok {
		version, _, _ := strings.Cut(runtime, "/")
		if componentStorageDigest(version, 64) {
			return componentStorageItem{kind: extensionHostKind, path: "plugins/runtime/" + version}
		}
	}
	return componentStorageItem{}
}

func componentStorageDigest(value string, length int) bool {
	if len(value) != length {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func (m *editorApp) componentStorage(c ui.C, state *storageOverview) {
	if settingsAction(c.Part("back"), uiText("返回存储管理")).Icon(chevronLeftIcon).Clicked() {
		c.After(func() { state.manageComponents, state.removeComponent = false, componentStorageItem{} })
	}
	if state.notice != "" {
		ui.Text(c, state.notice).Color(m.theme.Success)
	}
	if state.problem != "" {
		ui.Wrap(c, state.problem).Color(m.theme.Danger)
	}
	if len(state.components) == 0 {
		ui.Text(c, uiText("没有已下载的按需组件")).Muted()
	}
	for _, item := range state.components {
		part := c.Key(fmt.Sprintf("%t/%s", item.bundled, item.path))
		m.applicationSetting(part, documentComponentLabel(item.kind)+" · "+item.storageLabel(), item.path, func() {
			ui.Text(part, historySize(item.bytes)).Shrink(0)
			if item.bundled {
				return
			}
			if state.removeComponent.path == item.path {
				if ui.Button(part.Part("cancel"), uiText("取消")).Ghost().Disabled(state.cleaning).Clicked() {
					c.After(func() { state.removeComponent = componentStorageItem{} })
				}
				if ui.Button(part.Part("confirm"), uiText("确认移除")).Destructive().Disabled(state.cleaning).Clicked() {
					c.After(func() { m.removeStoredComponent(state, item) })
				}
			} else if settingsAction(part.Part("remove"), uiText("移除…")).Icon(storageClearIcon).
				Disabled(state.cleaning || m.documentComponentDownload != nil).Clicked() {
				c.After(func() { state.removeComponent = item })
			}
		})
	}
}

func (m *editorApp) removeStoredComponent(state *storageOverview, item componentStorageItem) {
	state.removeComponent = componentStorageItem{}
	if item.bundled {
		return
	}
	for _, window := range m.protectionWindows() {
		if window.documentComponentDownload != nil {
			state.problem = uiText("请等当前组件安装完成后再移除")
			return
		}
		if strings.HasPrefix(item.path, "plugins/runtime/") && window.plugins.run != nil {
			state.problem = uiText("请等当前插件命令结束后再移除运行环境")
			return
		}
		delete(window.documentResources, item.kind)
		delete(window.documentResourceUsed, item.kind)
	}
	directory := m.dataDirectory
	state.problem, state.notice, state.cleaning = "", "", true
	state.request = ui.NewEffect[editorStorageScan, int](func(ctx context.Context) (editorStorageScan, error) {
		if directory == "" || storedComponent(item.path).path != item.path {
			scan, err := scanEditorStorage(ctx, directory, false)
			return scan, errors.Join(os.ErrInvalid, err)
		}
		root, removeErr := os.OpenRoot(directory)
		if removeErr == nil {
			if !strings.HasPrefix(item.path, doccomponents.Folder+"/") {
				target := filepath.Join(directory, filepath.FromSlash(item.path))
				executable, inUse := doccomponents.ExtensionHost+".exe", "请等当前插件命令结束后再移除运行环境"
				if item.kind == doccomponents.TheiaWindows {
					executable, inUse = theiaExecutable, "请先退出 Theia 扩展工作台"
				}
				if componentRuntimeInUse(target, executable) {
					removeErr = errors.New(uiText(inUse))
				} else {
					info, statErr := root.Lstat(item.path)
					switch {
					case statErr != nil:
						removeErr = statErr
					case !info.IsDir() || info.Mode()&os.ModeSymlink != 0:
						removeErr = os.ErrInvalid
					default:
						removeErr = root.RemoveAll(item.path)
					}
				}
			} else {
				removeErr = root.Remove(item.path)
			}
			root.Close()
		}
		scan, scanErr := scanEditorStorage(ctx, directory, false)
		if removeErr == nil {
			scan.cleared = item.bytes
		} else if !errors.Is(removeErr, os.ErrNotExist) {
			return scan, errors.Join(fmt.Errorf(uiText("无法移除 %s：%w"), documentComponentLabel(item.kind), removeErr), scanErr)
		}
		return scan, scanErr
	})
}
