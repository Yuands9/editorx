package editor

import (
	"bytes"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLargeWindowsScanUsesIndependentReaders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "segments.txt")
	output, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	digest := sha256.New()
	line := append(bytes.Repeat([]byte{'a'}, 126), '\r', '\n')
	block := bytes.Repeat(line, largeTextScanBytes/len(line))
	writer := io.MultiWriter(output, digest)
	for i := range 64 {
		block[0] = byte('a' + i%26)
		if _, err := writer.Write(block); err != nil {
			t.Fatal(err)
		}
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	source, err := openSharedTextFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		t.Fatal(err)
	}
	version := largeTextVersion(source, info)
	readers := openLargeScanReaders(source, info, version, 2)
	defer closeLargeScanReaders(readers)
	if len(readers) != 2 || readers[0].Fd() == readers[1].Fd() || readers[0].Fd() == source.Fd() {
		t.Fatal("scan workers did not receive independent handles")
	}
	if _, err := readers[0].Seek(200, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if other, err := readers[1].Seek(0, io.SeekCurrent); err != nil || other != 0 {
		t.Fatalf("moving one scan handle changed the other: %d, %v", other, err)
	}
	previous := runtime.GOMAXPROCS(2)
	defer runtime.GOMAXPROCS(previous)
	index, err := scanLargeUTF8(t.Context(), source, info, nil, sha256.New(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !index.verified || !bytes.Equal(index.digest[:], digest.Sum(nil)) || index.crlf != 64*largeTextScanBytes/len(line) {
		t.Fatalf("parallel scan lost byte order or CRLF count: verified=%t crlf=%d", index.verified, index.crlf)
	}
	if err := writeFileAtomicallyWith(path, replaceLargeEditFile, func(output io.Writer) error {
		_, err := io.WriteString(output, "replacement\n")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if replacement, err := os.Stat(path); err != nil || os.SameFile(info, replacement) {
		t.Fatalf("path was not replaced: %v", err)
	}
	var retained [128]byte
	if _, err := readers[1].ReadAt(retained[:], 0); err != nil || !bytes.Equal(retained[:], line) {
		t.Fatalf("a scan handle changed to the replacement: %v", err)
	}
}
