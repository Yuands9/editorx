package editor

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestIDEFrontendBrowserSourceBreakpoints(t *testing.T) {
	root, adapter := os.Getenv("EDITORX_FRONTEND_QA_DIR"), os.Getenv("EDITORX_BROWSER_ADAPTER")
	if root == "" || adapter == "" {
		t.Skip("requires Vue and React fixtures and the standalone browser adapter")
	}
	browser, adapterType := browserRuntime("")
	if browser == "" {
		t.Fatal("Chrome or Edge is required")
	}
	for _, fixture := range []struct {
		name, file string
		line       int
	}{{"react", "App.tsx", 1}, {"vue", "App.vue", 3}} {
		t.Run(fixture.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
			defer cancel()
			project := filepath.Join(root, "apps", fixture.name)
			path := filepath.Join(project, "src", fixture.file)
			cmd, err := ideNodeCommand(ctx, project, root, "run", "dev")
			if err != nil {
				t.Fatal(err)
			}
			serverLog := &ideBuildRun{}
			cmd.Stdout, cmd.Stderr = serverLog, serverLog
			stopped := make(chan error, 1)
			go func() { stopped <- runIDEBuildCommand(cmd) }()
			defer func() {
				cancel()
				select {
				case <-stopped:
				case <-time.After(6 * time.Second):
					t.Error("Vite did not stop")
				}
			}()
			var address string
			for address == "" {
				log, _, _ := serverLog.snapshot(0, 4000)
				address = localDevURL.FindString(log)
				select {
				case <-ctx.Done():
					t.Fatalf("Vite did not start: %s", log)
				case <-time.After(60 * time.Millisecond):
				}
			}
			process, stop := context.WithCancel(ctx)
			defer stop()
			log := &ideBuildRun{}
			session, err := launchBrowserDebug(ctx, process, stop, adapter, project, project, address, browser, adapterType,
				[]string{"--headless=new", "--disable-gpu"}, map[string][]int{path: {fixture.line}}, log, nil)
			if err != nil {
				output, _, _ := log.snapshot(0, 3000)
				t.Fatalf("launch browser: %v\n%s", err, output)
			}
			defer session.close()
			for {
				select {
				case <-ctx.Done():
					output, _, _ := log.snapshot(0, 3000)
					t.Fatalf("no source breakpoint hit\n%s", output)
				case event := <-session.events:
					if event.kind != "stopped" {
						continue
					}
					inspection, err := session.inspect(ctx, event.thread)
					if err != nil {
						t.Fatal(err)
					}
					if !slices.ContainsFunc(inspection.frames, func(frame ideDebugFrame) bool {
						return strings.EqualFold(filepath.Clean(frame.Source.Path), path) && frame.Line == fixture.line
					}) {
						t.Fatalf("stop did not resolve to original source: %#v", inspection.frames)
					}
					if err := session.rpc.call(ctx, "continue", map[string]int{"threadId": event.thread}, nil); err != nil {
						t.Fatal(err)
					}
					session.close()
					select {
					case <-process.Done():
					case <-time.After(5 * time.Second):
						t.Fatal("browser adapter did not exit")
					}
					t.Logf("Vite source map mapped browser breakpoint to %s", fixture.file)
					return
				}
			}
		})
	}
}
