package editor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/vivaui/viva/app"
)

type languageResourceSample struct {
	Own, Tree, Working uint64
	Children           map[string]uint64
}

func languageProcessResources(t *testing.T) languageResourceSample {
	type counters struct {
		Size, Faults                                                                                    uint32
		PeakWorking, Working, PeakPaged, Paged, PeakNonPaged, NonPaged, Pagefile, PeakPagefile, Private uintptr
	}
	type unicodeString struct {
		Length, Capacity uint16
		Buffer           *uint16
	}
	memory := syscall.NewLazyDLL("psapi.dll").NewProc("GetProcessMemoryInfo")
	query := syscall.NewLazyDLL("ntdll.dll").NewProc("NtQueryInformationProcess")
	entries := ideTestProcesses(t)
	root := uint32(os.Getpid())
	descendants := map[uint32]bool{root: true}
	for {
		before := len(descendants)
		for _, entry := range entries {
			if descendants[entry.ParentProcessID] {
				descendants[entry.ProcessID] = true
			}
		}
		if before == len(descendants) {
			break
		}
	}
	sample := languageResourceSample{Children: make(map[string]uint64)}
	for _, entry := range entries {
		if !descendants[entry.ProcessID] {
			continue
		}
		process, err := syscall.OpenProcess(0x1000|0x10, false, entry.ProcessID)
		if err != nil {
			continue
		}
		data := counters{Size: uint32(unsafe.Sizeof(counters{}))}
		ok, _, _ := memory.Call(uintptr(process), uintptr(unsafe.Pointer(&data)), uintptr(data.Size))
		if ok != 0 {
			sample.Tree += uint64(data.Private)
			if entry.ProcessID == root {
				sample.Own, sample.Working = uint64(data.Private), uint64(data.Working)
			} else {
				name := strings.ToLower(syscall.UTF16ToString(entry.ExeFile[:]))
				if name == "node.exe" {
					var buffer [4096]byte
					status, _, _ := query.Call(uintptr(process), 60, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)), 0)
					if status == 0 {
						header := (*unicodeString)(unsafe.Pointer(&buffer[0]))
						if int(header.Length) <= len(buffer)-int(unsafe.Sizeof(*header)) && header.Buffer != nil {
							command := strings.ToLower(syscall.UTF16ToString(unsafe.Slice(header.Buffer, header.Length/2)))
							for _, role := range []struct{ token, name string }{
								{"eslint.js", "ESLint"}, {"tsserver.js", "TypeScript"}, {"cli.mjs", "TypeScript LSP"},
								{"langserver.index.js", "Pyright"}, {"vue-language-server", "Vue LSP"},
							} {
								if strings.Contains(command, role.token) {
									name = role.name
									break
								}
							}
						}
					}
				}
				sample.Children[name] += uint64(data.Private)
			}
		}
		_ = syscall.CloseHandle(process)
	}
	return sample
}

func TestFrontendDiagnosticResourceProfile(t *testing.T) {
	workspace := os.Getenv("EDITORX_FRONTEND_QUALITY_QA_DIR")
	mode := os.Getenv("EDITORX_RESOURCE_PROFILE")
	if workspace == "" || mode != "vue" && mode != "react" && mode != "editor" {
		t.Skip("requires a real frontend test workspace and an EditorX resource profile mode")
	}
	project, relative, injection := filepath.Join(workspace, "apps", mode), "src/App.tsx", "\nconst editorxWrong: number = \"benchmark\"\ndebugger\n"
	if mode == "vue" {
		relative = "src/App.vue"
	}
	if mode == "editor" {
		project = filepath.Join(workspace, "apps", "react")
	}
	path := filepath.Join(project, filepath.FromSlash(relative))
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m := newIDEEditorApp()
	if mode == "editor" {
		m = newEditorApp()
	}
	m.dataDirectory = t.TempDir()
	m.editorPrefs.DisableIDEAutoSave = true
	m.addProjects(project)
	m.load(path)
	s := openTestSession(t, m)
	if m.ide != nil {
		t.Cleanup(m.ide.frontend.stop)
	}
	source := string(original)
	if mode == "vue" {
		source = strings.Replace(source, "</script>", injection+"</script>", 1)
	} else {
		source += injection
	}
	tab := m.active
	tab.source.replace(source)
	start := time.Now()
	var firstType, firstLint time.Duration
	var peak, last languageResourceSample
	var idleTime time.Duration
	maxima := make(map[string]uint64)
	captureAt := start
	var afterReady time.Time
	waitForIdle := os.Getenv("EDITORX_RESOURCE_IDLE") == "1"
	err = s.WaitFor(func(app.Snapshot) bool {
		now := time.Now()
		if check := tab.frontendProblems; check.current(tab) {
			for _, problem := range check.types {
				if firstType == 0 && strings.Contains(problem.message, "not assignable") {
					firstType = now.Sub(start)
				}
			}
			for _, problem := range check.lint {
				if firstLint == 0 && problem.code == "no-debugger" {
					firstLint = now.Sub(start)
				}
			}
		}
		if afterReady.IsZero() && firstType != 0 && firstLint != 0 {
			afterReady = now
		}
		if now.Before(captureAt) {
			return false
		}
		captureAt = now.Add(50 * time.Millisecond)
		last = languageProcessResources(t)
		if last.Tree > peak.Tree {
			peak = last
		}
		for role, value := range last.Children {
			maxima[role] = max(maxima[role], value)
		}
		if mode == "editor" {
			return now.Sub(start) >= 3*time.Second
		}
		if !afterReady.IsZero() && waitForIdle && len(last.Children) == 0 {
			idleTime = now.Sub(afterReady)
			return true
		}
		return !afterReady.IsZero() && !waitForIdle && now.Sub(afterReady) >= 750*time.Millisecond
	}, 54*time.Second)
	if err != nil {
		t.Fatalf("benchmark did not finish: %v, type=%v, lint=%v, diagnostics=%+v", err, firstType, firstLint, tab.frontendProblems)
	}
	result, _ := json.Marshal(map[string]any{
		"mode": mode, "type_ms": firstType.Milliseconds(), "eslint_ms": firstLint.Milliseconds(),
		"peak": peak, "settled": last, "component_peaks": maxima, "idle_ms": idleTime.Milliseconds(),
	})
	t.Log(string(result))
	if mode == "editor" && len(maxima) != 0 {
		t.Fatal("EditorX started frontend tooling")
	}
}
