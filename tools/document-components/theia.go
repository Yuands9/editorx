package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Yuands9/editorx/internal/doccomponents"
)

func packTheia(runtimeDirectory, output string) error {
	source := os.DirFS(runtimeDirectory)
	for _, name := range []string{"TheiaIDE.exe", "resources/app.asar"} {
		info, err := fs.Stat(source, name)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("Theia runtime is missing %s", name)
		}
	}
	file, err := os.CreateTemp(output, ".theia-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	digest := sha256.New()
	archive := zip.NewWriter(io.MultiWriter(file, digest))
	walkErr := fs.WalkDir(source, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name == "data" {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("invalid Theia runtime file %q", name)
		}
		reader, err := source.Open(name)
		if err != nil {
			return err
		}
		defer reader.Close()
		writer, err := archive.Create(name)
		if err != nil {
			return err
		}
		_, err = io.Copy(writer, reader)
		return err
	})
	if err := errors.Join(walkErr, archive.Close(), file.Close()); err != nil {
		return err
	}
	info, err := os.Stat(file.Name())
	if err != nil {
		return err
	}
	spec := doccomponents.Spec{Bytes: info.Size(), SHA256: hex.EncodeToString(digest.Sum(nil))}
	if !spec.ValidSize(doccomponents.TheiaMaxBytes) {
		return errors.New("invalid Theia runtime archive size")
	}
	kind := doccomponents.TheiaWindows
	if err := os.Rename(file.Name(), filepath.Join(output, spec.Filename(kind))); err != nil {
		return err
	}
	return printManifest(map[string]doccomponents.Spec{kind: spec})
}
