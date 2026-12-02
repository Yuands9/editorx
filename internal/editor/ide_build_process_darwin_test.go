package editor

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDarwinBuildReapsChildren(t *testing.T) {
	for _, hold := range []bool{false, true} {
		root := t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		script := "sleep 60 & echo $! > child"
		if hold {
			script += "; wait"
		}
		cmd, err := ideBuildToolCommand(ctx, "/bin/sh", []string{"-c", script})
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		cmd.Dir = root
		// A real build streams both descriptors to the output pane. A worker
		// may inherit those pipes after its successful wrapper exits.
		log := &ideBuildRun{}
		cmd.Stdout, cmd.Stderr = log, log
		cmd.WaitDelay = 100 * time.Millisecond
		finished := make(chan error, 1)
		go func() { finished <- runIDEBuildCommand(cmd) }()
		var pid int
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			data, _ := os.ReadFile(filepath.Join(root, "child"))
			pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
			if pid > 1 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if pid < 2 {
			cancel()
			t.Fatal("child did not start")
		}
		if hold {
			cancel()
		}
		result := <-finished
		cancel()
		if (result != nil) != hold {
			t.Fatalf("cancel=%t: %v", hold, result)
		}
		for deadline := time.Now().Add(time.Second); syscall.Kill(pid, 0) == nil; {
			if time.Now().After(deadline) {
				_ = syscall.Kill(pid, syscall.SIGKILL)
				t.Fatalf("build left PID %d behind; cancel=%t", pid, hold)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func markFixtureHidden(path string) error { return syscall.Chflags(path, finderHiddenFlag) }

func TestDarwinQuitStopsToolsAndRejectsLateStarts(t *testing.T) {
	var pool macToolProcesses
	root := t.TempDir()
	cmd := exec.Command("/bin/sh", "-c", "sleep 60 & echo $! > child; wait")
	cmd.Dir = root
	if err := pool.start(cmd); err != nil {
		t.Fatal(err)
	}
	defer pool.stop()
	var pid int
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		b, _ := os.ReadFile(filepath.Join(root, "child"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		if pid > 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if pid < 2 {
		t.Fatal("worker did not start")
	}
	pool.stop()
	if pool.wait(cmd) == nil {
		t.Fatal("shutdown did not terminate the active tool")
	}
	if err := pool.start(exec.Command("/bin/true")); !errors.Is(err, context.Canceled) {
		t.Fatalf("accepted late start: %v", err)
	}
	for deadline := time.Now().Add(time.Second); syscall.Kill(pid, 0) == nil; {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("tool child survived application exit")
		}
		time.Sleep(time.Millisecond)
	}
	if len(pool.commands) != 0 {
		t.Fatal("finished command reference retained")
	}
}
