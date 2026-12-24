package editor

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

func TestPluginCenterExternalBrowsing(t *testing.T) {
	m := newTestEditorWithDocument()
	m.dataDirectory = t.TempDir()
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	rating := 4.5
	entry := plugins.VSXEntry{Namespace: "example", Name: "text-tools", DisplayName: "Text Tools", Version: "1.0.0",
		Description: "Tools for text", AverageRating: &rating, ReviewCount: 2, DownloadCount: 123}
	state := &m.plugins.external
	m.openPluginCenter()
	m.showPluginCenterPage(pluginExternal)
	if !state.requested || state.search == nil || state.page != 0 || state.query != "" {
		t.Fatal("opening extension sources did not request the default page")
	}
	state.search, state.page, state.query = nil, 1, "text tools"
	state.result = plugins.VSXPage{Offset: pluginPageSize, Total: pluginPageSize + 1, Extensions: []plugins.VSXEntry{entry}}
	m.plugins.pages[pluginExternal].search.SetText(state.query)
	check(s.Frame())
	for _, label := range []string{"Text Tools", "example · ★ 4.5", "第 2 页 / 共 2 页"} {
		if !s.HasText(label) {
			t.Fatalf("missing extension list text %q", label)
		}
	}
	previous, err := s.Locate("button:上一页")
	check(err)
	next, err := s.Locate("button:下一页")
	check(err)
	if previous.Disabled || !next.Disabled {
		t.Fatal("the final page did not stop forward navigation")
	}
	m.openExternalPluginDetails(entry, nil)
	state.detail.job = nil
	state.detail.info.VSXEntry = entry
	state.detail.info.PublishedBy.FullName = "Example Developer"
	check(s.Frame())
	for _, label := range []string{"开发者 Example Developer", "★ 4.5 / 5（2 条评价）", "下载次数 123"} {
		if !s.HasText(label) {
			t.Fatalf("missing extension detail text %q", label)
		}
	}
	check(s.ClickLabel("button:返回插件列表"))
	check(s.Frame())
	if state.page != 1 || !s.HasText("Text Tools") || m.plugins.pages[pluginExternal].search.Text() != "text tools" {
		t.Fatal("returning from details lost the current search page")
	}
	check(s.ClickLabel("button:Boop"))
	check(s.Frame())
	check(s.ClickLabel("button:Join Lines"))
	check(s.Frame())
	if state.detail == nil || state.detail.script == nil || !s.HasText("开发者 riesentoaster") ||
		!s.HasText("暂无评分") || !s.HasText("合并为一行") {
		t.Fatal("the Boop card did not open its detail page")
	}
	if out := os.Getenv("VIVA_PREVIEW_DIR"); out != "" {
		check(s.Screenshot(filepath.Join(out, "plugin-center-extension-detail.png")))
	}
}

func openVSXTestArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for name, body := range files {
		file, err := archive.Create("extension/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestPluginCenterOpenVSXCompatibilityGate(t *testing.T) {
	for _, trial := range []struct {
		name, contributions, message string
		allowed                      bool
	}{
		{"custom editor", `"customEditors":[{"viewType":"example.preview"}]`, "此扩展需要 VS Code 的自定义编辑器接口", false},
		{"snippets only", `"snippets":[{"path":"snippets.json"}],"customEditors":[{"viewType":"example.preview"}]`, "仅可导入代码片段", true},
	} {
		t.Run(trial.name, func(t *testing.T) {
			data := openVSXTestArchive(t, map[string]string{
				"package.json":  `{"publisher":"example","name":"preview","version":"1.0.0","contributes":{` + trial.contributions + `}}`,
				"snippets.json": `{"Greeting":{"body":"Hello"}}`,
			})
			entry := plugins.VSXEntry{Namespace: "example", Name: "preview", Version: "1.0.0"}
			m := newTestEditorWithDocument()
			m.dataDirectory = t.TempDir()
			state := &m.plugins.external
			state.requested = true
			state.result = plugins.VSXPage{Total: 1, Extensions: []plugins.VSXEntry{entry}}
			m.openPluginCenter()
			m.showPluginCenterPage(pluginExternal)
			s := openTestSession(t, m)
			if _, err := s.Locate("button:查看兼容性"); err != nil {
				t.Fatal(err)
			}
			if button, err := s.Locate("button:安装"); err == nil && button.Label == "安装" {
				t.Fatal("the Open VSX list offered installation before checking compatibility")
			}
			m.openExternalPluginDetails(entry, nil)
			detail := state.detail
			detail.job = nil
			gate := make(chan struct{})
			detail.checkJob = ui.NewEffect[openVSXCompatibility, int](func(ctx context.Context) (openVSXCompatibility, error) {
				select {
				case <-ctx.Done():
					return openVSXCompatibility{}, ctx.Err()
				case <-gate:
				}
				edition, err := prepareOpenVSXPlugin(ctx, entry, data)
				return openVSXCompatibility{edition: edition, problem: err}, nil
			})
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			button, err := s.Locate("button:安装")
			if err != nil || button.Label != "安装" || !button.Disabled || !s.HasText("正在检查 Open VSX 插件兼容性") {
				t.Fatalf("installation was not blocked during the check: %v", err)
			}
			close(gate)
			if err := s.WaitFor(func(app.Snapshot) bool { return detail.checkJob == nil }, 3*time.Second); err != nil {
				t.Fatal(err)
			}
			button, err = s.Locate("button:安装")
			if err != nil || button.Label != "安装" || button.Disabled == trial.allowed || !s.HasText(trial.message) {
				t.Fatalf("wrong compatibility rendering: disabled=%t, %v, result=%+v", button.Disabled, err, detail.compatibility)
			}
			if trial.allowed {
				if err := s.ClickLabel("button:安装"); err != nil {
					t.Fatal(err)
				}
				if !m.plugins.reviewOpen || m.plugins.proposal != detail.compatibility.edition || m.plugins.load != nil {
					t.Fatal("installation did not reuse the checked package for the permission review")
				}
			}
		})
	}
}

func TestOpenVSXPreflightChecksExtensionActivation(t *testing.T) {
	entry := plugins.VSXEntry{Namespace: "example", Name: "commands", Version: "1.0.0"}
	const manifest = `{"publisher":"example","name":"commands","version":"1.0.0","main":"./extension.js","contributes":{"commands":[{"command":"example.run","title":"Run"},{"command":"example.absent","title":"Absent"}]}}`
	broken := openVSXTestArchive(t, map[string]string{"package.json": manifest,
		"extension.js": `exports.activate = () => { require("./missing-module"); };`})
	if _, err := prepareOpenVSXPlugin(context.Background(), entry, broken); !errors.Is(err, errOpenVSXActivation) {
		t.Fatalf("a missing extension module passed compatibility: %v", err)
	}
	working := openVSXTestArchive(t, map[string]string{"package.json": manifest,
		"extension.js": `exports.activate = () => { require("vscode").commands.registerCommand("example.run", () => { throw new Error("preflight invoked a command"); }); };`})
	edition, err := prepareOpenVSXPlugin(context.Background(), entry, working)
	if err != nil || !edition.Runtime || len(edition.Manifest.Commands) != 1 || edition.Manifest.Commands[0].Title != "Run" {
		t.Fatalf("preflight did not retain only registered commands: %+v, %v", edition, err)
	}
}

func TestPluginCenterMarketPagination(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.plugins.catalogAsked = true
	for number := 1; number <= pluginPageSize+1; number++ {
		m.plugins.catalog = append(m.plugins.catalog, plugins.Release{Manifest: plugins.Manifest{
			ID: fmt.Sprintf("example.tool-%02d", number), Name: fmt.Sprintf("分页示例 %02d", number), Version: "1.0.0", API: plugins.API,
		}})
	}
	m.openPluginCenter()
	m.showPluginCenterPage(pluginMarket)
	s := openTestSession(t, m)
	if !s.HasText("第 1 页 / 共 2 页") || s.HasText("分页示例 13") {
		t.Fatal("the community market did not open on the first page")
	}
	if err := s.ClickLabel("button:下一页"); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if !s.HasText("第 2 页 / 共 2 页") || !s.HasText("分页示例 13") || s.HasText("分页示例 01") {
		t.Fatal("the community market did not show the last page")
	}
	state := &m.plugins.pages[pluginMarket]
	state.search.SetText("example.tool-01")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if state.page != 0 || !s.HasText("分页示例 01") || s.HasText("分页示例 13") {
		t.Fatal("filtering did not reset pagination to the first result page")
	}
}

func TestPluginCenterImportsOpenVSXResources(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for name, body := range map[string]string{
		"package.json": `{"publisher":"example","name":"resources","version":"1.0.0","contributes":{
			"themes":[{"label":"Example Dark","path":"./themes/dark.json","uiTheme":"vs-dark"}],
			"iconThemes":[{"path":"./themes/icons.json"}],
			"snippets":[{"path":"./snippets.json"}]}}`,
		"themes/dark.json":  `{"include":"./base.json","colors":{"editor.background":"#123456",}}`,
		"themes/base.json":  `{"colors":{"editor.foreground":"#abcdef"}}`,
		"themes/icons.json": `{"fileExtensions":{"go":"go"},"iconDefinitions":{"go":{"iconPath":"../go.svg"}}}`,
		"go.svg":            `<svg viewBox="0 0 16 16"><path fill="#acf" d="M2 2h12v8a2 2 0 0 1-2 2H2Z"/></svg>`,
		"snippets.json":     `{"Hello":{"prefix":"greet","body":["Hello ${1:world}!","$0"]}}`,
	} {
		file, err := writer.Create("extension/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(file, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	entry := plugins.VSXEntry{Namespace: "example", Name: "resources", Version: "1.0.0"}
	pkg, resources, runtime, err := plugins.ReadVSIX(archive.Bytes(), entry, cleanWorkspaceJSON)
	if err != nil || runtime || len(resources.Themes) != 1 || len(resources.Icons) != 1 || len(pkg.Manifest.Commands) != 1 {
		t.Fatalf("imported theme/icon/snippet package: %+v, %+v, %v, %v", pkg.Manifest, resources, runtime, err)
	}
	m := newTestEditorWithDocument()
	m.dataDirectory = t.TempDir()
	session := openTestSession(t, m)
	m.openPluginCenter()
	m.plugins.external.boop = true
	m.showPluginCenterPage(pluginExternal)
	if err := session.Frame(); err != nil || !session.HasText("Boop") || !session.HasText("Open VSX") || !session.HasText("Join Lines") {
		t.Fatalf("external market did not render: %v", err)
	}
	m.downloadExternalPlugin("Open VSX", func(context.Context) (plugins.Package, *plugins.VSXResources, bool, error) {
		return pkg, &resources, runtime, nil
	})
	if err := session.WaitFor(func(app.Snapshot) bool { return m.plugins.reviewOpen }, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("button:授权并安装"); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("button:应用主题"); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("button:应用文件图标"); err != nil {
		t.Fatal(err)
	}
	other := newEditorApp()
	other.dataDirectory = m.dataDirectory
	other.setLightMode(true)
	icon, _ := other.fileAppearance("main.go")
	if other.light || other.theme.Background != gfx.RGB24(0x123456) || other.theme.Foreground != gfx.RGB24(0xabcdef) || len(icon.Layers) != 1 {
		t.Fatal("the applied theme or icon was lost across startup")
	}
	m.closeSettings()
	m.active.source.text.Insert("prefix ")
	m.runPluginCommand(entry.ID(), "snippet-1")
	if err := session.WaitFor(func(app.Snapshot) bool { return m.plugins.preview != nil && m.plugins.preview.Ready }, 3*time.Second); err != nil {
		t.Fatalf("snippet preview: %v (%s)", err, m.status)
	}
	if err := session.ClickLabel("button:插入片段"); err != nil {
		t.Fatal(err)
	}
	if got := m.active.source.text.CommittedString(); got != "prefix Hello world!\n" {
		t.Fatalf("snippet insertion: %q", got)
	}
	if _, err := os.Stat(filepath.Join(m.dataDirectory, doccomponents.Folder)); !os.IsNotExist(err) {
		t.Fatalf("resource-only VSIX requested a component: %v", err)
	}
}

func TestPluginRuntimeReleaseArtifact(t *testing.T) {
	samples := os.Getenv("EDITORX_TEST_PLUGIN_SAMPLES")
	if samples == "" {
		t.Skip("set EDITORX_TEST_PLUGIN_SAMPLES to the directory of release and Open VSX test artifacts")
	}
	for _, sample := range []struct{ file, publisher, name, version string }{
		{"dark-theme.vsix", "zhuangtongfa", "material-theme", "3.20.7"},
		{"material-icons.vsix", "PKief", "material-icon-theme", "5.41.0"},
		{"sort-lines.vsix", "Tyriar", "sort-lines", "1.12.0"},
	} {
		data, err := os.ReadFile(filepath.Join(samples, sample.file))
		if err != nil {
			t.Fatal(err)
		}
		entry := plugins.VSXEntry{Namespace: sample.publisher, Name: sample.name, Version: sample.version}
		pkg, resources, runtime, err := plugins.ReadVSIX(data, entry, cleanWorkspaceJSON)
		if err != nil {
			t.Fatalf("importing %s: %v", sample.file, err)
		}
		switch sample.file {
		case "dark-theme.vsix":
			if runtime || len(resources.Themes) != 5 || resources.Themes[0].Colors["editor.background"] == "" {
				t.Fatalf("unexpected One Dark Pro themes: %+v", resources.Themes)
			}
		case "material-icons.vsix":
			for _, key := range []string{"*", "/", ".java", ".js", ".md"} {
				if len(parsePluginIcon(resources.Icons[key]).Layers) == 0 {
					t.Fatalf("Material Icon Theme did not render %q", key)
				}
			}
		case "sort-lines.vsix":
			if !runtime {
				t.Fatal("Sort Lines was not recognized as a functional extension")
			}
			verifyPluginRuntimeArtifact(t, samples, pkg)
		}
	}
}

func verifyPluginRuntimeArtifact(t *testing.T, samples string, pkg plugins.Package) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(samples, "final", "EditorX-component-"+extensionHostKind+"-*.zip"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("expected one runtime archive: %v, %v", matches, err)
	}
	data, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	spec := doccomponents.Spec{Bytes: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	original := documentComponents
	documentComponents = func() map[string]doccomponents.Spec { return map[string]doccomponents.Spec{extensionHostKind: spec} }
	t.Cleanup(func() { documentComponents = original })
	var downloads atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/"+spec.Filename(extensionHostKind) {
			http.NotFound(w, r)
			return
		}
		downloads.Add(1)
		_, _ = w.Write(data)
	}))
	defer source.Close()
	t.Setenv("EDITORX_COMPONENT_SOURCE", source.URL)
	m := newTestEditorWithDocument()
	m.dataDirectory = t.TempDir()
	m.post = func(resume func()) { resume() }
	session := openTestSession(t, m)
	pack, err := pkg.Archive()
	if err != nil {
		t.Fatal(err)
	}
	m.plugins.proposal = &pluginEdition{Manifest: pkg.Manifest, Package: pack, Source: "Open VSX", Runtime: true}
	m.confirmPluginInstall()
	editor := m.active.source.text
	editor.Insert("zebra\napple\nbanana")
	editor.SetSelection(text.Range{Start: 0, End: 18})
	command := pkg.Manifest.Commands[0]
	m.runPluginCommand(pkg.Manifest.ID, command.ID)
	if downloads.Load() != 0 || m.documentComponentDownload == nil {
		t.Fatal("extension ran without allowing the runtime download")
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("button:下载并继续"); err != nil {
		t.Fatal(err)
	}
	ready := func(app.Snapshot) bool { return m.plugins.preview != nil && m.plugins.preview.Ready }
	if err := session.WaitFor(ready, 5*time.Second); err != nil {
		t.Fatalf("Sort Lines preview: %v (%s)", err, m.status)
	}
	if want := "apple\nbanana\nzebra"; m.plugins.preview.Output != want || editor.CommittedString() == want {
		t.Fatalf("unexpected result or unapproved edit: %q / %q", m.plugins.preview.Output, editor.CommittedString())
	}
	if err := session.ClickLabel("button:替换选区"); err != nil {
		t.Fatal(err)
	}
	if editor.CommittedString() != "apple\nbanana\nzebra" || downloads.Load() != 1 {
		t.Fatalf("Sort Lines apply or download count failed: %q, %d", editor.CommittedString(), downloads.Load())
	}
	source.Close()
	delete(m.documentResources, extensionHostKind)
	editor.SetSelection(text.Range{Start: 0, End: 18})
	m.runPluginCommand(pkg.Manifest.ID, command.ID)
	if err := session.WaitFor(ready, 5*time.Second); err != nil || downloads.Load() != 1 {
		t.Fatalf("runtime did not run from the offline cache: %v, %s", err, m.status)
	}
}
