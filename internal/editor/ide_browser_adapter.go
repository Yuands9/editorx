package editor

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const browserDAPVersion = "v1.140.1"
const browserDAPHash = "c72fab31bcbfdce6ad1f42adfd28eff8d4681dd3b03b5e2e6f9e72e6f9927faf"
const browserDAPEntry = "js-debug/src/dapDebugServer.js"

func browserAdapterPath(data string) string {
	if override := os.Getenv("EDITORX_BROWSER_ADAPTER"); filepath.IsAbs(override) {
		return override
	}
	return filepath.Join(frontendToolsDirectory(data), "browser-"+browserDAPVersion, filepath.FromSlash(browserDAPEntry))
}

func browserRuntime(preferred string) (string, string) {
	type browser struct{ relative, adapter string }
	folders := []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")}
	browsers := []browser{{"Google/Chrome/Application/chrome.exe", "pwa-chrome"}, {"Microsoft/Edge/Application/msedge.exe", "pwa-msedge"}}
	if runtime.GOOS == "darwin" {
		folders = []string{"/Applications"}
		if home, err := os.UserHomeDir(); err == nil {
			folders = append(folders, filepath.Join(home, "Applications"))
		}
		browsers = []browser{{"Google Chrome.app/Contents/MacOS/Google Chrome", "pwa-chrome"}, {"Microsoft Edge.app/Contents/MacOS/Microsoft Edge", "pwa-msedge"}}
	}
	for _, folder := range folders {
		if folder == "" {
			continue
		}
		for _, item := range browsers {
			if preferred != "" && item.adapter != preferred {
				continue
			}
			path := filepath.Join(folder, filepath.FromSlash(item.relative))
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				return path, item.adapter
			}
		}
	}
	return "", ""
}

var browserAdapterInstall sync.Mutex

func installBrowserAdapter(ctx context.Context, data string) error {
	if !browserAdapterInstall.TryLock() {
		return errors.New(uiText("正在另一个窗口安装浏览器调试器。"))
	}
	defer browserAdapterInstall.Unlock()
	directory := frontendToolsDirectory(data)
	destination := filepath.Join(directory, "browser-"+browserDAPVersion)
	if info, err := os.Stat(filepath.Join(destination, filepath.FromSlash(browserDAPEntry))); err == nil && info.Mode().IsRegular() {
		return nil
	}
	uri := "https://github.com/microsoft/vscode-js-debug/releases/download/" + browserDAPVersion +
		"/js-debug-dap-" + browserDAPVersion + ".tar.gz"
	req, err := http.NewRequestWithContext(ctx, "GET", uri, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 90 * time.Second}
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Microsoft js-debug: %s", response.Status)
	}
	dataBytes, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(dataBytes)) != browserDAPHash {
		return errors.New(uiText("浏览器调试器校验失败。"))
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(directory, ".browser-debug-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	bundle, err := gzip.NewReader(bytes.NewReader(dataBytes))
	if err != nil {
		return err
	}
	defer bundle.Close()
	archive := tar.NewReader(io.LimitReader(bundle, 32<<20))
	root, err := os.OpenRoot(staging)
	if err != nil {
		return err
	}
	defer root.Close()
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		path := filepath.FromSlash(header.Name)
		if !filepath.IsLocal(path) || !strings.HasPrefix(filepath.ToSlash(path), "js-debug") {
			return errors.New("invalid browser adapter archive path")
		}
		switch header.Typeflag {
		case tar.TypeDir:
			err = root.MkdirAll(path, 0700)
		case tar.TypeReg:
			if err = root.MkdirAll(filepath.Dir(path), 0700); err == nil {
				var file *os.File
				file, err = root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
				if err == nil {
					_, err = io.Copy(file, archive)
					err = errors.Join(err, file.Close())
				}
			}
		default:
			return errors.New("invalid browser adapter archive entry")
		}
		if err != nil {
			return err
		}
	}
	if info, err := root.Stat(filepath.FromSlash(browserDAPEntry)); err != nil || !info.Mode().IsRegular() {
		return errors.New("browser adapter not found in archive")
	}
	if err := root.Close(); err != nil {
		return err
	}
	return os.Rename(staging, destination)
}

type browserDAPConnection struct {
	session *ideDebugSession
	ready   chan struct{}
}

func connectBrowserDAP(ctx context.Context, address string, log *ideBuildRun, wake func(), reverse func(string, json.RawMessage) bool) (browserDAPConnection, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return browserDAPConnection{}, err
	}
	session := &ideDebugSession{conn: conn, rpc: newIDEProtocol(conn, conn, true), events: make(chan ideDebugEvent, 64)}
	ready := make(chan struct{})
	var once sync.Once
	session.rpc.reverse = reverse
	session.rpc.event = func(event string, raw json.RawMessage) {
		switch event {
		case "initialized":
			once.Do(func() { close(ready) })
		case "stopped", "terminated", "exited", "continued":
			var info struct {
				ThreadID int `json:"threadId"`
			}
			_ = json.Unmarshal(raw, &info)
			select {
			case session.events <- ideDebugEvent{event, info.ThreadID}:
			default:
			}
		case "output":
			var info struct{ Output string }
			if json.Unmarshal(raw, &info) == nil {
				_, _ = log.Write([]byte(info.Output))
			}
		}
		if wake != nil {
			wake()
		}
	}
	go session.rpc.read()
	return browserDAPConnection{session, ready}, nil
}

func (connection browserDAPConnection) configure(ctx context.Context, breakpoints map[string][]int) error {
	session := connection.session
	if err := session.rpc.call(ctx, "initialize", map[string]any{
		"adapterID": "js-debug", "clientID": "editorx", "pathFormat": "path", "linesStartAt1": true, "columnsStartAt1": true,
	}, nil); err != nil {
		return err
	}
	select {
	case <-connection.ready:
	case <-ctx.Done():
		return ctx.Err()
	case <-session.rpc.done:
		return session.rpc.failure
	}
	for path, lines := range breakpoints {
		if err := session.setBreakpoints(ctx, path, lines); err != nil {
			return err
		}
	}
	if err := session.rpc.call(ctx, "setExceptionBreakpoints", map[string]any{"filters": []string{}}, nil); err != nil {
		return err
	}
	return session.rpc.call(ctx, "configurationDone", map[string]any{}, nil)
}

func launchBrowserDebug(ctx, process context.Context, stop context.CancelFunc, adapter, root, webRoot, addressURL, runtime, adapterType string,
	runtimeArgs []string, breakpoints map[string][]int, logs *ideBuildRun, wake func(), preferredNodes ...string) (*ideDebugSession, error) {
	preferred := ""
	if len(preferredNodes) != 0 {
		preferred = preferredNodes[0]
	}
	node, err := lookupIDERuntime(toolName("node.exe"), preferred)
	if err != nil {
		return nil, errors.New(uiText("未找到 Node.js，无法启动前端语言服务。"))
	}
	if _, err := os.Stat(adapter); err != nil {
		return nil, errors.New(uiText("请先安装浏览器调试器。"))
	}
	if runtime == "" {
		return nil, errors.New(uiText("未找到 Chrome 或 Edge。"))
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	command := exec.CommandContext(process, node, adapter, "0", "127.0.0.1")
	command.Dir, command.WaitDelay, command.Stderr = root, 2*time.Second, logs
	configureCustomTool(command)
	output, err := command.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := startEditorTool(command); err != nil {
		output.Close()
		return nil, err
	}
	addressReady, exited := make(chan string, 1), make(chan struct{})
	go func() {
		defer close(exited)
		reader := bufio.NewScanner(output)
		for reader.Scan() {
			if address, ok := strings.CutPrefix(reader.Text(), "Debug server listening at "); ok {
				select {
				case addressReady <- address:
				default:
				}
			}
		}
		_ = waitEditorTool(command)
	}()
	var parent, child browserDAPConnection
	complete := false
	defer func() {
		if !complete {
			if child.session != nil {
				child.session.close()
			}
			if parent.session != nil {
				parent.session.close()
			}
			stop()
		}
	}()
	var address string
	select {
	case address = <-addressReady:
	case <-exited:
		log, _, _ := logs.snapshot(0, 1600)
		return nil, fmt.Errorf("js-debug: %s", log)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if host, _, err := net.SplitHostPort(address); err != nil || host != "127.0.0.1" {
		return nil, errors.New("invalid local browser adapter address")
	}
	targets := make(chan json.RawMessage, 1)
	accepted := false
	parent, err = connectBrowserDAP(ctx, address, logs, wake, func(method string, args json.RawMessage) bool {
		if method != "startDebugging" || accepted {
			return false
		}
		var request struct{ Configuration json.RawMessage }
		if json.Unmarshal(args, &request) != nil || len(request.Configuration) == 0 {
			return false
		}
		targets <- request.Configuration
		accepted = true
		return true
	})
	if err != nil {
		return nil, err
	}
	if err := parent.configure(ctx, nil); err != nil {
		return nil, err
	}
	started := make(chan error, 1)
	go func() {
		started <- parent.session.rpc.call(ctx, "launch", map[string]any{
			"type": adapterType, "request": "launch", "name": applicationIDEName, "url": addressURL,
			"webRoot": webRoot, "cwd": root, "runtimeExecutable": runtime, "runtimeArgs": runtimeArgs,
			"sourceMaps": true, "userDataDir": true,
		}, nil)
	}()
	var target json.RawMessage
	for target == nil {
		select {
		case target = <-targets:
		case err := <-started:
			if err != nil {
				return nil, err
			}
			started = nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	child, err = connectBrowserDAP(ctx, address, logs, wake, nil)
	if err != nil {
		return nil, err
	}
	if err := child.configure(ctx, breakpoints); err != nil {
		return nil, err
	}
	if err := child.session.rpc.call(ctx, "launch", target, nil); err != nil {
		return nil, err
	}
	child.session.dispose = func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
		defer cancel()
		_ = parent.session.rpc.call(shutdown, "disconnect", map[string]bool{"terminateDebuggee": true}, nil)
		_ = parent.session.conn.Close()
		stop()
	}
	complete = true
	return child.session, nil
}
