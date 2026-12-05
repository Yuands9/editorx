package editor

import (
	"bytes"
	"context"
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
	documents   []string
	missing     bool
}

type markdownImageAudit struct {
	rows    []markdownImageAsset
	skipped int
}

type markdownImageAuditPanel struct {
	root    string
	open    bool
	filter  string
	list    ui.ListState
	result  markdownImageAudit
	problem string
	request *ui.EffectState[markdownImageAudit, int]
}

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
		directory := strings.Split(filepath.ToSlash(filepath.Dir(relative)), "/")
		if slices.ContainsFunc(directory, func(name string) bool { return strings.EqualFold(name, "assets") }) {
			assets[strings.ToLower(path)] = markdownImageAsset{path: path, label: filepath.ToSlash(relative)}
		}
	}
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if documentFormat(path) != "Markdown" {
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
		record := func(destination string, image bool) {
			local, valid := markdownsyntax.LocalImagePath(destination)
			if !valid || !image && !isImageFile(local) {
				return
			}
			imagePath := filepath.Join(filepath.Dir(path), filepath.FromSlash(local))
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
			if !known || len(asset.documents) == 0 {
				info, err := folder.Stat(relative)
				if err != nil && !os.IsNotExist(err) {
					result.skipped++
					return
				}
				asset = markdownImageAsset{path: imagePath, label: filepath.ToSlash(relative),
					missing: err != nil || !info.Mode().IsRegular()}
			}
			asset.documents = append(asset.documents, path)
			assets[key] = asset
		}
		if err := walkMarkdownImageReferences(ctx, []byte(value), record); err != nil {
			return result, err
		}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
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

func walkMarkdownImageReferences(ctx context.Context, source []byte, record func(string, bool)) error {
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
			lexer := htmlnode.NewTokenizer(bytes.NewReader(segments.Value(source)))
			for token := lexer.Next(); token != htmlnode.ErrorToken; token = lexer.Next() {
				if token != htmlnode.StartTagToken && token != htmlnode.SelfClosingTagToken {
					continue
				}
				tag, attr := lexer.TagName()
				if string(tag) != "img" {
					continue
				}
				for attr {
					key, value, more := lexer.TagAttr()
					if string(key) == "src" {
						record(string(value), true)
					}
					attr = more
				}
			}
			if err := lexer.Err(); err != nil && err != io.EOF {
				return ast.WalkStop, err
			}
		}
		return ast.WalkContinue, nil
	})
}

func (m *editorApp) openMarkdownImageAudit(tab *editorTab) {
	root := m.projectRoot(tab.doc.path)
	if root == "" || tab != m.active || m.interactionBlocked() {
		return
	}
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
	panel.problem, panel.list = "", ui.ListState{}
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
	ui.ModalWith(c, &panel.open, uiText("项目图片资产"), ui.ModalSpec{Width: 675}, func() {
		if panel.request != nil {
			ui.Text(c, uiText("正在检查项目图片引用…")).Muted()
			return
		}
		if panel.problem != "" {
			ui.Wrap(c, panel.problem).Color(m.theme.Danger)
			return
		}
		ui.Select(c, &panel.filter, []string{"all", "referenced", "missing", "unused"}, markdownImageAuditCategory).
			Label(uiText("图片状态")).FillWidth()
		if panel.result.skipped > 0 {
			ui.Wrap(c, fmt.Sprintf(uiText("有 %d 处无法扫描，部分引用可能未列出"), panel.result.skipped)).Muted()
		}
		var rows []markdownImageAsset
		for _, asset := range panel.result.rows {
			category := "referenced"
			if asset.missing {
				category = "missing"
			} else if len(asset.documents) == 0 {
				category = "unused"
			}
			if panel.filter == "all" || panel.filter == category {
				rows = append(rows, asset)
			}
		}
		if len(rows) == 0 {
			ui.Text(c, uiText("没有匹配的图片")).Muted()
			return
		}
		panel.list.Label = func(index int) string { return rows[index].label }
		ui.List(c.Part("images"), &panel.list, len(rows), func(row ui.ListRow) {
			asset := rows[row.Index]
			names := make([]string, 0, len(asset.documents))
			for _, path := range asset.documents {
				name, _ := filepath.Rel(panel.root, path)
				names = append(names, filepath.ToSlash(name))
			}
			row.Element.Height(50).PadX(6).Tooltip(strings.Join(names, "\n")).Children(func() {
				ui.Column(row.C).Fill().Gap(3).Children(func() {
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
			})
			if row.Element.Clicked() {
				c.After(func() { m.openAuditedMarkdownImage(panel, asset) })
			}
		}).FillWidth().Height(min(320, float32(50*len(rows))))
		if index, submitted := panel.list.Submitted(); submitted && index >= 0 && index < len(rows) {
			c.After(func() { m.openAuditedMarkdownImage(panel, rows[index]) })
		}
	}, func() {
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
