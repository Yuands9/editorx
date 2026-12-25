package editor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/Yuands9/editorx/internal/pluginworker"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == plugins.WorkerArgument {
		pluginworker.Run(os.Stdin, os.Stdout)
		return
	}
	os.Exit(m.Run())
}

func TestPluginCenterRunAndRollback(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	pkg, err := plugins.ReadDirectory(filepath.Join("..", "..", "plugins", "examples", "selection-prefix"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := pkg.Archive()
	if err != nil {
		t.Fatal(err)
	}
	previous := pluginEdition{Manifest: pkg.Manifest, Package: first}
	pkg.Manifest.Version = "1.1.0"
	data, err := pkg.Archive()
	if err != nil {
		t.Fatal(err)
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	id := pkg.Manifest.ID
	check(m.changePluginRecord(id, func(item *pluginRecord) error {
		item.Active = pluginEdition{Manifest: pkg.Manifest, Package: data}
		item.Previous, item.Enabled = &previous, true
		return nil
	}))
	m.newDocument()
	tab := m.active
	tab.source.text.Insert("甲\n  乙")
	tab.source.text.SetSelection(text.Range{Start: 0, End: 5})
	s := openTestSession(t, m)
	m.openPluginCenter()
	check(s.Frame())
	check(s.ClickLabel("button:选区行前缀"))
	check(s.ClickLabel("button:更多插件操作"))
	check(s.ClickLabel("回退到 1.0.0"))
	check(s.Frame())
	record := m.plugins.installedPlugin(id)
	if record == nil || record.Active.Manifest.Version != "1.0.0" || !s.HasText("已回退") {
		t.Fatal("rolling back the plugin did not show the restored version and feedback")
	}
	if out := os.Getenv("VIVA_PREVIEW_DIR"); out != "" {
		check(s.Screenshot(filepath.Join(out, "plugin-center-commands.png")))
	}
	check(s.ClickLabel("button:运行 为选区添加行前缀"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.plugins.preview != nil && m.plugins.preview.Ready
	}, 4*time.Second))
	const want = "> 甲\n>   乙"
	if m.plugins.preview.Output != want || tab.source.text.CommittedString() != "甲\n  乙" {
		t.Fatal("opening the preview altered the editor or lost whitespace")
	}
	check(s.ClickLabel("button:在新标签中打开"))
	if m.appSettings.open || m.active == tab || m.active.source.text.CommittedString() != want {
		t.Fatal("opening the result did not show a new editor tab")
	}
}

func TestPluginAgentGuideExample(t *testing.T) {
	root := t.TempDir()
	document := strings.ReplaceAll(pluginAgentGuide, "\r\n", "\n")
	for _, file := range []struct{ name, language string }{
		{"manifest.json", "json"}, {"prefix.js", "javascript"},
	} {
		_, content, opened := strings.Cut(document, "```"+file.language+"\n")
		code, _, closed := strings.Cut(content, "\n```")
		if !opened || !closed {
			t.Fatalf("could not find %s in the guide", file.name)
		}
		if err := os.WriteFile(filepath.Join(root, file.name), []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pkg, err := plugins.ReadDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkg.Manifest.Settings) != 1 || pkg.Manifest.Settings[0].Default != "> " {
		t.Fatal("the manifest no longer matches the example's documented default prefix")
	}
	script := pkg.Scripts[pkg.Manifest.Commands[0].Script]
	for _, tt := range []struct{ selection, prefix, output string }{
		{"甲\r\n\r\n乙\n", "> ", "> 甲\r\n\r\n> 乙\n"},
		{"alpha\nbeta", "- ", "- alpha\n- beta"},
		{"", "> ", ""},
	} {
		input := plugins.Input{Selection: tt.selection, Settings: map[string]string{"prefix": tt.prefix}}
		got, err := plugins.Run(context.Background(), script, input)
		if err != nil || got != tt.output {
			t.Errorf("input %q produced %q, want %q, error %v", tt.selection, got, tt.output, err)
		}
	}
}
