package editor

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Yuands9/editorx/internal/markdownoutput/markdownsyntax"
	"github.com/vivaui/viva/ui"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	goldmarktext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	htmlnode "golang.org/x/net/html"
)

type markdownImageAsset struct {
	path, label string
	bytes       int64
	documents   []string
	missing     bool
}

type markdownImageAudit struct {
	rows    []markdownImageAsset
	skipped int
}

type markdownImageAuditPanel struct {
	root               string
	open               bool
	filter             string
	lastFilter         string
	search             ui.Field
	lastSearch         string
	bySize, lastBySize bool
	references         *markdownImageAsset
	referenceList      ui.ListState
	filtered           []markdownImageAsset
	list               ui.ListState
	result             markdownImageAudit
	problem            string
	warning            string
	request            *ui.EffectState[markdownImageAudit, int]
	verify             *ui.EffectState[bool, int]
	recycle            string
	recycleInfo        os.FileInfo
	drafts             []markdownAssetDraft
}

type markdownAssetDraft struct{ path, source string }

var markdownGFMParser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()

func auditMarkdownImages(ctx context.Context, root string, catalog *projectFileCatalog, buffers map[string]string) (markdownImageAudit, error) {
	paths, skipped, err := projectPathsForMarkdownScan(ctx, root, catalog)
	result := markdownImageAudit{skipped: skipped}
	if err != nil {
		return result, err
	}
	folder, err := os.OpenRoot(root)
	if err != nil {
		return result, err
	}
	defer folder.Close()
	assets := make(map[string]markdownImageAsset)
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if !isImageFile(path) {
			continue
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			continue
		}
		info, err := folder.Stat(relative)
		if err != nil || !info.Mode().IsRegular() {
			result.skipped++
			continue
		}
		assets[strings.ToLower(path)] = markdownImageAsset{path: path, label: filepath.ToSlash(relative), bytes: info.Size()}
	}
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if format := documentFormat(path); format != "Markdown" && format != "HTML" {
			continue
		}
		value, open := buffers[strings.ToLower(path)]
		if !open {
			doc, err := readDirectoryDocument(ctx, path)
			if err != nil {
				result.skipped++
				continue
			}
			value = doc.saved
		}
		if len(value) > directorySearchFileLimit {
			result.skipped++
			continue
		}
		if !strings.ContainsAny(value, "[<") {
			continue
		}
		seen := make(map[string]bool)
		record := func(imagePath string) {
			relative, err := filepath.Rel(root, imagePath)
			if err != nil || !filepath.IsLocal(relative) {
				return
			}
			key := strings.ToLower(imagePath)
			if seen[key] {
				return
			}
			seen[key] = true
			asset, known := assets[key]
			if !known {
				info, err := folder.Stat(relative)
				if err != nil && !os.IsNotExist(err) {
					result.skipped++
					return
				}
				asset = markdownImageAsset{path: imagePath, label: filepath.ToSlash(relative),
					missing: err != nil || !info.Mode().IsRegular()}
				if !asset.missing {
					asset.bytes = info.Size()
				}
			}
			asset.documents = append(asset.documents, path)
			assets[key] = asset
		}
		if err := walkMarkdownImageReferences(ctx, path, value, record); err != nil {
			return result, err
		}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	result.rows = make([]markdownImageAsset, 0, len(assets))
	for _, asset := range assets {
		result.rows = append(result.rows, asset)
	}
	slices.SortFunc(result.rows, func(left, right markdownImageAsset) int {
		if left.missing != right.missing {
			if left.missing {
				return -1
			}
			return 1
		}
		return strings.Compare(left.label, right.label)
	})
	return result, nil
}

func walkMarkdownImageReferences(ctx context.Context, document, value string, visit func(string)) error {
	directory := filepath.Dir(document)
	record := func(destination string, image bool) {
		// Strip URL suffixes before decoding so a literal %23 remains part of the filename.
		destination = strings.TrimSpace(destination)
		if i := strings.IndexAny(destination, "?#"); i >= 0 {
			destination = destination[:i]
		}
		var path string
		if local, ok := markdownsyntax.LocalImagePath(destination); ok {
			path = filepath.Join(directory, filepath.FromSlash(local))
		} else if filepath.IsAbs(destination) {
			path = filepath.Clean(destination)
		} else {
			path = lspURIPath(destination)
		}
		if path != "" && (image || isImageFile(path)) {
			visit(path)
		}
	}
	if documentFormat(document) == "HTML" {
		return walkHTMLImageReferences(ctx, strings.NewReader(value), record)
	}
	source := []byte(value)
	doc := markdownGFMParser.Parse(goldmarktext.NewReader(source))
	return ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if err := ctx.Err(); err != nil {
			return ast.WalkStop, err
		}
		if !entering {
			return ast.WalkContinue, nil
		}
		var segments *goldmarktext.Segments
		switch ref := node.(type) {
		case *ast.Image:
			record(string(util.URLEscape(ref.Destination, true)), true)
		case *ast.Link:
			record(string(util.URLEscape(ref.Destination, true)), false)
		case *ast.RawHTML:
			segments = ref.Segments
		case *ast.HTMLBlock:
			segments = ref.Lines()
		}
		if segments != nil {
			if err := walkHTMLImageReferences(ctx, bytes.NewReader(segments.Value(source)), record); err != nil {
				return ast.WalkStop, err
			}
		}
		return ast.WalkContinue, nil
	})
}

func walkHTMLImageReferences(ctx context.Context, source io.Reader, record func(string, bool)) error {
	lexer := htmlnode.NewTokenizer(source)
	for token := lexer.Next(); token != htmlnode.ErrorToken; token = lexer.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if token != htmlnode.StartTagToken && token != htmlnode.SelfClosingTagToken {
			continue
		}
		tag, attr := lexer.TagName()
		for attr {
			key, value, more := lexer.TagAttr()
			switch string(key) {
			case "src", "href", "poster":
				record(string(value), string(tag) == "img" && string(key) == "src")
			case "srcset":
				for candidate := range strings.SplitSeq(string(value), ",") {
					if fields := strings.Fields(candidate); len(fields) > 0 {
						record(fields[0], false)
					}
				}
			}
			attr = more
		}
	}
	if err := lexer.Err(); err != io.EOF {
		return err
	}
	return nil
}

func (m *editorApp) openMarkdownImageAudit(tab *editorTab) {
	if tab.doc.path == "" || tab != m.active || m.interactionBlocked() {
		return
	}
	root := m.markdownImageScope(tab)
	panel := &markdownImageAuditPanel{root: root, open: true, filter: "all"}
	m.markdownImageAudit = panel
	m.refreshMarkdownImageAudit(panel)
}

func (m *editorApp) refreshMarkdownImageAudit(panel *markdownImageAuditPanel) {
	root := panel.root
	catalog, buffers := m.watchedProjectCatalog(root), m.markdownOpenBuffers(root)
	panel.request = ui.NewEffect[markdownImageAudit, int](func(ctx context.Context) (markdownImageAudit, error) {
		return auditMarkdownImages(ctx, root, catalog, buffers)
	})
	panel.problem, panel.warning, panel.list = "", "", ui.ListState{}
	panel.lastFilter, panel.filtered = "", nil
	panel.references = nil
	m.invalidator.Invalidate()
}

func markdownImageAuditCategory(kind string) string {
	switch kind {
	case "missing":
		return uiText("缺失图片")
	case "unused":
		return uiText("未发现引用")
	case "referenced":
		return uiText("已引用图片")
	default:
		return uiText("全部图片")
	}
}

func (m *editorApp) markdownImageAuditDialog(c ui.C) {
	panel := m.markdownImageAudit
	if panel == nil {
		return
	}
	if panel.request != nil {
		ui.Effect(c, panel.request, 0)
		if result, err, done := panel.request.Take(); done {
			panel.result, panel.request = result, nil
			if err != nil {
				panel.problem = fmt.Sprintf(uiText("扫描图片资产失败：%v"), err)
			}
		}
	}
	if panel.verify != nil {
		ui.Effect(c, panel.verify, 0)
		if safe, err, done := panel.verify.Take(); done {
			panel.verify = nil
			path, info := panel.recycle, panel.recycleInfo
			drafts := panel.drafts
			panel.recycle, panel.recycleInfo, panel.drafts = "", nil, nil
			switch {
			case err != nil:
				panel.warning = fmt.Sprintf(uiText("无法移到回收站：%s"), err.Error())
			case !safe || !slices.Equal(drafts, m.markdownAssetDrafts(panel.root)):
				panel.warning = uiText("图片仍有引用、文档已变化或扫描未完成，已保留文件")
			default:
				if err := recycleMarkdownAsset(panel.root, path, info); err != nil {
					panel.warning = fmt.Sprintf(uiText("无法移到回收站：%s"), err.Error())
				} else {
					m.status = fmt.Sprintf(uiText("已移到回收站：%s"), filepath.Base(path))
					m.refreshMarkdownImageAudit(panel)
				}
			}
		}
	}
	ui.ModalWith(c, &panel.open, uiText("项目图片资产"), ui.ModalSpec{Width: 675}, func() {
		if asset := panel.references; asset != nil {
			ui.Wrap(c, asset.label).Bold().FillWidth()
			ui.List(c.Part("references"), &panel.referenceList, len(asset.documents), func(row ui.ListRow) {
				path := asset.documents[row.Index]
				label, _ := filepath.Rel(panel.root, path)
				row.Element.Height(36).PadX(8).Tooltip(path).Children(func() {
					ui.Text(row.C, label).FillWidth().Ellipsis()
				})
				if row.Element.Clicked() {
					c.After(func() { m.markdownImageAudit = nil; m.loadTextFile(path, "", nil) })
				}
			}).FillWidth().Height(min(320, float32(36*len(asset.documents))))
			return
		}
		if panel.recycle != "" {
			ui.Wrap(c, panel.recycle)
			label := "确认后将重新检查扫描范围内的 Markdown 和 HTML 文件及其打开的草稿。请确认其他位置没有使用这张图片。"
			if panel.verify != nil {
				label = "正在重新检查图片引用…"
			}
			ui.Wrap(c, uiText(label)).Muted()
			ui.Wrap(c, fmt.Sprintf(uiText("扫描目录：%s"), panel.root)).Muted()
			return
		}
		if panel.request != nil {
			ui.Text(c, uiText("正在检查项目图片引用…")).Muted()
			return
		}
		if panel.problem != "" {
			ui.Wrap(c, panel.problem).Color(m.theme.Danger)
			return
		}
		if panel.warning != "" {
			ui.Wrap(c, panel.warning).Color(m.theme.Danger)
		}
		ui.Row(c.Part("options")).FillWidth().Gap(10).Items(ui.Center).Children(func() {
			ui.TextField(c.Part("search"), &panel.search, uiText("筛选图片"), uiText("搜索文件名或路径")).Grow(1).MinWidth(0).Height(32)
			ui.Select(c, &panel.filter, []string{"all", "referenced", "missing", "unused"}, markdownImageAuditCategory).
				Label(uiText("图片状态")).Width(146)
			ui.Checkbox(c.Part("size"), &panel.bySize, uiText("大图优先"))
		})
		if panel.result.skipped > 0 {
			ui.Wrap(c, fmt.Sprintf(uiText("有 %d 处无法扫描，部分引用可能未列出"), panel.result.skipped)).Muted()
		}
		search := strings.ToLower(strings.TrimSpace(panel.search.Text()))
		if panel.lastFilter != panel.filter || panel.lastSearch != search || panel.lastBySize != panel.bySize {
			panel.lastSearch, panel.lastBySize = search, panel.bySize
			panel.lastFilter, panel.list = panel.filter, ui.ListState{}
			panel.filtered = panel.result.rows
			if panel.filter != "all" || search != "" || panel.bySize {
				panel.filtered = nil
				for _, asset := range panel.result.rows {
					if search != "" && !strings.Contains(strings.ToLower(asset.label), search) {
						continue
					}
					category := "referenced"
					if asset.missing {
						category = "missing"
					} else if len(asset.documents) == 0 {
						category = "unused"
					}
					if panel.filter == "all" || panel.filter == category {
						panel.filtered = append(panel.filtered, asset)
					}
				}
				if panel.bySize {
					slices.SortStableFunc(panel.filtered, func(a, b markdownImageAsset) int { return cmp.Compare(b.bytes, a.bytes) })
				}
			}
		}
		rows := panel.filtered
		if len(rows) == 0 {
			ui.Text(c, uiText("没有匹配的图片")).Muted()
			return
		}
		panel.list.Label = func(index int) string { return rows[index].label }
		ui.List(c.Part("images"), &panel.list, len(rows), func(row ui.ListRow) {
			asset := rows[row.Index]
			var names []string
			for _, path := range asset.documents[:min(3, len(asset.documents))] {
				name, _ := filepath.Rel(panel.root, path)
				names = append(names, filepath.ToSlash(name))
			}
			row.Element.Height(50).PadX(6).Tooltip(asset.path).Children(func() {
				ui.Row(row.C).Fill().Items(ui.Center).Gap(6).Children(func() {
					ui.Column(row.C).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(row.C, asset.label).FillWidth().Ellipsis()
						detail := markdownImageAuditCategory("unused")
						if len(asset.documents) > 0 {
							detail = fmt.Sprintf(uiText("%d 份文档引用 · %s"), len(asset.documents), strings.Join(names[:min(3, len(names))], "、"))
						}
						if asset.missing {
							detail = uiText("缺失图片") + " · " + detail
						}
						ui.Text(row.C, detail).FillWidth().Ellipsis().Muted().FontSize(11)
					})
					if !asset.missing {
						ui.Text(row.C, historySize(asset.bytes)).FontSize(12).Muted().Shrink(0)
						if ui.Button(row.C.Part("folder"), uiText("打开图片所在目录")).Icon(folderOpenIcon).IconOnly().Ghost().Size(28, 28).Tooltip(uiText("打开图片所在目录")).Clicked() {
							c.After(func() { m.openExplorerFolder(filepath.Dir(asset.path)) })
						}
					}
					if len(asset.documents) > 0 && ui.Button(row.C.Part("refs"), uiText("查看引用")).Ghost().Height(28).Clicked() {
						c.After(func() { panel.references = &asset; panel.referenceList = ui.ListState{} })
					}
					if !asset.missing && len(asset.documents) == 0 &&
						ui.Button(row.C.Part("recycle"), uiText("移到回收站…")).Ghost().Height(28).
							Disabled(panel.result.skipped != 0).Clicked() {
						c.After(func() {
							info, err := os.Lstat(asset.path)
							if err != nil || !info.Mode().IsRegular() {
								panel.warning = uiText("原图片已变化，请重新扫描")
								return
							}
							panel.recycle, panel.recycleInfo, panel.warning = asset.path, info, ""
						})
					}
				})
			})
			if row.Element.Clicked() {
				c.After(func() { m.openAuditedMarkdownImage(panel, asset) })
			}
		}).FillWidth().Height(min(320, float32(50*len(rows))))
		if index, submitted := panel.list.Submitted(); submitted && index >= 0 && index < len(rows) {
			c.After(func() { m.openAuditedMarkdownImage(panel, rows[index]) })
		}
	}, func() {
		if panel.references != nil {
			if ui.Button(c, uiText("返回图片列表")).Ghost().Clicked() {
				panel.references = nil
			}
			return
		}
		if panel.recycle != "" {
			if ui.Button(c.Part("cancel-recycle"), uiText("取消")).Ghost().Disabled(panel.verify != nil).Clicked() {
				panel.recycle, panel.recycleInfo = "", nil
			}
			if ui.Button(c.Part("confirm-recycle"), uiText("确认移到回收站")).Destructive().Disabled(panel.verify != nil).Clicked() {
				c.After(func() { m.verifyMarkdownAssetRecycle(panel) })
			}
			return
		}
		if ui.Button(c, uiText("重新扫描")).Ghost().Disabled(panel.request != nil).Clicked() {
			c.After(func() { m.refreshMarkdownImageAudit(panel) })
		}
		if ui.Button(c, uiText("关闭")).Clicked() {
			panel.open = false
		}
	})
	if !panel.open {
		m.markdownImageAudit = nil
	}
}

func (m *editorApp) markdownAssetDrafts(root string) []markdownAssetDraft {
	var drafts []markdownAssetDraft
	for _, window := range m.protectionWindows() {
		for _, tab := range window.tabs {
			format := documentFormat(tab.doc.path)
			if format != "Markdown" && format != "HTML" || !gitPathWithin(root, tab.doc.path) ||
				tab.pendingText != nil || !historyEditableTab(tab) {
				continue
			}
			if source := tab.source.text.CommittedString(); source != tab.doc.saved {
				drafts = append(drafts, markdownAssetDraft{tab.doc.path, source})
			}
		}
	}
	return drafts
}

func (m *editorApp) verifyMarkdownAssetRecycle(panel *markdownImageAuditPanel) {
	panel.drafts = m.markdownAssetDrafts(panel.root)
	path, root, drafts := panel.recycle, panel.root, panel.drafts
	panel.verify = ui.NewEffect[bool, int](func(ctx context.Context) (bool, error) {
		result, err := auditMarkdownImages(ctx, root, nil, nil)
		if err != nil || result.skipped != 0 {
			return false, err
		}
		asset := slices.IndexFunc(result.rows, func(row markdownImageAsset) bool {
			return editorPathsEqual(path, row.path)
		})
		if asset < 0 || result.rows[asset].missing || len(result.rows[asset].documents) > 0 {
			return false, nil
		}
		for _, draft := range drafts {
			if len(draft.source) > directorySearchFileLimit {
				return false, nil
			}
			found := false
			err := walkMarkdownImageReferences(ctx, draft.path, draft.source, func(imagePath string) {
				found = found || editorPathsEqual(path, imagePath)
			})
			if err != nil || found {
				return false, err
			}
		}
		return true, nil
	})
}

func recycleMarkdownAsset(root, path string, before os.FileInfo) error {
	relative, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(relative) || !isImageFile(path) {
		return os.ErrInvalid
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	current, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if editorPathKey(resolved) != editorPathKey(filepath.Join(resolvedRoot, relative)) ||
		!current.Mode().IsRegular() || !os.SameFile(before, current) ||
		before.ModTime() != current.ModTime() || before.Size() != current.Size() {
		return errors.New(uiText("原图片已变化，请重新扫描"))
	}
	return recycleProjectEntry(resolved)
}

func (m *editorApp) openAuditedMarkdownImage(panel *markdownImageAuditPanel, asset markdownImageAsset) {
	if m.markdownImageAudit != panel {
		return
	}
	path := asset.path
	if asset.missing && len(asset.documents) != 0 {
		path = asset.documents[0]
	}
	m.markdownImageAudit = nil
	m.loadTextFile(path, "", nil)
}
