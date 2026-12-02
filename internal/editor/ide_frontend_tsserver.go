package editor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Diagnostics use tsserver's own protocol. Interactive navigation still goes
// through the language server, including the Vue bridge when a command needs it.
func startFrontendTypeServer(ctx context.Context, root, sdk, plugin, preferredNode string) (*ideLanguageServer, error) {
	node, err := lookupIDERuntime(toolName("node.exe"), preferredNode)
	if err != nil {
		return nil, errors.New(uiText("未找到 Node.js，无法启动前端语言服务。"))
	}
	args := []string{"--max-old-space-size=768", filepath.Join(sdk, "tsserver.js"),
		"--disableAutomaticTypingAcquisition", "--useInferredProjectPerProjectRoot", "--noGetErrOnBackgroundUpdate"}
	if plugin != "" {
		args = append(args, "--globalPlugins", "@vue/typescript-plugin", "--pluginProbeLocations", plugin)
	}
	command := exec.CommandContext(ctx, node, args...)
	command.Dir, command.WaitDelay = root, 2*time.Second
	configureCustomTool(command)
	input, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := command.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	logs := &ideBuildRun{}
	command.Stderr = logs
	if err := startEditorTool(command); err != nil {
		input.Close()
		output.Close()
		return nil, err
	}
	server := &ideLanguageServer{rpc: newIDEProtocol(output, input, false), documents: make(map[string]lspDocument), exited: make(chan struct{})}
	server.rpc.tsserver = true
	go func() {
		server.rpc.read()
		_ = input.Close()
		_ = waitEditorTool(command)
		close(server.exited)
	}()
	init, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	config := map[string]any{"hostInfo": applicationIDEName}
	if plugin != "" {
		config["extraFileExtensions"] = []map[string]any{{"extension": ".vue", "isMixedContent": true, "scriptKind": 7}}
	}
	if err := server.rpc.call(init, "configure", config, nil); err != nil {
		_ = command.Cancel()
		log, _, _ := logs.snapshot(0, 1200)
		return nil, fmt.Errorf("%w %s", err, strings.TrimSpace(log))
	}
	if err := server.rpc.call(init, "compilerOptionsForInferredProjects", map[string]any{
		"options": map[string]any{"allowJs": true, "allowSyntheticDefaultImports": true, "jsx": "preserve", "target": "ESNext",
			"module": "ESNext", "moduleResolution": "Bundler"},
	}, nil); err != nil {
		_ = command.Cancel()
		return nil, err
	}
	return server, nil
}

func (s *ideLanguageServer) syncFrontendTypeDocuments(ctx context.Context, root string, docs []lspDocument) error {
	if !s.rpc.tsserver {
		return s.syncDocuments(docs)
	}
	next := make(map[string]lspDocument, len(docs))
	var opened []map[string]any
	var changed []map[string]any
	var closed []string
	for _, doc := range docs {
		next[doc.uri] = doc
		path := filepath.ToSlash(lspURIPath(doc.uri))
		if prior, ok := s.documents[doc.uri]; !ok {
			file := map[string]any{"file": path, "fileContent": doc.source, "projectRootPath": filepath.ToSlash(root)}
			opened = append(opened, file)
		} else if prior.version != doc.version || prior.source != doc.source {
			end := lspPositionAt(prior.source, len(prior.source))
			changed = append(changed, map[string]any{
				"fileName": path, "textChanges": []map[string]any{{
					"start": map[string]int{"line": 1, "offset": 1}, "end": map[string]int{"line": end.Line + 1, "offset": end.Character + 1},
					"newText": doc.source,
				}},
			})
		}
	}
	for uri := range s.documents {
		if _, open := next[uri]; !open {
			closed = append(closed, filepath.ToSlash(lspURIPath(uri)))
		}
	}
	if len(opened)+len(changed)+len(closed) == 0 {
		return nil
	}
	if err := s.rpc.call(ctx, "updateOpen", map[string]any{"openFiles": opened, "changedFiles": changed, "closedFiles": closed}, nil); err != nil {
		return err
	}
	s.documents = next
	return nil
}
