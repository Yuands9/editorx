package editor

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/vivaui/viva/ui"
)

const markdownWikiPrefix = "wikilink:"

func markdownWikiDestination(target string) string {
	return markdownWikiPrefix + target
}

func markdownWikiTarget(target string) (name, heading string) {
	name, heading, _ = strings.Cut(target, "#")
	return strings.TrimSpace(name), strings.TrimSpace(heading)
}

func projectPathsForMarkdownScan(ctx context.Context, root string, catalog *projectFileCatalog) (paths []string, skipped int, err error) {
	if catalog != nil {
		snapshot, err := catalog.current(ctx)
		if err == nil && !snapshot.partial {
			return snapshot.paths, 0, nil
		}
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
	}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			if path == root {
				return walkErr
			}
			skipped++
			return nil
		}
		if entry.IsDir() {
			if path != root && projectCatalogExcluded(entry.Name()) {
				return fs.SkipDir
			}
		} else if entry.Type().IsRegular() {
			paths = append(paths, path)
		}
		return nil
	})
	return paths, skipped, err
}

func projectMarkdownPaths(ctx context.Context, root string, catalog *projectFileCatalog) ([]string, int, error) {
	paths, skipped, err := projectPathsForMarkdownScan(ctx, root, catalog)
	if err != nil {
		return nil, skipped, err
	}
	var markdownPaths []string
	for _, path := range paths {
		if documentFormat(path) == "Markdown" {
			markdownPaths = append(markdownPaths, path)
		}
	}
	return markdownPaths, skipped, nil
}

type markdownWikiFiles struct {
	root   string
	byPath map[string]string
	byName map[string][]string
}

func indexMarkdownWikiFiles(root string, paths []string) markdownWikiFiles {
	files := markdownWikiFiles{
		root: root, byPath: make(map[string]string, len(paths)), byName: make(map[string][]string),
	}
	for _, path := range paths {
		key := strings.ToLower(path)
		files.byPath[key] = path
		name := filepath.Base(key)
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		files.byName[name] = append(files.byName[name], path)
		if documentFormat(stem) != "Markdown" {
			files.byName[stem] = append(files.byName[stem], path)
		}
	}
	return files
}

func (files markdownWikiFiles) resolve(source, name string) (path string, ambiguous bool) {
	if name == "" || strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\:") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", false
	}
	if strings.Contains(name, "/") {
		base := files.root
		if strings.HasPrefix(name, "./") || strings.HasPrefix(name, "../") {
			base = filepath.Dir(source)
		}
		return files.at(filepath.Join(base, filepath.FromSlash(name)))
	}
	if local, ambiguous := files.at(filepath.Join(filepath.Dir(source), name)); local != "" || ambiguous {
		return local, ambiguous
	}
	matches := files.byName[strings.ToLower(name)]
	if len(matches) == 1 {
		return matches[0], false
	}
	return "", len(matches) > 1
}

func (files markdownWikiFiles) at(path string) (string, bool) {
	key := strings.ToLower(path)
	if documentFormat(key) == "Markdown" {
		return files.byPath[key], false
	}
	md, markdown := files.byPath[key+".md"], files.byPath[key+".markdown"]
	if md != "" {
		if markdown != "" {
			return "", true
		}
		return md, false
	}
	return markdown, false
}

type markdownWikiOpenJob struct {
	tab     *editorTab
	source  string
	name    string
	heading string
	request *ui.EffectState[markdownWikiMatch, int]
}

type markdownWikiMatch struct {
	path      string
	ambiguous bool
}

func resolveProjectMarkdownWiki(ctx context.Context, project markdownWikiProject, name string) (markdownWikiMatch, error) {
	paths, _, err := projectMarkdownPaths(ctx, project.root, project.catalog)
	if err != nil {
		return markdownWikiMatch{}, err
	}
	path, ambiguous := indexMarkdownWikiFiles(project.root, paths).resolve(project.source, name)
	return markdownWikiMatch{path: path, ambiguous: ambiguous}, nil
}

func (m *editorApp) openMarkdownWikiLink(tab *editorTab, target string) {
	root := m.projectRoot(tab.doc.path)
	if root == "" {
		m.status = uiText("请打开项目内的 Markdown 文件")
		return
	}
	name, heading := markdownWikiTarget(target)
	source := tab.doc.path
	project := markdownWikiProject{root: root, source: source, catalog: m.watchedProjectCatalog(root)}
	job := &markdownWikiOpenJob{tab: tab, source: source, name: name, heading: heading}
	job.request = ui.NewEffect[markdownWikiMatch, int](func(ctx context.Context) (markdownWikiMatch, error) {
		return resolveProjectMarkdownWiki(ctx, project, name)
	})
	m.wikiOpen = job
	m.invalidator.Invalidate()
}

func (m *editorApp) updateMarkdownWikiOpen(c ui.C) {
	job := m.wikiOpen
	if job == nil {
		return
	}
	ui.Effect(c, job.request, 0)
	match, err, done := job.request.Take()
	if !done {
		return
	}
	m.wikiOpen = nil
	if m.active != job.tab || job.tab.doc.path != job.source || m.interactionBlocked() {
		return
	}
	if err != nil {
		m.status = fmt.Sprintf(uiText("查找 Markdown 双链失败：%v"), err)
	} else if match.ambiguous {
		m.status = fmt.Sprintf(uiText("有多个 Markdown 文件名为 %s，请在双链中写明路径"), job.name)
	} else if match.path == "" {
		m.status = fmt.Sprintf(uiText("项目中未找到 Markdown 文件：%s"), job.name)
	} else {
		m.loadTextFile(match.path, "", func(tab *editorTab) {
			if job.heading != "" && tab != nil && tab.protection == nil && tab.largeText == nil {
				m.jumpMarkdownAnchor(tab, job.heading)
			}
		})
	}
}
