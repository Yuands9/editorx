package editor

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/ui"
)

const workspaceSnapshotsFile = "workspaces.json"

type namedWorkspace struct {
	ID      string `json:",omitempty"`
	Name    string
	IDE     bool
	Updated time.Time `json:",omitzero"`
	State   windowSession
	Split   *namedWorkspaceSplit `json:",omitempty"`
}

type namedWorkspaceSplit struct {
	Left, Right  string
	Width        float32
	RightFocused bool
}

type namedWorkspaceDialog struct {
	open        bool
	name, query ui.Field
	items       []namedWorkspace
	problem     string
	editKey     string
	editAction  string
	menuKey     string
	opening     *ui.EffectState[workspaceOpenPlan, int]
	prepared    *workspaceOpenPlan
}

type workspaceOpenPlan struct {
	item    namedWorkspace
	missing []string
}

func (item namedWorkspace) key() string {
	if item.ID != "" {
		return item.ID
	}
	return "legacy:" + strings.ToLower(item.Name)
}

func (m *editorApp) openNamedWorkspaces() {
	if m.store == nil {
		return
	}
	items, err := m.readNamedWorkspaces()
	if err != nil {
		m.fail(fmt.Errorf(uiText("无法读取工作区快照：%w"), err))
		return
	}
	m.workspaces = &namedWorkspaceDialog{open: true, items: items}
}

func (m *editorApp) readNamedWorkspaces() ([]namedWorkspace, error) {
	var items []namedWorkspace
	raw, err := readTextAsset(filepath.Join(m.store.directory, workspaceSnapshotsFile), 4<<20)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	err = json.Unmarshal(raw, &items)
	return items, err
}

func (m *editorApp) workspaceSnapshot(name string) namedWorkspace {
	original := m.snapshotSession()
	state := windowSession{
		Active: -1, Projects: original.Projects, TabGroups: original.TabGroups,
		ShowFiles: original.ShowFiles, ShowOutline: original.ShowOutline, FilesVisibilityChosen: original.FilesVisibilityChosen,
		FilesWidth: original.FilesWidth, OutlineRatio: original.OutlineRatio, IDEActiveProject: original.IDEActiveProject,
		IDEStructureSplitRatio: original.IDEStructureSplitRatio, IDEProjectRightRatio: original.IDEProjectRightRatio,
	}
	for index, saved := range original.Tabs {
		if saved.Path == "" || saved.Protected || saved.RecoveryNotice {
			continue
		}
		if index == original.Active {
			state.Active = len(state.Tabs)
		}
		// A workspace is a set of paths and positions. Keep document bodies,
		// credentials, unsaved changes and transient tools in the live session.
		source := saved.Source
		source.Content = ""
		var office *officeSession
		if saved.Office != nil {
			office = &officeSession{Kind: saved.Office.Kind, NativeTable: saved.Office.NativeTable}
		}
		state.Tabs = append(state.Tabs, tabSession{
			Path: saved.Path, Name: saved.Name, DisplayName: saved.DisplayName, Pinned: saved.Pinned,
			GroupID: saved.GroupID, Source: source, EOL: saved.EOL, Encoding: saved.Encoding,
			Office: office, Picture: saved.Picture, ImageZoom: saved.ImageZoom, ImagePan: saved.ImagePan,
			BinaryPreviewOffset: saved.BinaryPreviewOffset, LargeTextPage: saved.LargeTextPage, Bookmarks: saved.Bookmarks,
			LanguageOverride: saved.LanguageOverride, MarkdownMode: saved.MarkdownMode, HTMLMode: saved.HTMLMode,
			MarkdownPosition: saved.MarkdownPosition, MarkdownOffset: saved.MarkdownOffset,
			MarkdownEditingClosed: saved.MarkdownEditingClosed, OutlineCollapsed: saved.OutlineCollapsed, HTMLScroll: saved.HTMLScroll,
			WrapOverride: saved.WrapOverride, SplitPos: saved.SplitPos, SplitRatio: saved.SplitRatio, SyncScroll: saved.SyncScroll,
		})
	}
	item := namedWorkspace{ID: rand.Text(), Name: name, IDE: m.ide != nil, Updated: time.Now(), State: state}
	if split := m.editorSplit; split != nil && historyEditableTab(split.left) && historyEditableTab(split.right) &&
		split.left.doc.path != "" && split.right.doc.path != "" {
		item.Split = &namedWorkspaceSplit{Left: split.left.doc.path, Right: split.right.doc.path, Width: split.divider.Pos,
			RightFocused: split.rightFocused}
	}
	return item
}

func (m *editorApp) writeNamedWorkspaces(items []namedWorkspace) error {
	data, err := json.Marshal(items)
	if err != nil {
		return err
	}
	if len(data) > 4<<20 {
		return errors.New(uiText("工作区快照超出存储上限"))
	}
	return writeFile(filepath.Join(m.store.directory, workspaceSnapshotsFile), data)
}

func (m *editorApp) focusNamedWorkspace(item namedWorkspace) bool {
	store := m.store
	if m.desktop != nil {
		store = m.desktop.store
	}
	for _, window := range store.windows {
		if window.namedWorkspaceKey == item.key() && window.nativeWindow != nil && !window.nativeWindow.Closed() && !window.windowClosed {
			window.nativeWindow.Show()
			m.workspaces = nil
			return true
		}
	}
	return false
}

func prepareWorkspaceOpen(ctx context.Context, item namedWorkspace) (workspaceOpenPlan, error) {
	plan := workspaceOpenPlan{item: item}
	plan.item.State.Active = -1
	plan.item.State.Tabs = nil
	plan.item.State.Projects = nil
	for index, tab := range item.State.Tabs {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		info, err := os.Stat(tab.Path)
		if err != nil || !info.Mode().IsRegular() {
			plan.missing = append(plan.missing, tab.Path)
			continue
		}
		if index == item.State.Active {
			plan.item.State.Active = len(plan.item.State.Tabs)
		}
		plan.item.State.Tabs = append(plan.item.State.Tabs, tab)
	}
	for _, project := range item.State.Projects {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		info, err := os.Stat(project.Path)
		if err != nil || !info.IsDir() {
			plan.missing = append(plan.missing, project.Path)
			continue
		}
		plan.item.State.Projects = append(plan.item.State.Projects, project)
	}
	return plan, nil
}

func (m *editorApp) startNamedWorkspaceOpen(dialog *namedWorkspaceDialog, item namedWorkspace) {
	if m.focusNamedWorkspace(item) {
		return
	}
	dialog.prepared, dialog.problem = nil, ""
	dialog.opening = ui.NewEffect[workspaceOpenPlan, int](func(ctx context.Context) (workspaceOpenPlan, error) {
		return prepareWorkspaceOpen(ctx, item)
	})
}

func (m *editorApp) restoreNamedWorkspace(item namedWorkspace) error {
	if err := m.restoreSessionWithProgress(context.Background(), item.State, nil); err != nil {
		return err
	}
	split := item.Split
	if split == nil {
		return nil
	}
	left, right := m.tabAtPath(split.Left), m.tabAtPath(split.Right)
	if !historyEditableTab(left) || !historyEditableTab(right) {
		return nil
	}
	m.loadRestoredTextTab(left)
	m.loadRestoredTextTab(right)
	if !historyEditableTab(left) || !historyEditableTab(right) {
		return nil
	}
	m.editorSplit = &editorSplitState{left: left, right: right, rightFocused: split.RightFocused}
	m.editorSplit.divider.Pos = split.Width
	if split.RightFocused {
		m.activate(right)
	} else {
		m.activate(left)
	}
	m.focusActiveSource()
	return nil
}

func (m *editorApp) openNamedWorkspace(item namedWorkspace) {
	if m.application == nil || item.IDE != (m.ide != nil) || !m.modeEnabled(item.IDE) || m.focusNamedWorkspace(item) {
		return
	}
	next := newEditorApp()
	if item.IDE {
		next = newIDEEditorApp()
	}
	m.configureCompanionWindow(next)
	item.State.Light = m.light
	if err := next.restoreNamedWorkspace(item); err != nil {
		m.fail(err)
		return
	}
	if err := openEditorWindow(m.application, next); err != nil {
		m.fail(err)
		return
	}
	m.store.attach(next)
	next.namedWorkspaceKey = item.key()
	if m.desktop != nil && m.desktop.store != m.store {
		m.desktop.store.windows = append(m.desktop.store.windows, next)
	}
	m.workspaces = nil
}

func (m *editorApp) namedWorkspaceView(c ui.C) {
	dialog := m.workspaces
	if dialog == nil {
		return
	}
	if dialog.opening != nil {
		ui.Effect(c.Part("check-paths"), dialog.opening, 0)
		if plan, err, ready := dialog.opening.Take(); ready {
			dialog.opening = nil
			if err != nil {
				dialog.problem = err.Error()
			} else if len(plan.missing) == 0 {
				c.After(func() {
					if m.workspaces == dialog && dialog.open {
						m.openNamedWorkspace(plan.item)
					}
				})
			} else {
				dialog.prepared = &plan
			}
		}
	}
	ui.ModalWith(c, &dialog.open, uiText("工作区快照"), ui.ModalSpec{Width: 660}, func() {
		ui.Wrap(c, uiText("工作区保存文件与布局，未保存的改动仍在原会话中。")).Muted()
		if dialog.problem != "" {
			ui.Wrap(c, dialog.problem).Color(m.theme.Danger)
		}
		if dialog.opening != nil {
			ui.Text(c, uiText("正在核对工作区路径…")).Muted()
		}
		if plan := dialog.prepared; plan != nil {
			ui.Text(c, fmt.Sprintf(uiText("%d 个文件或目录无法访问"), len(plan.missing))).Bold()
			for _, path := range plan.missing[:min(len(plan.missing), 4)] {
				ui.Text(c, path).Muted().FillWidth().Ellipsis().Tooltip(path)
			}
			ui.Row(c.Part("available")).Gap(8).Children(func() {
				if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
					dialog.prepared = nil
				}
				if ui.Button(c.Part("open-available"), uiText("打开可用的文件和项目")).
					Disabled(len(plan.item.State.Tabs)+len(plan.item.State.Projects) == 0).Clicked() {
					c.After(func() { m.openNamedWorkspace(plan.item) })
				}
			})
			return
		}
		if dialog.editKey != "" {
			m.namedWorkspaceEdit(c.Part("edit"), dialog)
			return
		}
		ui.Row(c.Part("save")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			input := ui.TextField(c.Part("name"), &dialog.name, uiText("工作区名称"), uiText("例如 项目开发")).Grow(1).Height(32)
			empty := len(m.tabs) == 0 && len(m.projectDirectories()) == 0
			if ui.Button(c.Part("capture"), uiText("保存当前工作区")).Disabled(empty || dialog.opening != nil).Clicked() ||
				input.Submitted() && !empty && dialog.opening == nil {
				c.After(func() { m.applyWorkspaceEdit(dialog, "create") })
			}
		})
		ui.TextField(c.Part("search"), &dialog.query, uiText("搜索工作区"), uiText("按工作区名称搜索")).FillWidth().Height(32)
		query := strings.ToLower(strings.TrimSpace(dialog.query.Text()))
		visible := 0
		ui.Scroll(c.Part("items")).FillWidth().Height(205).Children(func() {
			for _, item := range dialog.items {
				if !strings.Contains(strings.ToLower(item.Name), query) {
					continue
				}
				visible++
				place := c.Key(item.key())
				ui.Row(place).FillWidth().Height(44).Gap(8).Items(ui.Center).Children(func() {
					ui.Column(place.Part("info")).Grow(1).MinWidth(0).Children(func() {
						ui.Text(place, item.Name).Bold().FillWidth().Ellipsis()
						mode := applicationName
						if item.IDE {
							mode = applicationIDEName
						}
						label := fmt.Sprintf(uiText("%s · %d 个项目 · %d 个文件"), mode, len(item.State.Projects), len(item.State.Tabs))
						if !item.Updated.IsZero() {
							label += " · " + item.Updated.Format("01-02 15:04")
						}
						ui.Text(place, label).Muted().FontSize(11).FillWidth().Ellipsis()
					})
					if ui.Button(place.Part("open"), uiText("打开工作区")).Ghost().Disabled(m.application == nil ||
						item.IDE != (m.ide != nil) || !m.modeEnabled(item.IDE) || dialog.opening != nil).Clicked() {
						c.After(func() { m.startNamedWorkspaceOpen(dialog, item) })
					}
					button := ui.Button(place.Part("actions"), uiText("管理工作区")+" "+item.Name).
						Icon(chevronDownIcon).IconOnly().Ghost().Size(28, 28).Disabled(dialog.opening != nil).Tooltip(uiText("管理工作区"))
					open := dialog.menuKey == item.key()
					if button.Clicked() {
						open = !open
					}
					ui.Menu(place, button, &open, func(menu *ui.MenuItems) {
						if menu.Item(uiText("重命名")).Clicked() {
							dialog.editKey, dialog.editAction = item.key(), "rename"
							dialog.name.SetText(item.Name)
						}
						if menu.Item(uiText("用当前窗口更新…")).Disabled(item.IDE != (m.ide != nil)).Clicked() {
							dialog.editKey, dialog.editAction = item.key(), "update"
						}
						if menu.Item(uiText("移除…")).Clicked() {
							dialog.editKey, dialog.editAction = item.key(), "remove"
						}
					})
					if open {
						dialog.menuKey = item.key()
					} else if dialog.menuKey == item.key() {
						dialog.menuKey = ""
					}
				})
			}
			if visible == 0 {
				label := "没有匹配项"
				if len(dialog.items) == 0 {
					label = "还没有保存工作区"
				}
				ui.Text(c, uiText(label)).Muted().Pad(12)
			}
		})
	}, nil)
	if !dialog.open {
		m.workspaces = nil
	}
}

func (m *editorApp) namedWorkspaceEdit(c ui.C, dialog *namedWorkspaceDialog) {
	label := "保存名称"
	submitted := false
	switch dialog.editAction {
	case "rename":
		field := ui.TextField(c.Part("rename"), &dialog.name, uiText("工作区名称"), "").FillWidth().Height(32)
		submitted = field.Submitted()
	case "update":
		label = "确认更新工作区"
		ui.Wrap(c, uiText("用当前窗口的文件、项目和布局替换这份快照。已有窗口和草稿会保留。"))
	case "remove":
		label = "确认移除快照"
		ui.Wrap(c, uiText("移除工作区快照后，磁盘文件和已打开窗口仍会保留。"))
	}
	ui.Row(c.Part("confirm")).FillWidth().Gap(8).Children(func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			dialog.editKey, dialog.editAction, dialog.problem = "", "", ""
			dialog.name.SetText("")
		}
		if ui.Button(c.Part("apply"), uiText(label)).Clicked() || submitted {
			c.After(func() { m.applyWorkspaceEdit(dialog, dialog.editAction) })
		}
	})
}

func (m *editorApp) applyWorkspaceEdit(dialog *namedWorkspaceDialog, action string) {
	items, err := m.readNamedWorkspaces()
	if err != nil {
		dialog.problem = err.Error()
		return
	}
	index := slices.IndexFunc(items, func(item namedWorkspace) bool { return item.key() == dialog.editKey })
	if index < 0 && action != "create" {
		dialog.items, dialog.editKey, dialog.editAction = items, "", ""
		dialog.problem = uiText("工作区快照已变化，请重新选择")
		return
	}
	if action == "create" || action == "rename" {
		name := strings.TrimSpace(dialog.name.Text())
		if name == "" || utf8.RuneCountInString(name) > 48 {
			dialog.problem = uiText("请输入 1 至 48 个字符的名称")
			return
		}
		if found := slices.IndexFunc(items, func(item namedWorkspace) bool { return strings.EqualFold(item.Name, name) }); found >= 0 && found != index {
			dialog.problem = uiText("已有同名工作区快照")
			return
		}
		if action == "create" {
			item := m.workspaceSnapshot(name)
			if len(item.State.Tabs)+len(item.State.Projects) == 0 {
				dialog.problem = uiText("当前窗口没有可保存到工作区的文件或项目")
				return
			}
			items = append(items, item)
		} else {
			items[index].ID, items[index].Name = items[index].key(), name
		}
	} else if action == "update" {
		if items[index].IDE != (m.ide != nil) {
			return
		}
		updated := m.workspaceSnapshot(items[index].Name)
		if len(updated.State.Tabs)+len(updated.State.Projects) == 0 {
			dialog.problem = uiText("当前窗口没有可保存到工作区的文件或项目")
			return
		}
		updated.ID = items[index].key()
		items[index] = updated
	} else if action == "remove" {
		items = slices.Delete(items, index, index+1)
	}
	if err := m.writeNamedWorkspaces(items); err != nil {
		dialog.problem = err.Error()
		return
	}
	dialog.items, dialog.editKey, dialog.editAction, dialog.problem = items, "", "", ""
	dialog.name.SetText("")
}
