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
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			shell := filepath.Join(os.Getenv("SystemRoot"), "System32/WindowsPowerShell/v1.0/powershell.exe")
			command := exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-Command", "& $env:EDITORX_TEST_CHILD_SCRIPT; exit $LASTEXITCODE")
			command.Env = append(os.Environ(), "EDITORX_TEST_CHILD_SCRIPT="+script)
			command.Dir = root
			var stderr strings.Builder
			command.Stderr = &stderr
			configureCustomTool(command)
			result := make(chan error, 1)
			go func() { result <- runIDEBuildCommand(command) }()
			var pid uint64
			deadline := time.Now().Add(20 * time.Second)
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
				cancel()
				t.Fatalf("child never started: %v, stderr: %s", <-result, stderr.String())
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

func markFixtureHidden(path string) error {
	return syscall.SetFileAttributes(syscall.StringToUTF16Ptr(path), syscall.FILE_ATTRIBUTE_HIDDEN)
}
