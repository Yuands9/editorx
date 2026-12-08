package editor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type gitPatchDialog struct {
	open, applying      bool
	root, path, problem string
	clipboard           string
	strip, directory    ui.Field
	data                gitPatchData
	unchecked           map[string]bool
	read                *ui.EffectState[gitPatchData, int]
	list                ui.ListState
	content             ui.Field
	selected            int
}

func (m *editorApp) openGitPatch(root string) {
	paths, err := app.OpenFiles(app.OpenFileOptions{Title: uiText("导入 Git 补丁"),
		Filters: []app.FileFilter{{Name: uiText("Git 补丁"), Pattern: "*.patch;*.diff"}, {Name: uiText("所有文件"), Pattern: "*.*"}}})
	if errors.Is(err, app.ErrCanceled) || err == nil && len(paths) == 0 {
		return
	}
	if err != nil {
		m.showGitPatchCheck(err.Error())
		return
	}
	m.previewGitPatch(&gitPatchDialog{root: root, path: paths[0]})
}

func (m *editorApp) openGitClipboardPatch(root string) {
	text, err := app.ClipboardText()
	if err != nil {
		m.showGitPatchCheck(err.Error())
		return
	}
	if strings.TrimSpace(text) == "" {
		m.showGitPatchCheck(uiText("剪贴板中没有补丁文本"))
		return
	}
	if len(text) > gitPatchSizeLimit {
		m.showGitPatchCheck(fmt.Sprintf(uiText("补丁超过 %d MiB"), gitPatchSizeLimit>>20))
		return
	}
	// Undo clipboard-wide CRLF conversion, preserving mixed Git patch line endings.
	if strings.Count(text, "\n") == strings.Count(text, "\r\n") {
		text = strings.ReplaceAll(text, "\r\n", "\n")
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	m.previewGitPatch(&gitPatchDialog{root: root, clipboard: text})
}

func (m *editorApp) previewGitPatch(d *gitPatchDialog) {
	m.closeGitInlineDiff()
	m.showGitPatchCheck("")
	d.open = true
	d.strip.SetText("1")
	d.reload(gitPatchMapping{strip: 1})
	m.gitPatchImport = d
}

func (m *editorApp) showGitPatchCheck(problem string) {
	m.gitToasts.Close(m.gitPatchCheckToast)
	m.gitPatchCheckToast = 0
	if problem != "" {
		m.gitPatchCheckToast = m.addGitNotice(gitOperationNotice{action: "检查补丁", problem: problem})
	}
}

func (d *gitPatchDialog) reload(mapping gitPatchMapping) {
	root, path, clipboard := d.root, d.path, d.clipboard
	previous, unchecked := d.data, maps.Clone(d.unchecked)
	d.problem = ""
	d.read = ui.NewEffect[gitPatchData, int](func(ctx context.Context) (gitPatchData, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if path == "" {
			return checkGitPatch(ctx, root, clipboard, mapping, previous, unchecked)
		}
		return readGitPatch(ctx, root, path, mapping, previous, unchecked)
	})
}

func (d *gitPatchDialog) selectFile(i int) {
	d.selected = i
	content := d.data.text
	const header = "diff --git "
	if first := strings.Index(content, header); first >= 0 {
		sections := strings.Split(content[first:], "\n"+header)
		if len(sections) == len(d.data.files) {
			content = sections[i]
			if i != 0 {
				content = header + content
			}
		}
	}
	const previewLimit = 48 << 10
	if len(content) > previewLimit {
		content = strings.ToValidUTF8(content[:previewLimit], "�") + "\n\n" + uiText("其余内容已省略，应用时使用完整补丁。")
	}
	d.content.SetText(content)
}

func (m *editorApp) showGitPatches(c ui.C) {
	if export := m.gitPatchExport; export != nil {
		ui.Effect(c.Part("export"), export, 0)
		if path, err, done := export.Take(); done {
			m.gitPatchExport = nil
			notice := gitOperationNotice{action: "导出补丁"}
			if err != nil {
				notice.problem = err.Error()
			} else {
				notice.note = path
			}
			m.addGitNotice(notice)
		}
	}
	d := m.gitPatchImport
	if d == nil {
		return
	}
	if d.read != nil {
		ui.Effect(c.Part("check"), d.read, 0)
		if data, err, done := d.read.Take(); done {
			selected := ""
			if d.selected < len(d.data.files) {
				selected = d.data.files[d.selected].path
			}
			previousMapping := d.data.mapping
			d.read, d.data, d.unchecked = nil, data, maps.Clone(data.unchecked)
			d.problem = data.problem
			if err != nil {
				d.problem = err.Error()
			}
			if d.problem != "" {
				m.showGitPatchCheck(d.problem)
			}
			if len(data.files) > 0 {
				index := slices.IndexFunc(data.files, func(file gitPatchFile) bool { return file.path == selected })
				if index < 0 && previousMapping != data.mapping {
					index = min(d.selected, len(data.files)-1)
				}
				d.selectFile(max(0, index))
			}
		}
	}
	busy := m.tools.git.request != nil || d.applying
	mapping, mappingErr := parseGitPatchMapping(d.strip.Text(), d.directory.Text())
	mappingChanged := mapping != d.data.mapping
	selectionChanged := !maps.Equal(d.unchecked, d.data.unchecked)
	fileCount := len(d.data.selected) + len(d.data.unchecked)
	selectedCount := fileCount - len(d.unchecked)
	submitted := false
	if ui.ModalWith(c, &d.open, uiText("应用 Git 补丁"), ui.ModalSpec{Width: min(980, c.Bounds().Width-26), Height: min(515, c.Bounds().Height-26), NoClose: d.applying}, func() {
		source, sourceDetail := filepath.Base(d.path), d.path
		if d.path == "" {
			source = uiText("剪贴板中的补丁")
			sourceDetail = source
		}
		ui.Text(c, source+"  →  "+m.gitRepositoryLabel(d.root)).Bold().FillWidth().Ellipsis().
			Hit(ui.ID(c.Part("target")), d.root).Tooltip(sourceDetail + "\n" + d.root)
		ui.Row(c.Part("paths")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, uiText("剥离前导层数")).FontSize(12).Shrink(0)
			strip := ui.TextField(c.Part("strip"), &d.strip, uiText("剥离前导层数"), "1").Width(48).Height(29).Disabled(busy).
				Tooltip(uiText("Git 补丁通常剥离 a/ 或 b/ 这一层"))
			ui.Text(c, uiText("目标目录")).FontSize(12).Shrink(0)
			directory := ui.TextField(c.Part("directory"), &d.directory, uiText("目标目录"), uiText("仓库根目录")).Grow(1).MinWidth(70).
				Height(29).Disabled(busy)
			submitted = strip.Submitted() || directory.Submitted()
		})
		if d.applying {
			ui.Text(c, uiText("正在应用补丁…")).Muted()
		} else if d.read != nil {
			ui.Text(c, uiText("正在检查补丁…")).Muted()
		} else if mappingErr != nil {
			ui.Wrap(c, mappingErr.Error()).MaxLines(2).FillWidth().Color(m.theme.Danger)
		} else if mappingChanged {
			ui.Text(c, uiText("路径设置有变化，请重新检查目标文件")).Muted()
		} else if len(d.data.files) != 0 && selectedCount == 0 {
			ui.Text(c, uiText("请勾选至少一个补丁文件")).Muted()
		} else if selectionChanged {
			ui.Text(c, uiText("已更改勾选，请重新检查所选文件")).Muted()
		} else if d.problem != "" {
			ui.Wrap(c, d.problem).MaxLines(4).FillWidth().Color(m.theme.Danger)
		} else {
			message := "可以应用到工作区"
			if selectedCount < fileCount {
				message = "所选文件可以应用到工作区"
			}
			ui.Text(c, uiText(message)).Color(m.theme.Success).FontSize(12)
		}
		if len(d.data.files) == 0 || mappingChanged || mappingErr != nil {
			return
		}
		ui.Row(c.Part("contents")).FillWidth().Grow(1).MinHeight(0).Gap(8).Children(func() {
			ui.Column(c.Part("file-pane")).Width(min(305, max(185, c.Bounds().Width*.26))).Shrink(0).FillHeight().Gap(4).Children(func() {
				ui.Row(c.Part("selection-controls")).FillWidth().Gap(4).Items(ui.Center).Children(func() {
					ui.Text(c, fmt.Sprintf(uiText("已勾选 %d / %d"), selectedCount, fileCount)).FontSize(12).Grow(1).MinWidth(0).Ellipsis()
					label := "全选补丁文件"
					if selectedCount == fileCount {
						label = "取消全选补丁文件"
					}
					if ui.Button(c.Part("all-files"), uiText(label)).Ghost().FontSize(11).Height(26).Disabled(busy || d.read != nil).Clicked() {
						c.After(func() {
							if selectedCount < fileCount {
								d.unchecked = nil
								return
							}
							d.unchecked = make(map[string]bool, fileCount)
							for _, file := range d.data.files {
								d.unchecked[file.path] = true
							}
						})
					}
				})
				d.list.Label = func(i int) string { return d.data.files[i].path }
				ui.List(c.Part("files"), &d.list, len(d.data.files), func(row ui.ListRow) {
					file := d.data.files[row.Index]
					row.Element.Height(34).Children(func() {
						item := ui.Row(row.C).Fill().PadX(6).Gap(5).Items(ui.Center).Radius(5)
						item.HitWith(ui.ID(row.C.Part("file")), uiText("查看补丁文件")+" · "+file.path,
							gfx.HitOptions{Role: gfx.RoleButton, Selected: d.selected == row.Index}).
							Tooltip(file.path).Hover(ui.Look{}.Background(m.theme.Hover))
						if d.selected == row.Index {
							item.Background(m.theme.Selection)
						}
						item.Children(func() {
							checked := !d.unchecked[file.path]
							if ui.Checkbox(row.C.Part("apply-file"), &checked, "").Label(uiText("应用补丁到") + " · " + file.path).
								Shrink(0).Disabled(busy || d.read != nil).Changed() {
								row.C.After(func() {
									if checked {
										delete(d.unchecked, file.path)
									} else {
										if d.unchecked == nil {
											d.unchecked = make(map[string]bool)
										}
										d.unchecked[file.path] = true
									}
								})
							}
							ui.Text(row.C, file.path).Grow(1).MinWidth(0).Ellipsis()
							counts := "+" + file.added + " −" + file.deleted
							if file.added == "-" {
								counts = uiText("二进制")
							} else if file.added == "0" && file.deleted == "0" {
								counts = uiText("属性变更")
							}
							ui.Text(row.C, counts).Muted().FontSize(11).Shrink(0)
						})
						if item.Clicked() && row.Index != d.selected {
							row.C.After(func() { d.selectFile(row.Index) })
						}
					})
				}).FillWidth().Grow(1).MinHeight(0).Scrollbars().Label(uiText("补丁文件"))
			})
			if i, submitted := d.list.Submitted(); submitted && i >= 0 && i < len(d.data.files) && i != d.selected {
				c.After(func() { d.selectFile(i) })
			}
			ui.Column(c.Part("preview")).Grow(1).MinWidth(0).FillHeight().Gap(4).Children(func() {
				name := d.data.files[d.selected].path
				ui.Text(c, uiText("目标文件")+" · "+name).Bold().FontSize(12).FillWidth().Ellipsis().
					Hit(ui.ID(c.Part("mapped-name")), name).Tooltip(name)
				ui.TextArea(c.Part("diff"), &d.content, uiText("补丁内容"), "").ReadOnly(true).Mono().FillWidth().Grow(1).MinHeight(0)
			})
		})
	}, func() {
		canCheck := !busy && d.read == nil && mappingErr == nil
		if ui.Button(c.Part("check"), uiText("重新检查")).Icon(refreshIcon).Ghost().Disabled(!canCheck).Clicked() || canCheck && submitted {
			c.After(func() { m.showGitPatchCheck(""); d.reload(mapping) })
		}
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Disabled(d.applying).Clicked() {
			c.After(func() { m.gitPatchImport = nil })
		}
		ready := canCheck && !mappingChanged && !selectionChanged && d.problem == "" && len(d.data.selected) != 0
		label := "应用补丁"
		if selectedCount < fileCount {
			label = "应用所选文件"
		}
		if ui.Button(c.Part("apply"), uiText(label)).Disabled(!ready).Clicked() {
			c.After(func() {
				m.setGitDirectory(d.root)
				m.tools.git.snapshot.root = d.root
				paths := append([]string{strconv.Itoa(d.data.mapping.strip), d.data.mapping.directory}, d.data.selected...)
				m.startGit(gitApplyPatch, d.data.text, paths)
				d.applying = m.tools.git.request != nil
				if !d.applying {
					d.problem = m.tools.git.issue
				}
			})
		}
	}) || !d.open {
		m.gitPatchImport = nil
	}
}

func (m *editorApp) exportGitPatch(source gitPatchSource) {
	if m.gitPatchExport != nil {
		return
	}
	name := filepath.Base(source.root)
	if source.revision != "" {
		name += "-" + source.revision[:min(8, len(source.revision))]
	}
	destination, err := app.SaveFile(app.SaveFileOptions{Title: uiText("导出 Git 补丁"), SuggestedName: name + ".patch",
		Filters: []app.FileFilter{{Name: uiText("Git 补丁"), Pattern: "*.patch"}}})
	if errors.Is(err, app.ErrCanceled) || err == nil && destination == "" {
		return
	}
	if err != nil {
		m.notifyGitResult("导出补丁", err.Error())
		return
	}
	m.gitPatchExport = ui.NewEffect[string, int](func(ctx context.Context) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		git, err := exec.LookPath(toolName("git.exe"))
		if err != nil {
			return "", err
		}
		patch, err := createGitPatch(ctx, git, source)
		if err != nil {
			return "", err
		}
		err = writeFileAtomically(destination, func(output io.Writer) error {
			_, err := io.WriteString(output, patch)
			return err
		})
		if err != nil {
			return "", fmt.Errorf("%s: %w", filepath.Base(destination), err)
		}
		return destination, nil
	})
	m.invalidator.Invalidate()
}
