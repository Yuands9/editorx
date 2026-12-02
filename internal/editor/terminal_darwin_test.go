package editor

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDarwinTerminalInteractiveLifecycle(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	root := t.TempDir()
	process, err := startTerminalProcess(root, terminalSize{cols: 90, rows: 25})
	if err != nil {
		t.Fatal(err)
	}
	defer process.close()
	done := make(chan struct{})
	output := make(chan string, 128)
	process.run(func(chunk []byte) { output <- string(chunk) }, func() { close(done) })
	if !process.enqueue(terminalInput{size: terminalSize{cols: 120, rows: 35}}) ||
		!process.enqueue(terminalInput{text: "stty size; sleep 60 & echo $! > worker.pid; printf 'ready%s\\n' 123\r"}) {
		t.Fatal("terminal queue rejected input")
	}
	deadline := time.After(5 * time.Second)
	var log strings.Builder
	for !strings.Contains(log.String(), "35 120") || !strings.Contains(log.String(), "ready123") {
		select {
		case text := <-output:
			log.WriteString(text)
		case <-deadline:
			t.Fatalf("no terminal response: %q", log.String())
		case <-done:
			t.Fatalf("early exit: %q", log.String())
		}
	}
	pidBytes, err := os.ReadFile(filepath.Join(root, "worker.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
	if err != nil || pid < 2 {
		t.Fatal("invalid worker PID")
	}
	defer syscall.Kill(pid, syscall.SIGKILL)
	process.close()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("terminal did not close")
	}
	for deadline := time.Now().Add(2 * time.Second); syscall.Kill(pid, 0) == nil; {
		if time.Now().After(deadline) {
			t.Fatal("background job outlived terminal")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDarwinTerminalClosedDuringLaunch(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	desktop := &editorDesktop{}
	// Quit can discard every queued AppKit callback. Cleanup must happen even
	// before the UI has received the new process handle.
	window := &editorApp{desktop: desktop, post: func(func()) {}}
	shell := &localShell{directory: t.TempDir()}
	window.tools.terminals = []*localShell{shell}
	window.startShellProcess(shell)
	window.closeLocalShell(shell)
	drained := make(chan struct{})
	go func() { desktop.buildWork.Wait(); close(drained) }()
	select {
	case <-drained:
	case <-time.After(3 * time.Second):
		t.Fatal("terminal outlived window")
	}
}

func TestDarwinFinderSearchPath(t *testing.T) {
	const stock = "/usr/bin:/bin:/usr/sbin:/sbin"
	got := filepath.SplitList(macToolSearchPath(stock, "/Users/example"))
	if got[0] != "/opt/homebrew/bin" || got[1] != "/usr/local/bin" || slices.Index(got, "/Users/example/.local/bin") >= slices.Index(got, "/usr/bin") {
		t.Fatal(got)
	}
	custom := "/Users/example/tools:" + stock
	if result := macToolSearchPath(custom, "/Users/example"); !strings.HasPrefix(result, custom+":") {
		t.Fatalf("overrode the caller's PATH: %q", result)
	}
}
