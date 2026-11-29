package editor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/vivaui/viva/app"
)

func ideTestProcesses(t *testing.T) []syscall.ProcessEntry32 {
	t.Helper()
	handle, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(handle)
	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	var result []syscall.ProcessEntry32
	for err = syscall.Process32First(handle, &entry); err == nil; err = syscall.Process32Next(handle, &entry) {
		result = append(result, entry)
	}
	if err != syscall.ERROR_NO_MORE_FILES {
		t.Fatal(err)
	}
	return result
}

func ideTestJavaChildren(t *testing.T) []uint32 {
	t.Helper()
	entries := ideTestProcesses(t)
	descendants := map[uint32]bool{uint32(os.Getpid()): true}
	for {
		changed := false
		for _, entry := range entries {
			if descendants[entry.ParentProcessID] && !descendants[entry.ProcessID] {
				descendants[entry.ProcessID] = true
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	var java []uint32
	for _, entry := range entries {
		name := strings.ToLower(syscall.UTF16ToString(entry.ExeFile[:]))
		if descendants[entry.ProcessID] && (name == "java.exe" || name == "javaw.exe") {
			java = append(java, entry.ProcessID)
		}
	}
	return java
}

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

func TestIDEBuildJobReapsOrphanOnSuccessFailureAndCancel(t *testing.T) {
	for _, mode := range []string{"success", "failure", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			script := filepath.Join(root, "spawn.ps1")
			content := "$worker=Start-Process -FilePath (Join-Path $env:SystemRoot 'System32\\ping.exe') -ArgumentList @('-n','60','127.0.0.1') -WindowStyle Hidden -PassThru; [IO.File]::WriteAllText((Join-Path $PWD 'child.pid'),[string]$worker.Id); "
			if mode == "cancel" {
				content += "Start-Sleep -Seconds 30"
			} else if mode == "failure" {
				content += "exit 2"
			}
			if err := os.WriteFile(script, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			shell := filepath.Join(os.Getenv("SystemRoot"), "System32/WindowsPowerShell/v1.0/powershell.exe")
			command := exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-Command", "& $env:EDITORX_TEST_CHILD_SCRIPT; exit $LASTEXITCODE")
			command.Env = append(os.Environ(), "EDITORX_TEST_CHILD_SCRIPT="+script)
			command.Dir = root
			configureCustomTool(command)
			result := make(chan error, 1)
			go func() { result <- runIDEBuildCommand(command) }()
			var pid uint64
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				data, err := os.ReadFile(filepath.Join(root, "child.pid"))
				if err == nil {
					pid, _ = strconv.ParseUint(string(data), 10, 32)
					if pid != 0 {
						break
					}
				}
				time.Sleep(10 * time.Millisecond)
			}
			if pid == 0 {
				t.Fatal("child never started")
			}
			if mode == "cancel" {
				cancel()
			}
			err := <-result
			if mode == "success" && err != nil || mode != "success" && err == nil {
				t.Fatalf("unexpected result %v", err)
			}
			deadline = time.Now().Add(2 * time.Second)
			for {
				alive := false
				for _, entry := range ideTestProcesses(t) {
					if entry.ProcessID == uint32(pid) {
						alive = true
					}
				}
				if !alive {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("build leaked its orphan child", pid)
				}
				time.Sleep(20 * time.Millisecond)
			}
		})
	}
}
