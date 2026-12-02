package editor

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vivaui/viva/keymap"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/codeeditor"
)

const ideHTTPBodyLimit = 2 << 20

var ideHTTPRequestLine = regexp.MustCompile(`^(GET|HEAD|POST|PUT|PATCH|DELETE|OPTIONS|CONNECT|TRACE)\s+((?:\{\{\s*[[:alnum:]_.-]+\s*\}\}|[^\s])+)(?:\s+HTTP/[0-9.]+)?$`)
var ideHTTPVariable = regexp.MustCompile(`\{\{\s*([[:alnum:]_.-]+)\s*\}\}`)

type ideHTTPBlock struct {
	method, address, body string
	headers               [][2]string
	variables             map[string]string
}

type ideHTTPResponse struct {
	status, body, headers string
	requestLabel          string
	elapsed               time.Duration
	truncated             bool
}

const ideHTTPResponseHistoryLimit = 5
const ideHTTPResponseHistoryBytes = 8 << 20

type ideHTTPRun struct {
	response ideHTTPResponse
	at       time.Time
	label    string
}

type ideHTTPComparison struct {
	open          bool
	older, newest ideHTTPRun
	job           *ui.EffectState[components.CodeDiffResult, int]
	diff          codeeditor.Diff
}

type ideHTTPDocument struct {
	project, envRoot, environment, problem string
	environments                           []string
	envVersion                             uint64
	envCatalog                             *projectFileCatalog
	envProblem                             string
	envJob                                 *ui.EffectState[[]string, int]
	job                                    *ui.EffectState[ideHTTPResponse, int]
	response                               ideHTTPResponse
	runs                                   []ideHTTPRun
	runIndex                               int
	comparison                             *ideHTTPComparison
	output, find                           ui.Field
	showHeaders, searching, cancelled      bool
	lastFind                               string
	findOffset                             int
}

func httpDocumentTab(tab *editorTab) bool {
	return tab != nil && tab.protection == nil && tab.largeText == nil && !tab.readOnlyPreview() &&
		strings.EqualFold(filepath.Ext(firstRuntimePath(tab.doc.path, tab.title())), ".http")
}

func parseIDEHTTPBlock(source string, caretLine int) (ideHTTPBlock, error) {
	if len(source) > ideHTTPBodyLimit {
		return ideHTTPBlock{}, errors.New(uiText("HTTP 请求文件不能超过 2 MiB"))
	}
	lines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")
	caretLine = max(0, min(caretLine, len(lines)-1))
	start, end := 0, len(lines)
	for index, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "###") {
			if index <= caretLine {
				start = index + 1
			} else {
				end = index
				break
			}
		}
	}
	var request ideHTTPBlock
	request.variables = make(map[string]string)
	// The preamble and the selected request can each declare variables.
	for _, line := range lines[:start] {
		line = strings.TrimSpace(line)
		if ideHTTPRequestLine.MatchString(line) {
			break
		}
		if name, value, ok := strings.Cut(line, "="); ok && strings.HasPrefix(name, "@") {
			request.variables[strings.TrimSpace(name[1:])] = strings.TrimSpace(value)
		}
	}
	for index := start; index < end; index++ {
		line := strings.TrimSpace(lines[index])
		if name, value, ok := strings.Cut(line, "="); ok && strings.HasPrefix(name, "@") {
			request.variables[strings.TrimSpace(name[1:])] = strings.TrimSpace(value)
			continue
		}
		match := ideHTTPRequestLine.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		request.method, request.address = match[1], match[2]
		inBody := false
		var body []string
		for _, line := range lines[index+1 : end] {
			value := strings.TrimSpace(line)
			if inBody {
				body = append(body, line)
				continue
			}
			if value == "" {
				inBody = true
				continue
			}
			if strings.HasPrefix(value, "#") || strings.HasPrefix(value, "//") {
				continue
			}
			name, header, ok := strings.Cut(line, ":")
			if !ok || strings.TrimSpace(name) == "" {
				return ideHTTPBlock{}, errors.New(uiText("HTTP 请求头格式无效"))
			}
			request.headers = append(request.headers, [2]string{strings.TrimSpace(name), strings.TrimSpace(header)})
		}
		request.body = strings.Join(body, "\n")
		return request, nil
	}
	return ideHTTPBlock{}, errors.New(uiText("光标所在位置没有 HTTP 请求"))
}

func ideHTTPEnvironment(root string, private bool) (map[string]map[string]json.RawMessage, error) {
	if root == "" {
		return nil, nil
	}
	name := "http-client.env.json"
	if private {
		name = "http-client.private.env.json"
	}
	data, err := readTextAsset(filepath.Join(root, name), 256<<10)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var values map[string]map[string]json.RawMessage
	if err != nil || json.Unmarshal(data, &values) != nil {
		return nil, fmt.Errorf(uiText("无法读取 HTTP 环境文件 %s"), name)
	}
	return values, nil
}

func ideHTTPEnvironments(root string) ([]string, error) {
	names := make(map[string]bool)
	for _, private := range []bool{false, true} {
		values, err := ideHTTPEnvironment(root, private)
		if err != nil {
			return nil, err
		}
		for name := range values {
			if name != "" {
				names[name] = true
			}
		}
	}
	result := make([]string, 0, len(names)+1)
	for name := range names {
		result = append(result, name)
	}
	slices.Sort(result)
	return append([]string{""}, result...), nil
}

func ideHTTPSubstitute(value string, variables map[string]string) (string, error) {
	var result strings.Builder
	start := 0
	for _, match := range ideHTTPVariable.FindAllStringSubmatchIndex(value, -1) {
		name := value[match[2]:match[3]]
		replacement, ok := variables[name]
		if !ok {
			return "", fmt.Errorf(uiText("HTTP 变量未定义 · %s"), name)
		}
		if result.Len()+match[0]-start+len(replacement) > ideHTTPBodyLimit {
			return "", errors.New(uiText("HTTP 请求变量展开后过大"))
		}
		result.WriteString(value[start:match[0]])
		result.WriteString(replacement)
		start = match[1]
	}
	if result.Len()+len(value)-start > ideHTTPBodyLimit {
		return "", errors.New(uiText("HTTP 请求变量展开后过大"))
	}
	result.WriteString(value[start:])
	return result.String(), nil
}

func executeIDEHTTP(ctx context.Context, client *http.Client, block ideHTTPBlock, root, environment string) (ideHTTPResponse, error) {
	var result ideHTTPResponse
	if environment != "" {
		found := false
		for _, private := range []bool{false, true} {
			env, err := ideHTTPEnvironment(root, private)
			if err != nil {
				return result, err
			}
			values, ok := env[environment]
			found = found || ok
			for name, raw := range values {
				var value string
				if json.Unmarshal(raw, &value) != nil {
					value = string(raw)
				}
				block.variables[name] = value
			}
		}
		if !found {
			return result, errors.New(uiText("所选 HTTP 环境已不存在"))
		}
	}
	address, err := ideHTTPSubstitute(block.address, block.variables)
	if err != nil {
		return result, err
	}
	body, err := ideHTTPSubstitute(block.body, block.variables)
	if err != nil {
		return result, err
	}
	request, err := http.NewRequestWithContext(ctx, block.method, address, strings.NewReader(body))
	if err != nil || request.URL.Host == "" || request.URL.User != nil || (request.URL.Scheme != "http" && request.URL.Scheme != "https") {
		return result, errors.New(uiText("请输入有效的 HTTP 或 HTTPS 地址"))
	}
	for _, header := range block.headers {
		value, err := ideHTTPSubstitute(header[1], block.variables)
		if err != nil {
			return result, err
		}
		if strings.ContainsAny(value, "\r\n\x00") {
			return result, errors.New(uiText("HTTP 请求头不能包含换行"))
		}
		if strings.EqualFold(header[0], "Host") {
			request.Host = value
		} else {
			request.Header.Add(header[0], value)
		}
	}
	start := time.Now()
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		return result, ideHTTPRequestError(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, ideHTTPBodyLimit+1))
	if err != nil {
		var timeout net.Error
		if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
			return result, ideHTTPRequestError(err)
		}
		return result, errors.New(uiText("无法读取 HTTP 响应"))
	}
	var headers bytes.Buffer
	_ = response.Header.Write(&headers)
	result.headers = strings.ReplaceAll(headers.String(), "\r\n", "\n")
	result.status, result.elapsed = response.Status, time.Since(start)
	result.truncated = len(data) > ideHTTPBodyLimit
	data = data[:min(len(data), ideHTTPBodyLimit)]
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		result.body = uiText("响应是二进制内容")
		return result, nil
	}
	if !result.truncated && len(data) <= 128<<10 && json.Valid(data) {
		// Limit indentation growth for deeply nested responses.
		depth, withinString, escaped := 0, false, false
		bounded := true
		for _, ch := range data {
			switch {
			case escaped:
				escaped = false
			case withinString && ch == '\\':
				escaped = true
			case ch == '"':
				withinString = !withinString
			case !withinString && (ch == '{' || ch == '['):
				depth++
				bounded = bounded && depth <= 32
			case !withinString && (ch == '}' || ch == ']'):
				depth--
			}
		}
		var pretty bytes.Buffer
		if bounded && json.Indent(&pretty, data, "", "  ") == nil && pretty.Len() <= ideHTTPBodyLimit {
			data = pretty.Bytes()
		}
	}
	result.body = string(data)
	return result, nil
}

func ideHTTPRequestError(err error) error {
	var timeout net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
		return errors.New(uiText("HTTP 请求超时"))
	}
	var verification *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	if errors.As(err, &verification) || errors.As(err, &unknown) || errors.As(err, &hostname) || errors.As(err, &invalid) {
		return errors.New(uiText("HTTPS 证书校验失败"))
	}
	return errors.New(uiText("HTTP 连接失败，请检查地址、网络或代理"))
}

func (d *ideHTTPDocument) displayResponse(headers bool) {
	d.showHeaders = headers
	d.lastFind, d.findOffset = "", -1
	d.output = ui.Field{ReadOnly: true}
	content := d.response.body
	if headers {
		content = d.response.headers
	}
	d.output.SetText(content)
}

func (d *ideHTTPDocument) findResponse(backward bool) {
	query := d.find.Text()
	if query == "" {
		return
	}
	body := d.response.body
	if query != d.lastFind {
		d.lastFind, d.findOffset = query, -1
	}
	next := -1
	if backward {
		if d.findOffset >= 0 {
			next = strings.LastIndex(body[:d.findOffset], query)
		}
		if next == -1 {
			next = strings.LastIndex(body, query)
		}
	} else {
		start := 0
		if d.findOffset >= 0 {
			start = d.findOffset + len(query)
		}
		if occurrence := strings.Index(body[start:], query); occurrence >= 0 {
			next = start + occurrence
		} else {
			next = strings.Index(body, query)
		}
	}
	d.findOffset = next
	if next >= 0 {
		editor := d.output.GetEditor()
		if editor != nil {
			editor.SetSelection(text.Range{Start: editor.RuneIndex(next), End: editor.RuneIndex(next + len(query))})
		}
	}
}

var ideHTTPClient = func() *http.Client {
	transport := linkedFileHTTP.Transport.(*http.Transport).Clone()
	transport.MaxResponseHeaderBytes = 256 << 10
	systemProxy := transport.Proxy
	transport.Proxy = func(request *http.Request) (*url.URL, error) {
		host := request.URL.Hostname()
		if strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback() {
			return nil, nil
		}
		return systemProxy(request)
	}
	return &http.Client{Transport: transport, Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}()

func (m *editorApp) updateIDEHTTPRequests(c ui.C) {
	for _, tab := range m.tabs {
		d := &tab.httpRequest
		if d.job == nil {
			continue
		}
		ui.Effect(c, d.job, 0)
		if response, err, done := d.job.Take(); done {
			d.job = nil
			if err != nil {
				d.problem = err.Error()
				continue
			}
			d.rememberResponse(response, time.Now())
		}
	}
}

func (m *editorApp) runIDEHTTP(tab *editorTab, root string) {
	d := &tab.httpRequest
	if d.job != nil || tab.source.text.CompositionActive() {
		return
	}
	editor := tab.source.text
	source := editor.CommittedString()
	line := lspPositionAt(source, editor.ByteOffset(editor.Caret())).Line
	selected := d.environment
	d.problem, d.cancelled, d.runIndex, d.response = "", false, -1, ideHTTPResponse{}
	d.displayResponse(d.showHeaders)
	d.job = ui.NewEffect[ideHTTPResponse, int](func(ctx context.Context) (ideHTTPResponse, error) {
		request, err := parseIDEHTTPBlock(source, line)
		if err != nil {
			return ideHTTPResponse{}, err
		}
		response, err := executeIDEHTTP(ctx, ideHTTPClient, request, root, selected)
		response.requestLabel = request.method + " · " + fmt.Sprintf(uiText("第 %d 行"), line+1)
		return response, err
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) ideHTTPDocumentView(c ui.C, tab *editorTab, blocked bool) {
	d := &tab.httpRequest
	root := m.projectRoot(tab.doc.path)
	if tab.doc.path == "" && d.project != "" {
		root = d.project
	}
	if root == "" {
		if tab.doc.path != "" {
			root = filepath.Dir(tab.doc.path)
		} else {
			root = m.currentToolbarProject()
		}
	}
	catalog := m.watchedProjectCatalog(root)
	var version uint64
	if catalog != nil {
		version = catalog.version.Load()
	}
	if root != d.envRoot {
		d.envRoot, d.environment, d.environments, d.envJob = root, "", nil, nil
	}
	if d.envCatalog != catalog || d.envVersion != version || d.environments == nil && d.envJob == nil {
		d.envCatalog, d.envVersion = catalog, version
		d.envJob = ui.NewEffect[[]string, int](func(context.Context) ([]string, error) { return ideHTTPEnvironments(root) })
	}
	if d.envJob != nil {
		ui.Effect(c.Part("http-environments"), d.envJob, 0)
		if environments, err, done := d.envJob.Take(); done {
			d.envJob = nil
			d.environments, d.envProblem = environments, ""
			if err != nil {
				d.environments = []string{""}
				d.envProblem = err.Error()
			}
			if !slices.Contains(d.environments, d.environment) {
				d.environment = ""
			}
		}
	}
	ui.Row(c.Part("http-tools")).FillWidth().Height(36).Shrink(0).PadX(6).Gap(7).Items(ui.Center).Children(func() {
		if ui.Button(c.Part("run"), uiText("运行当前请求")).Icon(runTaskIcon).Secondary().Height(28).Tooltip("Ctrl+Enter").Disabled(blocked || d.job != nil).Clicked() {
			m.runIDEHTTP(tab, root)
		}
		if len(d.environments) > 1 {
			ui.Select(c.Part("environment"), &d.environment, d.environments, func(name string) string {
				if name == "" {
					return uiText("文件变量")
				}
				return name
			}).Label(uiText("HTTP 环境")).Width(140).Height(28).Disabled(blocked || d.job != nil)
		}
		if ui.Button(c.Part("reload-env"), uiText("刷新 HTTP 环境")).Icon(refreshIcon).IconOnly().Ghost().Size(28, 28).
			Disabled(blocked || d.job != nil || d.envJob != nil).Clicked() {
			d.environments = nil
		}
		ui.Slot(c).Grow(1)
		if d.job != nil && ui.Button(c.Part("cancel"), uiText("取消请求")).Ghost().Height(28).Disabled(blocked).Clicked() {
			c.After(func() { d.job, d.cancelled = nil, true })
		}
	})
	ui.Row(c.Part("http-split")).FillWidth().Grow(1).MinHeight(0).Children(func() {
		source := ui.Column(c.Part("source")).FillHeight().Grow(1).MinWidth(0).Clip()
		source.Children(func() {
			editor := m.sourceEditor(c, tab, blocked).Fill()
			if !blocked && d.job == nil && editor.Shortcut(keymap.Primary, "enter") {
				c.After(func() { m.runIDEHTTP(tab, root) })
			}
		})
		if d.job == nil && !d.cancelled && d.problem == "" && d.envProblem == "" && d.response.status == "" {
			return
		}
		ui.Column(c.Part("response")).FillHeight().Grow(0.8).MinWidth(0).Pad(8).Gap(5).Children(func() {
			ui.Row(c.Part("status")).FillWidth().Gap(5).Items(ui.Center).Children(func() {
				label := d.response.status
				switch {
				case d.job != nil:
					label = uiText("正在发送 HTTP 请求…")
				case d.cancelled:
					label = uiText("HTTP 请求已取消")
				case label != "":
					label += " · " + d.response.elapsed.Round(time.Millisecond).String()
				}
				ui.Text(c, label).Bold().Grow(1).MinWidth(0).Ellipsis()
				if d.output.Text() != "" && ui.Button(c.Part("copy"), uiText("复制响应")).Ghost().Height(24).Disabled(blocked).Clicked() {
					c.After(func() {
						if err := app.SetClipboardText(d.output.Text()); err != nil {
							m.fail(err)
						}
					})
				}
			})
			if d.envProblem != "" {
				ui.Wrap(c, d.envProblem).Color(m.theme.Danger).FillWidth()
			}
			if d.problem != "" {
				ui.Wrap(c, d.problem).Color(m.theme.Danger).FillWidth()
			}
			if len(d.runs) > 1 || d.runIndex < 0 && len(d.runs) > 0 {
				ui.Row(c.Part("history")).FillWidth().Items(ui.Center).Gap(5).Children(func() {
					choices := make([]int, len(d.runs))
					for i := range choices {
						choices[i] = i
					}
					if ui.Select(c.Part("run"), &d.runIndex, choices, func(index int) string {
						run := d.runs[index]
						return run.at.Format("15:04:05") + " · " + run.label + " · " + run.response.status
					}).Label(uiText("响应记录")).Grow(1).MinWidth(0).Height(26).Disabled(blocked).Changed() {
						d.response = d.runs[d.runIndex].response
						d.displayResponse(d.showHeaders)
					}
					if ui.Button(c.Part("compare"), uiText("与最新响应对比")).Icon(historyCompareIcon).Ghost().Height(26).
						Disabled(blocked || d.runIndex <= 0).Clicked() {
						c.After(d.compareResponse)
					}
				})
			}
			if d.response.status == "" {
				return
			}
			ui.Row(c.Part("response-tools")).FillWidth().Gap(4).Children(func() {
				for _, view := range []struct {
					label   string
					headers bool
				}{{"响应正文", false}, {"响应头", true}} {
					button := ui.Button(c.Key(view.label), uiText(view.label)).Ghost().Height(24).Disabled(blocked)
					if d.showHeaders == view.headers {
						button.Secondary()
					}
					if button.Clicked() {
						d.displayResponse(view.headers)
					}
				}
				if !d.showHeaders && ui.Button(c.Part("find"), uiText("查找响应")).Icon(searchIcon).IconOnly().
					Ghost().Size(26, 24).Disabled(blocked).Clicked() {
					d.searching = !d.searching
				}
			})
			if d.searching && !d.showHeaders {
				ui.Row(c.Part("find-bar")).FillWidth().Gap(4).Children(func() {
					input := ui.TextField(c.Part("query"), &d.find, uiText("查找响应"), uiText("查找正文")).Grow(1).MinWidth(0).Height(26).Disabled(blocked)
					if ui.Button(c.Part("previous"), uiText("上一个")).Ghost().Height(26).Disabled(blocked || d.find.Text() == "").Clicked() {
						d.findResponse(true)
					}
					if ui.Button(c.Part("next"), uiText("下一个")).Ghost().Height(26).Disabled(blocked || d.find.Text() == "").Clicked() || input.Submitted() {
						d.findResponse(false)
					}
				})
				if d.find.Text() != "" && d.lastFind == d.find.Text() && d.findOffset < 0 {
					ui.Text(c, uiText("未找到匹配内容")).Muted().FontSize(11)
				}
			}
			if d.response.truncated && !d.showHeaders {
				ui.Text(c, uiText("仅显示响应的前 2 MiB")).Muted().FontSize(11)
			}
			ui.TextArea(c.Part("body"), &d.output, uiText("HTTP 响应"), "").FillWidth().Grow(1).MinHeight(0)
		})
	})
	m.ideHTTPComparisonModal(c.Part("compare-modal"), d)
}

func (d *ideHTTPDocument) rememberResponse(response ideHTTPResponse, now time.Time) {
	d.runs = append([]ideHTTPRun{{response, now, response.requestLabel}}, d.runs...)
	bytes := 0
	for index, run := range d.runs {
		bytes += len(run.response.body) + len(run.response.headers)
		if index >= ideHTTPResponseHistoryLimit || index > 0 && bytes > ideHTTPResponseHistoryBytes {
			clear(d.runs[index:])
			d.runs = d.runs[:index]
			break
		}
	}
	d.runIndex, d.response = 0, response
	d.displayResponse(d.showHeaders)
}

func (d *ideHTTPDocument) compareResponse() {
	if d.runIndex < 1 || d.runIndex >= len(d.runs) {
		return
	}
	older, newest := d.runs[d.runIndex], d.runs[0]
	state := &ideHTTPComparison{open: true, older: older, newest: newest}
	state.job = ui.NewEffect[components.CodeDiffResult, int](func(ctx context.Context) (components.CodeDiffResult, error) {
		if err := ctx.Err(); err != nil {
			return components.CodeDiffResult{}, err
		}
		return components.DiffCodeLines(older.response.body, newest.response.body), ctx.Err()
	})
	d.comparison = state
}

func (m *editorApp) ideHTTPComparisonModal(c ui.C, d *ideHTTPDocument) {
	state := d.comparison
	if state == nil {
		return
	}
	var result components.CodeDiffResult
	if state.job != nil {
		ui.Effect(c.Part("diff"), state.job, 0)
		if compared, err, done := state.job.Take(); done {
			state.job = nil
			if err != nil {
				d.comparison = nil
				return
			}
			state.diff.Snapshot.Result = compared
		}
	}
	result = state.diff.Snapshot.Result
	label := func(run ideHTTPRun) string {
		return run.at.Format("15:04:05") + " · " + run.response.status + " · " + run.response.elapsed.Round(time.Millisecond).String()
	}
	close := func() { d.comparison = nil }
	if ui.ModalWith(c, &state.open, uiText("HTTP 响应对比"), ui.ModalSpec{Width: min(930, c.Bounds().Width-32)}, func() {
		ui.Column(c).FillWidth().Gap(7).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, uiText("历史响应")+" · "+label(state.older)).Grow(1).MinWidth(0).Ellipsis()
				ui.Text(c, uiText("最新响应")+" · "+label(state.newest)).Grow(1).MinWidth(0).Ellipsis()
			})
			if state.job != nil {
				ui.Text(c, uiText("正在比较响应…")).Muted()
				return
			}
			if state.older.response.truncated || state.newest.response.truncated {
				ui.Text(c, uiText("仅显示响应的前 2 MiB")).Muted().FontSize(11)
			}
			state.diff.Snapshot = components.CodeDiffSnapshot{Result: result, ReadOnly: true, CenterGutters: true,
				FontSize: 13, TabWidth: m.editorPrefs.TabWidth, MonoFace: gfx.MonoFamily(m.editorPrefs.FontFamily),
				VerticalScrollbarID: gfx.Item(1), HorizontalScrollbarID: gfx.Item(2)}
			codeeditor.DiffView(c.Part("body"), uiText("响应正文差异"), &state.diff).FillWidth().Height(min(455, c.Bounds().Height*0.60))
		})
	}, func() {
		if ui.Button(c, uiText("关闭")).Ghost().Clicked() {
			c.After(close)
		}
	}) {
		close()
	}
}
