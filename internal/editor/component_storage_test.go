package editor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/Yuands9/editorx/internal/installlayout"
)

func TestInstallationComponentInventory(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	exe := filepath.Join(root, "EditorX.app", "Contents", "MacOS", "EditorX")
	bundled := bundledComponentDirectory(exe)
	dir := filepath.Dir(bundled)
	payload, spec := testExcalidrawArchive(t, "fixture")
	name := spec.Filename(doccomponents.Excalidraw)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, folder := range []string{bundled, filepath.Join(data, doccomponents.Folder)} {
		check(os.MkdirAll(folder, 0700))
		check(os.WriteFile(filepath.Join(folder, name), payload, 0600))
	}
	marker := filepath.Join(dir, installlayout.Marker)
	host := "EditorX-component-extension-host-windows-amd64-0123456789abcdef.zip\n"
	check(os.WriteFile(marker, []byte(installlayout.MarkerHeader+host+name+"\n"), 0600))
	local := storedComponent(doccomponents.Folder + "/" + name)
	local.bytes = spec.Bytes
	scan := editorStorageScan{components: []componentStorageItem{local}}
	scan.includeInstallation(exe, data)
	if len(scan.components) != 2 || !scan.components[0].duplicate || scan.components[1].removableLeftover(dir) {
		t.Fatal("expected a duplicate download and a protected bundled file")
	}
	check(os.WriteFile(marker, []byte(installlayout.MarkerHeader+host), 0600))
	scan = editorStorageScan{}
	scan.includeInstallation(exe, data)
	item := scan.components[0]
	if scan.bundledBytes != 0 || scan.leftoverBytes != spec.Bytes {
		t.Fatal("leftovers were counted as bundled components")
	}
	if !item.removableLeftover(dir) {
		t.Fatal("standard component not identified after light overlay")
	}
	check(os.WriteFile(marker, []byte(installlayout.MarkerHeader), 0600))
	if item.removableLeftover(dir) {
		t.Fatal("missing inventory must not allow removal")
	}
	check(os.WriteFile(marker, []byte(installlayout.MarkerHeader+host), 0600))
	payload[0] ^= 1
	check(os.WriteFile(filepath.Join(dir, doccomponents.Folder, name), payload, 0600))
	if item.removableLeftover(dir) {
		t.Fatal("replaced file must be preserved")
	}
}
