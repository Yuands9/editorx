package editor

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/Yuands9/editorx/internal/doccomponents"
)

var extensionHostKind = doccomponents.ExtensionHostKind(runtime.GOOS, runtime.GOARCH)
var extensionHostMu sync.Mutex
var extensionHostCache struct {
	archive [32]byte
	binary  [32]byte
	size    int64
}

func installExtensionHost(directory string, archive *doccomponents.Archive) (string, error) {
	name := doccomponents.ExtensionHost
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	compressed, err := archive.Asset(name + ".gz")
	if err != nil {
		return "", err
	}
	extensionHostMu.Lock()
	defer extensionHostMu.Unlock()
	archiveHash := sha256.Sum256(compressed)
	root := filepath.Join(directory, "plugins", "runtime")
	if extensionHostCache.size > 0 && archiveHash == extensionHostCache.archive {
		target := filepath.Join(root, fmt.Sprintf("%x", extensionHostCache.binary), name)
		if validExtensionHost(target) {
			return target, nil
		}
	}
	stream, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return "", err
	}
	defer stream.Close()
	const limit = 32 << 20
	binary, err := io.ReadAll(io.LimitReader(stream, limit+1))
	if err != nil {
		return "", err
	}
	if len(binary) == 0 || len(binary) > limit {
		return "", errors.New("invalid extension host size")
	}
	extensionHostCache.archive, extensionHostCache.binary, extensionHostCache.size = archiveHash, sha256.Sum256(binary), int64(len(binary))
	dir := filepath.Join(root, fmt.Sprintf("%x", extensionHostCache.binary))
	target := filepath.Join(dir, name)
	if !validExtensionHost(target) {
		if err = os.MkdirAll(dir, 0700); err != nil {
			return "", err
		}
		if err = writeFileAtomically(target, func(w io.Writer) error { _, err := w.Write(binary); return err }); err != nil {
			return "", err
		}
	}
	return target, os.Chmod(target, 0700)
}

// The digest comes only from an unpacked, verified archive, never from the installed file.
func validExtensionHost(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != extensionHostCache.size || runtime.GOOS != "windows" && info.Mode()&0100 == 0 {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, info.Size()+1))
	return err == nil && n == info.Size() && bytes.Equal(hash.Sum(nil), extensionHostCache.binary[:])
}
