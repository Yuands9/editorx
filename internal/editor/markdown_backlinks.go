package editor

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	goldmarktext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var markdownBacklinkParser = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithInlineParsers(util.Prioritized(markdownWikiParser{}, 150))),
).Parser()

var markdownWikiSource = parser.NewContextKey()
var markdownWikiLinkKind = ast.NewNodeKind("MarkdownWikiFileLink")

type markdownWikiLink struct {
	ast.BaseInline
	target string
}

func (link *markdownWikiLink) Kind() ast.NodeKind { return markdownWikiLinkKind }

func (link *markdownWikiLink) Dump(source []byte, level int) {
	ast.DumpHelper(link, source, level, map[string]string{"Target": link.target}, nil)
}

type markdownWikiParser struct{}

func (markdownWikiParser) Trigger() []byte { return []byte{'['} }

func (markdownWikiParser) Parse(_ ast.Node, reader goldmarktext.Reader, ctx parser.Context) ast.Node {
	line, segment := reader.PeekLine()
	if len(line) < 2 || line[1] != '[' || segment.Padding != 0 {
		return nil
	}
	source := ctx.Get(markdownWikiSource).(string)
	_, target, end := markdown.ParseWikiLink(source, segment.Start)
	if end < 0 || end > segment.Stop || strings.HasPrefix(target, "#") {
		return nil
	}
	reader.Advance(end - segment.Start)
	link := &markdownWikiLink{target: target}
	link.SetPos(segment.Start)
	return link
}

func (markdownWikiParser) CloseBlock(ast.Node, parser.Context) {}

type markdownBacklink struct {
	path, relative, excerpt string
	line, column, offset    int
	digest                  [sha256.Size]byte
}

type markdownBacklinkResults struct {
	links   []markdownBacklink
	skipped int
	partial bool
}

type markdownBacklinkPanel struct {
	tab          *editorTab
	root, target string
	open         bool
	list         ui.ListState
	result       markdownBacklinkResults
	problem      string
	request      *ui.EffectState[markdownBacklinkResults, int]
}

func scanMarkdownBacklinks(ctx context.Context, root, target string, buffers map[string]string, catalog *projectFileCatalog) (markdownBacklinkResults, error) {
	paths, skipped, err := projectMarkdownPaths(ctx, root, catalog)
	result := markdownBacklinkResults{skipped: skipped}
	if err != nil {
		return result, err
	}
	files := indexMarkdownWikiFiles(root, paths)
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if strings.EqualFold(path, target) {
			continue
		}
		value, open := buffers[strings.ToLower(path)]
		if !open {
			doc, err := readDirectoryDocument(ctx, path)
			if err != nil {
				if canceled := ctx.Err(); canceled != nil {
					return result, canceled
				}
				result.skipped++
				continue
			}
			value = doc.saved
		}
		if len(value) > directorySearchFileLimit {
			result.skipped++
			continue
		}
		positions, truncated, err := markdownBacklinkPositions(ctx, files, path, target, value, directorySearchLimit-len(result.links))
		if err != nil {
			return result, err
		}
		if len(positions) != 0 {
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return result, err
			}
			name, digest := filepath.ToSlash(relative), sha256.Sum256([]byte(value))
			line, column, lineStart, cursor := 1, 1, 0, 0
			for _, position := range positions {
				for next := strings.IndexByte(value[cursor:position], '\n'); next >= 0; next = strings.IndexByte(value[cursor:position], '\n') {
					cursor += next + 1
					lineStart, column = cursor, 1
					line++
				}
				column += utf8.RuneCountInString(value[cursor:position])
				cursor = position
				excerpt := newSearchResultLine(line, column, 0, int64(position), value[lineStart:position], value[position:], false)
				result.links = append(result.links, markdownBacklink{
					path: path, relative: name, excerpt: excerpt.excerpt, line: line, column: column, offset: position, digest: digest,
				})
			}
		}
		if truncated {
			result.partial = true
			break
		}
	}
	return result, nil
}

func markdownBacklinkPositions(ctx context.Context, files markdownWikiFiles, path, target, value string, limit int) ([]int, bool, error) {
	if !strings.Contains(value, "[") {
		return nil, false, nil
	}
	parseContext := parser.NewContext()
	parseContext.Set(markdownWikiSource, value)
	document := markdownBacklinkParser.Parse(goldmarktext.NewReader([]byte(value)), parser.WithContext(parseContext))
	directory := filepath.Dir(path)
	var positions []int
	truncated := false
	err := ast.Walk(document, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if err := ctx.Err(); err != nil {
			return ast.WalkStop, err
		}
		if !entering {
			return ast.WalkContinue, nil
		}
		behavior, resolved := ast.WalkContinue, ""
		switch link := node.(type) {
		case *ast.Link:
			behavior = ast.WalkSkipChildren
			if destination := markdownRelativeLink(string(util.URLEscape(link.Destination, true))); destination != nil {
				resolved = filepath.Join(directory, filepath.FromSlash(destination.Path))
			}
		case *ast.Image:
			return ast.WalkSkipChildren, nil
		case *markdownWikiLink:
			name, _ := markdownWikiTarget(link.target)
			resolved, _ = files.resolve(path, name)
		}
		if !strings.EqualFold(resolved, target) || node.Pos() < 0 || node.Pos() >= len(value) {
			return behavior, nil
		}
		if len(positions) == limit {
			truncated = true
			return ast.WalkStop, nil
		}
		positions = append(positions, node.Pos())
		return behavior, nil
	})
	slices.Sort(positions)
	return positions, truncated, err
}

func (m *editorApp) markdownBacklinksPopover(c ui.C, tab *editorTab, anchor ui.Box, root string, available bool) {
	if m.backlinksPinned && !m.markdownOutlineFloating(tab) {
		return
	}
	panel := m.backlinks
	if panel == nil || panel.tab != tab {
		return
	}
	if !available || panel.target != tab.doc.path || panel.root != root || !panel.open {
		m.backlinks = nil
		return
	}
	m.updateMarkdownBacklinks(c, panel)
	ui.PopoverWith(c.Part("panel"), anchor, ui.PopoverSpec{Width: 450, Align: ui.End, Padding: 8, Instant: true}, &panel.open, func() {
		if !m.markdownOutlineFloating(tab) && ui.Button(c, uiText("固定到侧栏")).Ghost().Clicked() {
			m.backlinksPinned, m.backlinksShowOutline = true, false
		}
		m.markdownBacklinksView(c, panel, false)
	})
	if !panel.open {
		m.backlinks = nil
	}
}

func (m *editorApp) updateMarkdownBacklinks(c ui.C, panel *markdownBacklinkPanel) {
	if panel.request == nil {
		return
	}
	ui.Effect(c, panel.request, 0)
	if result, err, done := panel.request.Take(); done {
		panel.result, panel.request = result, nil
		if err != nil {
			panel.problem = fmt.Sprintf(uiText("扫描反向链接失败：%v"), err)
		}
	}
}

func (m *editorApp) markdownBacklinksSidebar(c ui.C, tab *editorTab, blocked bool) {
	ui.Flow(c).FillWidth().Pad(6).Gap(4).LineGap(3).Items(ui.Center).Children(func() {
		backlinks := ui.Button(c, uiText("反向链接")).Ghost().Disabled(blocked)
		outline := ui.Button(c, uiText("文档大纲")).Ghost().Disabled(blocked)
		if m.backlinksShowOutline {
			outline.Secondary()
		} else {
			backlinks.Secondary()
		}
		if backlinks.Clicked() {
			m.backlinksShowOutline = false
		}
		if outline.Clicked() {
			m.backlinksShowOutline = true
		}
		if ui.Button(c, uiText("取消固定")).Ghost().Disabled(blocked).Clicked() {
			m.backlinksPinned, m.backlinks = false, nil
		}
	})
	if !m.backlinksPinned {
		return
	}
	if m.backlinksShowOutline {
		m.outlinePanel(c, tab)
		return
	}
	target := tab.doc.path
	root := m.projectRoot(target)
	if root == "" || documentFormat(target) != "Markdown" {
		ui.Wrap(c, uiText("请打开项目内的 Markdown 文件")).Muted().Pad(8)
		return
	}
	panel := m.backlinks
	if panel == nil || panel.tab != tab || panel.root != root || panel.target != target {
		if blocked {
			return
		}
		m.openMarkdownBacklinks(tab, root, target)
		panel = m.backlinks
		if panel == nil {
			return
		}
	}
	m.updateMarkdownBacklinks(c, panel)
	if ui.Button(c, uiText("刷新反向链接")).Ghost().Disabled(blocked || panel.request != nil).Clicked() {
		c.After(func() { m.openMarkdownBacklinks(tab, root, target) })
	}
	m.markdownBacklinksView(c, panel, true)
}

func (m *editorApp) openMarkdownBacklinks(tab *editorTab, root, target string) {
	if m.active != tab || root == "" || tab.doc.path != target || m.interactionBlocked() {
		return
	}
	buffers := m.markdownOpenBuffers(root)
	catalog := m.watchedProjectCatalog(root)
	panel := &markdownBacklinkPanel{tab: tab, root: root, target: target, open: true}
	panel.request = ui.NewEffect[markdownBacklinkResults, int](func(ctx context.Context) (markdownBacklinkResults, error) {
		return scanMarkdownBacklinks(ctx, root, target, buffers, catalog)
	})
	m.backlinks = panel
	m.invalidator.Invalidate()
}

func (m *editorApp) markdownOpenBuffers(root string) map[string]string {
	buffers := make(map[string]string)
	for _, candidate := range m.tabs {
		if candidate.pendingText != nil || documentFormat(candidate.doc.path) != "Markdown" || !historyEditableTab(candidate) {
			continue
		}
		if _, inside := aiRelativeTo(root, candidate.doc.path); inside {
			buffers[strings.ToLower(candidate.doc.path)] = candidate.source.text.CommittedString()
		}
	}
	return buffers
}

func (m *editorApp) markdownBacklinksView(c ui.C, panel *markdownBacklinkPanel, docked bool) {
	column := ui.Column(c).FillWidth().Gap(6).Pad(6)
	if docked {
		column.Grow(1).MinHeight(0)
	}
	column.Children(func() {
		ui.Text(c, fmt.Sprintf(uiText("引用 %s 的文档"), filepath.Base(panel.target))).FillWidth().Ellipsis().Bold()
		if panel.request != nil {
			ui.Text(c, uiText("正在扫描项目 Markdown…")).Muted().FontSize(12)
			return
		}
		if panel.problem != "" {
			ui.Wrap(c, panel.problem).FillWidth().Color(m.theme.Danger).FontSize(12)
		}
		if len(panel.result.links) == 0 && panel.problem == "" {
			ui.Text(c, uiText("未找到引用")).Muted().FontSize(12)
		}
		if len(panel.result.links) != 0 {
			label := func(index int) string {
				link := panel.result.links[index]
				return fmt.Sprintf("%s:%d:%d", link.relative, link.line, link.column)
			}
			panel.list.Label = label
			list := ui.List(c.Part("results"), &panel.list, len(panel.result.links), func(row ui.ListRow) {
				link := panel.result.links[row.Index]
				row.Element.Height(43).PadX(8).Tooltip(label(row.Index)).Children(func() {
					ui.Column(row.C).Fill().Gap(2).Children(func() {
						ui.Text(row.C, label(row.Index)).FillWidth().Ellipsis().FontSize(12)
						ui.Text(row.C, link.excerpt).FillWidth().Ellipsis().Muted().FontSize(11)
					})
				})
				if row.Element.Clicked() {
					c.After(func() { m.jumpMarkdownBacklink(panel, link) })
				}
			}).FillWidth()
			if docked {
				list.Grow(1).MinHeight(0)
			} else {
				list.Height(min(float32(43*len(panel.result.links)), max(75, min(300, c.Bounds().Height-210))))
			}
			if index, submitted := panel.list.Submitted(); submitted {
				link := panel.result.links[index]
				c.After(func() { m.jumpMarkdownBacklink(panel, link) })
			}
		}
		if panel.result.skipped != 0 {
			ui.Text(c, fmt.Sprintf(uiText("有 %d 处无法扫描"), panel.result.skipped)).Muted().FontSize(11)
		}
		if panel.result.partial {
			ui.Text(c, fmt.Sprintf(uiText("仅显示前 %d 处引用"), directorySearchLimit)).Muted().FontSize(11)
		}
	})
}

func (m *editorApp) jumpMarkdownBacklink(panel *markdownBacklinkPanel, link markdownBacklink) {
	if m.backlinks != panel || m.active != panel.tab {
		return
	}
	panel.open, m.backlinks = false, nil
	m.loadTextFile(link.path, "", func(tab *editorTab) {
		if tab == nil || tab.protection != nil || tab.largeText != nil {
			return
		}
		value := tab.source.text.CommittedString()
		if sha256.Sum256([]byte(value)) != link.digest {
			m.status = uiText("引用文件已变化，请重新扫描反向链接")
			m.invalidator.Invalidate()
			return
		}
		if tab.showingDocumentTranslation() {
			m.closeDocumentTranslation(tab)
		}
		if tab.markdownMode == "预览" {
			tab.markdownMode = "分屏"
		}
		m.restoreNavigationCaret(tab, editorLocation{offset: link.offset})
		m.status = fmt.Sprintf(uiText("已定位 %s · 行 %d，列 %d"), tab.title(), link.line, link.column)
		m.invalidator.Invalidate()
	})
}
