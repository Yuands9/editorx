package main

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing/fstest"

	"github.com/Yuands9/editorx/internal/doccomponents"
)

func packDrawio(archivePath, output string) error {
	upstream, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer upstream.Close()
	assets := fstest.MapFS{}
	for _, file := range upstream.File {
		if !file.Mode().IsRegular() || !drawioAsset(file.Name) {
			continue
		}
		if !fs.ValidPath(file.Name) || strings.ContainsAny(file.Name, "\\:") || file.UncompressedSize64 > 24<<20 {
			return fmt.Errorf("invalid draw.io asset: %s", file.Name)
		}
		stream, err := file.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(stream, 24<<20+1))
		stream.Close()
		if err != nil || len(data) > 24<<20 {
			return fmt.Errorf("could not read draw.io asset: %s", file.Name)
		}
		name := file.Name
		if len(data) > 1024 && filepath.Ext(name) != ".html" {
			var compressed bytes.Buffer
			writer := gzip.NewWriter(&compressed)
			if _, err := writer.Write(data); err != nil {
				return err
			}
			if err := writer.Close(); err != nil {
				return err
			}
			if compressed.Len() < len(data) {
				name, data = name+".gz", compressed.Bytes()
			}
		}
		if assets[name] != nil {
			return fmt.Errorf("duplicate draw.io asset: %s", name)
		}
		assets[name] = &fstest.MapFile{Data: data, Mode: 0644}
	}
	for _, asset := range []string{"index.html", "js/bootstrap.js", "js/app.min.js"} {
		if assets[asset] == nil && assets[asset+".gz"] == nil {
			return fmt.Errorf("missing draw.io asset: %s", asset)
		}
	}
	for name, path := range map[string]string{
		"DRAWIO-LICENSE.txt":  strings.TrimSuffix(archivePath, ".war") + ".LICENSE",
		"editorx-drawio.html": "tools/drawio/editorx-drawio.html",
		"editorx-drawio.js":   "tools/drawio/editorx-drawio.js",
	} {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		assets[name] = &fstest.MapFile{Data: data, Mode: 0644}
	}
	spec, err := writeComponent(doccomponents.Drawio, output, assets, slices.Collect(maps.Keys(assets)))
	if err != nil {
		return err
	}
	return printManifest(map[string]doccomponents.Spec{doccomponents.Drawio: spec})
}

func drawioAsset(name string) bool {
	switch name {
	case "index.html", "favicon.ico", "shortcuts.svg":
		return true
	case "js/integrate.min.js", "js/viewer.min.js", "js/viewer-static.min.js", "js/embed.dev.js":
		return false
	}
	if strings.HasSuffix(name, ".map") || strings.HasPrefix(name, "mxgraph/src/") {
		return false
	}
	top, _, _ := strings.Cut(name, "/")
	switch top {
	case "js", "images", "img", "math4", "mxgraph", "resources", "shapes", "stencils", "styles", "templates":
		return true
	}
	return false
}
