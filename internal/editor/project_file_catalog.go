package editor

import (
	"context"
	"errors"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/app"
)

const projectCatalogLimit = 150000

type javaSourceEntry struct {
	path     string
	modified time.Time
	size     int64
	change   uint64
}

type projectFileEntry struct {
	path      string
	directory bool
	java      *javaSourceEntry
	content   projectContentFile
	skipped   bool
}

type projectFileSnapshot struct {
	paths        []string
	javaFiles    []javaSourceEntry
	javaSkipped  int
	content      []projectContentFile
	entryCount   int
	revision     uint64
	watchVersion uint64 // Last watcher batch consumed before this scan started.
	partial      bool
}

// A window's project watcher feeds both consumers. Only the workers hold the
// scan gate; a paint can report changes while enumeration is in progress.
type projectFileCatalog struct {
	root        string
	paths       projectPathMode
	gate        chan struct{}
	contentOnly bool

	mu      sync.Mutex
	pending map[string]string
	resync  bool
	version atomic.Uint64

	entries  map[string]projectFileEntry
	snapshot *projectFileSnapshot
}

var projectCatalogChange atomic.Uint64
var errProjectCatalogLimit = errors.New("project catalog entry limit exceeded")

func newProjectFileCatalog(root string) *projectFileCatalog {
	catalog := &projectFileCatalog{root: root, paths: projectPathModeFor(root), gate: make(chan struct{}, 1)}
	catalog.version.Store(projectCatalogChange.Add(1))
	return catalog
}

func projectCatalogExcluded(name string) bool {
	switch strings.ToLower(name) {
	case ".git", ".hg", ".svn", ".dev", "node_modules", "target":
		return true
	}
	return false
}

func javaSourceDirectoryExcluded(name string) bool {
	switch strings.ToLower(name) {
	case ".git", ".hg", ".svn", ".idea", ".dev", ".gradle", "target", "build", "dist", "node_modules", "vendor", ".venv":
		return true
	}
	return false
}

func (catalog *projectFileCatalog) note(changes app.DirectoryChanges) {
	if !changes.Resync && len(changes.Names) == 0 {
		return
	}
	catalog.mu.Lock()
	defer catalog.mu.Unlock()
	catalog.version.Store(projectCatalogChange.Add(1))
	if changes.Resync || len(catalog.pending)+len(changes.Names) > 2048 {
		catalog.resync = true
		catalog.pending = nil
	}
	if catalog.resync {
		return
	}
	if catalog.pending == nil {
		catalog.pending = make(map[string]string)
	}
	for _, name := range changes.Names {
		path := filepath.Clean(filepath.FromSlash(name))
		if filepath.IsLocal(path) && path != "." {
			catalog.pending[catalog.paths.key(path)] = path
		}
	}
}

func (catalog *projectFileCatalog) current(ctx context.Context) (*projectFileSnapshot, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case catalog.gate <- struct{}{}:
	}
	defer func() { <-catalog.gate }()
	catalog.mu.Lock()
	pending, resync := catalog.pending, catalog.resync
	watchVersion := catalog.version.Load()
	catalog.pending, catalog.resync = nil, false
	catalog.mu.Unlock()

	if catalog.snapshot != nil && !resync && len(pending) == 0 {
		return catalog.snapshot, nil
	}
	var err error
	var change uint64
	if catalog.snapshot != nil || catalog.contentOnly {
		change = projectCatalogChange.Add(1)
	}
	if catalog.snapshot == nil || resync || catalog.snapshot.partial {
		catalog.entries = make(map[string]projectFileEntry)
		err = catalog.scan(ctx, catalog.root, change)
	} else {
		paths := make([]string, 0, len(pending))
		for _, path := range pending {
			paths = append(paths, path)
		}
		// Directory notifications can cover files also reported in the burst.
		slices.SortFunc(paths, func(a, b string) int { return strings.Compare(catalog.paths.key(a), catalog.paths.key(b)) })
		var scanned string
		for _, relative := range paths {
			if err = ctx.Err(); err != nil {
				break
			}
			key := catalog.paths.key(relative)
			if scanned != "" && strings.HasPrefix(key, scanned) {
				continue
			}
			if parent := filepath.Dir(key); parent != "." && !catalog.entries[parent].directory {
				continue
			}
			path := filepath.Join(catalog.root, relative)
			prior := catalog.entries[key]
			info, statErr := os.Lstat(path)
			if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
				err = statErr
				break
			}
			if prior.directory || statErr == nil && info.IsDir() {
				prefix := key + string(filepath.Separator)
				for entry := range catalog.entries {
					if strings.HasPrefix(entry, prefix) {
						delete(catalog.entries, entry)
					}
				}
				scanned = prefix
			}
			delete(catalog.entries, key)
			if statErr == nil {
				if info.IsDir() {
					err = catalog.scan(ctx, path, change)
				} else {
					catalog.put(path, relative, info, change)
				}
				if err != nil {
					break
				}
			}
			if len(catalog.entries) > projectCatalogLimit {
				err = errProjectCatalogLimit
				break
			}
		}
	}
	if err != nil && !errors.Is(err, errProjectCatalogLimit) {
		// The map may have been partly changed. Re-enumerate on the next use.
		catalog.snapshot, catalog.entries = nil, nil
		return nil, err
	}

	snapshot := &projectFileSnapshot{partial: err != nil, entryCount: len(catalog.entries), revision: change, watchVersion: watchVersion}
	for _, entry := range catalog.entries {
		if !entry.directory {
			if catalog.contentOnly {
				snapshot.content = append(snapshot.content, entry.content)
			} else {
				snapshot.paths = append(snapshot.paths, entry.path)
			}
		}
		if entry.java != nil {
			snapshot.javaFiles = append(snapshot.javaFiles, *entry.java)
		}
		if entry.skipped {
			snapshot.javaSkipped++
		}
	}
	slices.Sort(snapshot.paths)
	slices.SortFunc(snapshot.content, func(a, b projectContentFile) int {
		return compareSearchWalkPaths(a.path[len(catalog.root):], b.path[len(catalog.root):])
	})
	slices.SortFunc(snapshot.javaFiles, func(a, b javaSourceEntry) int { return strings.Compare(a.path, b.path) })
	if snapshot.partial {
		if len(snapshot.paths) > paletteFileLimit {
			snapshot.paths = slices.Clone(snapshot.paths[:paletteFileLimit])
		}
		snapshot.javaFiles, catalog.entries = nil, nil
	}
	catalog.snapshot = snapshot
	return snapshot, nil
}

// streamContent builds the first snapshot in WalkDir order while handing files
// to the search. A cancelled or incomplete walk is never used for later queries.
func (catalog *projectFileCatalog) streamContent(ctx context.Context, visited *int, result *directorySearchResult,
	consume func(*projectFileSnapshot, iter.Seq[projectContentFile])) bool {
	select {
	case <-ctx.Done():
		return false
	case catalog.gate <- struct{}{}:
	}
	defer func() { <-catalog.gate }()
	if catalog.snapshot != nil {
		return false
	}
	catalog.mu.Lock()
	catalog.pending, catalog.resync = nil, false
	watchVersion := catalog.version.Load()
	catalog.mu.Unlock()
	catalog.entries = make(map[string]projectFileEntry)
	snapshot := &projectFileSnapshot{revision: projectCatalogChange.Add(1), watchVersion: watchVersion}
	var incomplete bool
	consume(snapshot, func(yield func(projectContentFile) bool) {
		err := catalog.walk(ctx, catalog.root, snapshot.revision, func(walkErr error) error {
			if *visited >= directorySearchVisitLimit {
				result.partial, incomplete = true, true
				return fs.SkipAll
			}
			*visited++
			if walkErr != nil {
				result.skipped++
				incomplete = true
			}
			return nil
		}, func(file projectContentFile) error {
			snapshot.content = append(snapshot.content, file)
			if !yield(file) {
				incomplete = true
				return fs.SkipAll
			}
			return nil
		})
		if err != nil {
			result.partial, incomplete = true, true
		}
	})
	if incomplete || ctx.Err() != nil {
		catalog.entries = nil
		snapshot.partial = true
	} else {
		snapshot.entryCount = len(catalog.entries)
		catalog.snapshot = snapshot
	}
	return true
}

func (catalog *projectFileCatalog) scan(ctx context.Context, root string, change uint64) error {
	return catalog.walk(ctx, root, change, nil, nil)
}

func (catalog *projectFileCatalog) walk(ctx context.Context, root string, change uint64,
	observe func(error) error, publish func(projectContentFile) error) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if observe != nil {
			if err := observe(walkErr); err != nil {
				return err
			}
			if walkErr != nil {
				return nil
			}
		} else if walkErr != nil {
			return walkErr
		}
		if path == catalog.root {
			return nil
		}
		relative := path[len(catalog.root):]
		relative = strings.TrimLeft(relative, "\\/")
		excluded := false
		if catalog.contentOnly {
			// WalkDir already prunes excluded ancestors. Incremental scans enter
			// a directory only when its parent is in the catalog.
			excluded = projectContentExcluded(entry.Name())
		} else {
			excluded = catalog.isExcluded(relative) || entry.IsDir() && projectCatalogExcluded(entry.Name())
		}
		if excluded {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		key := catalog.paths.key(relative)
		if entry.IsDir() {
			catalog.entries[key] = projectFileEntry{path: path, directory: true}
		} else if entry.Type().IsRegular() {
			record := projectFileEntry{path: path}
			if catalog.contentOnly {
				record.content = projectContentFile{path: path, revision: change}
				if info, err := entry.Info(); err == nil {
					record.content.size = info.Size()
				} else {
					record.content.size = -1
				}
			} else if catalog.isJavaSource(relative) {
				info, err := entry.Info()
				if err != nil {
					record.skipped = true
				} else {
					record.java = &javaSourceEntry{path, info.ModTime(), info.Size(), change}
				}
			}
			catalog.entries[key] = record
			if publish != nil {
				if err := publish(record.content); err != nil {
					return err
				}
			}
		}
		if len(catalog.entries) >= projectCatalogLimit {
			return errProjectCatalogLimit
		}
		return nil
	})
}

func (catalog *projectFileCatalog) put(path, relative string, info fs.FileInfo, change uint64) {
	if !info.Mode().IsRegular() || catalog.isExcluded(relative) {
		return
	}
	record := projectFileEntry{path: path}
	if catalog.contentOnly {
		record.content = projectContentFile{path: path, revision: change, size: info.Size()}
	} else if catalog.isJavaSource(relative) {
		record.java = &javaSourceEntry{path, info.ModTime(), info.Size(), change}
	}
	catalog.entries[catalog.paths.key(relative)] = record
}

func (catalog *projectFileCatalog) isExcluded(relative string) bool {
	if catalog.contentOnly {
		for name := range strings.SplitSeq(filepath.ToSlash(relative), "/") {
			if projectContentExcluded(name) {
				return true
			}
		}
		return false
	}
	// The final component can be a regular file with the same name.
	for name := range strings.SplitSeq(filepath.ToSlash(filepath.Dir(relative)), "/") {
		if projectCatalogExcluded(name) {
			return true
		}
	}
	return false
}

func (catalog *projectFileCatalog) isJavaSource(relative string) bool {
	if !strings.EqualFold(filepath.Ext(relative), ".java") {
		return false
	}
	for name := range strings.SplitSeq(filepath.ToSlash(filepath.Dir(relative)), "/") {
		if javaSourceDirectoryExcluded(name) {
			return false
		}
	}
	return true
}
