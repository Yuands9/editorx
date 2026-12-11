package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Yuands9/editorx/internal/doccomponents"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: document-components <built web assets> <output>")
		os.Exit(2)
	}
	if err := pack(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func pack(assets, output string) error {
	index, err := os.ReadFile(filepath.Join(assets, ".document-components.json"))
	if err != nil {
		return err
	}
	var files struct{ Excel, PDF []string }
	if err := json.Unmarshal(index, &files); err != nil {
		return err
	}
	packed := os.DirFS(filepath.Join(assets, "packed"))
	if _, err := fs.Stat(packed, "excalidraw/index.html"); err != nil {
		return err
	}
	boardFiles := []string{"THIRD-PARTY-NOTICES.txt"}
	if err := fs.WalkDir(packed, doccomponents.Excalidraw, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			boardFiles = append(boardFiles, path)
		}
		return err
	}); err != nil {
		return err
	}
	font := os.DirFS("internal/markdownoutput/exportpdf/font")
	manifest := make(map[string]doccomponents.Spec)
	for _, component := range []struct {
		kind   string
		source fs.FS
		files  []string
	}{
		{doccomponents.Excel, packed, files.Excel},
		{doccomponents.PDF, packed, files.PDF},
		{doccomponents.PDFFont, font, []string{doccomponents.FontFile, "OFL.txt"}},
		{doccomponents.Excalidraw, packed, boardFiles},
	} {
		data, err := packFiles(component.source, component.files)
		if err != nil {
			return fmt.Errorf("%s: %w", component.kind, err)
		}
		digest := sha256.Sum256(data)
		spec := doccomponents.Spec{Bytes: int64(len(data)), SHA256: hex.EncodeToString(digest[:])}
		if !spec.Valid() {
			return fmt.Errorf("invalid size for %s", component.kind)
		}
		if err := os.WriteFile(filepath.Join(output, spec.Filename(component.kind)), data, 0644); err != nil {
			return err
		}
		manifest[component.kind] = spec
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	fmt.Println(base64.RawURLEncoding.EncodeToString(data))
	return nil
}

func packFiles(source fs.FS, paths []string) ([]byte, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("empty component file list")
	}
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	sort.Strings(paths)
	for _, name := range paths {
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") {
			return nil, fmt.Errorf("invalid component asset %q", name)
		}
		content, err := fs.ReadFile(source, name)
		if os.IsNotExist(err) {
			name += ".gz"
			content, err = fs.ReadFile(source, name)
		}
		if err != nil {
			return nil, err
		}
		header := &zip.FileHeader{Name: name, Method: zip.Store}
		header.SetMode(0644)
		entry, err := archive.CreateHeader(header)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(content); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}
