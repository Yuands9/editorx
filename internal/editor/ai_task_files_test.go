package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestAITaskFilesUseOnlySelectedTextAndLazyDirectory(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	active := write("active.txt", "outer selection")
	draft := write("draft.txt", "disk")
	lazy := write("lazy.txt", "before")
	write("binary.txt", protectedMagic+"never expose")
	write("node_modules/noise.txt", "irrelevant")
	selection := aiTarget{path: active, base: "outer selection", start: 6, end: 15, file: aiFileContext{ID: 10, Name: "active.txt", Scope: "选区", Text: "selection"}}
	open := aiTarget{path: draft, base: "draft only", end: 10, file: aiFileContext{ID: 15, Name: "draft.txt", Text: "draft only"}}
	snapshot := aiRequestContext{
		files: []aiTarget{selection, selection}, folders: []string{root, root},
		drafts: map[string]aiTarget{strings.ToLower(draft): open},
	}
	files, err := snapshot.taskFiles(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(files.close)
	if len(files.initial) != 1 || files.initial[0].file.Text != "selection" || files.count() != 4 {
		t.Fatalf("unexpected explicit context or directory count: %d, %d", len(files.initial), files.count())
	}
	list, _, err := files.tool(t.Context(), aiTaskCall{Tool: "list"})
	if err != nil || strings.Contains(list, "before") || strings.Contains(list, "node_modules") || strings.Contains(list, root) {
		t.Fatalf("directory listing %q: %v", list, err)
	}
	write("lazy.txt", "changed after indexing")
	search, madeEditable, err := files.tool(t.Context(), aiTaskCall{Tool: "search", Query: "changed"})
	if err != nil || len(madeEditable) != 0 || !strings.Contains(search, "changed after") {
		t.Fatalf("lazy search %q: %v", search, err)
	}
	for _, query := range []string{"outer", "disk", "never expose"} {
		page, _, err := files.tool(t.Context(), aiTaskCall{Tool: "search", Query: query})
		if err != nil || strings.Contains(page, "match_offset") {
			t.Fatalf("search exposed content outside selected scope: %q %v", page, err)
		}
	}
	page, editable, err := files.tool(t.Context(), aiTaskCall{Tool: "read", ID: open.file.ID})
	if err != nil || !strings.Contains(page, "draft only") || len(editable) != 1 || editable[0].base != "draft only" {
		t.Fatalf("lost draft: %q %v", page, err)
	}
	_, _, err = files.tool(t.Context(), aiTaskCall{Tool: "read", ID: 9999})
	if err == nil {
		t.Fatal("unknown ID accepted")
	}
	legacy, ok, err := files.smallTargets(t.Context(), 1024)
	if err != nil || !ok || len(legacy) != 3 || !slices.ContainsFunc(legacy, func(target aiTarget) bool {
		return target.path == lazy && target.file.ID == -3 && target.file.Text == "changed after indexing"
	}) {
		t.Fatalf("small folder shortcut: %d targets, ok=%v, err=%v", len(legacy), ok, err)
	}
	if err := os.Remove(lazy); err != nil {
		t.Fatal(err)
	}
	if _, ready, err := files.smallTargets(t.Context(), 1024); ready || err != nil {
		t.Fatalf("unreadable neighbor prevented targeted lookup: %v", err)
	}
}

func TestAITaskListFiltersWholeCatalogBeforePagination(t *testing.T) {
	files := &aiTaskFiles{}
	for i := range 100 {
		path := fmt.Sprintf("root/config-%03d.yml", i)
		if i >= 64 {
			path = fmt.Sprintf("root/Tail-%03d.go", i)
		}
		files.entries = append(files.entries, aiTaskFile{target: aiTarget{file: aiFileContext{ID: -1 - i, Path: path}}})
	}
	for _, offset := range []int{0, 96} {
		raw, _, err := files.tool(t.Context(), aiTaskCall{Tool: "list", Query: "TAiL", Offset: offset})
		if err != nil {
			t.Fatal(err)
		}
		var page aiTaskFilePage
		if err := json.Unmarshal([]byte(raw), &page); err != nil {
			t.Fatal(err)
		}
		if offset == 0 && (len(page.Files) != 32 || page.Files[0].ID != -65 || page.NextOffset == nil || *page.NextOffset != 96) {
			t.Fatalf("first filtered page: %s", raw)
		}
		if offset == 96 && (len(page.Files) != 4 || page.Files[0].ID != -97 || page.NextOffset != nil) {
			t.Fatalf("last filtered page: %s", raw)
		}
	}
}

func TestAITaskReadRequiresConsecutivePagesOfOneVersion(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "pages.txt")
	value := strings.Repeat("中", aiTaskPageBytes/3+17)
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := (aiRequestContext{folders: []string{root}}).taskFiles(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(files.close)
	read := func(offset int) (aiTaskFilePage, []aiTarget, error) {
		t.Helper()
		raw, targets, err := files.tool(t.Context(), aiTaskCall{Tool: "read", ID: -1, Offset: offset})
		var page aiTaskFilePage
		if err == nil {
			err = json.Unmarshal([]byte(raw), &page)
		}
		return page, targets, err
	}
	if _, targets, err := read(len(value) - 3); err != nil || len(targets) != 0 {
		t.Fatalf("reading the end in isolation authorized editing: %v", err)
	}
	first, targets, err := read(0)
	if err != nil || first.NextOffset == nil || len(targets) != 0 || first.Text == nil || !utf8.ValidString(*first.Text) {
		t.Fatalf("first page: %v", err)
	}
	if _, _, err := read(*first.NextOffset + 1); err == nil {
		t.Fatal("accepted a partial UTF-8 code point")
	}
	if err := os.WriteFile(path, []byte("shorter than the first page"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, targets, err := read(*first.NextOffset); !errors.Is(err, errAITaskFileChanged) || len(targets) != 0 {
		t.Fatal("mixed two versions across pages")
	}
	if err := os.WriteFile(path, []byte("abc"+value[3:]), 0600); err != nil {
		t.Fatal(err)
	}
	first, _, err = read(0)
	if err != nil || first.NextOffset == nil {
		t.Fatalf("restart: %v", err)
	}
	last, targets, err := read(*first.NextOffset)
	if err != nil || last.NextOffset != nil || len(targets) != 1 || *first.Text+*last.Text != targets[0].file.Text {
		t.Fatalf("complete same-version text unavailable for review: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := files.tool(ctx, aiTaskCall{Tool: "search", Query: "abc"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation ignored: %v", err)
	}
}

func TestAITaskDirectoryReadStaysInsideSelectedRoot(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note.txt")
	if err := os.WriteFile(path, []byte("selected"), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := (aiRequestContext{folders: []string{root}}).taskFiles(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(files.close)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Skipf("cannot create a symlink in this environment: %v", err)
	}
	if raw, targets, err := files.tool(t.Context(), aiTaskCall{Tool: "read", ID: -1}); err == nil || len(targets) != 0 || strings.Contains(raw, "outside") {
		t.Fatal("directory read followed a replacement link outside the attachment")
	}
}
