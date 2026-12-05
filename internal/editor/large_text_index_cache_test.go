package editor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLargeUTF8ScanPreservesOrderedDigest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ordered.txt")
	// Split both a multibyte character and CRLF across scan blocks.
	data := []byte(strings.Repeat("a", largeTextScanBytes-1) + "中\n" +
		strings.Repeat("b", largeTextScanBytes-4) + "\r\n" +
		strings.Repeat("c", 2*largeTextScanBytes) + "\nlast")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	index, err := scanLargeUTF8(t.Context(), file, info, nil, sha256.New(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if index.digest != sha256.Sum256(data) || !index.verified || index.total != 3 || index.crlf != 1 {
		t.Fatalf("unexpected verification: %v, lines=%d, CRLF=%d, error=%v",
			index.verified, index.total, index.crlf, index.textError)
	}
	for i, count := range index.breaks {
		if count != bytes.Count(data[:i*largeEditIndexStride], []byte{'\n'}) {
			t.Fatalf("wrong cumulative count at block %d", i)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := scanLargeUTF8(ctx, file, info, nil, sha256.New(), nil); err != context.Canceled {
		t.Fatalf("canceled scan returned %v", err)
	}
}

func TestLargeVerifiedIndexCacheReusesAndInvalidates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.txt")
	directory := t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	data := []byte(strings.Repeat("stable original text\r\n", plainTextThreshold/22+2))
	check(os.WriteFile(path, data, 0600))
	lookup := func() largeLineIndex {
		t.Helper()
		index, err := indexLargeTextWithCache(t.Context(), path, utf8Encoding, false, directory)
		check(err)
		return index
	}
	cacheFor := func() largeIndexCache {
		t.Helper()
		file, err := openSharedTextFile(path)
		check(err)
		defer file.Close()
		info, err := file.Stat()
		check(err)
		version := largeTextVersion(file, info)
		cache := openLargeIndexCache(directory, path, file, info, version)
		if cache.path == "" && runtime.GOOS == "windows" && version.change != 0 {
			if stable := openStableLargeText(file, path); stable != nil {
				stable.Close()
				t.Fatal("local stable source with ChangeTime has no cache identity")
			}
		}
		return cache
	}
	cache := cacheFor()
	if cache.path == "" {
		t.Skip("verified index cache unavailable on this volume")
	}
	first := lookup()
	if first.utf8 == nil || first.utf8.digest != sha256.Sum256(data) {
		t.Fatal("first scan did not verify the file")
	}
	old := time.Unix(1600000000, 0)
	check(os.Chtimes(cache.path, old, old))
	second := lookup()
	info, err := os.Stat(cache.path)
	check(err)
	if !info.ModTime().Equal(old) || second.utf8.digest != first.utf8.digest ||
		!slices.Equal(first.utf8.breaks, second.utf8.breaks) {
		t.Fatal("cache was not reused")
	}
	corrupt, err := os.ReadFile(cache.path)
	check(err)
	corrupt[len(corrupt)-1] ^= 1
	check(os.WriteFile(cache.path, corrupt, 0600))
	fixed := lookup()
	if fixed.utf8.digest != first.utf8.digest {
		t.Fatal("corrupt cache affected the digest")
	}
	repaired, err := os.ReadFile(cache.path)
	check(err)
	if bytes.Equal(repaired, corrupt) {
		t.Fatal("corrupt cache was not replaced")
	}

	original, err := os.Stat(path)
	check(err)
	data[0] = 'X'
	check(os.WriteFile(path, data, 0600))
	check(os.Chtimes(path, original.ModTime(), original.ModTime()))
	if cacheFor().key == cache.key || lookup().utf8.digest != sha256.Sum256(data) {
		t.Fatal("a same-size rewrite with the original mtime reused the old index")
	}
	data[0] = 'Y'
	check(writeFile(path, data))
	check(os.Chtimes(path, original.ModTime(), original.ModTime()))
	if lookup().utf8.digest != sha256.Sum256(data) {
		t.Fatal("an atomic replacement reused the old index")
	}
}
