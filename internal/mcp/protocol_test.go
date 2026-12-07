package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMCPStdioFixture(t *testing.T) {
	if os.Getenv("EDITORX_TEST_MCP_STDIO") != "1" {
		return
	}
	tools := []Tool{{Name: "echo", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	err := serveFixture(context.Background(), os.Stdin, os.Stdout, "test", tools, func(_ context.Context, call Call) (string, error) {
		return string(call.Arguments), nil
	})
	if err != nil {
		os.Exit(1)
	}
	if marker := os.Getenv("EDITORX_TEST_MCP_STDIO_CLOSED"); marker != "" {
		if err := os.WriteFile(marker, []byte("clean exit"), 0600); err != nil {
			os.Exit(1)
		}
	}
	os.Exit(0)
}

func TestMCPStdioClient(t *testing.T) {
	t.Setenv("EDITORX_TEST_MCP_STDIO", "1")
	marker := filepath.Join(t.TempDir(), "stdio-closed")
	t.Setenv("EDITORX_TEST_MCP_STDIO_CLOSED", marker)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	client, err := Stdio(ctx, os.Args[0], []string{"-test.run=^TestMCPStdioFixture$"})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.Initialize(ctx, "test"); err != nil {
		t.Fatal(err)
	}
	tools, err := client.ListTools(ctx)
	if err != nil || len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("tools=%v, err=%v", tools, err)
	}
	const arguments = `{"text":"中文"}`
	result, err := client.Call(ctx, Call{Name: "echo", Arguments: json.RawMessage(arguments)})
	if err != nil || result.IsError || len(result.Content) != 1 || result.Content[0].Text != arguments {
		t.Fatalf("result=%+v, err=%v", result, err)
	}
	client.Close()
	if value, err := os.ReadFile(marker); err != nil || string(value) != "clean exit" {
		t.Fatalf("stdio process did not exit cleanly after EOF: %q, %v", value, err)
	}
}

func TestMCPServerLifecycle(t *testing.T) {
	input := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}
{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":3,"method":"tools/list"}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"read"}}
`)
	var output bytes.Buffer
	err := serveFixture(t.Context(), input, &output, "test", []Tool{{Name: "read"}}, func(_ context.Context, call Call) (string, error) {
		return call.Name, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var replies []message
	decoder := json.NewDecoder(&output)
	for decoder.More() {
		var next message
		if err := decoder.Decode(&next); err != nil {
			t.Fatal(err)
		}
		replies = append(replies, next)
	}
	if len(replies) != 4 || replies[0].Error == nil || replies[0].Error.Code != -32002 ||
		!bytes.Contains(replies[1].Result, []byte("2025-06-18")) || !bytes.Contains(replies[2].Result, []byte(`"name":"read"`)) ||
		!bytes.Contains(replies[3].Result, []byte(`"text":"read"`)) {
		t.Fatalf("unexpected MCP replies: %+v", replies)
	}
}

func TestMCPStreamableHTTP(t *testing.T) {
	pong := make(chan struct{}, 1)
	handler := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" || r.Method == http.MethodPost && r.Header.Get("Accept") != "application/json, text/event-stream" {
			t.Errorf("unexpected MCP request headers")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodDelete {
			if r.Header.Get("Mcp-Session-Id") != "fixture-session" || r.Header.Get("Authorization") != "Bearer fixture" {
				t.Error("session cleanup did not retain authentication")
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var request message
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if request.Method != "initialize" && (r.Header.Get("Mcp-Session-Id") != "fixture-session" || r.Header.Get("MCP-Protocol-Version") != "2025-06-18") {
			t.Error("session headers or negotiated protocol were not retained")
		}
		reply := message{JSONRPC: "2.0", ID: request.ID}
		switch request.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "fixture-session")
			reply.Result = json.RawMessage(`{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}`)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
			return
		case "tools/list":
			if bytes.Contains(request.Params, []byte("next")) {
				reply.Result = json.RawMessage(`{"tools":[{"name":"second","inputSchema":{"type":"object"}}]}`)
			} else {
				reply.Result = json.RawMessage(`{"tools":[{"name":"first","inputSchema":{"type":"object"}}],"nextCursor":"next"}`)
			}
		case "":
			if string(request.ID) != `"server-ping"` || string(request.Result) != "{}" {
				t.Errorf("unexpected ping response: %+v", request)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			pong <- struct{}{}
			w.WriteHeader(http.StatusAccepted)
			return
		case "tools/call":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"id\":\"server-ping\",\"method\":\"ping\"}\n\n")
			w.(http.Flusher).Flush()
			select {
			case <-pong:
			case <-time.After(2 * time.Second):
				t.Error("client did not answer the server ping")
				return
			}
			reply.Result = json.RawMessage(`{"content":[{"type":"text","text":"from SSE"}]}`)
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", payload(reply))
			return
		default:
			t.Errorf("unexpected method %s", request.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reply)
	}))
	defer handler.Close()
	client := StreamableHTTP(handler.Client(), handler.URL, "fixture")
	defer client.Close()
	if err := client.Initialize(t.Context(), "test"); err != nil {
		t.Fatal(err)
	}
	tools, err := client.ListTools(t.Context())
	if err != nil || len(tools) != 2 || tools[1].Name != "second" {
		t.Fatalf("tools=%v, err=%v", tools, err)
	}
	result, err := client.Call(t.Context(), Call{Name: "second"})
	if err != nil || len(result.Content) != 1 || result.Content[0].Text != "from SSE" {
		t.Fatalf("result=%v, err=%v", result, err)
	}
}

func TestMCPHTTPResumeKeepsTheOriginalCall(t *testing.T) {
	var calls atomic.Int32
	requestID := make(chan json.RawMessage, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if r.Header.Get("Last-Event-ID") != "cursor-1" || r.Header.Get("Mcp-Session-Id") != "test-session" {
				t.Error("resume request omitted the event cursor or MCP session")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			reply := message{JSONRPC: "2.0", ID: <-requestID, Result: json.RawMessage(`{"content":[{"type":"text","text":"resumed"}]}`)}
			fmt.Fprintf(w, "data: %s\n\n", payload(reply))
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var request message
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch request.Method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Mcp-Session-Id", "test-session")
			_ = json.NewEncoder(w).Encode(message{JSONRPC: "2.0", ID: request.ID,
				Result: json.RawMessage(`{"protocolVersion":"2025-11-25","capabilities":{"tools":{}}}`)})
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/call":
			if calls.Add(1) != 1 {
				t.Error("client submitted the tool call again")
				w.WriteHeader(http.StatusConflict)
				return
			}
			requestID <- request.ID
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "id: cursor-1\ndata:\n\n")
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	client := StreamableHTTP(server.Client(), server.URL, "")
	defer client.Close()
	if err := client.Initialize(ctx, "test"); err != nil {
		t.Fatal(err)
	}
	reply, err := client.Call(ctx, Call{Name: "fixture"})
	if err != nil || calls.Load() != 1 || len(reply.Content) != 1 || reply.Content[0].Text != "resumed" {
		t.Fatalf("calls=%d reply=%+v error=%v", calls.Load(), reply, err)
	}
}

func TestMCPHTTPCancellationNotifiesServer(t *testing.T) {
	started := make(chan json.RawMessage, 1)
	cancelled := make(chan json.RawMessage, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request message
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch request.Method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(message{JSONRPC: "2.0", ID: request.ID,
				Result: json.RawMessage(`{"protocolVersion":"2025-11-25","capabilities":{"tools":{}}}`)})
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/call":
			started <- request.ID
			<-r.Context().Done()
		case "notifications/cancelled":
			var params struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			if err := json.Unmarshal(request.Params, &params); err != nil {
				t.Error(err)
			}
			cancelled <- params.RequestID
			w.WriteHeader(http.StatusAccepted)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	setup, done := context.WithTimeout(t.Context(), 5*time.Second)
	defer done()
	client := StreamableHTTP(server.Client(), server.URL, "")
	defer client.Close()
	if err := client.Initialize(setup, "test"); err != nil {
		t.Fatal(err)
	}
	request, cancel := context.WithCancel(setup)
	defer cancel()
	outcome := make(chan error, 1)
	go func() {
		_, err := client.Call(request, Call{Name: "fixture"})
		outcome <- err
	}()
	var id json.RawMessage
	select {
	case id = <-started:
	case <-setup.Done():
		t.Fatal("server did not receive tool request")
	}
	cancel()
	select {
	case err := <-outcome:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("call returned %v", err)
		}
	case <-setup.Done():
		t.Fatal("cancelled request did not return")
	}
	select {
	case got := <-cancelled:
		if !bytes.Equal(got, id) {
			t.Fatalf("cancelled request %s, expected %s", got, id)
		}
	case <-setup.Done():
		t.Fatal("server did not receive the cancellation")
	}
}

func serveFixture(ctx context.Context, input io.Reader, output io.Writer, version string, tools []Tool, call func(context.Context, Call) (string, error)) error {
	scan, encode := scanner(input), json.NewEncoder(output)
	initialized, ready := false, false
	for scan.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var request message
		response := message{JSONRPC: "2.0", ID: json.RawMessage("null")}
		if err := json.Unmarshal(scan.Bytes(), &request); err != nil {
			response.Error = &rpcError{Code: -32700, Message: "Invalid JSON"}
		} else {
			if len(request.ID) != 0 {
				response.ID = request.ID
			}
			switch {
			case request.JSONRPC != "2.0" || request.Method == "":
				response.Error = &rpcError{Code: -32600, Message: "Invalid request"}
			case len(request.ID) == 0:
				if initialized && request.Method == "notifications/initialized" {
					ready = true
				}
				continue
			case request.Method == "ping":
				response.Result = json.RawMessage("{}")
			case request.Method == "initialize" && !initialized:
				var options initializeRequest
				if err := json.Unmarshal(request.Params, &options); err != nil || options.ProtocolVersion == "" {
					response.Error = &rpcError{Code: -32602, Message: "Invalid initialization parameters"}
					break
				}
				if !protocolSupported(options.ProtocolVersion) {
					options.ProtocolVersion = ProtocolVersion
				}
				initialized = true
				response.Result = payload(initializeResult{
					ProtocolVersion: options.ProtocolVersion,
					Capabilities:    map[string]json.RawMessage{"tools": json.RawMessage("{}")},
					ServerInfo:      implementation{Name: "EditorX", Version: version},
				})
			case !ready:
				response.Error = &rpcError{Code: -32002, Message: "MCP session is not initialized"}
			case request.Method == "tools/list":
				response.Result = payload(toolPage{Tools: tools})
			case request.Method == "tools/call":
				var invocation Call
				if err := json.Unmarshal(request.Params, &invocation); err != nil || invocation.Name == "" {
					response.Error = &rpcError{Code: -32602, Message: "Invalid tool arguments"}
					break
				}
				if !slices.ContainsFunc(tools, func(tool Tool) bool { return tool.Name == invocation.Name }) {
					response.Error = &rpcError{Code: -32602, Message: "Unknown tool"}
					break
				}
				report, err := call(ctx, invocation)
				if err != nil {
					report = err.Error()
				}
				response.Result = payload(Result{Content: []Content{{Type: "text", Text: report}}, IsError: err != nil})
			default:
				response.Error = &rpcError{Code: -32601, Message: "Method not found"}
			}
		}
		if err := encode.Encode(response); err != nil {
			return err
		}
	}
	return scan.Err()
}
