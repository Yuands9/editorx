package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Yuands9/editorx/internal/updatedelta"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: update-delta <previous-exe> <new-exe> <output-directory>")
		os.Exit(2)
	}
	if err := build(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func build(previous, current, output string) error {
	base, err := os.ReadFile(previous)
	if err != nil {
		return err
	}
	target, err := os.ReadFile(current)
	if err != nil {
		return err
	}
	if bytes.Equal(base, target) {
		return nil
	}
	var patch, result bytes.Buffer
	if err := updatedelta.Build(&patch, base, target); err != nil {
		return err
	}
	if patch.Len() >= len(target) {
		return nil
	}
	if _, err := updatedelta.Apply(&result, bytes.NewReader(base), int64(len(base)), bytes.NewReader(patch.Bytes()), int64(len(target))); err != nil {
		return err
	}
	if !bytes.Equal(result.Bytes(), target) {
		return fmt.Errorf("update delta did not reproduce %s", current)
	}
	path := filepath.Join(output, updatedelta.Filename(filepath.Base(current), sha256.Sum256(base)))
	if err := os.WriteFile(path, patch.Bytes(), 0644); err != nil {
		return err
	}
	fmt.Printf("%s (%d of %d bytes)\n", path, patch.Len(), len(target))
	return nil
}
