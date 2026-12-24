package main

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Yuands9/editorx/internal/doccomponents"
)

func main() {
	var err error
	switch {
	case len(os.Args) == 4 && os.Args[1] == "--ctool":
		err = packCtool(os.Args[2], os.Args[3])
	case len(os.Args) == 4 && os.Args[1] == "--drawio":
		err = packDrawio(os.Args[2], os.Args[3])
	case len(os.Args) == 4 && os.Args[1] == "--theia":
		err = packTheia(os.Args[2], os.Args[3])
	case len(os.Args) == 3:
		err = pack(os.Args[1], os.Args[2])
	case len(os.Args) == 5 && os.Args[1] == "--runtime":
		err = packRuntime(os.Args[2], os.Args[3], os.Args[4])
	default:
		fmt.Fprintln(os.Stderr, "usage: document-components <built web assets> <output> | --runtime <executable> <output> <platform> | --ctool <web assets> <output> | --drawio <draw.war> <output> | --theia <unpacked runtime> <output>")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func packCtool(assets, output string) error {
	source := os.DirFS(assets)
	if _, err := fs.Stat(source, "tool.html"); err != nil {
		return err
	}
	var files []string
	if err := fs.WalkDir(source, ".", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			files = append(files, path)
		}
		return err
	}); err != nil {
		return err
	}
	spec, err := writeComponent(doccomponents.Ctool, output, source, files)
	if err != nil {
		return err
	}
	return printManifest(map[string]doccomponents.Spec{doccomponents.Ctool: spec})
}

func packRuntime(executable, output, platform string) error {
	name := filepath.Base(executable)
	kind := doccomponents.ExtensionHost + "-" + platform
	if (name != doccomponents.ExtensionHost && name != doccomponents.ExtensionHost+".exe") ||
		(platform != "windows-amd64" && platform != "windows-arm64" && platform != "darwin-amd64" && platform != "darwin-arm64") {
		return fmt.Errorf("invalid runtime executable or platform")
	}
	var notices strings.Builder
	for _, path := range []string{"LICENSE", "vendor/github.com/dop251/goja/LICENSE", "vendor/github.com/dlclark/regexp2/v2/LICENSE",
		"vendor/github.com/go-sourcemap/sourcemap/LICENSE", "vendor/github.com/google/pprof/LICENSE", "vendor/golang.org/x/text/LICENSE"} {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(&notices, "%s\n\n%s\n\n", path, data)
	}
	const noticeFile = "EXTENSION-HOST-NOTICES.txt"
	directory := filepath.Dir(executable)
	if err := os.WriteFile(filepath.Join(directory, noticeFile), []byte(notices.String()), 0644); err != nil {
		return err
	}
	binary, err := os.Open(executable)
	if err != nil {
		return err
	}
	defer binary.Close()
	var compressed bytes.Buffer
	stream, err := gzip.NewWriterLevel(&compressed, gzip.BestCompression)
	if err != nil {
		return err
	}
	if _, err = io.Copy(stream, binary); err != nil {
		return err
	}
	if err = stream.Close(); err != nil {
		return err
	}
	name += ".gz"
	if err = os.WriteFile(filepath.Join(directory, name), compressed.Bytes(), 0644); err != nil {
		return err
	}
	spec, err := writeComponent(kind, output, os.DirFS(directory), []string{name, noticeFile})
	if err != nil {
		return err
	}
	return printManifest(map[string]doccomponents.Spec{kind: spec})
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
		spec, err := writeComponent(component.kind, output, component.source, component.files)
		if err != nil {
			return fmt.Errorf("%s: %w", component.kind, err)
		}
		manifest[component.kind] = spec
	}
	return printManifest(manifest)
}

func writeComponent(kind, output string, source fs.FS, files []string) (doccomponents.Spec, error) {
	data, err := packFiles(source, files)
	if err != nil {
		return doccomponents.Spec{}, err
	}
	digest := sha256.Sum256(data)
	spec := doccomponents.Spec{Bytes: int64(len(data)), SHA256: hex.EncodeToString(digest[:])}
	if !spec.Valid() {
		return doccomponents.Spec{}, fmt.Errorf("invalid size for %s", kind)
	}
	return spec, os.WriteFile(filepath.Join(output, spec.Filename(kind)), data, 0644)
}

func printManifest(manifest map[string]doccomponents.Spec) error {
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
