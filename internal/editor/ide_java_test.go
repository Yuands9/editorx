package editor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

func TestIDEJavaPositionUsesUTF16AndCompletionAppliesImports(t *testing.T) {
	textValue := "😀 example\n作用域.Test"
	p := lspPositionAt(textValue, len("😀 example\n作用域."))
	if p != (lspPosition{1, 4}) {
		t.Fatalf("bad LSP position: %+v", p)
	}
	p = lspPositionAt(textValue, len("😀 "))
	if p != (lspPosition{0, 3}) {
		t.Fatalf("non-BMP rune did not count twice: %+v", p)
	}
	if offset, ok := lspPositionOffset(textValue, p); !ok || offset != len("😀 ") {
		t.Fatalf("offset not round-tripped: %d %t", offset, ok)
	}
	if _, ok := lspPositionOffset(textValue, lspPosition{0, 1}); ok {
		t.Fatal("position inside surrogate accepted")
	}
	pane := newEditorPane("package test;\nclass Main { Arr }", false)
	editor := pane.text
	editor.MoveTo(editor.RuneIndex(len(editor.String())-2), false)
	pane.openCompletion()
	completion := pane.completion
	completion.items = []string{"ArrayList"}
	completion.lspEdits = []lspCompletionItem{{
		Label: "ArrayList", TextEdit: &lspEdit{lspRange{lspPosition{1, 13}, lspPosition{1, 16}}, "ArrayList"},
		Additional: []lspEdit{{lspRange{lspPosition{1, 0}, lspPosition{1, 0}}, "import java.util.ArrayList;\n"}},
	}}
	if !pane.acceptCompletion(completion, 0) || !strings.Contains(editor.String(), "import java.util.ArrayList;\nclass Main { ArrayList }") {
		t.Fatalf("completion did not apply exact edits: %s", editor.String())
	}
}

func TestIDEJavaPacketLength(t *testing.T) {
	var payload bytes.Buffer
	if err := writeIDEPacket(&payload, map[string]string{"msg": "编译😀"}); err != nil {
		t.Fatal(err)
	}
	raw, err := readIDEPacket(bufio.NewReader(&payload))
	if err != nil || !strings.Contains(string(raw), "编译😀") {
		t.Fatalf("failed frame: %s %v", raw, err)
	}
	if _, err := readIDEPacket(bufio.NewReader(strings.NewReader("Content-Length: 20000000\r\n\r\n"))); err == nil {
		t.Fatal("oversized body accepted")
	}
}

func TestIDEJavaSettingsAndLazyUI(t *testing.T) {
	root := t.TempDir()
	m := newIDEEditorApp()
	m.dataDirectory = root
	path := filepath.Join(root, "Main.java")
	if err := os.WriteFile(path, []byte("class Main {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m.addProjects(root)
	m.load(path)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(960, 600))
	if m.ide.java.request != nil || m.ide.java.cancel != nil || m.ide.java.settingsRead {
		t.Fatal("opening Java eagerly started its tools")
	}
	check(s.ClickLabel("button:主菜单"))
	check(s.ClickLabel("menuitem:代码"))
	check(s.ClickLabel("menuitem:Java"))
	check(s.ClickLabel("menuitem:JDK 设置"))
	config := m.ide.java.config
	if config == nil {
		t.Fatal("could not open Java configuration")
	}
	config.projectJDK.SetText(root)
	if _, err := s.Locate("textfield:Maven 程序"); err == nil {
		t.Fatal("the JDK dialog still includes Maven settings")
	}
	check(s.Frame())
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "jdk-settings.png")))
	}
	check(s.ClickLabel("button:保存配置"))
	p, err := readIDEJavaSettings(root)
	check(err)
	if p.ProjectJDK != root || p.MavenProfiles != "" || p.MavenOffline {
		t.Fatalf("settings did not round trip: %+v", p)
	}
	check(s.ClickLabel("button:主菜单"))
	check(s.ClickLabel("menuitem:代码"))
	check(s.ClickLabel("menuitem:Java"))
	check(s.ClickLabel("menuitem:按 URL 查接口"))
	check(s.WaitFor(func(app.Snapshot) bool { return m.ide.java.request == nil }, time.Second))
	if m.ide.java.server != nil || m.ide.java.cancel != nil {
		t.Fatal("native interface lookup started the language service")
	}
}
func TestIDEJavaDefinitionConsumesAsyncTarget(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "From.java")
	to := filepath.Join(root, "To.java")
	for _, path := range []string{from, to} {
		if err := os.WriteFile(path, []byte("class To {}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.load(from)
	s := openTestSession(t, m)
	state := &m.ide.java
	state.tab, state.revision = m.active, m.active.source.text.TrackEdits()
	state.caret = m.active.source.text.ByteOffset(m.active.source.text.Caret())
	state.request = ui.NewEffect[ideLanguageResult, int](func(ctx context.Context) (ideLanguageResult, error) {
		return ideLanguageResult{action: "definition", locations: []lspLocation{{URI: lspFileURI(to)}}}, ctx.Err()
	})
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return strings.EqualFold(m.active.doc.path, to) }, 2*time.Second); err != nil {
		t.Fatal(err)
	}
}

func testJavaToolSettings(t *testing.T) ideJavaSettings {
	t.Helper()
	dir, runtime := os.Getenv("EDITORX_TEST_JDTLS"), os.Getenv("EDITORX_TEST_JAVA_HOME")
	if dir == "" || runtime == "" {
		t.Skip("requires local JDT LS and Java fixture configuration")
	}
	return ideJavaSettings{LanguageServer: dir, LanguageJDK: runtime, ProjectJDK: os.Getenv("EDITORX_TEST_PROJECT_JDK"),
		DebugBundle: os.Getenv("EDITORX_TEST_DEBUG_BUNDLE"), MavenSettings: os.Getenv("EDITORX_TEST_MAVEN_SETTINGS"),
		MavenRepo: os.Getenv("EDITORX_TEST_MAVEN_REPO"), MavenOffline: true}
}

func javaProbe(t *testing.T, ctx context.Context, s *ideLanguageServer, path, value, word, method string, version uint64) json.RawMessage {
	t.Helper()
	start := strings.Index(value, word)
	if start < 0 {
		t.Fatalf("missing probe symbol %q", word)
	}
	offset := start + len(word)
	if method != "completion" {
		offset = start + len(word)/2
	}
	uri := lspFileURI(path)
	if err := s.syncDocuments([]lspDocument{{uri, value, version}}); err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"textDocument": map[string]string{"uri": uri}, "position": lspPositionAt(value, offset)}
	if method == "references" {
		params["context"] = map[string]bool{"includeDeclaration": false}
	}
	var raw json.RawMessage
	if err := s.rpc.call(ctx, "textDocument/"+method, params, &raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestIDEJavaDebuggerHitsBreakpoint(t *testing.T) {
	settings := testJavaToolSettings(t)
	if settings.DebugBundle == "" || settings.ProjectJDK == "" {
		t.Skip("requires Java debugger and project JDK")
	}
	root := t.TempDir()
	source := filepath.Join(root, "Main.java")
	if err := os.WriteFile(source, []byte("public class Main {\n public static void main(String[] args) {\n  int count = 3;\n  System.out.println(count);\n  System.out.println(count + 1);\n }\n}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	javac := exec.CommandContext(ctx, filepath.Join(settings.ProjectJDK, "bin", "javac.exe"), "-g", source)
	javac.Dir = root
	configureCustomTool(javac)
	if out, err := javac.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	java := exec.CommandContext(ctx, filepath.Join(settings.ProjectJDK, "bin", "java.exe"), "-agentlib:jdwp=transport=dt_socket,server=y,suspend=y,address=127.0.0.1:0", "-cp", root, "Main")
	configureCustomTool(java)
	pipe, err := java.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := java.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = java.Wait() }()
	probe := make(chan int, 1)
	go func() {
		scan := bufio.NewScanner(pipe)
		for scan.Scan() {
			if text, ok := strings.CutPrefix(scan.Text(), "Listening for transport dt_socket at address: "); ok {
				port, _ := strconv.Atoi(strings.TrimSpace(text))
				probe <- port
			}
		}
	}()
	var port int
	select {
	case port = <-probe:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cache := t.TempDir()
	server, err := startJavaLanguageServer(ctx, cache, root, settings)
	if err != nil {
		t.Fatal(err)
	}
	defer server.shutdown()
	if err := server.waitReady(ctx); err != nil {
		t.Fatal(err)
	}
	sourceBytes, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := server.syncDocuments([]lspDocument{{lspFileURI(source), string(sourceBytes), 1}}); err != nil {
		t.Fatal(err)
	}
	session, err := attachJavaDebugger(ctx, server, port, map[string][]int{source: {4}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.close()
	expect := func(line int) ideDebugEvent {
		t.Helper()
		for {
			select {
			case e := <-session.events:
				if e.kind == "terminated" || e.kind == "exited" {
					t.Fatal("JVM ended before the breakpoint")
				}
				if e.kind != "stopped" {
					continue
				}
				state, err := session.inspect(ctx, e.thread)
				if err != nil || len(state.frames) == 0 || state.frames[0].Line != line {
					t.Fatalf("wrong stop: %+v %v", state, err)
				}
				if !strings.Contains(fmt.Sprint(state.variables), "count 3") {
					t.Fatalf("local variable was unavailable: %+v", state.variables)
				}
				return e
			case <-session.rpc.done:
				t.Fatal("debugger closed:", session.rpc.failure)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	event := expect(4)
	if err := session.rpc.call(ctx, "next", map[string]int{"threadId": event.thread}, nil); err != nil {
		t.Fatal(err)
	}
	_ = expect(5)
	if err := session.rpc.call(ctx, "continue", map[string]int{"threadId": event.thread}, nil); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	t.Log("local JVM halted at breakpoint, reported count=3, stepped, and resumed")
}
