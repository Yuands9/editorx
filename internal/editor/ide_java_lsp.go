package editor

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type lspPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}
type lspRange struct {
	Start lspPosition `json:"start"`
	End   lspPosition `json:"end"`
}
type lspEdit struct {
	Range   lspRange `json:"range"`
	NewText string   `json:"newText"`
}
type lspLocation struct {
	URI   string   `json:"uri"`
	Range lspRange `json:"range"`
}
type lspCompletionItem struct {
	Label      string    `json:"label"`
	InsertText string    `json:"insertText"`
	TextEdit   *lspEdit  `json:"textEdit"`
	Additional []lspEdit `json:"additionalTextEdits"`
}
type lspDocument struct {
	uri, source string
	version     uint64
}
type lspFolder struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

func lspFileURI(path string) string {
	plain := filepath.ToSlash(path)
	if strings.HasPrefix(plain, "//") {
		host, tail, _ := strings.Cut(plain[2:], "/")
		return (&url.URL{Scheme: "file", Host: host, Path: "/" + tail}).String()
	}
	if !strings.HasPrefix(plain, "/") {
		plain = "/" + plain
	}
	return (&url.URL{Scheme: "file", Path: plain}).String()
}

func lspURIPath(value string) string {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "file" {
		return ""
	}
	path := parsed.Path
	if parsed.Host != "" && parsed.Host != "localhost" {
		path = "//" + parsed.Host + path
	} else if len(path) > 2 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	path = filepath.FromSlash(path)
	if !filepath.IsAbs(path) {
		return ""
	}
	return filepath.Clean(path)
}

func lspPositionAt(value string, offset int) lspPosition {
	prefix := value[:min(max(offset, 0), len(value))]
	last := strings.LastIndexByte(prefix, '\n')
	pos := lspPosition{Line: strings.Count(prefix, "\n")}
	for _, r := range prefix[last+1:] {
		pos.Character++
		if r > 0xffff {
			pos.Character++
		}
	}
	return pos
}

func lspPositionOffset(value string, pos lspPosition) (int, bool) {
	if pos.Line < 0 || pos.Character < 0 {
		return 0, false
	}
	offset := 0
	for range pos.Line {
		end := strings.IndexByte(value[offset:], '\n')
		if end < 0 {
			return 0, false
		}
		offset += end + 1
	}
	for col := 0; col < pos.Character; {
		if offset == len(value) || value[offset] == '\n' || value[offset] == '\r' {
			return 0, false
		}
		r, length := utf8.DecodeRuneInString(value[offset:])
		col++
		if r > 0xffff {
			col++
		}
		if col > pos.Character {
			return 0, false
		}
		offset += length
	}
	return offset, true
}

type ideLanguageServer struct {
	language         string
	documentLanguage func(string) string
	rpc              *ideProtocol
	ready            chan struct{}
	once             sync.Once
	documents        map[string]lspDocument
	version          int
	exited           chan struct{}
}

func javaWorkspaceFolders(root string) []lspFolder {
	var projects []lspFolder
	if _, err := os.Stat(filepath.Join(root, "pom.xml")); err != nil {
		entries, _ := os.ReadDir(root)
		for _, entry := range entries {
			if entry.Type() != os.ModeDir || strings.HasPrefix(entry.Name(), ".") || len(projects) == 64 {
				continue
			}
			path := filepath.Join(root, entry.Name())
			if info, err := os.Stat(filepath.Join(path, "pom.xml")); err == nil && !info.IsDir() {
				projects = append(projects, lspFolder{lspFileURI(path), entry.Name()})
			}
		}
	}
	if len(projects) == 0 {
		projects = append(projects, lspFolder{lspFileURI(root), filepath.Base(root)})
	}
	return projects
}

func javaLSPConfiguration(p ideJavaSettings) map[string]any {
	var runtimes []map[string]any
	if p.ProjectJDK != "" {
		release, _ := os.ReadFile(filepath.Join(p.ProjectJDK, "release"))
		for _, line := range strings.Split(string(release), "\n") {
			if version, ok := strings.CutPrefix(line, "JAVA_VERSION="); ok {
				version = strings.TrimPrefix(strings.TrimSpace(version), "\"")
				major, _, _ := strings.Cut(strings.TrimPrefix(strings.Trim(version, "\""), "1."), ".")
				if major == "8" || major == "7" {
					major = "1." + major
				}
				runtimes = append(runtimes, map[string]any{"name": "JavaSE-" + major, "path": p.ProjectJDK, "default": true})
				break
			}
		}
	}
	return map[string]any{
		"configuration": map[string]any{
			"updateBuildConfiguration": "automatic",
			"maven":                    map[string]any{"userSettings": p.MavenSettings},
			"runtimes":                 runtimes,
		},
		"import": map[string]any{"generatesMetadataFilesAtProjectRoot": false,
			"maven":  map[string]bool{"enabled": true},
			"gradle": map[string]bool{"enabled": false}, "exclusions": []string{"**/.git/**", "**/target/**", "**/node_modules/**"}},
		"autobuild": map[string]bool{"enabled": false},
	}
}

func startJavaLanguageServer(ctx context.Context, directory, root string, settings ideJavaSettings) (*ideLanguageServer, error) {
	settings, java, err := settings.toolPaths(directory)
	if err != nil {
		return nil, err
	}
	launchers, _ := filepath.Glob(filepath.Join(settings.LanguageServer, "plugins", "org.eclipse.equinox.launcher_*.jar"))
	if len(launchers) == 0 {
		return nil, errors.New(uiText("未找到已解压的 Eclipse JDT LS 目录"))
	}
	configuration := filepath.Join(settings.LanguageServer, jdtConfiguration())
	if info, err := os.Stat(configuration); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("%s: %w", configuration, os.ErrNotExist)
	}
	fingerprint := sha256.Sum256([]byte(projectPathModeFor(root).key(root) + "\x00" + launchers[len(launchers)-1]))
	cache := ideIndexCacheDirectory(directory)
	if cache == "" {
		return nil, errors.New(uiText("无法取得 EditorX IDE 缓存目录"))
	}
	data := filepath.Join(cache, javaWorkspaceCacheDirectory, fmt.Sprintf("%x", fingerprint[:12]))
	if err := os.MkdirAll(data, 0700); err != nil {
		return nil, err
	}
	args := []string{"-Xms64m", "-Xmx1024m", "-XX:+UseSerialGC", "-Dfile.encoding=UTF-8",
		"-Declipse.application=org.eclipse.jdt.ls.core.id1", "-Dosgi.bundles.defaultStartLevel=4",
		"-Declipse.product=org.eclipse.jdt.ls.core.product", "-Dosgi.configuration.area=" + filepath.Join(data, "configuration"),
		"-Dosgi.sharedConfiguration.area=" + lspFileURI(configuration),
		"--add-modules=ALL-SYSTEM", "--add-opens", "java.base/java.util=ALL-UNNAMED", "--add-opens", "java.base/java.lang=ALL-UNNAMED"}
	if settings.MavenRepo != "" {
		args = append(args, "-Dmaven.repo.local="+settings.MavenRepo)
	}
	args = append(args, "-jar", launchers[len(launchers)-1], "-configuration", configuration, "-data", data)
	command := exec.CommandContext(ctx, java, args...)
	command.Dir = root
	command.Env = slices.DeleteFunc(os.Environ(), func(value string) bool {
		key, _, _ := strings.Cut(value, "=")
		return strings.EqualFold(key, "CLIENT_PORT") || strings.EqualFold(key, "CLIENT_HOST")
	})
	configureCustomTool(command)
	command.WaitDelay = 2 * time.Second
	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, err
	}
	logs := &ideBuildRun{}
	command.Stderr = logs
	if err := startEditorTool(command); err != nil {
		stdin.Close()
		stdout.Close()
		return nil, err
	}
	server := &ideLanguageServer{language: "java", rpc: newIDEProtocol(stdout, stdin, false), ready: make(chan struct{}), documents: make(map[string]lspDocument), exited: make(chan struct{})}
	folders := javaWorkspaceFolders(root)
	javaConfig := javaLSPConfiguration(settings)
	server.rpc.handle = func(method string, raw json.RawMessage) any {
		switch method {
		case "workspace/workspaceFolders":
			return folders
		case "workspace/configuration":
			var req struct {
				Items []struct {
					Section string `json:"section"`
				} `json:"items"`
			}
			_ = json.Unmarshal(raw, &req)
			result := make([]any, len(req.Items))
			for i, item := range req.Items {
				switch item.Section {
				case "":
					result[i] = map[string]any{"java": javaConfig}
				case "java":
					result[i] = javaConfig
				default:
					var value any = javaConfig
					for _, key := range strings.Split(strings.TrimPrefix(item.Section, "java."), ".") {
						values, _ := value.(map[string]any)
						value = values[key]
					}
					result[i] = value
				}
			}
			return result
		case "workspace/applyEdit":
			return map[string]bool{"applied": false}
		}
		return nil
	}
	server.rpc.event = func(method string, raw json.RawMessage) {
		if method != "language/status" {
			return
		}
		var message struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(raw, &message)
		if message.Type == "ServiceReady" {
			server.once.Do(func() { close(server.ready) })
		}
	}
	go func() {
		server.rpc.read()
		_ = stdin.Close()
		_ = waitEditorTool(command)
		close(server.exited)
	}()
	var bundles []string
	if settings.DebugBundle != "" {
		bundles = append(bundles, settings.DebugBundle)
	}
	capabilities := map[string]any{
		"workspace": map[string]bool{"workspaceFolders": true, "configuration": true},
		"textDocument": map[string]any{
			"synchronization": map[string]bool{"didSave": true},
			"completion":      map[string]any{"completionItem": map[string]bool{"snippetSupport": false}},
			"definition":      map[string]bool{"linkSupport": true},
		},
	}
	initCtx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	if err := server.rpc.call(initCtx, "initialize", map[string]any{
		"processId": os.Getpid(), "rootUri": lspFileURI(root), "workspaceFolders": folders, "capabilities": capabilities,
		"initializationOptions": map[string]any{"bundles": bundles, "workspaceFolders": folderURIs(folders),
			"settings": map[string]any{"java": javaConfig}, "extendedClientCapabilities": map[string]bool{"classFileContentsSupport": true}},
	}, nil); err != nil {
		_ = command.Cancel()
		log, _, _ := logs.snapshot(0, 2200)
		if strings.TrimSpace(log) != "" {
			return nil, fmt.Errorf("%w\n%s", err, log)
		}
		return nil, err
	}
	if err := server.rpc.notify("initialized", map[string]any{}); err != nil {
		_ = command.Cancel()
		return nil, err
	}
	return server, nil
}

func (s *ideLanguageServer) shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), 900*time.Millisecond)
	defer cancel()
	if s.rpc.call(ctx, "shutdown", nil, nil) == nil {
		_ = s.rpc.notify("exit", nil)
	}
	select {
	case <-s.exited:
	case <-ctx.Done():
	}
}

func folderURIs(folders []lspFolder) []string {
	result := make([]string, len(folders))
	for i, folder := range folders {
		result[i] = folder.URI
	}
	return result
}

func (s *ideLanguageServer) waitReady(ctx context.Context) error {
	select {
	case <-s.ready:
		return nil
	case <-s.rpc.done:
		if errors.Is(s.rpc.failure, io.EOF) {
			return errors.New(uiText("Java 语言服务已退出"))
		}
		return s.rpc.failure
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *ideLanguageServer) syncDocuments(docs []lspDocument) error {
	seen := make(map[string]bool, len(docs))
	for _, doc := range docs {
		seen[doc.uri] = true
		old, opened := s.documents[doc.uri]
		if opened && old.version == doc.version && old.source == doc.source {
			continue
		}
		s.version++
		if !opened {
			language := s.language
			if s.documentLanguage != nil {
				language = s.documentLanguage(doc.uri)
			}
			if err := s.rpc.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{
				"uri": doc.uri, "languageId": language, "text": doc.source, "version": s.version}}); err != nil {
				return err
			}
		} else {
			if err := s.rpc.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": doc.uri, "version": s.version},
				"contentChanges": []map[string]string{{"text": doc.source}}}); err != nil {
				return err
			}
		}
		s.documents[doc.uri] = doc
	}
	for uri := range s.documents {
		if seen[uri] {
			continue
		}
		if err := s.rpc.notify("textDocument/didClose", map[string]any{"textDocument": map[string]string{"uri": uri}}); err != nil {
			return err
		}
		delete(s.documents, uri)
	}
	return nil
}

func lspLocations(raw json.RawMessage) ([]lspLocation, error) {
	var result []lspLocation
	var entries []struct {
		lspLocation
		TargetURI string   `json:"targetUri"`
		Target    lspRange `json:"targetSelectionRange"`
	}
	if len(raw) > 0 && raw[0] == '{' {
		raw = append(append([]byte{'['}, raw...), ']')
	}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.TargetURI != "" {
			entry.lspLocation = lspLocation{entry.TargetURI, entry.Target}
		}
		if entry.URI != "" {
			result = append(result, entry.lspLocation)
		}
		if len(result) == 1000 {
			break
		}
	}
	return result, nil
}
