package plugins

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const API = 1
const MaxPackageBytes = 2 << 20
const MaxTextBytes = 256 << 10
const manifestFile = "manifest.json"

var errPluginSizeLimit = errors.New("plugin file exceeds size limit")

var pluginID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}\.[a-z][a-z0-9-]{0,47}$`)
var commandID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)
var version = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)
var scriptName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,80}\.js$`)

type Manifest struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Version     string    `json:"version"`
	API         int       `json:"apiVersion"`
	Description string    `json:"description,omitempty"`
	Permissions []string  `json:"permissions"`
	Commands    []Command `json:"commands"`
	Settings    []Setting `json:"settings,omitempty"`
}

type Command struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Script string `json:"script"`
}

type Setting struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Default string `json:"default,omitempty"`
}

func (m Manifest) Validate() error {
	return m.validate(false)
}

func (m Manifest) ValidateResources() error {
	return m.validate(true)
}

func (m Manifest) validate(resources bool) error {
	if !pluginID.MatchString(m.ID) || strings.HasPrefix(m.ID, "editorx.") || !version.MatchString(m.Version) ||
		strings.TrimSpace(m.Name) == "" || len(m.Name) > 120 || len(m.Description) > 2048 {
		return errors.New("invalid plugin identity or version")
	}
	if m.API != API {
		return fmt.Errorf("unsupported plugin API %d (expected %d)", m.API, API)
	}
	if resources && len(m.Commands) == 0 && len(m.Permissions) == 0 && len(m.Settings) == 0 {
		return nil
	}
	if len(m.Commands) == 0 || len(m.Commands) > 12 || len(m.Settings) > 12 {
		return errors.New("invalid number of commands or settings")
	}
	if !slices.Contains(m.Permissions, "selection.read") || len(m.Permissions) > 2 {
		return errors.New("selection.read is required for a text plugin")
	}
	for _, permission := range m.Permissions {
		if permission != "selection.read" && permission != "selection.write" {
			return fmt.Errorf("unsupported permission %q", permission)
		}
	}
	seen := make(map[string]bool)
	for _, command := range m.Commands {
		if !commandID.MatchString(command.ID) || !scriptName.MatchString(command.Script) ||
			strings.TrimSpace(command.Title) == "" || len(command.Title) > 120 || seen[command.ID] {
			return fmt.Errorf("invalid command %q", command.ID)
		}
		seen[command.ID] = true
	}
	clear(seen)
	for _, setting := range m.Settings {
		if !commandID.MatchString(setting.ID) || strings.TrimSpace(setting.Label) == "" ||
			len(setting.Label) > 120 || len(setting.Default) > 512 || seen[setting.ID] {
			return fmt.Errorf("invalid setting %q", setting.ID)
		}
		seen[setting.ID] = true
	}
	return nil
}

type Package struct {
	Manifest Manifest
	Scripts  map[string]string
}

func ReadFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readLimited(f, limit)
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errPluginSizeLimit
	}
	return data, nil
}

func ReadPackage(data []byte) (Package, error) {
	if len(data) > MaxPackageBytes {
		return Package{}, errors.New("plugin package exceeds size limit")
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Package{}, err
	}
	if len(archive.File) > 13 {
		return Package{}, errors.New("too many plugin files")
	}
	files := make(map[string]*zip.File)
	for _, f := range archive.File {
		if (f.Name != manifestFile && !scriptName.MatchString(f.Name)) ||
			!f.Mode().IsRegular() || files[strings.ToLower(f.Name)] != nil || f.UncompressedSize64 > MaxPackageBytes {
			return Package{}, fmt.Errorf("invalid package file %q", f.Name)
		}
		files[strings.ToLower(f.Name)] = f
	}
	return readPackage(func(name string, limit int64) ([]byte, error) {
		f := files[strings.ToLower(name)]
		if f == nil || f.Name != name {
			return nil, fmt.Errorf("missing %s", name)
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return readLimited(r, limit)
	})
}

func ReadDirectory(path string) (Package, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return Package{}, err
	}
	defer root.Close()
	return readPackage(func(name string, limit int64) ([]byte, error) {
		f, err := root.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		stat, err := f.Stat()
		if err != nil {
			return nil, err
		}
		if !stat.Mode().IsRegular() {
			return nil, fmt.Errorf("invalid plugin file %q", name)
		}
		return readLimited(f, limit)
	})
}

func readPackage(read func(string, int64) ([]byte, error)) (Package, error) {
	data, err := read(manifestFile, 32<<10)
	if err != nil {
		return Package{}, err
	}
	var pkg Package
	if err = json.Unmarshal(data, &pkg.Manifest); err != nil {
		return Package{}, err
	}
	if err = pkg.Manifest.Validate(); err != nil {
		return Package{}, err
	}
	pkg.Scripts = make(map[string]string)
	remaining := int64(MaxPackageBytes - len(data))
	for _, command := range pkg.Manifest.Commands {
		if _, ok := pkg.Scripts[command.Script]; ok {
			continue
		}
		src, err := read(command.Script, min(remaining, MaxTextBytes))
		if err != nil {
			return Package{}, err
		}
		if !utf8.Valid(src) {
			return Package{}, fmt.Errorf("%s must be UTF-8", command.Script)
		}
		remaining -= int64(len(src))
		pkg.Scripts[command.Script] = string(src)
	}
	return pkg, nil
}

func (pkg Package) Archive() ([]byte, error) {
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	manifest, err := json.MarshalIndent(pkg.Manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	names := []string{manifestFile}
	for name := range pkg.Scripts {
		names = append(names, name)
	}
	slices.Sort(names[1:])
	for _, name := range names {
		file, err := archive.Create(name)
		if err != nil {
			return nil, err
		}
		if name == manifestFile {
			_, err = file.Write(manifest)
		} else {
			_, err = io.WriteString(file, pkg.Scripts[name])
		}
		if err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}
