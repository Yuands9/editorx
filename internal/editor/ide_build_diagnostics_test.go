package editor

import (
	"github.com/vivaui/viva/app"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIDEBuildDiagnosticsClickableAndBounded(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "中文 File.java")
	if err := os.WriteFile(path, []byte("class Example {\n void broken() {\n  missing();\n }\n}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	task := &ideBuildRun{directory: root}
	log := "\x1b[31m[ERROR] " + path + ":[3,3] cannot find symbol\x1b[0m\n"
	for _, part := range []string{log[:18], log[18 : len(log)-3], log[len(log)-3:]} {
		_, _ = task.Write([]byte(part))
	}
	_, _ = task.Write([]byte(strings.Repeat("noise\n", 100000)))
	if len(task.diagnostics) != 1 || task.diagnostics[0].path != path || task.diagnostics[0].line != 3 || task.diagnostics[0].column != 3 {
		t.Fatalf("split/evicted diagnostic: %+v", task.diagnostics)
	}
	maven, ok := parseIDEBuildDiagnostic(root, "[ERROR] /"+filepath.ToSlash(path)+":[3,3] cannot find symbol")
	if !ok || maven.path != path {
		t.Fatal("Maven slash-prefixed drive", maven, ok)
	}
	gradle, ok := parseIDEBuildDiagnostic(root, "中文 File.java:3: error: cannot find symbol")
	if !ok || gradle.path != path || gradle.line != 3 {
		t.Fatal(gradle, ok)
	}
	m := newIDEEditorApp()
	m.ide.build.open, m.ide.build.output = true, task
	m.showIDETool(ideBuild)
	s := openTestSession(t, m)
	if err := s.Resize(1100, 720); err != nil {
		t.Fatal(err)
	}
	label := "button:中文 File.java:3:3  cannot find symbol"
	if err := s.ClickLabel(label); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return m.active != nil && m.active.doc.path == path }, time.Second); err != nil {
		t.Fatal(err)
	}
	position := lspPositionAt(m.active.source.text.CommittedString(), m.active.source.text.ByteOffset(m.active.source.text.Caret()))
	if position != (lspPosition{Line: 2, Character: 2}) {
		t.Fatal("diagnostic did not select source line", position)
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		if err := s.Screenshot(filepath.Join(output, "native-build-problems.png")); err != nil {
			t.Fatal(err)
		}
	}
}
