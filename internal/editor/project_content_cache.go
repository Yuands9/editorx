package editor

import (
	"bytes"
	"context"
	"iter"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text/find"
)

const (
	projectContentCacheLimit         = 160 << 20
	projectContentCacheFileLimit     = 4 << 20
	projectContentCacheEntryCost     = 192
	projectContentReadAheadFileLimit = 1 << 20
)

// The search watches its own roots because generated files (including target)
// are searchable even when the IDE's navigation catalog skips them.
type projectContentCache struct {
	sources map[string]*projectContentSource
	mu      sync.Mutex
	bytes   int
}

type projectContentSource struct {
	cache   *projectContentCache
	catalog *projectFileCatalog
	watch   *app.DirectoryWatch
	ready   atomic.Bool

	// Protected by cache.mu. A newer catalog snapshot must never be replaced
	// by a worker that is winding down after its search was cancelled.
	snapshot *projectFileSnapshot
	values   map[string]projectContentValue
	retired  bool
}

type projectContentFile struct {
	path     string
	size     int64
	revision uint64
}

type projectContentQuery struct {
	pattern string
	options find.Options
}

type projectContentValue struct {
	text     directorySearchText
	revision uint64
	// Queries with no matches can skip matching entirely on the next pass.
	noMatches [2]projectContentQuery
}

var projectContentExclude = strings.Split(directorySearchDefaultExclude, ";")

func projectContentExcluded(name string) bool {
	return slices.Contains(projectContentExclude, strings.ToLower(name))
}

func (cache *projectContentCache) prepare(projects, roots []string, wake func()) map[string]*projectContentSource {
	if cache.sources == nil {
		cache.sources = make(map[string]*projectContentSource)
	}
	for root, source := range cache.sources {
		if !slices.Contains(projects, root) && !slices.Contains(roots, root) {
			source.close()
			delete(cache.sources, root)
		}
	}
	active := make(map[string]*projectContentSource, len(roots))
	for _, root := range roots {
		source := cache.sources[root]
		if source == nil {
			watch, err := app.WatchTree(root, projectContentExcluded, wake)
			if err != nil {
				continue
			}
			catalog := newProjectFileCatalog(root)
			catalog.contentOnly = true
			source = &projectContentSource{cache: cache, catalog: catalog, watch: watch, values: make(map[string]projectContentValue)}
			cache.sources[root] = source
		}
		source.readChanges(wake)
		if source.watch != nil {
			active[root] = source
		} else {
			source.close()
			delete(cache.sources, root)
		}
	}
	return active
}

func (cache *projectContentCache) close() {
	for _, source := range cache.sources {
		source.close()
	}
	cache.sources = nil
}

func (source *projectContentSource) close() {
	if source.watch != nil {
		source.watch.Close()
		source.watch = nil
	}
	source.cache.mu.Lock()
	defer source.cache.mu.Unlock()
	for _, entry := range source.values {
		source.cache.bytes -= len(entry.text.value) + projectContentCacheEntryCost
	}
	source.values, source.snapshot, source.retired = nil, nil, true
}

func (source *projectContentSource) readChanges(wake func()) bool {
	if source.watch == nil {
		return false
	}
	changes := source.watch.Changes(nil)
	if changes.Resync {
		root := source.catalog.root
		source.watch.Close()
		source.watch, _ = app.WatchTree(root, projectContentExcluded, wake)
	}
	source.catalog.note(changes)
	return changes.Resync || len(changes.Names) != 0
}

func compareSearchWalkPaths(a, b string) int {
	for {
		left, leftRest, moreLeft := strings.Cut(a, string(filepath.Separator))
		right, rightRest, moreRight := strings.Cut(b, string(filepath.Separator))
		if order := strings.Compare(left, right); order != 0 || !moreLeft || !moreRight {
			if order == 0 && moreLeft != moreRight {
				if moreLeft {
					return 1
				}
				return -1
			}
			return order
		}
		a, b = leftRest, rightRest
	}
}

func (source *projectContentSource) useSnapshot(snapshot *projectFileSnapshot) bool {
	source.cache.mu.Lock()
	defer source.cache.mu.Unlock()
	if source.retired || source.snapshot != nil && source.snapshot.revision > snapshot.revision {
		return false
	}
	if source.snapshot == snapshot {
		return len(source.values) < len(snapshot.content)/2
	}
	unchanged := make(map[string]projectContentValue, len(source.values))
	for _, file := range snapshot.content {
		if value, ok := source.values[file.path]; ok && value.revision == file.revision {
			delete(source.values, file.path)
			unchanged[file.path] = value
		}
	}
	for _, value := range source.values {
		source.cache.bytes -= len(value.text.value) + projectContentCacheEntryCost
	}
	source.values = unchanged
	source.snapshot = snapshot
	return len(unchanged) < len(snapshot.content)/2
}

type projectContentRead struct {
	file       projectContentFile
	value      string
	open       bool
	cached     bool
	prefetched bool
	matched    bool
	matches    []find.Match
	entry      projectContentValue
}

func (source *projectContentSource) scan(ctx context.Context, snapshot *projectFileSnapshot, query *find.Query, include []string,
	buffers map[string]string, options directoryScanOptions, result *directorySearchResult, visited *int, progress func()) {
	needsReads := source.useSnapshot(snapshot)
	source.ready.Store(true)
	*visited += snapshot.entryCount + 1
	source.scanFiles(ctx, snapshot, slices.Values(snapshot.content), needsReads && len(snapshot.content) >= 64, query, include, buffers, options, result, progress)
}

func (source *projectContentSource) scanInitial(ctx context.Context, query *find.Query, include []string,
	buffers map[string]string, options directoryScanOptions, result *directorySearchResult, visited *int, progress func()) bool {
	var scanned *projectFileSnapshot
	handled := source.catalog.streamContent(ctx, visited, result, func(snapshot *projectFileSnapshot, files iter.Seq[projectContentFile]) {
		scanned = snapshot
		source.useSnapshot(snapshot)
		source.scanFiles(ctx, snapshot, files, true, query, include, buffers, options, result, progress)
	})
	if !handled {
		return false
	}
	if !scanned.partial {
		source.ready.Store(true)
		return true
	}
	source.cache.mu.Lock()
	defer source.cache.mu.Unlock()
	if source.snapshot == scanned {
		for _, entry := range source.values {
			source.cache.bytes -= len(entry.text.value) + projectContentCacheEntryCost
		}
		source.values = make(map[string]projectContentValue)
		source.snapshot = nil
	}
	return true
}

func (source *projectContentSource) scanFiles(ctx context.Context, snapshot *projectFileSnapshot, files iter.Seq[projectContentFile], parallel bool,
	query *find.Query, include []string, buffers map[string]string, options directoryScanOptions, result *directorySearchResult, progress func()) {
	var contents bytes.Buffer
	queryKey := projectContentQuery{query.Pattern(), query.Options()}
	batchSize := 1
	var jobs chan *projectContentRead
	var workers, reads sync.WaitGroup
	if parallel {
		// Keep read-ahead small. Results still appear in file order and the
		// matching limit remains global, even when reads finish out of order.
		batchSize = 16
		jobs = make(chan *projectContentRead, batchSize)
		literal := !query.Options().Regexp
		for range 4 {
			workers.Go(func() {
				var contents bytes.Buffer
				for job := range jobs {
					if ctx.Err() == nil {
						text, grew := readDirectorySearchTextWithin(ctx, job.file.path, job.file.size, projectContentReadAheadFileLimit, &contents)
						job.entry.text, job.prefetched = text, !grew
						if literal && !text.skipped && len(text.value) <= directorySearchFileLimit {
							matches, truncated := directoryFileMatches(text.value, query, options.foldedQuery, 32)
							if !truncated {
								job.matches, job.matched = matches, true
							}
						}
					}
					reads.Done()
				}
			})
		}
		defer func() {
			close(jobs)
			workers.Wait()
		}()
	}
	batch := make([]projectContentRead, 0, batchSize)
	flush := func() bool {
		if jobs != nil {
			for i := range batch {
				item := &batch[i]
				if !item.open && !item.cached && item.file.size >= 0 && item.file.size <= projectContentReadAheadFileLimit {
					reads.Add(1)
					jobs <- item
				}
			}
			reads.Wait()
		}
		for _, item := range batch {
			if ctx.Err() != nil || len(result.hits) >= directorySearchLimit {
				result.partial = true
				return false
			}
			if item.file.size < 0 || item.file.size > directorySearchFileLimit {
				result.skipped++
			} else if item.open {
				if len(item.value) > directorySearchFileLimit {
					result.skipped++
				} else {
					result.addFile(item.file.path, item.value, query, options.foldedQuery, options.withPreview)
				}
			} else {
				if !item.prefetched && !item.cached {
					item.entry.text = readDirectorySearchText(ctx, item.file.path, item.file.size, &contents)
				}
				source.searchFile(ctx, snapshot, item, queryKey, query, options, result)
			}
			progress()
		}
		batch = batch[:0]
		return true
	}
	for file := range files {
		if ctx.Err() != nil || len(result.hits) >= directorySearchLimit {
			result.partial = true
			return
		}
		if !projectContentFileInScope(source.catalog.root, file.path, include, options) {
			continue
		}
		value, open := buffers[strings.ToLower(file.path)]
		item := projectContentRead{file: file, value: value, open: open}
		if !open && file.size >= 0 && file.size <= directorySearchFileLimit {
			source.cache.mu.Lock()
			entry, cached := source.values[file.path]
			source.cache.mu.Unlock()
			if cached && entry.revision == file.revision {
				item.entry, item.cached = entry, true
			} else {
				item.entry.revision = file.revision
			}
		}
		batch = append(batch, item)
		if len(batch) == cap(batch) && !flush() {
			return
		}
	}
	flush()
}

func projectContentFileInScope(root, path string, include []string, options directoryScanOptions) bool {
	name := filepath.Base(path)
	if options.nonRecursive && filepath.Dir(path) != root ||
		len(include) > 0 && !matchesDirectoryPattern(name, include) ||
		len(options.excludeFiles) > 0 && matchesDirectoryPattern(name, options.excludeFiles) {
		return false
	}
	if options.scope == contentTestFiles || options.scope == contentNonTestFiles {
		relative, err := filepath.Rel(root, path)
		if err != nil || isProjectContentTestFile(relative) != (options.scope == contentTestFiles) {
			return false
		}
	}
	if len(options.skipDirectories) > 0 {
		for parent := filepath.Dir(path); parent != root; parent = filepath.Dir(parent) {
			if options.skipDirectories[strings.ToLower(parent)] {
				return false
			}
		}
	}
	return true
}

func isProjectContentTestFile(relative string) bool {
	path := "/" + strings.ToLower(filepath.ToSlash(relative))
	base := filepath.Base(relative)
	name := strings.ToLower(base)
	return strings.Contains(path, "/test/") || strings.Contains(path, "/tests/") || strings.Contains(path, "/__tests__/") ||
		strings.HasSuffix(name, "_test.go") || strings.HasSuffix(base, "Test.java") || strings.HasSuffix(base, "Tests.java") ||
		strings.HasSuffix(name, ".py") && (strings.HasPrefix(name, "test_") || strings.HasSuffix(name, "_test.py")) || isVitestFile(name)
}

func (source *projectContentSource) searchFile(ctx context.Context, snapshot *projectFileSnapshot, item projectContentRead,
	key projectContentQuery, query *find.Query, options directoryScanOptions, result *directorySearchResult) {
	file, entry := item.file, item.entry
	if item.cached && (entry.noMatches[0] == key || entry.noMatches[1] == key) {
		result.files++
		return
	}
	if entry.text.skipped || len(entry.text.value) > directorySearchFileLimit {
		result.skipped++
	} else {
		before := len(result.hits)
		if item.matched {
			result.addFileMatches(file.path, entry.text.value, item.matches, false, options.withPreview)
		} else {
			result.addFile(file.path, entry.text.value, query, options.foldedQuery, options.withPreview)
		}
		if len(result.hits) == before && !result.partial {
			entry.noMatches[1], entry.noMatches[0] = entry.noMatches[0], key
		}
	}
	if !entry.text.cacheable || len(entry.text.value) > projectContentCacheFileLimit || ctx.Err() != nil {
		return
	}
	source.cache.mu.Lock()
	defer source.cache.mu.Unlock()
	if source.snapshot != snapshot {
		return
	}
	prior, present := source.values[file.path]
	if !present {
		cost := len(entry.text.value) + projectContentCacheEntryCost
		if source.cache.bytes+cost > projectContentCacheLimit {
			return
		}
		source.cache.bytes += cost
	} else {
		if prior.noMatches[0].pattern != "" && prior.noMatches[0] != entry.noMatches[0] {
			entry.noMatches[1] = prior.noMatches[0]
		}
	}
	source.values[file.path] = entry
}
