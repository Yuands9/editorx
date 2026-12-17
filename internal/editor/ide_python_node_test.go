package editor

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
)

func TestPythonNodeUnpacksMacArchive(t *testing.T) {
	distro := pythonNodeRelease("darwin", "arm64")
	directory := t.TempDir()
	archive := filepath.Join(t.TempDir(), "node.tar.gz")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	compressed := gzip.NewWriter(file)
	tarball := tar.NewWriter(compressed)
	for _, name := range []string{"bin/node", "lib/node_modules/npm/bin/npm-cli.js", "LICENSE", "include/node/node.h"} {
		if err := tarball.WriteHeader(&tar.Header{Name: distro.folder + "/" + name, Size: int64(len(name)), Mode: 0644}); err != nil {
			t.Fatal(err)
		}
		if _, err := tarball.Write([]byte(name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tarball.Close(), compressed.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	if err := unpackPythonNode(t.Context(), archive, directory, distro); err != nil {
		t.Fatal(err)
	}
	node := filepath.Join(directory, "bin", "node")
	if info, err := os.Stat(node); err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0100 == 0 {
		t.Fatalf("the macOS executable was not unpacked with execution permission: %v", err)
	}
	for _, name := range []string{"lib/node_modules/npm/bin/npm-cli.js", "LICENSE"} {
		if value, err := os.ReadFile(filepath.Join(directory, filepath.FromSlash(name))); err != nil || string(value) != name {
			t.Fatalf("missing Node.js file %q: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(directory, "include")); !os.IsNotExist(err) {
		t.Fatalf("the runtime extracted build headers: %v", err)
	}
}

func TestPythonNodeInstallVerifiesAndReusesArchive(t *testing.T) {
	distro := pythonNodeRelease(runtime.GOOS, runtime.GOARCH)
	if distro.folder == "" {
		t.Skip("no managed Node.js for this platform")
	}
	var buffer bytes.Buffer
	zipped := zip.NewWriter(&buffer)
	for _, name := range []string{distro.executable, distro.npmDirectory + "/bin/npm-cli.js", "LICENSE", "README.md"} {
		entry, err := zipped.Create(distro.folder + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	payload := buffer.Bytes()
	badPayload := bytes.Clone(payload)
	badPayload[0] ^= 1
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := payload
		if downloads.Add(1) == 1 {
			body = badPayload
		}
		_, _ = w.Write(body)
	}))
	defer server.Close()
	distro.archive = offlineArchive{server.URL + "/node.zip", fmt.Sprintf("%x", sha256.Sum256(payload)), int64(len(payload))}
	data := t.TempDir()
	if _, err := installPythonNode(t.Context(), server.Client(), data, distro, &dictionaryProgress{}); err == nil {
		t.Fatal("accepted a Node.js archive with a mismatched digest")
	}
	if _, err := os.Stat(distro.directory(data)); !os.IsNotExist(err) {
		t.Fatalf("failed installation published a managed runtime: %v", err)
	}
	node, err := installPythonNode(t.Context(), server.Client(), data, distro, &dictionaryProgress{})
	if err != nil {
		t.Fatal(err)
	}
	cli, err := npmCLIEntry(node)
	expectedCLI := filepath.Join(distro.directory(data), filepath.FromSlash(distro.npmDirectory), "bin", "npm-cli.js")
	if err != nil || !editorPathsEqual(cli, expectedCLI) {
		t.Fatalf("managed Node.js did not select its own npm: %q, %v", cli, err)
	}
	if _, err := os.Stat(filepath.Join(distro.directory(data), "README.md")); !os.IsNotExist(err) {
		t.Fatalf("runtime copied an unused archive entry: %v", err)
	}
	server.Close()
	cached, err := installPythonNode(t.Context(), server.Client(), data, distro, &dictionaryProgress{})
	if err != nil || cached != node || downloads.Load() != 2 {
		t.Fatalf("offline reuse failed: %q, %v (%d downloads)", cached, err, downloads.Load())
	}
}
