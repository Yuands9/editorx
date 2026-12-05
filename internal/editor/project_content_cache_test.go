package editor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vivaui/viva/text/find"
)

func TestProjectContentColdReadPreservesSearchOrderAndScope(t *testing.T) {
	root := t.TempDir()
	write := func(relative, value string) string {
		t.Helper()
		path := filepath.Join(root, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for i := range 75 {
		write(fmt.Sprintf("group/entry-%02d.txt", i), fmt.Sprintf("previous line\n中文 Needle %d\nnext line\n", i))
	}
	draft := write("draft.txt", "on disk")
	write("target/generated.txt", "Needle in generated content")
	write("outside.log", "Needle outside file mask")
	write(".git/ignored.txt", "Needle in Git metadata")
	write("large.txt", strings.Repeat("text\n", projectContentReadAheadFileLimit/5+1)+"Needle")
	write("z-dense.txt", strings.Repeat("Needle\n", 40))
	query, err := find.Compile("needle", find.Options{})
	if err != nil {
		t.Fatal(err)
	}
	catalog := newProjectFileCatalog(root)
	catalog.contentOnly = true
	cache := &projectContentCache{}
	source := &projectContentSource{catalog: catalog, cache: cache, values: make(map[string]projectContentValue)}
	buf := map[string]string{strings.ToLower(draft): "Needle in draft"}
	options := directoryScanOptions{withPreview: true}
	ctx := context.Background()
	exclude, _ := directoryPatterns(directorySearchDefaultExclude)
	want, err := searchDirectoryScopes(ctx, []string{root}, query, []string{"*.txt"}, exclude, buf, options, nil)
	if err != nil {
		t.Fatal(err)
	}
	options.contentSources = map[string]*projectContentSource{root: source}
	firstCount := 0
	firstWhileWalking := false
	got, err := searchDirectoryScopes(ctx, []string{root}, query, []string{"*.txt"}, exclude, buf, options, func(result directorySearchResult) {
		if firstCount == 0 && len(result.hits) > 0 {
			firstCount = len(result.hits)
			firstWhileWalking = !source.ready.Load() && catalog.snapshot == nil && len(source.snapshot.content) < want.files
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if want.files != 79 || len(want.hits) != 118 || !reflect.DeepEqual(got, want) {
		t.Fatalf("cold parallel scan changed search results: got %d hits in %d files, want %d hits in %d files", len(got.hits), got.files, len(want.hits), want.files)
	}
	if firstCount != 1 || !firstWhileWalking || !source.ready.Load() {
		t.Fatalf("first batch contained %d matches, arrived during walk: %t; cache ready: %t", firstCount, firstWhileWalking, source.ready.Load())
	}
	catalog = newProjectFileCatalog(root)
	catalog.contentOnly = true
	source = &projectContentSource{catalog: catalog, cache: &projectContentCache{}, values: make(map[string]projectContentValue)}
	options.contentSources[root] = source
	canceled, cancel := context.WithCancel(ctx)
	defer cancel()
	got, err = searchDirectoryScopes(canceled, []string{root}, query, []string{"*.txt"}, exclude, buf, options,
		func(result directorySearchResult) {
			if len(result.hits) > 0 {
				cancel()
			}
		})
	if err != nil || !got.partial || source.ready.Load() || catalog.snapshot != nil || source.cache.bytes != 0 {
		t.Fatalf("canceled walk was marked complete or retained its cache: partial=%t, ready=%t, err=%v", got.partial, source.ready.Load(), err)
	}
}
