package editor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLargeEditReverseSearchReusesBoundedMatches(t *testing.T) {
	ctx := context.Background()
	store, err := newLargeEditStorage()
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	const line = "Foo\r\n"
	piece, err := store.append([]byte(strings.Repeat(line, largeEditReverseMatchLimit+2)))
	if err != nil {
		t.Fatal(err)
	}
	revision := &largeEditRevision{store: store}
	revision.addPiece(piece)
	query, err := (searchOptions{mode: searchRegexp}).compile("foo")
	if err != nil {
		t.Fatal(err)
	}
	stream, err := newLargeEditQuery(query)
	if err != nil {
		t.Fatal(err)
	}
	var cache *largeEditReverseMatches
	match, err := searchLargeEdit(ctx, revision, stream, revision.size, -1, false, false, &cache)
	if err != nil || int64(match.Start) != revision.size-int64(len(line)) || cache == nil ||
		len(cache.matches) != largeEditReverseMatchLimit {
		t.Fatalf("first match or bounds were wrong: %+v, %v", match, err)
	}
	previous := cache
	match, err = searchLargeEdit(ctx, revision, stream, int64(match.Start), -1, false, false, &cache)
	if err != nil || int64(match.Start) != revision.size-2*int64(len(line)) || cache != previous {
		t.Fatalf("previous match did not reuse the cache: %+v, %v", match, err)
	}
	match, err = searchLargeEdit(ctx, revision, stream, previous.from-1, -1, false, false, &cache)
	if err != nil || match.Start != len(line) || cache == previous {
		t.Fatalf("near the discarded prefix, lookup must scan again: %+v, %v", match, err)
	}
	edited, err := revision.apply(ctx, []largeEditChange{{Start: revision.size - 5, End: revision.size - 2, Text: "bar"}})
	if err != nil {
		t.Fatal(err)
	}
	match, err = searchLargeEdit(ctx, edited, stream, edited.size, -1, false, false, &cache)
	if err != nil || int64(match.Start) != edited.size-2*int64(len(line)) || cache.revision != edited {
		t.Fatalf("search used stale matches after an edit: %+v, %v", match, err)
	}
}

func TestLargeLogFollowExtendsIndexAndHandlesRotation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "append.log")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	appendBytes := func(value string) {
		t.Helper()
		file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
		check(err)
		_, err = file.WriteString(value)
		check(err)
		check(file.Close())
	}
	check(os.WriteFile(path, []byte("first\n"+strings.Repeat("x", largeTextPageBytes-7)+"\r"), 0600))
	index, err := indexLargeText(ctx, path, utf8Encoding)
	check(err)
	appendBytes("\n" + "中"[:2])
	file, err := openSharedTextFile(path)
	check(err)
	seed, err := scanLargeUTF8(ctx, file, index.file, nil, nil, index.tail)
	check(err)
	check(file.Close())
	if seed.total != index.total {
		t.Fatal("indexing the old prefix consumed bytes appended later")
	}
	page, grown, err := readLargeLogTail(ctx, path, utf8Encoding, index)
	check(err)
	if grown.total != 2 || len(grown.breaks) != 2 || grown.breaks[1] != 1 || strings.Contains(page.value, "�") {
		t.Fatal("append split a UTF-8 character or misplaced the CRLF boundary")
	}
	appendBytes("中"[2:] + "\n")
	page, complete, err := readLargeLogTail(ctx, path, utf8Encoding, grown)
	check(err)
	if complete.total != 3 || !strings.HasSuffix(page.value, "中\n") || &grown.breaks[0] != &complete.breaks[0] {
		t.Fatal("within-page append did not keep the existing checkpoints")
	}
	check(os.Rename(path, path+".old"))
	check(os.WriteFile(path, []byte("rotated\n"), 0600))
	page, reset, err := readLargeLogTail(ctx, path, utf8Encoding, complete)
	check(err)
	if reset.file != nil || page.value != "rotated\n" {
		t.Fatal("rotation did not discard the previous file's checkpoints")
	}
}
