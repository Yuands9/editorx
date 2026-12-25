package editor

import (
	"os"
	"runtime"
	"testing"

	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/Yuands9/editorx/internal/pluginworker"
	"github.com/vivaui/viva/app"
)

// testing runs each test on a worker goroutine. Cocoa needs the process's
// initial OS thread even when running one isolated integration test.
var nativeTestMainThread = make(chan func())

func init() {
	if os.Getenv("VIVA_NATIVE_SMOKE") == "1" {
		runtime.LockOSThread()
		runNativeTestApplication = func(start func(*app.Application) error) error {
			result := make(chan error, 1)
			nativeTestMainThread <- func() { result <- app.RunApplication(start) }
			return <-result
		}
	}
}

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == plugins.WorkerArgument {
		pluginworker.Run(os.Stdin, os.Stdout)
		return
	}
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		os.Exit(m.Run())
	}
	finished := make(chan int, 1)
	go func() { finished <- m.Run() }()
	for {
		select {
		case f := <-nativeTestMainThread:
			f()
		case code := <-finished:
			os.Exit(code)
		}
	}
}
