package editor

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yuands9/editorx/internal/doccomponents"
)

func TestTheiaWorkbenchRejectsCorruptPackageAndReusesInstall(t *testing.T) {
	root := t.TempDir()
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, name := range []string{theiaExecutable, theiaApplication} {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, "runtime fixture"); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	data := archive.Bytes()
	spec := doccomponents.Spec{Bytes: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	path := filepath.Join(root, "workbench.zip")
	corrupt := bytes.Clone(data)
	corrupt[0] ^= 1
	if err := os.WriteFile(path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if err := installTheiaWorkbench(context.Background(), root, spec, path, &dictionaryProgress{}); err == nil {
		t.Fatal("accepted a corrupt workbench archive")
	}
	if _, err := os.Stat(theiaRuntimePath(root, spec)); !os.IsNotExist(err) {
		t.Fatalf("corrupt package published a runtime: %v", err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := installTheiaWorkbench(context.Background(), root, spec, path, &dictionaryProgress{}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDITORX_COMPONENT_SOURCE", "http://127.0.0.1:1")
	if err := installTheiaWorkbench(context.Background(), root, spec, "", &dictionaryProgress{}); err != nil {
		t.Fatalf("could not reuse the installed workbench offline: %v", err)
	}
}
