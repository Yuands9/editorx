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
	"github.com/Yuands9/editorx/internal/plugins"
)

var extensionHostKind = doccomponents.ExtensionHostKind(runtime.GOOS, runtime.GOARCH)
var extensionHostMu sync.Mutex

func installExtensionHost(directory string, archive *doccomponents.Archive) (string, error) {
	name := doccomponents.ExtensionHost
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	compressed, err := archive.Asset(name + ".gz")
	if err != nil {
		return "", err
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
	dir := filepath.Join(directory, "plugins", "runtime", fmt.Sprintf("%x", sha256.Sum256(binary)))
	target := filepath.Join(dir, name)
	extensionHostMu.Lock()
	defer extensionHostMu.Unlock()
	cached, err := plugins.ReadFile(target, int64(len(binary)))
	if err != nil || !bytes.Equal(cached, binary) {
		if err = os.MkdirAll(dir, 0700); err != nil {
			return "", err
		}
		if err = writeFileAtomically(target, func(w io.Writer) error { _, err := w.Write(binary); return err }); err != nil {
			return "", err
		}
	}
	return target, os.Chmod(target, 0700)
}
