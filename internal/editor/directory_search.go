package editor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/text/find"
	"github.com/vivaui/viva/ui"
)

const directorySearchLimit = 5000
const directorySearchFileLimit = 64 << 20
const directorySearchVisitLimit = 100000
const directorySearchDefaultExclude = ".git;.hg;.svn;node_modules;.dev"

type directorySearchHit struct {
	path, excerpt string
	line, column  int
	span          text.Span
	preview       *directoryHitPreview
}

type directoryHitPreview struct {
	line          searchResultLine
	before, after []string
}

type directorySearchResult struct {
	query          *find.Query
	hits           []directorySearchHit
	rows           []int // First occurrence in each displayed project-search excerpt.
	files, skipped int
	matchedFiles   int
	partial        bool
}
type directorySearchState struct {
	panelOpen                                                bool
	projectContentScope                                      string
	projectContentUnsavedOnly                                bool
	allProjects                                              bool
	replaceMode                                              bool
	replacement                                              ui.Field
	plan                                                     *directoryReplacementPlan
	planRequest                                              *ui.EffectState[*directoryReplacementPlan, int]
	replaceJob                                               *directoryReplacementJob
	replacing                                                bool
	replaceIndex, replacedFiles                              int
	replaceProblems                                          []string
	open, focus, caseSensitive, wholeWord, regularExpression bool
	root, query, include, exclude                            ui.Field
	list                                                     ui.ListState
	scroll                                                   float32
	result                                                   directorySearchResult
	problem                                                  string
	request                                                  *ui.EffectState[directorySearchResult, int]
	progress                                                 *atomic.Pointer[directorySearchResult]
	cancel                                                   context.CancelFunc
}

func (m *editorApp) openDirectorySearch(root string) {
	if m.directorySearch == nil {
		m.directorySearch = &directorySearchState{}
		m.directorySearch.include.SetText("*")
		m.directorySearch.exclude.SetText(directorySearchDefaultExclude)
	}
	s := m.directorySearch
	if root != "" {
		s.allProjects = false
	}
	s.open, s.focus, s.replaceMode = true, true, false
	if m.ide == nil {
		m.tools.terminalOpen = false
	}
	if root == "" {
		root = m.activeTextProject(m.active)
	}
	if root == "" && m.active != nil && m.active.doc.path != "" {
		root = filepath.Dir(m.active.doc.path)
	}
	if root != "" {
		s.root.SetText(root)
	}
	if m.active != nil && !m.active.readOnlyPreview() {
		p := m.active.source
		selection := p.text.Selection()
		value := p.text.String()[p.text.ByteOffset(selection.Start):p.text.ByteOffset(selection.End)]
		if len(value) > 0 && len(value) < 1024 && !strings.Contains(value, "\n") {
			s.query.SetText(value)
		}
	}
}

func directoryPatterns(value string) ([]string, error) {
	var patterns []string
	for _, pattern := range strings.Split(value, ";") {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}
		if _, err := filepath.Match(pattern, "test"); err != nil {
			return nil, fmt.Errorf(uiText("文件过滤格式无效：%s"), pattern)
		}
		patterns = append(patterns, strings.ToLower(pattern))
	}
	return patterns, nil
}

func matchesDirectoryPattern(name string, patterns []string) bool {
	name = strings.ToLower(name)
	for _, pattern := range patterns {
		if match, _ := filepath.Match(pattern, name); match {
			return true
		}
	}
	return false
}

func searchDirectory(ctx context.Context, root string, query *find.Query, include, exclude []string) (directorySearchResult, error) {
	return searchDirectoryWithBuffers(ctx, root, query, include, exclude, nil)
}

func searchDirectoryWithBuffers(ctx context.Context, root string, query *find.Query, include, exclude []string, buffers map[string]string) (directorySearchResult, error) {
	return searchDirectories(ctx, []string{root}, query, include, exclude, buffers, nil)
}

func searchDirectories(ctx context.Context, roots []string, query *find.Query, include, exclude []string, buffers map[string]string, report func(directorySearchResult)) (directorySearchResult, error) {
	return searchDirectoryScopes(ctx, roots, query, include, exclude, buffers, directoryScanOptions{}, report)
}

type directoryScanOptions struct {
	nonRecursive    bool
	withPreview     bool
	skipDirectories map[string]bool
	foldedQuery     *find.Query
	contentSources  map[string]*projectContentSource
	excludeFiles    []string
	scope           int
}

func searchDirectoryScopes(ctx context.Context, roots []string, query *find.Query, include, exclude []string, buffers map[string]string, options directoryScanOptions, report func(directorySearchResult)) (directorySearchResult, error) {
	result := directorySearchResult{query: query}
	options.foldedQuery = foldedDirectoryQuery(query)
	var problems error
	var last time.Time
	shown := 0
	visited := 0
	for _, root := range roots {
		if ctx.Err() != nil || len(result.hits) >= directorySearchLimit || visited >= directorySearchVisitLimit {
			result.partial = true
			break
		}
		if err := scanDirectorySearch(ctx, root, query, include, exclude, buffers, options, &result, &visited, func() {
			if report != nil && (shown == 0 && len(result.hits) != 0 || time.Since(last) >= 80*time.Millisecond) {
				last, shown = time.Now(), len(result.hits)
				update := result
				// Existing hits are immutable. The worker only appends beyond this prefix.
				update.hits = result.hits[:shown:shown]
				update.rows = result.rows[:len(result.rows):len(result.rows)]
				report(update)
			}
		}); err != nil {
			result.partial = true
			problems = errors.Join(problems, err)
		}
	}
	return result, problems
}

func scanDirectorySearch(ctx context.Context, root string, query *find.Query, include, exclude []string, buffers map[string]string, options directoryScanOptions, result *directorySearchResult, visited *int, progress func()) error {
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New(uiText("请选择一个目录"))
	}
	if source := options.contentSources[root]; source != nil {
		if !source.ready.Load() && !options.nonRecursive && len(options.skipDirectories) == 0 &&
			source.scanInitial(ctx, query, include, buffers, options, result, visited, progress) {
			return nil
		}
		if snapshot, err := source.catalog.current(ctx); err == nil && !snapshot.partial && snapshot.entryCount+*visited+1 < directorySearchVisitLimit {
			source.scan(ctx, snapshot, query, include, buffers, options, result, visited, progress)
			return nil
		}
	}
	var contents bytes.Buffer
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil || len(result.hits) >= directorySearchLimit || *visited >= directorySearchVisitLimit {
			result.partial = true
			return fs.SkipAll
		}
		*visited++
		if walkErr != nil {
			result.skipped++
			return nil
		}
		if path != root && (matchesDirectoryPattern(entry.Name(), exclude) || entry.IsDir() &&
			(options.nonRecursive || options.skipDirectories[strings.ToLower(path)])) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() || !entry.Type().IsRegular() || !projectContentFileInScope(root, path, include, options) {
			return nil
		}
		defer progress()
		info, err := entry.Info()
		if err != nil || info.Size() > directorySearchFileLimit {
			result.skipped++
			return nil
		}
		value, open := buffers[strings.ToLower(path)]
		if !open {
			text := readDirectorySearchText(ctx, path, info.Size(), &contents)
			if text.skipped {
				result.skipped++
				return nil
			}
			value = text.value
		}
		if len(value) > directorySearchFileLimit {
			result.skipped++
			return nil
		}
		result.addFile(path, value, query, options.foldedQuery, options.withPreview)
		return nil
	})
}

type directorySearchText struct {
	value              string
	skipped, cacheable bool
}

func readDirectorySearchText(ctx context.Context, path string, size int64, contents *bytes.Buffer) directorySearchText {
	text, _ := readDirectorySearchTextWithin(ctx, path, size, directorySearchFileLimit, contents)
	return text
}

// The second result lets the caller retry without read-ahead if a file has
// grown since the catalog was read.
func readDirectorySearchTextWithin(ctx context.Context, path string, size, limit int64, contents *bytes.Buffer) (directorySearchText, bool) {
	file, err := os.Open(path)
	if err != nil {
		return directorySearchText{skipped: true}, false
	}
	defer file.Close()
	contents.Reset()
	contents.Grow(int(size) + bytes.MinRead)
	_, err = contents.ReadFrom(io.LimitReader(largeEditContextReader{ctx: ctx, Reader: file}, limit+1))
	data := contents.Bytes()
	if contents.Cap() > 1<<20 {
		*contents = bytes.Buffer{}
	}
	if err != nil {
		return directorySearchText{skipped: true}, false
	}
	if int64(len(data)) > limit {
		return directorySearchText{skipped: true, cacheable: true}, true
	}
	doc, err := decodeDocumentContent(data, "")
	return directorySearchText{value: doc.saved, skipped: err != nil, cacheable: true}, false
}

func foldedDirectoryQuery(query *find.Query) *find.Query {
	options := query.Options()
	if options.Regexp || options.CaseSensitive || !directoryASCII(query.Pattern()) {
		return nil
	}
	options.CaseSensitive = true
	folded, _ := find.Compile(strings.ToLower(query.Pattern()), options)
	return folded
}

func directoryASCII(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func directoryFileMatches(value string, query, foldedQuery *find.Query, limit int) ([]find.Match, bool) {
	source := value
	// ASCII folding keeps byte offsets, with Unicode case folding and regex
	// still handled by the normal query when a file contains non-ASCII text.
	if foldedQuery != nil && directoryASCII(value) {
		query, source = foldedQuery, strings.ToLower(value)
	}
	return query.Matches(nil, source, limit)
}

func (result *directorySearchResult) addFile(path, value string, query, foldedQuery *find.Query, withPreview bool) {
	spans, truncated := directoryFileMatches(value, query, foldedQuery, directorySearchLimit-len(result.hits))
	result.addFileMatches(path, value, spans, truncated, withPreview)
}

func (result *directorySearchResult) addFileMatches(path, value string, spans []find.Match, truncated, withPreview bool) {
	result.files++
	remaining := directorySearchLimit - len(result.hits)
	if len(spans) > remaining {
		spans, truncated = spans[:remaining], true
	}
	result.partial = result.partial || truncated
	if len(spans) > 0 {
		result.matchedFiles++
	}
	line, start, column, last := 1, 0, 1, 0
	var preview *directoryHitPreview
	for _, span := range spans {
		between := value[last:span.Start]
		if newline := strings.LastIndexByte(between, '\n'); newline >= 0 {
			line += strings.Count(between, "\n")
			start = last + newline + 1
			column, last = 1, start
		}
		column += utf8.RuneCountInString(value[last:span.Start])
		last = span.Start
		index := len(result.hits)
		hit := directorySearchHit{path: path, line: line, column: column, span: span}
		if !withPreview || preview == nil || preview.line.number != line ||
			preview.line.clippedRight && int64(span.Start) >= preview.line.offset+int64(len(preview.line.excerpt)) {
			item := newSearchResultLine(line, column, index, int64(span.Start), value[start:span.Start], value[span.Start:], false)
			hit.excerpt = item.excerpt
			if withPreview {
				if preview != nil && preview.line.number == line {
					preview = &directoryHitPreview{line: item, before: preview.before, after: preview.after}
				} else {
					preview = newDirectoryHitPreview(value, start, span.Start, item)
				}
				result.rows = append(result.rows, index)
			}
		}
		if withPreview {
			preview.line.addHit(index, int64(span.Start), int64(span.End))
			hit.preview, hit.excerpt = preview, preview.line.excerpt
		}
		result.hits = append(result.hits, hit)
	}
}

func newDirectoryHitPreview(source string, start, match int, line searchResultLine) *directoryHitPreview {
	preview := &directoryHitPreview{line: line}
	for len(preview.before) < 3 && start > 0 {
		end := start - 1
		start = strings.LastIndexByte(source[:end], '\n') + 1
		preview.before = append(preview.before, directoryPreviewText(source[start:end]))
	}
	slices.Reverse(preview.before)
	_, rest, _ := strings.Cut(source[match:], "\n")
	for len(preview.after) < 3 && rest != "" {
		next, remaining, _ := strings.Cut(rest, "\n")
		preview.after = append(preview.after, directoryPreviewText(next))
		rest = remaining
	}
	return preview
}

func directoryPreviewText(value string) string {
	value = strings.TrimSuffix(value, "\r")
	if len(value) <= 384 {
		return strings.Clone(value)
	}
	end := 384
	for !utf8.RuneStart(value[end]) {
		end--
	}
	return value[:end] + "…"
}

func (m *editorApp) startDirectorySearch() {
	s := m.directorySearch
	if s == nil || s.request != nil || s.planRequest != nil || s.replacing || s.replaceJob != nil {
		return
	}
	options := searchOptions{CaseSensitive: s.caseSensitive, WholeWord: s.wholeWord}
	if s.regularExpression {
		options.mode = searchRegexp
	}
	query, err := options.compile(s.query.Text())
	if err != nil {
		s.problem = err.Error()
		return
	}
	if s.query.Text() == "" {
		s.problem = uiText("请输入查找内容")
		return
	}
	include, err := directoryPatterns(s.include.Text())
	if err != nil {
		s.problem = err.Error()
		return
	}
	exclude, err := directoryPatterns(s.exclude.Text())
	if err != nil {
		s.problem = err.Error()
		return
	}
	roots := []string{strings.TrimSpace(s.root.Text())}
	if s.allProjects {
		roots = nil
		for _, root := range m.projectDirectories() {
			covered := false
			for _, existing := range roots {
				if gitPathWithin(existing, root) {
					covered = true
					break
				}
			}
			if !covered {
				kept := roots[:0]
				for _, existing := range roots {
					if !gitPathWithin(root, existing) {
						kept = append(kept, existing)
					}
				}
				roots = append(kept, root)
			}
		}
		if len(roots) == 0 {
			s.problem = uiText("没有打开的项目")
			return
		}
	}
	buffers := map[string]string{}
	for _, tab := range m.tabs {
		if tab.pendingText == nil && historyEditableTab(tab) && tab.doc.path != "" {
			for _, root := range roots {
				if _, inside := aiRelativeTo(root, tab.doc.path); !inside {
					continue
				}
				if tab.format() == "JSON" {
					tab.updateResult()
				}
				buffers[strings.ToLower(tab.doc.path)] = tab.source.text.CommittedString()
				break
			}
		}
	}
	s.problem = ""
	s.projectContentScope = ""
	s.panelOpen, s.open = true, false
	if m.ide == nil {
		m.revealWorkbenchPanel(panelDirectoryResults)
	} else {
		m.ide.dock.findInDocuments = false
		m.results.open = false
		m.showIDETool(ideFind)
	}
	s.plan = nil
	s.result = directorySearchResult{}
	s.list.Select(0)
	s.scroll = 0
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	progress := &atomic.Pointer[directorySearchResult]{}
	s.progress = progress
	invalidator := &m.invalidator
	s.request = ui.NewEffect[directorySearchResult, int](func(effectContext context.Context) (directorySearchResult, error) {
		stop := context.AfterFunc(effectContext, cancel)
		defer stop()
		defer cancel()
		return searchDirectories(ctx, roots, query, include, exclude, buffers, func(update directorySearchResult) {
			progress.Store(&update)
			invalidator.Invalidate()
		})
	})
}

func (m *editorApp) chooseDirectoryHit(index int) {
	s := m.directorySearch
	if index < 0 || index >= len(s.result.hits) {
		return
	}
	hit := s.result.hits[index]
	s.open = false
	if s.projectContentScope != "" && m.ide != nil {
		m.openProjectContentMatch(hit, s.result.query, s.projectContentUnsavedOnly)
		return
	}
	m.openDirectoryMatch(hit, s.result.query)
}

func (m *editorApp) openDirectoryMatch(hit directorySearchHit, query *find.Query) {
	if query == nil {
		return
	}
	m.loadTextFile(hit.path, "", func(tab *editorTab) {
		if tab == nil || tab.protection != nil {
			return
		}
		if tab.largeText != nil {
			m.openLargeDirectoryMatch(tab, hit, query)
			return
		}
		if tab.readOnlyPreview() {
			return
		}
		// Re-find against current content rather than applying stale disk offsets to a dirty editor.
		spans, _ := query.Matches(nil, tab.source.text.String(), directorySearchLimit)
		closest, distance := -1, int(^uint(0)>>1)
		for index, span := range spans {
			delta := span.Start - hit.span.Start
			if delta < 0 {
				delta = -delta
			}
			if delta < distance {
				closest, distance = index, delta
			}
		}
		if closest >= 0 {
			span := spans[closest]
			position := text.PositionAt(tab.source.text.CommittedString(), span.Start)
			_ = m.revealTextPosition(tab, position.Line+1, position.Column+1)
			tab.source.text.SetSelection(text.Range{Start: tab.source.text.RuneIndex(span.Start), End: tab.source.text.RuneIndex(span.End)})
			tab.source.focus = true
		} else {
			m.status = uiText("文件内容已变化，原匹配已不存在")
		}
	})
}

func (m *editorApp) openLargeDirectoryMatch(tab *editorTab, hit directorySearchHit, query *find.Query) {
	state := tab.largeText
	if state.editing != nil {
		if err := m.revealTextLine(tab, hit.line); err != nil {
			m.status = err.Error()
		}
		return
	}
	path, encoding, page := tab.doc.path, tab.doc.encoding, state.page
	index := state.lines
	state.following, state.pageTurn = false, nil
	state.lastQuery, state.highlight, state.allMatches = "", "", nil
	state.search = ui.NewEffect[largeTextSearchPage, int](func(ctx context.Context) (largeTextSearchPage, error) {
		if index.file == nil {
			var err error
			index, err = indexLargeTextVersion(ctx, path, encoding, false)
			if err != nil {
				return largeTextSearchPage{}, err
			}
		}
		target, lineOffset, err := index.goToLine(path, encoding, hit.line, page)
		if err != nil {
			return largeTextSearchPage{}, err
		}
		offset := lineOffset + text.OffsetAt(target.value[lineOffset:], text.Position{Column: hit.column - 1})
		target.selectionStart = utf8.RuneCountInString(target.value[:offset])
		spans, _ := query.Matches(nil, target.value, directorySearchLimit)
		for _, span := range spans {
			if span.Start == offset {
				target.selectionEnd = utf8.RuneCountInString(target.value[:span.End])
				break
			}
		}
		if target.selectionEnd <= target.selectionStart && offset < len(target.value) {
			target.selectionEnd = target.selectionStart + 1
		}
		return largeTextSearchPage{page: target, offset: target.start}, nil
	})
}

func (m *editorApp) directorySearchDialog(c ui.C) {
	s := m.directorySearch
	if s == nil {
		return
	}
	m.updateDirectoryReplacement(c.Part("replacement"))
	if s.request != nil {
		ui.Effect(c.Part("search"), s.request, 0)
		if s.progress != nil {
			if update := s.progress.Swap(nil); update != nil {
				s.result = *update
			}
		}
		if result, err, done := s.request.Take(); done {
			s.result, s.request, s.cancel, s.progress = result, nil, nil, nil
			if err != nil {
				s.problem = err.Error()
			}
		}
	}
	if !s.open {
		return
	}
	busy := s.request != nil || s.planRequest != nil || s.replacing || s.replaceJob != nil
	title := uiText("在目录中查找")
	if s.replaceMode {
		title = uiText("在目录中替换")
	}
	dismissed := ui.ModalWith(c, &s.open, title, ui.ModalSpec{Width: min(850, c.Bounds().Width-32)}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				ui.TextField(c.Part("root"), &s.root, uiText("搜索目录"), uiText("目录路径")).Grow(1).Height(32).Disabled(busy || s.allProjects)
				if ui.Button(c, uiText("选择目录…")).Ghost().Disabled(busy || s.allProjects).Clicked() {
					c.After(func() {
						paths, err := app.OpenDirectories(app.OpenDirectoryOptions{Title: uiText("搜索目录")})
						if err == nil && len(paths) > 0 {
							s.root.SetText(paths[0])
						}
					})
				}
			})
			if len(m.projectDirectories()) > 1 || s.allProjects {
				ui.Checkbox(c.Part("all-projects"), &s.allProjects, uiText("所有已打开项目")).Disabled(busy)
			}
			field := ui.TextField(c.Part("query"), &s.query, uiText("目录查找内容"), uiText("查找内容")).FillWidth().Height(32).Disabled(busy)
			ui.TextField(c.Part("replacement"), &s.replacement, uiText("目录替换内容"), uiText("替换为（可留空；正则支持 $1）")).FillWidth().Height(32).Disabled(busy)
			if s.focus {
				field.AutoFocus()
				s.focus = false
			}
			if field.Submitted() {
				c.After(m.startDirectorySearch)
			}
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, uiText("包含文件")).FontSize(11).Muted()
					ui.TextField(c.Part("include"), &s.include, uiText("包含文件"), uiText("如 *.go;*.md")).FillWidth().Height(32).Disabled(busy)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, uiText("排除文件或目录")).FontSize(11).Muted()
					ui.TextField(c.Part("exclude"), &s.exclude, uiText("排除文件或目录"), uiText("用分号分隔名称或通配符")).FillWidth().Height(32).Disabled(busy)
				})
			})
			ui.Row(c).FillWidth().Gap(12).Items(ui.Center).Children(func() {
				ui.Checkbox(c, &s.caseSensitive, uiText("区分大小写")).Disabled(busy)
				ui.Checkbox(c, &s.wholeWord, uiText("整词")).Disabled(busy)
				ui.Checkbox(c, &s.regularExpression, uiText("正则")).Disabled(busy)
				ui.Slot(c).Grow(1)
				if busy {
					if ui.Button(c, uiText("停止搜索")).Clicked() && s.cancel != nil {
						s.cancel()
					}
				} else if ui.Button(c, uiText("搜索目录")).Clicked() {
					c.After(m.startDirectorySearch)
				}
			})
		})
		s.list.Label = func(index int) string {
			hit := s.result.hits[index]
			return fmt.Sprintf("%s:%d:%d %s", filepath.Base(hit.path), hit.line, hit.column, hit.excerpt)
		}
		ui.List(c.Part("results"), &s.list, len(s.result.hits), func(row ui.ListRow) {
			hit := s.result.hits[row.Index]
			box := row.Element.Height(44).PadX(8)
			if row.Selected() {
				box.Background(m.theme.Selection)
			}
			box.Children(func() {
				ui.Column(row.C).FillWidth().Children(func() {
					ui.Text(row.C, fmt.Sprintf("%s:%d:%d", hit.path, hit.line, hit.column)).FontSize(11).Muted().FillWidth().Ellipsis()
					ui.Text(row.C, hit.excerpt).FontSize(13).FillWidth().Ellipsis()
				})
			})
			if box.Clicked() {
				c.After(func() { m.chooseDirectoryHit(row.Index) })
			}
		}).FillWidth().Height(min(340, max(88, c.Bounds().Height-400)))
		if index, submitted := s.list.Submitted(); submitted {
			c.After(func() { m.chooseDirectoryHit(index) })
		}
		message := fmt.Sprintf(uiText("%d 个匹配 · 已搜索 %d 个文件 · 跳过 %d 个不可读取、二进制或超过 64 MiB 的文件"), len(s.result.hits), s.result.files, s.result.skipped)
		if busy {
			message = "正在搜索，可停止；已打开文件使用当前编辑内容。"
		}
		if s.result.partial {
			message += " · 结果未全部列出，请缩小范围或继续搜索"
		}
		if s.problem != "" {
			message = s.problem
		}
		ui.Wrap(c, message).FillWidth().Muted().FontSize(11)
	}, nil)
	if dismissed {
		s.open = false
		if s.cancel != nil {
			s.cancel()
		}
		m.focusActiveSource()
	}
}
