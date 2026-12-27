package editor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/Yuands9/editorx/internal/installlayout"
	"github.com/vivaui/viva/ui"
)

type componentStorageItem struct {
	kind, path         string
	bytes              int64
	bundled, duplicate bool
	leftoverDigest     string
}

func (item componentStorageItem) storageLabel() string {
	if item.leftoverDigest != "" {
		return uiText("旧安装残留")
	}
	if item.duplicate {
		return uiText("与安装包重复")
	}
	if item.bundled {
		return uiText("安装自带 · 只读")
	}
	label := uiText("已展开")
	if strings.HasSuffix(item.path, ".zip") {
		label = uiText("已下载")
	}
	if item.oldVersion() {
		label += " · " + uiText("旧版本")
	}
	return label
}

func (item componentStorageItem) oldVersion() bool {
	version := strings.TrimSuffix(filepath.Base(item.path), ".zip")
	version = version[strings.LastIndexByte(version, '-')+1:]
	spec := documentComponents()[item.kind]
	return len(version) == 16 && len(spec.SHA256) == 64 && version != spec.SHA256[:16]
}

func (item componentStorageItem) removableLeftover(directory string) bool {
	installed := installedArchives(directory)
	return item.bundled && item.leftoverDigest != "" && installed != nil && !installed[filepath.Base(item.path)] &&
		storedComponent(item.path).path == item.path && strings.HasSuffix(item.path, ".zip") && componentFileDigest(directory, item) == item.leftoverDigest
}

// Only installers with a complete inventory can distinguish bundled files
// from an older installation. Older markers and portable folders stay read-only.
func installedArchives(directory string) map[string]bool {
	file, err := os.Open(filepath.Join(directory, installlayout.Marker))
	if err != nil {
		return nil
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 8193))
	if err != nil || len(raw) > 8192 || !strings.HasSuffix(string(raw), "\n") {
		return nil
	}
	list, ok := strings.CutPrefix(string(raw), installlayout.MarkerHeader)
	if !ok {
		return nil
	}
	files := map[string]bool{}
	host := false
	for name := range strings.Lines(list) {
		name = strings.TrimSuffix(name, "\n")
		item := storedComponent(doccomponents.Folder + "/" + name)
		if item.path == "" || files[name] {
			return nil
		}
		host = host || item.kind == extensionHostKind
		files[name] = true
	}
	if !host {
		return nil
	}
	return files
}

func componentFileDigest(directory string, item componentStorageItem) string {
	if item.bytes <= 0 || item.bytes > doccomponents.TheiaMaxBytes {
		return ""
	}
	path := filepath.Join(directory, filepath.FromSlash(item.path))
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != item.bytes {
		return ""
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	hash := sha256.New()
	if n, err := io.Copy(hash, io.LimitReader(file, item.bytes+1)); err != nil || n != item.bytes {
		return ""
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if !strings.HasSuffix(item.path, "-"+digest[:16]+".zip") {
		return ""
	}
	return digest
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
	directory := filepath.Dir(folder)
	installed := installedArchives(directory)
	downloads := len(scan.components)
	entries, _ := os.ReadDir(folder)
	for _, entry := range entries {
		item := storedComponent(doccomponents.Folder + "/" + entry.Name())
		if item.path == "" || !entry.Type().IsRegular() {
			continue
		}
		if info, err := entry.Info(); err == nil {
			item.bytes, item.bundled = info.Size(), true
			if installed != nil && !installed[entry.Name()] {
				item.leftoverDigest = componentFileDigest(directory, item)
			}
			if item.leftoverDigest == "" {
				for i := 0; i < downloads; i++ {
					local := &scan.components[i]
					if local.path == item.path && local.bytes == item.bytes {
						digest := componentFileDigest(directory, item)
						local.duplicate = digest != "" && digest == componentFileDigest(data, *local)
					}
				}
			}
			if item.leftoverDigest != "" {
				scan.leftoverBytes += item.bytes
			} else {
				scan.bundledBytes += item.bytes
			}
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
	var old, duplicates, optional int64
	for _, item := range state.components {
		switch {
		case item.duplicate:
			duplicates += item.bytes
		case item.leftoverDigest != "" || !item.bundled && item.oldVersion():
			old += item.bytes
		case !item.bundled:
			optional += item.bytes
		}
	}
	ui.Wrap(c.Part("sizes"), fmt.Sprintf(uiText("可选组件 %s · 旧版本及残留 %s · 重复组件 %s"), historySize(optional), historySize(old), historySize(duplicates))).Muted().FontSize(12)
	for _, item := range state.components {
		part := c.Key(fmt.Sprintf("%t/%s", item.bundled, item.path))
		m.applicationSetting(part, documentComponentLabel(item.kind)+" · "+item.storageLabel(), item.path, func() {
			ui.Text(part, historySize(item.bytes)).Shrink(0)
			if item.bundled && item.leftoverDigest == "" {
				return
			}
			if state.removeComponent == item {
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
	if item.bundled && item.leftoverDigest == "" {
		return
	}
	for _, window := range m.protectionWindows() {
		if window.documentComponentDownload != nil {
			state.problem = uiText("请等当前组件安装完成后再移除")
			return
		}
		if window.pluginBoard != nil && item.kind == doccomponents.Excalidraw {
			state.problem = uiText("请先关闭白板再移除组件")
			return
		}
		if strings.HasPrefix(item.path, "plugins/runtime/") && window.plugins.run != nil {
			state.problem = uiText("请等当前插件命令结束后再移除运行环境")
			return
		}
	}
	for _, window := range m.protectionWindows() {
		delete(window.documentResources, item.kind)
		delete(window.documentResourceUsed, item.kind)
	}
	directory := m.dataDirectory
	state.problem, state.notice, state.cleaning, state.componentCleanup = "", "", true, true
	state.request = ui.NewEffect[editorStorageScan, int](func(ctx context.Context) (editorStorageScan, error) {
		if directory == "" || storedComponent(item.path).path != item.path {
			scan, err := scanEditorStorage(ctx, directory, false)
			return scan, errors.Join(os.ErrInvalid, err)
		}
		targetRoot := directory
		if item.bundled {
			exe, err := os.Executable()
			targetRoot = filepath.Dir(exe)
			if err != nil || !item.removableLeftover(targetRoot) {
				scan, scanErr := scanEditorStorage(ctx, directory, false)
				return scan, errors.Join(errors.New(uiText("组件已变化，请刷新占用后重试")), scanErr)
			}
		}
		root, removeErr := os.OpenRoot(targetRoot)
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
