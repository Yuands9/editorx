package editor

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type pluginAppearanceChoice struct {
	ThemePlugin string `json:"themePlugin,omitempty"`
	ThemeName   string `json:"themeName,omitempty"`
	IconPlugin  string `json:"iconPlugin,omitempty"`
}

type pluginAppearance struct {
	choice    pluginAppearanceChoice
	theme     *plugins.VSXTheme
	icons     map[string]gfx.Icon
	loaded    bool
	baseLight bool
}

func (m *editorApp) refreshPluginAppearance() {
	appearance := &m.plugins.appearance
	if m.dataDirectory == "" {
		return
	}
	appearance.loaded = true
	appearance.choice, appearance.theme, appearance.icons = pluginAppearanceChoice{}, nil, nil
	data, err := plugins.ReadFile(filepath.Join(m.dataDirectory, "plugins", "appearance.json"), 4096)
	if err == nil && json.Unmarshal(data, &appearance.choice) == nil {
		choice := appearance.choice
		if !m.plugins.loaded && (choice.ThemePlugin != "" || choice.IconPlugin != "") {
			m.plugins.records, _ = m.readPluginRegistry()
			m.plugins.loaded = true
		}
		if item := m.plugins.installedPlugin(choice.ThemePlugin); item != nil && item.Enabled && item.Active.Resources != nil {
			for _, theme := range item.Active.Resources.Themes {
				if theme.Name == choice.ThemeName {
					appearance.theme = &theme
					break
				}
			}
		}
		if item := m.plugins.installedPlugin(choice.IconPlugin); item != nil && item.Enabled && item.Active.Resources != nil {
			appearance.icons = make(map[string]gfx.Icon)
			for name, data := range item.Active.Resources.Icons {
				if icon := parsePluginIcon(data); len(icon.Layers) > 0 {
					appearance.icons[name] = icon
				}
			}
		}
	}
	m.applyPluginWorkbenchTheme(appearance.baseLight)
}

func (m *editorApp) choosePluginAppearance(choice pluginAppearanceChoice) {
	directory := filepath.Join(m.dataDirectory, "plugins")
	err := os.MkdirAll(directory, 0700)
	if err == nil {
		err = writeFileAtomically(filepath.Join(directory, "appearance.json"), func(w io.Writer) error {
			return json.NewEncoder(w).Encode(choice)
		})
	}
	if err != nil {
		m.plugins.problem = err.Error()
		return
	}
	m.plugins.problem = ""
	m.refreshAllPluginRegistries()
}

func (m *editorApp) pluginAppearanceActions(c ui.C, record pluginRecord, busy bool) {
	edition := record.Active
	if edition.Resources == nil || len(edition.Resources.Themes)+len(edition.Resources.Icons) == 0 {
		return
	}
	choice := m.plugins.appearance.choice
	ui.Column(c).FillWidth().Pad(12).Gap(6).Radius(10).Background(m.theme.Card).Children(func() {
		for index, theme := range edition.Resources.Themes {
			part := c.KeyInt(index)
			ui.Row(part).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(part.Part("theme"), theme.Name).Grow(1).MinWidth(0).Ellipsis()
				next := choice
				label := "应用主题"
				if choice.ThemePlugin == edition.Manifest.ID && choice.ThemeName == theme.Name {
					next.ThemePlugin, next.ThemeName = "", ""
					label = "恢复内置主题"
				} else {
					next.ThemePlugin, next.ThemeName = edition.Manifest.ID, theme.Name
				}
				if ui.Button(part.Part("apply"), uiText(label)).Secondary().Height(30).Disabled(busy || !record.Enabled).Clicked() {
					c.After(func() { m.choosePluginAppearance(next) })
				}
			})
		}
		if len(edition.Resources.Icons) > 0 {
			next := choice
			label := "应用文件图标"
			if choice.IconPlugin == edition.Manifest.ID {
				next.IconPlugin = ""
				label = "恢复内置图标"
			} else {
				next.IconPlugin = edition.Manifest.ID
			}
			if ui.Button(c.Part("icons"), uiText(label)).Secondary().Height(30).Disabled(busy || !record.Enabled).Clicked() {
				c.After(func() { m.choosePluginAppearance(next) })
			}
		}
	})
}

func (m *editorApp) applyPluginWorkbenchTheme(light bool) {
	imported := m.plugins.appearance.theme
	if imported != nil {
		light = imported.Light
	}
	theme := styledWorkbenchTheme(m.workbenchStyle, m.workbenchPalette, m.workbenchAccent, light)
	if imported != nil {
		for token, target := range map[string]*gfx.Color{
			"editor.background": &theme.Background, "editor.foreground": &theme.Foreground,
			"editor.selectionBackground": &theme.Selection, "editor.selectionForeground": &theme.SelectionForeground,
			"sideBar.background": &theme.Card, "sideBar.foreground": &theme.CardForeground,
			"editorWidget.background": &theme.Popover, "editorWidget.foreground": &theme.PopoverForeground,
			"panel.border": &theme.Border, "focusBorder": &theme.Ring,
			"list.hoverBackground": &theme.Hover, "descriptionForeground": &theme.MutedForeground,
		} {
			if color, ok := extensionHexColor(imported.Colors[token]); ok {
				*target = color
			}
		}
	}
	m.setWorkbenchTheme(theme, light)
}

func extensionHexColor(value string) (gfx.Color, bool) {
	if !strings.HasPrefix(value, "#") {
		return gfx.Color{}, false
	}
	hex := value[1:]
	if len(hex) == 3 || len(hex) == 4 {
		var full strings.Builder
		for _, digit := range hex {
			full.WriteRune(digit)
			full.WriteRune(digit)
		}
		hex = full.String()
	}
	if len(hex) == 6 {
		hex += "ff"
	}
	if len(hex) != 8 {
		return gfx.Color{}, false
	}
	color, err := strconv.ParseUint(hex, 16, 32)
	return gfx.RGBA(uint8(color>>24), uint8(color>>16), uint8(color>>8), float32(uint8(color))/255), err == nil
}

func (appearance pluginAppearance) fileIcon(name string) (gfx.Icon, bool) {
	if len(appearance.icons) == 0 {
		return gfx.Icon{}, false
	}
	name = strings.ToLower(filepath.Base(name))
	if icon, ok := appearance.icons[name]; ok {
		return icon, true
	}
	for _, suffix, _ := strings.Cut(name, "."); suffix != ""; _, suffix, _ = strings.Cut(suffix, ".") {
		if icon, ok := appearance.icons["."+suffix]; ok {
			return icon, true
		}
	}
	icon, ok := appearance.icons["*"]
	return icon, ok
}
