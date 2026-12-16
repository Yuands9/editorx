package editor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Yuands9/editorx/internal/plugins"
)

const builtinDrawingID = "editorx.excalidraw"
const pluginRecordLimit = 6 << 20

var pluginRegistryMu sync.Mutex

type pluginEdition struct {
	Manifest  plugins.Manifest      `json:"manifest"`
	Package   []byte                `json:"package,omitempty"`
	Directory string                `json:"directory,omitempty"`
	Market    bool                  `json:"market,omitempty"`
	Source    string                `json:"source,omitempty"`
	Resources *plugins.VSXResources `json:"resources,omitempty"`
	Runtime   bool                  `json:"runtime,omitempty"`
}
type pluginRecord struct {
	Active   pluginEdition     `json:"active"`
	Previous *pluginEdition    `json:"previous,omitempty"`
	Enabled  bool              `json:"enabled"`
	Settings map[string]string `json:"settings,omitempty"`
}

func (m *editorApp) pluginRegistryDirectory() string {
	return filepath.Join(m.dataDirectory, "plugins", "installed")
}

func readPluginRecord(path string) (pluginRecord, error) {
	var item pluginRecord
	data, err := plugins.ReadFile(path, pluginRecordLimit)
	if err != nil {
		return item, err
	}
	if err = json.Unmarshal(data, &item); err != nil {
		return item, err
	}
	if item.Active.Source == "Open VSX" && item.Active.Resources != nil {
		err = item.Active.Manifest.ValidateResources()
	} else {
		err = item.Active.Manifest.Validate()
	}
	if err != nil {
		return item, err
	}
	if filepath.Base(path) != item.Active.Manifest.ID+".json" {
		return item, errors.New("installed plugin identity differs from its filename")
	}
	return item, nil
}

func (m *editorApp) readPluginRegistry() ([]pluginRecord, error) {
	if m.dataDirectory == "" {
		return nil, nil
	}
	root := m.pluginRegistryDirectory()
	files, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var records []pluginRecord
	var problem error
	for _, file := range files {
		if !file.Type().IsRegular() || filepath.Ext(file.Name()) != ".json" {
			continue
		}
		if len(records) >= 64 {
			break
		}
		item, err := readPluginRecord(filepath.Join(root, file.Name()))
		if err != nil {
			if problem == nil {
				problem = fmt.Errorf("%s: %w", file.Name(), err)
			}
			continue
		}
		// Lists and command discovery only need metadata. Execution and updates reread the package.
		item.Active.Package = nil
		if item.Previous != nil {
			item.Previous.Package = nil
			item.Previous.Resources = nil
		}
		records = append(records, item)
	}
	return records, problem
}

func (m *editorApp) changePluginRecord(id string, update func(*pluginRecord) error) error {
	if m.dataDirectory == "" {
		return errors.New(uiText("尚未设置应用数据目录"))
	}
	pluginRegistryMu.Lock()
	defer pluginRegistryMu.Unlock()
	root := m.pluginRegistryDirectory()
	path := filepath.Join(root, id+".json")
	item, err := readPluginRecord(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err = update(&item); err != nil {
		return err
	}
	if item.Active.Manifest.ID == "" {
		return os.Remove(path)
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	return writeFileAtomically(path, func(w io.Writer) error { return json.NewEncoder(w).Encode(item) })
}

func (m *editorApp) drawingPluginEnabled() bool {
	if m.dataDirectory == "" {
		return true
	}
	_, err := os.Stat(filepath.Join(m.pluginRegistryDirectory(), "excalidraw.disabled"))
	return errors.Is(err, os.ErrNotExist)
}

func (m *editorApp) setDrawingPluginEnabled(enabled bool) error {
	if m.dataDirectory == "" {
		return errors.New(uiText("尚未设置应用数据目录"))
	}
	root := m.pluginRegistryDirectory()
	marker := filepath.Join(root, "excalidraw.disabled")
	if enabled {
		err := os.Remove(marker)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	return writeFileAtomically(marker, func(w io.Writer) error { _, err := io.WriteString(w, "disabled\n"); return err })
}

func (edition pluginEdition) label() string {
	switch {
	case edition.Source != "":
		return edition.Source
	case edition.Market:
		return uiText("市场")
	case edition.Directory != "":
		return uiText("本地开发")
	default:
		return uiText("离线安装")
	}
}

func pluginPermissions(manifest plugins.Manifest) string {
	if len(manifest.Commands) == 0 {
		return uiText("应用主题和图标")
	}
	labels := []string{uiText("读取当前选区")}
	for _, permission := range manifest.Permissions {
		if permission == "selection.write" {
			labels = append(labels, uiText("经确认替换当前选区"))
			break
		}
	}
	return strings.Join(labels, " · ")
}
