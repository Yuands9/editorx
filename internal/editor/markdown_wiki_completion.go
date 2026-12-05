package editor

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

const markdownWikiQueryLimit = 2048

type markdownWikiProject struct {
	root, source string
	catalog      *projectFileCatalog
}

type markdownWikiCandidate struct {
	label, search, insertion string
}

type markdownWikiRange struct {
	opener, start, end int
	target             string
	heading, keepAlias bool
}

type markdownWikiCompletion struct {
	project    markdownWikiProject
	opener     int
	target     string
	heading    bool
	request    *ui.EffectState[[]markdownWikiCandidate, int]
	candidates []markdownWikiCandidate
	labels     []string
	problem    error
}

var (
	errWikiHeadingProject   = errors.New("Markdown wiki link needs a project")
	errWikiHeadingMissing   = errors.New("Markdown wiki target is missing")
	errWikiHeadingAmbiguous = errors.New("Markdown wiki target is ambiguous")
)

func markdownWikiCandidates(ctx context.Context, project markdownWikiProject) ([]markdownWikiCandidate, error) {
	paths, _, err := projectMarkdownPaths(ctx, project.root, project.catalog)
	if err != nil {
		return nil, err
	}
	files := indexMarkdownWikiFiles(project.root, paths)
	candidates := make([]markdownWikiCandidate, 0, len(paths))
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		relative, err := filepath.Rel(project.root, path)
		if err != nil || strings.ContainsAny(relative, "[]#|") {
			continue
		}
		relative = filepath.ToSlash(relative)
		base := filepath.Base(path)
		name := strings.TrimSuffix(base, filepath.Ext(base))
		resolved, _ := files.resolve(project.source, name)
		if !strings.EqualFold(resolved, path) || strings.HasPrefix(name, "^") || strings.TrimSpace(name) != name {
			name = relative
			if !strings.Contains(name, "/") {
				fromSource, err := filepath.Rel(filepath.Dir(project.source), path)
				if err != nil {
					continue
				}
				name = filepath.ToSlash(fromSource)
				if !strings.HasPrefix(name, "../") {
					name = "./" + name
				}
			}
			if resolved, _ = files.resolve(project.source, name); !strings.EqualFold(resolved, path) {
				continue
			}
		}
		candidates = append(candidates, markdownWikiCandidate{label: relative, search: strings.ToLower(relative), insertion: name + "]]"})
	}
	return candidates, nil
}

// markdownWikiCompletionRange keeps the opening brackets and absorbs existing
// closing brackets, including auto-paired brackets beside the caret.
func markdownWikiCompletionRange(value string, caret int) (markdownWikiRange, bool) {
	left := max(0, caret-markdownWikiQueryLimit)
	prefix := value[left:caret]
	bracket := strings.LastIndexAny(prefix, "[]|\r\n\\")
	if bracket < 1 || prefix[bracket-1:bracket+1] != "[[" {
		return markdownWikiRange{}, false
	}
	start := left + bracket + 1
	opener := start - 2
	if opener > 0 && (value[opener-1] == '!' || value[opener-1] == '[') {
		return markdownWikiRange{}, false
	}
	escape := opener
	for escape > 0 && value[escape-1] == '\\' {
		escape--
	}
	if (opener-escape)%2 != 0 {
		return markdownWikiRange{}, false
	}
	name, _, heading := strings.Cut(value[start:caret], "#")
	target := ""
	if heading {
		start += len(name) + 1
		target = strings.TrimSpace(name)
	}
	end := caret
	for end < min(len(value), caret+2) && value[end] == ']' {
		end++
	}
	keepAlias := false
	if heading && caret < len(value) && value[caret] == '|' {
		alias := value[caret+1 : min(len(value), opener+markdownWikiQueryLimit+4)]
		if close := strings.IndexAny(alias, "[]\r\n"); close >= 0 {
			keepAlias = strings.HasPrefix(alias[close:], "]]")
		}
	}
	return markdownWikiRange{opener: opener, start: start, end: end, target: target, heading: heading, keepAlias: keepAlias}, true
}

func (p *editorPane) markdownWikiInCode(value string, opener int) bool {
	lineStart := strings.LastIndexByte(value[:opener], '\n') + 1
	prefix := value[lineStart:opener]
	lines := p.configHighlight.lines
	line := sort.Search(len(lines), func(index int) bool { return lines[index].offset >= lineStart })
	if line < len(lines) && lines[line].offset == lineStart {
		state := lines[line].state
		_, quotes := markdownQuotePrefix(prefix)
		if state.markdownMode == markdownHighlightFrontMatter || state.markdownFence != 0 && uint32(quotes) >= state.markdownFenceDepth {
			return true
		}
	}
	code := 0
	for i := 0; i < len(prefix); {
		if prefix[i] == '\\' && code == 0 {
			i += 2
			continue
		}
		if prefix[i] != '`' {
			i++
			continue
		}
		next := i + 1
		for next < len(prefix) && prefix[next] == '`' {
			next++
		}
		if count := next - i; code == 0 {
			code = count
		} else if code == count {
			code = 0
		}
		i = next
	}
	return code != 0
}

func (p *editorPane) updateMarkdownWikiCompletion(c ui.C, previous, revision uint64) bool {
	s := p.completion
	open := s != nil && s.wiki != nil
	project := p.wikiProject
	if p.wikiBuffers == nil || !p.completionSelectionEmpty() || open && (s.wiki.project != project || s.editor != p.text) {
		if open {
			p.completion = nil
		}
		return false
	}
	if !open && previous == revision {
		return false
	}
	if open && s.revision == revision && !p.completionCurrent(s) {
		p.completion = nil
		return true
	}

	value, caret := p.text.CommittedString(), p.text.ByteOffset(p.text.Caret())
	span, ok := markdownWikiCompletionRange(value, caret)
	if !ok || !span.heading && project.root == "" || open && span.opener != s.wiki.opener {
		if open {
			p.completion = nil
		}
		return open
	}
	if !open {
		var last [1]text.Edit
		edits, _, ok := p.text.EditsSince(revision-1, last[:0])
		if !ok || len(edits) != 1 || edits[0].Start >= span.start || edits[0].Start+edits[0].Inserted < span.start ||
			p.markdownWikiInCode(value, span.opener) {
			return false
		}
	}
	if !open || s.wiki.heading != span.heading || s.wiki.target != span.target {
		wiki := p.newMarkdownWikiCompletion(span, value)
		s = &editorCompletion{editor: p.text, selected: -1, automatic: true, wiki: wiki}
		p.completion = s
	}
	wiki := s.wiki
	refresh := s.revision != revision
	s.revision, s.start, s.caret, s.end = revision, span.start, caret, span.end
	if wiki.request != nil {
		ui.Effect(c, wiki.request, 0)
		if candidates, err, done := wiki.request.Take(); done {
			wiki.candidates, wiki.problem, wiki.request = candidates, err, nil
			refresh = true
		}
	}
	if refresh {
		s.filterMarkdownWikiCandidates(value[span.start:caret], span.keepAlias)
	}
	return true
}

func (p *editorPane) newMarkdownWikiCompletion(span markdownWikiRange, source string) *markdownWikiCompletion {
	project := p.wikiProject
	wiki := &markdownWikiCompletion{project: project, opener: span.opener, target: span.target, heading: span.heading}
	if !span.heading {
		wiki.request = ui.NewEffect[[]markdownWikiCandidate, int](func(ctx context.Context) ([]markdownWikiCandidate, error) {
			return markdownWikiCandidates(ctx, project)
		})
		return wiki
	}
	if span.target == "" {
		wiki.request = ui.NewEffect[[]markdownWikiCandidate, int](func(ctx context.Context) ([]markdownWikiCandidate, error) {
			return markdownWikiHeadingCandidates(ctx, source)
		})
		return wiki
	}
	if project.root == "" {
		wiki.problem = errWikiHeadingProject
		return wiki
	}
	buffers := p.wikiBuffers(project.root)
	wiki.request = ui.NewEffect[[]markdownWikiCandidate, int](func(ctx context.Context) ([]markdownWikiCandidate, error) {
		match, err := resolveProjectMarkdownWiki(ctx, project, span.target)
		if err != nil {
			return nil, err
		}
		if match.ambiguous {
			return nil, errWikiHeadingAmbiguous
		}
		if match.path == "" {
			return nil, errWikiHeadingMissing
		}
		value, open := buffers[strings.ToLower(match.path)]
		if !open {
			doc, err := readDirectoryDocument(ctx, match.path)
			if err != nil {
				return nil, err
			}
			value = doc.saved
		}
		return markdownWikiHeadingCandidates(ctx, value)
	})
	return wiki
}

func markdownWikiHeadingCandidates(ctx context.Context, value string) ([]markdownWikiCandidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	headings := parseMarkdownHeadings(value)
	first := make(map[string]int, len(headings))
	candidates := make([]markdownWikiCandidate, 0, len(headings))
	for index, section := range headings {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		title := strings.TrimSpace(section.title)
		folded := strings.ToLower(title)
		_, earlier := first[folded]
		if !earlier {
			first[folded] = index
		}
		if _, used := first[section.slug]; !used {
			first[section.slug] = index
		}
		label, anchor := title, title
		if earlier || title == "" || strings.HasPrefix(title, "^") || strings.ContainsAny(title, "[]|#%\\") {
			if first[section.slug] != index {
				continue
			}
			anchor = section.slug
		}
		if title == "" {
			label = section.slug
		} else if earlier {
			label += " · " + section.slug
		}
		candidates = append(candidates, markdownWikiCandidate{label: label, search: folded + "\n" + section.slug, insertion: anchor + "]]"})
	}
	return candidates, nil
}

func (wiki *markdownWikiCompletion) emptyMessage() string {
	if wiki.heading {
		switch wiki.problem {
		case errWikiHeadingProject:
			return uiText("请打开项目内的 Markdown 文件")
		case errWikiHeadingMissing:
			return fmt.Sprintf(uiText("项目中未找到 Markdown 文件：%s"), wiki.target)
		case errWikiHeadingAmbiguous:
			return fmt.Sprintf(uiText("有多个 Markdown 文件名为 %s，请在双链中写明路径"), wiki.target)
		case nil:
			if wiki.request != nil {
				return uiText("正在读取 Markdown 标题…")
			}
			return uiText("没有匹配的标题")
		default:
			return uiText("无法读取 Markdown 标题")
		}
	}
	if wiki.request != nil {
		return uiText("正在查找项目 Markdown 文件…")
	}
	if wiki.problem != nil {
		return uiText("无法读取项目 Markdown 文件")
	}
	return uiText("没有匹配的 Markdown 文件")
}

func (s *editorCompletion) filterMarkdownWikiCandidates(query string, keepAlias bool) {
	previous := ""
	if s.selected >= 0 && s.selected < len(s.items) {
		previous = s.items[s.selected]
	}
	s.items, s.wiki.labels = s.items[:0], s.wiki.labels[:0]
	query = strings.ToLower(strings.TrimSpace(query))
	for _, candidate := range s.wiki.candidates {
		if strings.Contains(candidate.search, query) {
			insertion := candidate.insertion
			if keepAlias {
				insertion = strings.TrimSuffix(insertion, "]]")
			}
			s.items = append(s.items, insertion)
			s.wiki.labels = append(s.wiki.labels, candidate.label)
			if len(s.items) == completionItemLimit {
				break
			}
		}
	}
	s.selected = slices.Index(s.items, previous)
}
