package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Yuands9/editorx/internal/installlayout"
	"github.com/Yuands9/editorx/internal/version"
	"github.com/vivaui/viva/tools/winpkg"
)

func main() {
	light := flag.Bool("light", false, "bundle only the extension host and fetch document components on demand")
	flag.Parse()
	if flag.NArg() != 4 {
		fmt.Fprintln(os.Stderr, "usage: windows-installer [-light] <arch> <exe> <component-directory> <output-directory>")
		os.Exit(2)
	}
	if err := build(flag.Arg(0), flag.Arg(1), flag.Arg(2), flag.Arg(3), *light); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func build(arch, executable, components, output string, light bool) error {
	program, err := filepath.Abs(executable)
	if err != nil {
		return err
	}
	components, err = filepath.Abs(components)
	if err != nil {
		return err
	}
	output, err = filepath.Abs(output)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp("", "editorx-setup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	marker := filepath.Join(stage, installlayout.Marker)
	manifest := installlayout.MarkerHeader
	files := []winpkg.ExtraFile{{Source: marker, Destination: installlayout.Marker}}
	for _, name := range []string{"THIRD-PARTY-NOTICES.txt", "AI-PROVIDER-LICENSE.txt", "DBX-ICON-LICENSE.txt",
		"XTERM-LICENSE.txt", "XTERM-ADDON-FIT-LICENSE.txt", "TODOX-THIRD-PARTY-NOTICES.txt", "MARKDOWN-THIRD-PARTY-NOTICES.txt", "register-open-with.ps1"} {
		files = append(files, winpkg.ExtraFile{Source: filepath.Join(output, name), Destination: name})
	}
	license, err := filepath.Abs("LICENSE")
	if err != nil {
		return err
	}
	files = append(files, winpkg.ExtraFile{Source: license, Destination: "LICENSE"})
	setup, pattern := installlayout.WindowsSetupName(arch), "EditorX-component-*.zip"
	if light {
		setup = "Light-" + setup
		pattern = "EditorX-component-extension-host-windows-" + arch + "-*.zip"
	}
	archives, err := filepath.Glob(filepath.Join(components, pattern))
	if err != nil || len(archives) == 0 {
		return fmt.Errorf("no document component archives found in %s", components)
	}
	for _, archive := range archives {
		manifest += filepath.Base(archive) + "\n"
		files = append(files, winpkg.ExtraFile{Source: archive, Destination: "document-components/" + filepath.Base(archive)})
	}
	if err := os.WriteFile(marker, []byte(manifest), 0644); err != nil {
		return err
	}
	icon, _, err := winpkg.LoadIcon("internal/editor/assets/icon.png")
	if err != nil {
		return err
	}
	iconPath := filepath.Join(stage, "EditorX.ico")
	if err := os.WriteFile(iconPath, icon, 0644); err != nil {
		return err
	}
	result, err := winpkg.Build(winpkg.Script{
		Name: "EditorX", Version: version.Number, Publisher: "EditorX", URL: "https://github.com/Yuands9/editorx",
		ID: "com.github.yuands9.editorx", Scope: winpkg.ScopeUser, Arch: arch, Executable: filepath.Base(program),
		Program: program, Output: filepath.Join(output, setup), Files: files, Icon: iconPath,
		FileTypes: []winpkg.FileType{
			{Name: "EditorX Document", Extensions: []string{"txt", "log", "md", "markdown", "json", "jsonl", "ndjson", "xml", "html", "htm", "yaml", "yml", "ini", "toml", "csv", "tsv"}},
			{Name: "EditorX Drawing", Extensions: []string{"excalidraw", "drawio", "dio"}},
			{Name: "EditorX Preview", Extensions: []string{"pdf", "xlsx", "xlsm", "xmind"}},
		},
	})
	for _, warning := range result.Warnings {
		fmt.Fprintln(os.Stderr, warning)
	}
	return err
}
