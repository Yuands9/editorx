package plugins

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const maxVSIXBytes = 24 << 20
const maxIconThemeBytes = 512 << 10

var (
	ErrVSIXPackageTooLarge  = errors.New("VSIX package exceeds 24 MiB")
	ErrVSIXManifestTooLarge = errors.New("VSIX manifest exceeds 1 MiB")
	ErrVSIXEntryTooLarge    = errors.New("VSIX selection command entry exceeds the size limit")
	ErrVSIXCustomEditor     = errors.New("VSIX requires a VS Code custom editor")
	ErrVSIXUnsupported      = errors.New("this VSIX has no supported theme, icons, snippets or bundled selection commands")
)

type VSXTheme struct {
	Name   string            `json:"name"`
	Light  bool              `json:"light"`
	Colors map[string]string `json:"colors"`
}

type VSXResources struct {
	Themes []VSXTheme        `json:"themes,omitempty"`
	Icons  map[string][]byte `json:"icons,omitempty"`
}

type vsxManifest struct {
	Publisher, Name, DisplayName, Version, Description string
	Main, Browser                                      string
	Contributes                                        struct {
		Themes        []struct{ Label, Path, UITheme string }
		IconThemes    []struct{ Path string }
		Snippets      []struct{ Path string }
		Commands      []struct{ Command, Title string }
		CustomEditors []json.RawMessage
		Configuration json.RawMessage
	}
}

func ReadVSIX(data []byte, entry VSXEntry, cleanJSON func([]byte) ([]byte, error)) (Package, VSXResources, bool, error) {
	var pkg Package
	var resources VSXResources
	if len(data) > maxVSIXBytes {
		return pkg, resources, false, ErrVSIXPackageTooLarge
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return pkg, resources, false, err
	}
	if len(archive.File) > 12000 {
		return pkg, resources, false, errors.New("VSIX contains too many files")
	}
	files := make(map[string]*zip.File)
	for _, file := range archive.File {
		if file.Mode().IsRegular() && strings.HasPrefix(file.Name, "extension/") && path.Clean(file.Name) == file.Name && !strings.ContainsAny(file.Name, "\\:") {
			if _, duplicate := files[file.Name]; duplicate {
				return pkg, resources, false, errors.New("duplicate VSIX file")
			}
			files[file.Name] = file
		}
	}
	read := func(name string, limit int64) ([]byte, error) {
		name = path.Clean(path.Join("extension", name))
		file := files[name]
		if file == nil {
			return nil, fmt.Errorf("VSIX resource missing: %s: %w", name, fs.ErrNotExist)
		}
		if file.UncompressedSize64 > uint64(limit) {
			return nil, fmt.Errorf("VSIX resource too large: %s: %w", name, errPluginSizeLimit)
		}
		stream, err := file.Open()
		if err != nil {
			return nil, err
		}
		defer stream.Close()
		return readLimited(stream, limit)
	}
	decode := func(name string, value any) error {
		body, err := read(name, 1<<20)
		if err != nil {
			return err
		}
		body, err = cleanJSON(bytes.TrimPrefix(body, []byte{0xef, 0xbb, 0xbf}))
		if err != nil {
			return err
		}
		return json.Unmarshal(body, value)
	}
	var manifest vsxManifest
	if err = decode("package.json", &manifest); err != nil {
		if errors.Is(err, errPluginSizeLimit) {
			err = ErrVSIXManifestTooLarge
		}
		return pkg, resources, false, err
	}
	if strings.ToLower(manifest.Publisher+"."+manifest.Name) != entry.ID() || manifest.Version != entry.Version {
		return pkg, resources, false, errors.New("VSIX identity differs from the Open VSX listing")
	}
	name := manifest.DisplayName
	if name == "" {
		name = manifest.Name
	}
	pkg = Package{
		Manifest: Manifest{ID: entry.ID(), Name: name, Description: manifest.Description, Version: entry.Version, API: API},
		Scripts:  make(map[string]string),
	}
	for _, contribution := range manifest.Contributes.Themes {
		if len(resources.Themes) >= 8 {
			break
		}
		if strings.TrimSpace(contribution.Label) == "" || len(contribution.Label) > 120 {
			continue
		}
		colors, err := readVSXTheme(decode, contribution.Path, 0)
		if err == nil && len(colors) > 0 {
			resources.Themes = append(resources.Themes, VSXTheme{contribution.Label, contribution.UITheme == "vs" || contribution.UITheme == "hc-light", colors})
		}
	}
	for _, contribution := range manifest.Contributes.IconThemes {
		resources.Icons = readVSXIcons(decode, read, contribution.Path)
		if len(resources.Icons) != 0 {
			break
		}
	}
	for _, snippet := range manifest.Contributes.Snippets {
		addVSXSnippets(&pkg, decode, snippet.Path)
	}
	functional := false
	if len(resources.Themes) == 0 && len(resources.Icons) == 0 && len(pkg.Manifest.Commands) == 0 {
		if err := addVSXCommands(&pkg, read, manifest); err != nil {
			return pkg, resources, false, err
		}
		functional = true
	}
	if len(pkg.Manifest.Commands) != 0 {
		pkg.Manifest.Permissions = []string{"selection.read", "selection.write"}
	}
	return pkg, resources, functional, pkg.Manifest.ValidateResources()
}

func readVSXTheme(decode func(string, any) error, file string, depth int) (map[string]string, error) {
	if depth >= 6 {
		return nil, errors.New("VS Code theme includes too many files")
	}
	var theme struct {
		Include string
		Colors  map[string]string
	}
	if err := decode(file, &theme); err != nil {
		return nil, err
	}
	colors := make(map[string]string)
	if theme.Include != "" {
		parent, err := readVSXTheme(decode, path.Join(path.Dir(file), theme.Include), depth+1)
		if err != nil {
			return nil, err
		}
		colors = parent
	}
	for _, token := range []string{"editor.background", "editor.foreground", "editor.selectionBackground", "editor.selectionForeground",
		"sideBar.background", "sideBar.foreground", "editorWidget.background", "editorWidget.foreground",
		"panel.border", "focusBorder", "list.hoverBackground", "descriptionForeground"} {
		if value := theme.Colors[token]; value != "" {
			colors[token] = value
		}
	}
	return colors, nil
}

func readVSXIcons(decode func(string, any) error, read func(string, int64) ([]byte, error), file string) map[string][]byte {
	var theme struct {
		File, Folder    string
		FileExtensions  map[string]string
		FileNames       map[string]string
		IconDefinitions map[string]struct{ IconPath string }
	}
	if decode(file, &theme) != nil {
		return nil
	}
	icons := make(map[string][]byte)
	used := 0
	add := func(key, id string) {
		key = strings.ToLower(key)
		if key == "" || id == "" || len(key) > 120 || len(icons) >= 400 || icons[key] != nil {
			return
		}
		name := theme.IconDefinitions[id].IconPath
		if !strings.EqualFold(path.Ext(name), ".svg") {
			return
		}
		data, err := read(path.Join(path.Dir(file), name), 24<<10)
		if err == nil && used+len(data) <= maxIconThemeBytes {
			used += len(data)
			icons[key] = data
		}
	}
	add("*", theme.File)
	add("/", theme.Folder)
	for _, extension := range []string{"c", "cpp", "css", "go", "html", "java", "js", "json", "md", "png", "py", "rs", "sh", "sql", "svg", "ts", "txt", "vue", "xml", "yaml", "yml", "zip"} {
		add("."+extension, theme.FileExtensions[extension])
	}
	for _, name := range []string{".editorconfig", ".gitignore", "dockerfile", "go.mod", "go.sum", "license", "makefile", "package.json", "pom.xml", "readme.md", "tsconfig.json"} {
		add(name, theme.FileNames[name])
	}
	for index, name := range sortedKeys(theme.FileNames) {
		if index == 100 {
			break
		}
		add(name, theme.FileNames[name])
	}
	for _, extension := range sortedKeys(theme.FileExtensions) {
		add("."+extension, theme.FileExtensions[extension])
	}
	for _, name := range sortedKeys(theme.FileNames) {
		add(name, theme.FileNames[name])
	}
	return icons
}

var snippetPlaceholder = regexp.MustCompile(`\$\{[0-9]+:([^{}]*)\}|\$\{[0-9]+\}|\$[0-9]+`)

func addVSXSnippets(pkg *Package, decode func(string, any) error, file string) {
	var snippets map[string]struct{ Body json.RawMessage }
	if decode(file, &snippets) != nil {
		return
	}
	for _, title := range sortedKeys(snippets) {
		if len(pkg.Manifest.Commands) == 12 {
			return
		}
		if strings.TrimSpace(title) == "" || len(title) > 120 {
			continue
		}
		var body string
		if json.Unmarshal(snippets[title].Body, &body) != nil {
			var lines []string
			if json.Unmarshal(snippets[title].Body, &lines) != nil {
				continue
			}
			body = strings.Join(lines, "\n")
		}
		body = snippetPlaceholder.ReplaceAllString(body, "${1}")
		if body == "" || len(body) > 16<<10 {
			continue
		}
		id := "snippet-" + strconv.Itoa(len(pkg.Manifest.Commands)+1)
		file := id + ".js"
		pkg.Manifest.Commands = append(pkg.Manifest.Commands, Command{id, title, file})
		literal, _ := json.Marshal(body)
		pkg.Scripts[file] = "function run(input) { return " + string(literal) + "; }"
	}
}

func sortedKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
