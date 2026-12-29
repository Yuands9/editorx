package editor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type editorStorageUsage struct {
	data, history, cache, indexes, ideCache, components int64
}

type javaIndexUsage struct {
	root, cacheFile, directory string
	bytes                      int64
}

type editorStorageScan struct {
	recoveries    []recoveryRecord
	sessionBytes  int64
	programBytes  int64
	bundledBytes  int64
	leftoverBytes int64
	usage         editorStorageUsage
	indexes       []javaIndexUsage
	components    []componentStorageItem
	cleared       int64
}

func scanEditorStorageDirectory(ctx context.Context, directory string, clean bool, excludeData string) (editorStorageScan, error) {
	var scan editorStorageScan
	components := make(map[string]componentStorageItem)
	root, err := os.OpenRoot(directory)
	if errors.Is(err, os.ErrNotExist) {
		return scan, nil
	}
	if err != nil {
		return scan, err
	}
	defer root.Close()
	var firstError error
	recordError := func(err error) {
		if firstError == nil && !errors.Is(err, os.ErrNotExist) {
			firstError = err
		}
	}
	err = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if canceled := ctx.Err(); canceled != nil {
			return canceled
		}
		if err != nil {
			recordError(err)
			return nil
		}
		top, relative, nested := strings.Cut(path, "/")
		indexDirectory := strings.EqualFold(top, javaIndexDirectory)
		workspaceDirectory := strings.EqualFold(top, javaWorkspaceCacheDirectory)
		if excludeData != "" && path != "." {
			if entry.IsDir() && ((!indexDirectory && !workspaceDirectory) || strings.EqualFold(filepath.Join(directory, filepath.FromSlash(path)), excludeData)) {
				return fs.SkipDir
			}
			if !indexDirectory && !workspaceDirectory {
				return nil
			}
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			recordError(err)
			return nil
		}
		if nested && strings.EqualFold(top, localHistoryDirectory) {
			scan.usage.history += info.Size()
			return nil
		}
		if nested && indexDirectory && !strings.Contains(relative, "/") && strings.EqualFold(filepath.Ext(relative), ".gob") {
			scan.usage.indexes += info.Size()
			input, err := root.Open(path)
			if err == nil {
				header, headerErr := readJavaIndexHeader(input)
				input.Close()
				if headerErr == nil && filepath.Base(javaIndexCachePath(directory, header.Root)) == entry.Name() {
					scan.indexes = append(scan.indexes, javaIndexUsage{root: header.Root, bytes: info.Size(), directory: directory})
				} else {
					scan.indexes = append(scan.indexes, javaIndexUsage{cacheFile: entry.Name(), bytes: info.Size(), directory: directory})
				}
			} else {
				recordError(err)
			}
			return nil
		}
		if nested && (indexDirectory || workspaceDirectory) {
			scan.usage.ideCache += info.Size()
			return nil
		}
		if item := storedComponent(path); item.path != "" {
			item.bytes = components[item.path].bytes + info.Size()
			components[item.path] = item
			scan.usage.components += info.Size()
			return nil
		}
		if owner := editorCacheOwner(path); owner != "" {
			key := editorCacheKey(filepath.Join(directory, filepath.FromSlash(owner)))
			activeEditorCache.Lock()
			_, active := activeEditorCache.paths[key]
			if clean && !active {
				err = root.Remove(path)
			}
			activeEditorCache.Unlock()
			if !active {
				if clean && err == nil {
					scan.cleared += info.Size()
					return nil
				}
				if errors.Is(err, os.ErrNotExist) {
					return nil
				}
				recordError(err)
				scan.usage.cache += info.Size()
			}
		}
		switch strings.ToLower(top) {
		case "session.json", "session.json.bak", "session.json" + sessionLayoutSuffix, "session.json" + sessionTextSuffix,
			ideSessionFile, ideSessionFile + ".bak", ideSessionFile + sessionLayoutSuffix, ideSessionFile + sessionTextSuffix, largeDraftDirectory:
			scan.sessionBytes += info.Size()
			if (top == "session.json"+sessionTextSuffix || top == ideSessionFile+sessionTextSuffix) && !strings.Contains(relative, "/") {
				if record, ok := inspectRecoveryRecord(ctx, filepath.Join(directory, top), relative, info); ok {
					scan.recoveries = append(scan.recoveries, record)
				}
				if canceled := ctx.Err(); canceled != nil {
					return canceled
				}
			}
		}
		scan.usage.data += info.Size()
		return nil
	})
	slices.SortFunc(scan.indexes, func(a, b javaIndexUsage) int {
		return strings.Compare(strings.ToLower(a.root), strings.ToLower(b.root))
	})
	for _, item := range components {
		scan.components = append(scan.components, item)
	}
	slices.SortFunc(scan.components, func(a, b componentStorageItem) int {
		return strings.Compare(a.path, b.path)
	})
	return scan, errors.Join(firstError, err)
}

type storageOverview struct {
	sessionBytes     int64
	programBytes     int64
	bundledBytes     int64
	leftoverBytes    int64
	usage            editorStorageUsage
	indexes          []javaIndexUsage
	components       []componentStorageItem
	recoveries       []recoveryRecord
	manageRecoveries bool
	removeRecovery   string
	loadingRecovery  *ui.EffectState[recoveryDraft, int]
	exportRecovery   *ui.EffectState[struct{}, int]
	recoveryQuery    ui.Field
	recoveryFilter   string
	recoveryMenu     string
	manageComponents bool
	removeComponent  componentStorageItem
	indexCleanup     bool
	componentCleanup bool
	manageIndexes    bool
	request          *ui.EffectState[editorStorageScan, int]
	ready, cleaning  bool
	notice, problem  string
}

func scanEditorStorage(ctx context.Context, directory string, clean bool) (editorStorageScan, error) {
	scan, err := scanEditorStorageDirectory(ctx, directory, clean, "")
	if exe, exeErr := os.Executable(); exeErr == nil && ctx.Err() == nil {
		scan.includeInstallation(exe, directory)
	}
	cache := ideIndexCacheDirectory(directory)
	if directory == "" || cache == "" || ctx.Err() != nil {
		return scan, err
	}
	dataPath := directory
	if resolved, err := filepath.EvalSymlinks(directory); err == nil {
		dataPath = resolved
	}
	if resolved, err := filepath.EvalSymlinks(cache); err == nil {
		cache = resolved
	}
	if gitPathWithin(dataPath, cache) {
		return scan, err
	}
	external, cacheErr := scanEditorStorageDirectory(ctx, cache, false, dataPath)
	scan.indexes = append(scan.indexes, external.indexes...)
	scan.usage.indexes += external.usage.indexes
	scan.usage.ideCache += external.usage.ideCache
	return scan, errors.Join(err, cacheErr)
}

func (state *storageOverview) startScan(directory string, clean bool) {
	state.cleaning, state.notice, state.problem = clean, "", ""
	state.request = ui.NewEffect[editorStorageScan, int](func(ctx context.Context) (editorStorageScan, error) {
		return scanEditorStorage(ctx, directory, clean)
	})
}

func (state *storageOverview) clearIndexes(directory string, indexes []javaIndexUsage) {
	state.cleaning, state.indexCleanup, state.notice, state.problem = true, true, "", ""
	state.request = ui.NewEffect[editorStorageScan, int](func(ctx context.Context) (editorStorageScan, error) {
		var cleared int64
		var cleanErr error
		for _, index := range indexes {
			if ctx.Err() != nil {
				return editorStorageScan{}, ctx.Err()
			}
			path := javaIndexCachePath(index.directory, index.root)
			if index.cacheFile != "" {
				path = filepath.Join(index.directory, javaIndexDirectory, index.cacheFile)
			}
			if err := removeJavaDiskIndex(path); err != nil {
				cleanErr = errors.Join(cleanErr, err)
			} else {
				cleared += index.bytes
			}
		}
		scan, err := scanEditorStorage(ctx, directory, false)
		scan.cleared = cleared
		return scan, errors.Join(cleanErr, err)
	})
}

func (m *editorApp) storageOverview(c ui.C, page *localHistoryPage) {
	state := &page.overview
	if !state.ready && state.request == nil {
		state.startScan(m.dataDirectory, false)
	}
	if state.request != nil {
		ui.Effect(c.Part("scan"), state.request, 0)
		if scan, err, ready := state.request.Take(); ready {
			state.usage, state.indexes, state.ready, state.request = scan.usage, scan.indexes, true, nil
			state.components = scan.components
			state.recoveries, state.removeRecovery = scan.recoveries, ""
			slices.SortStableFunc(state.recoveries, func(a, b recoveryRecord) int { return b.info.ModTime().Compare(a.info.ModTime()) })
			state.sessionBytes, state.programBytes, state.bundledBytes = scan.sessionBytes, scan.programBytes, scan.bundledBytes
			state.leftoverBytes = scan.leftoverBytes
			if state.cleaning && (err == nil || scan.cleared > 0) {
				label := "已清理 %s 缓存"
				if state.indexCleanup {
					label = "已清理 %s 项目索引"
				} else if state.componentCleanup {
					label = "已移除组件，释放 %s"
				}
				state.notice = fmt.Sprintf(uiText(label), historySize(scan.cleared))
			}
			if err != nil {
				label := "存储统计不完整"
				if state.componentCleanup {
					label = "组件移除失败"
					if scan.cleared > 0 {
						label = "存储统计不完整"
					}
				} else if state.cleaning {
					label = "部分缓存无法清理"
				}
				state.problem = fmt.Sprintf(uiText("%s：%s"), uiText(label), err.Error())
			}
			state.cleaning, state.indexCleanup, state.componentCleanup = false, false, false
		}
	}
	if state.manageIndexes {
		m.javaIndexStorage(c, state)
		return
	}
	if state.manageRecoveries {
		m.recoveryStorage(c.Part("recoveries"), state)
		return
	}
	if state.manageComponents {
		m.componentStorage(c.Part("components"), state)
		return
	}
	usage := state.usage
	total := usage.data + usage.history + usage.indexes + usage.ideCache + usage.components
	showIndexes := m.ide != nil || usage.indexes > 0
	type storageSegment struct {
		label string
		bytes int64
		color gfx.Color
	}
	segments := []storageSegment{{"应用数据", usage.data, m.theme.Ring}, {"历史版本", usage.history, m.theme.Success}}
	if usage.components > 0 {
		segments = append(segments, storageSegment{"按需组件", usage.components, m.theme.Chart[1]})
	}
	if showIndexes {
		indexColor := gfx.RGB(177, 146, 222)
		if m.light {
			indexColor = gfx.RGB(113, 70, 159)
		}
		segments = append(segments, storageSegment{"Java 项目索引", usage.indexes, indexColor})
	}
	if usage.ideCache > 0 {
		segments = append(segments, storageSegment{"IDE 缓存", usage.ideCache, m.theme.Chart[2]})
	}
	size := func(bytes int64) string {
		if !state.ready {
			return uiText("统计中…")
		}
		return historySize(bytes)
	}
	m.workbenchFrame(ui.Column(c.Part("total")).FillWidth().Pad(14).Gap(9), 12).Background(m.theme.Background).Children(func() {
		ui.Row(c.Part("heading")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, uiText("总占用")).FontSize(13).Muted()
				ui.Text(c, size(total+state.programBytes+state.bundledBytes+state.leftoverBytes)).FontSize(22).Bold()
			})
			ui.Column(c.Part("reclaimable")).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, uiText("可释放缓存")).FontSize(13).Muted()
				ui.Text(c, size(usage.cache)).FontSize(22).Bold()
			})
			if state.programBytes > 0 || state.bundledBytes > 0 || state.leftoverBytes > 0 {
				ui.Column(c.Part("installed")).Gap(4).Children(func() {
					if state.programBytes > 0 {
						ui.Text(c, fmt.Sprintf(uiText("主程序 %s"), size(state.programBytes))).Muted().FontSize(12)
					}
					ui.Text(c, fmt.Sprintf(uiText("自带组件 %s"), size(state.bundledBytes))).Muted().FontSize(12)
					if state.leftoverBytes > 0 {
						ui.Text(c, fmt.Sprintf(uiText("旧安装残留 %s"), size(state.leftoverBytes))).Muted().FontSize(12)
					}
				})
			}
			if settingsAction(c.Part("refresh"), uiText("刷新占用")).Icon(refreshIcon).
				Disabled(state.request != nil).Clicked() {
				c.After(func() { state.ready = false })
			}
		})
		ui.Text(c, uiText("数据与缓存占用")+"  "+size(total)).Muted().FontSize(12)
		ui.Row(c.Part("distribution")).FillWidth().Height(8).Radius(4).Background(m.theme.Muted).Clip().Draw(func(d *ui.DrawContext) {
			if total == 0 {
				return
			}
			var used int64
			left := d.Rect.X
			for _, entry := range segments {
				if entry.bytes == 0 {
					continue
				}
				used += entry.bytes
				right := d.Rect.X + d.Rect.Width*float32(float64(used)/float64(total))
				d.Canvas.Fill(gfx.Rect{X: left, Y: d.Rect.Y, Width: right - left, Height: d.Rect.Height}, entry.color)
				left = right
			}
		})
		ui.Flow(c.Part("legend")).FillWidth().Gap(15).LineGap(5).Children(func() {
			for _, entry := range segments {
				ui.Row(c.Key(entry.label)).Gap(5).Items(ui.Center).Children(func() {
					ui.Slot(c).Size(8, 8).Radius(4).Background(entry.color)
					ui.Text(c, uiText(entry.label)).Muted().FontSize(12)
				})
			}
		})
	})
	m.workbenchFrame(ui.Column(c.Part("data")).FillWidth().Pad(14).Gap(10), 12).Background(m.theme.Background).Children(func() {
		ui.Row(c.Part("data-heading")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, uiText("应用数据")).FontSize(14).Bold()
				path := m.dataDirectory
				ui.Text(c, path).FontSize(12).Muted().Ellipsis().Hit(ui.ID(c.Part("data-path")), path).Tooltip(path)
			})
			ui.Text(c, size(state.usage.data)).FontSize(15).Bold().Shrink(0)
			if settingsAction(c.Part("browse"), uiText("打开数据目录")).Icon(folderOpenIcon).
				Disabled(m.dataDirectory == "").Clicked() {
				c.After(func() { m.openExplorerFolder(m.dataDirectory) })
			}
		})
		ui.Text(c, fmt.Sprintf(uiText("其中会话、草稿与备份 %s"), size(state.sessionBytes))).FontSize(12).Muted()
		if len(state.recoveries) > 0 {
			var bytes int64
			for _, record := range state.recoveries {
				bytes += record.info.Size()
			}
			m.applicationSetting(c.Part("recovery"), uiText("异常恢复记录"), fmt.Sprintf(uiText("%d 份索引，共 %s，已计入会话。可能含未保存的正文。"), len(state.recoveries), size(bytes)), func() {
				if settingsAction(c.Part("manage-recovery"), uiText("管理恢复记录")).Disabled(state.request != nil).Clicked() {
					c.After(func() { state.manageRecoveries = true })
				}
			})
		}
		ui.Row(c.Part("cache-details")).FillWidth().Gap(12).Items(ui.Center).Children(func() {
			ui.Text(c, uiText("可清理 ")+size(state.usage.cache)).FontSize(12).Muted().Shrink(0)
			ui.Text(c, uiText("不可清理 ")+size(usage.data-usage.cache)).FontSize(12).Muted().Grow(1).MinWidth(0).Ellipsis()
			if settingsAction(c.Part("change"), uiText("更换位置…")).Icon(folderIcon).
				Disabled(m.desktop == nil || m.desktop.dataLocation.path == "" || state.cleaning).Clicked() {
				c.After(m.chooseDataLocation)
			}
			label := "清理缓存"
			if state.cleaning {
				label = "正在清理…"
			}
			if settingsAction(c.Part("clean"), uiText(label)).Icon(storageClearIcon).
				Tooltip(uiText("清理残留的 HTML 预览和 AI CLI 临时文件") + " · " + uiText("预计释放 ") + size(usage.cache)).Disabled(state.request != nil || state.usage.cache == 0).Clicked() {
				c.After(func() { state.startScan(m.dataDirectory, true) })
			}
		})
		if state.notice != "" {
			ui.Text(c, state.notice).FontSize(12).Color(m.theme.Success)
		}
	})
	m.dataLocationPending(c.Part("location"))
	if len(state.components) > 0 {
		removable := usage.components + state.leftoverBytes
		m.applicationSetting(c.Part("component-cache"), uiText("按需组件"), uiText("可选组件和安装残留需单独确认移除，清理缓存不会删除它们。"), func() {
			ui.Text(c, size(removable)).FontSize(15).Bold().Shrink(0)
			if settingsAction(c.Part("manage-components"), uiText("管理按需组件")).Icon(folderIcon).Disabled(state.cleaning).Clicked() {
				c.After(func() { state.manageComponents = true })
			}
		})
	}
	if showIndexes {
		m.applicationSetting(c.Part("java-indexes"), uiText("Java 项目索引"),
			uiText("查看各项目的索引占用，按项目清理。"), func() {
				ui.Text(c, size(state.usage.indexes)).FontSize(15).Bold().Shrink(0)
				if settingsAction(c.Part("manage"), uiText("管理项目索引")).Icon(folderIcon).Disabled(state.cleaning).Clicked() {
					c.After(func() { state.manageIndexes = true })
				}
			})
	}
	if usage.ideCache > 0 {
		m.applicationSetting(c.Part("ide-cache"), uiText("IDE 缓存"), uiText("Java 工作区和索引临时文件。"), func() {
			ui.Text(c, size(usage.ideCache)).FontSize(15).Bold().Shrink(0)
		})
	}
	m.applicationSetting(c.Part("history"), uiText("历史版本"),
		fmt.Sprintf(uiText("只记录大小在 %d MiB 以内的版本。"), localHistoryFileSizeLimit>>20), func() {
			ui.Text(c, size(state.usage.history)).FontSize(15).Bold().Shrink(0)
			if settingsAction(c.Part("manage"), uiText("管理历史版本")).Icon(historyCompareIcon).Disabled(state.cleaning).Clicked() {
				c.After(func() { page.manage = true })
			}
		})
	if state.problem != "" {
		ui.Wrap(c, state.problem).FillWidth().Muted().FontSize(12)
	}
}

type javaIndexGroup struct {
	root  string
	bytes int64
	items []javaIndexUsage
}

func groupJavaIndexes(indexes []javaIndexUsage, projects []string) []javaIndexGroup {
	known := make(map[string]string, len(projects))
	for _, path := range projects {
		known[editorPathKey(path)] = path
	}
	groups := make(map[string]*javaIndexGroup)
	for _, index := range indexes {
		key := editorPathKey(index.root)
		root, ok := known[key]
		if index.root == "" || !ok {
			key, root = "", ""
		}
		group := groups[key]
		if group == nil {
			group = &javaIndexGroup{root: root}
			groups[key] = group
		}
		group.items = append(group.items, index)
		group.bytes += index.bytes
	}
	result := make([]javaIndexGroup, 0, len(groups))
	for _, group := range groups {
		if group.root != "" {
			result = append(result, *group)
		}
	}
	slices.SortFunc(result, func(a, b javaIndexGroup) int {
		return strings.Compare(strings.ToLower(a.root), strings.ToLower(b.root))
	})
	if other := groups[""]; other != nil {
		result = append(result, *other)
	}
	return result
}

func (m *editorApp) javaIndexStorage(c ui.C, state *storageOverview) {
	ui.Wrap(c, uiText("当前和最近打开的项目单独显示。清理后，下次打开项目会重新创建索引。")).FontSize(12).Muted().FillWidth()
	if state.notice != "" {
		ui.Text(c, state.notice).FontSize(12).Color(m.theme.Success)
	}
	if state.problem != "" {
		ui.Wrap(c, state.problem).FontSize(12).Color(m.theme.Danger).FillWidth()
	}
	if !state.ready {
		ui.Text(c, uiText("统计中…")).Muted().FontSize(12)
		return
	}
	if len(state.indexes) == 0 {
		ui.Text(c, uiText("暂无已保存的项目索引")).Muted().FontSize(12)
		return
	}
	projects := m.projectDirectories()
	if m.store != nil {
		for _, window := range m.store.windows {
			if window != m && window.ide != nil {
				projects = append(projects, window.projectDirectories()...)
			}
		}
		for _, item := range m.store.recentProjects {
			projects = append(projects, item.Path)
		}
	}
	for _, group := range groupJavaIndexes(state.indexes, projects) {
		key, title, description := group.root, filepath.Base(group.root), group.root
		clear := "清理索引"
		if key == "" {
			key, title = "other", uiText("其他索引")
			description = fmt.Sprintf(uiText("%d 份索引"), len(group.items))
			clear = "清理其他索引"
		}
		m.applicationSetting(c.Key(key), title, description, func() {
			ui.Text(c, historySize(group.bytes)).Muted().FontSize(12).Shrink(0)
			if settingsAction(c.Part("clear"), uiText(clear)).Icon(storageClearIcon).Disabled(state.request != nil).Clicked() {
				c.After(func() { state.clearIndexes(m.dataDirectory, group.items) })
			}
		})
	}
}
