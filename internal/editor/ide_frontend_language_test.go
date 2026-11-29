package editor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestIDEFrontendLanguageOnDemand(t *testing.T) {
	root := os.Getenv("EDITORX_FRONTEND_QA_DIR")
	if root == "" || os.Getenv("EDITORX_FRONTEND_TOOLS") == "" {
		t.Skip("requires installed Vue and React fixtures and frontend language tools")
	}
	for _, sample := range []struct {
		project, file, definition, reference, completion, suggestion string
	}{
		{"react", "App.tsx", "<App />", "const App", "\nconst item = { displayName: 'Demo' }; item.disp\n", "displayName"},
		{"vue", "App.vue", "{{ message }}", "const message", "\nmessage.toUp\n", "toUpperCase"},
	} {
		t.Run(sample.project, func(t *testing.T) {
			project := filepath.Join(root, "apps", sample.project)
			path := filepath.Join(project, "src", sample.file)
			source, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			m := newIDEEditorApp()
			m.dataDirectory = t.TempDir()
			m.addProjects(project)
			tab := m.addTab(document{path: path, saved: string(source), eol: "LF"}, sample.file)
			s := openTestSession(t, m)
			t.Cleanup(m.ide.frontend.stop)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(s.Frame())
			state := &m.ide.frontend
			if state.cancel != nil || state.servers.ts != nil || state.servers.vue != nil {
				t.Fatal("frontend language process started on file open")
			}
			position := func(needle string, shift int) int {
				t.Helper()
				value := tab.source.text.CommittedString()
				offset := strings.Index(value, needle)
				if offset < 0 {
					t.Fatalf("fixture is missing %q", needle)
				}
				tab.source.text.MoveTo(tab.source.text.RuneIndex(offset+shift), false)
				return offset + shift
			}
			position(sample.definition, len(sample.definition)/2)
			check(s.Keys("F12"))
			want := strings.Index(string(source), sample.reference) + len("const ")
			err = s.WaitFor(func(app.Snapshot) bool {
				return state.request == nil && state.servers.ts != nil && tab.source.text.ByteOffset(tab.source.text.Caret()) == want
			}, 25*time.Second)
			if err != nil {
				t.Fatalf("definition: %v; %s; caret %d, want %d", err, state.status, tab.source.text.ByteOffset(tab.source.text.Caret()), want)
			}
			position(sample.reference, len("const ")+1)
			check(s.Keys("Alt+F7"))
			err = s.WaitFor(func(app.Snapshot) bool {
				return state.request == nil && len(state.locations) != 0 && m.ideToolVisible(ideUsages)
			}, 20*time.Second)
			if err != nil {
				t.Fatalf("references: %v; %s", err, state.status)
			}
			m.hideIDETools()
			value := string(source) + sample.completion
			if sample.project == "vue" {
				value = strings.Replace(string(source), "</script>", sample.completion+"</script>", 1)
			}
			tab.source.replace(value)
			completion := strings.TrimSuffix(sample.completion, "\n")
			position(completion, len(completion))
			m.requestFrontend("completion")
			err = s.WaitFor(func(app.Snapshot) bool {
				list := tab.source.completion
				return state.request == nil && list != nil && slices.Contains(list.items, sample.suggestion)
			}, 20*time.Second)
			if err != nil {
				t.Fatalf("completion: %v; %s; %s", err, state.status, m.status)
			}
			ts, vue := state.servers.ts, state.servers.vue
			state.used = time.Now().Add(-frontendIdleTimeout)
			check(s.Frame())
			if state.servers.ts != nil || state.servers.vue != nil {
				t.Fatal("idle language services were not released")
			}
			for _, server := range []*ideLanguageServer{ts, vue} {
				if server != nil {
					select {
					case <-server.exited:
					case <-time.After(5 * time.Second):
						t.Fatal("language server process did not exit")
					}
				}
			}
		})
	}
}
