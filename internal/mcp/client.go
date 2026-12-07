package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	send           func(context.Context, message) (message, error)
	close          func()
	version        string
	nextID         uint64
	cancelInFlight bool
}

func Stdio(ctx context.Context, command string, args []string) (*Client, error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, command, args...)
	hideConsole(cmd)
	input, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		input.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		input.Close()
		output.Close()
		return nil, err
	}
	type readResult struct {
		response message
		err      error
	}
	incoming := make(chan readResult, 1)
	drain := make(chan struct{})
	go func() {
		defer close(incoming)
		scan := scanner(output)
		for scan.Scan() {
			var response message
			err := json.Unmarshal(scan.Bytes(), &response)
			select {
			case incoming <- readResult{response: response, err: err}:
			case <-drain:
			case <-ctx.Done():
				return
			}
		}
		if err := scan.Err(); err != nil {
			select {
			case incoming <- readResult{err: err}:
			case <-drain:
			case <-ctx.Done():
			}
		}
	}()
	write := func(wait context.Context, request message) error {
		written := make(chan error, 1)
		go func() { written <- json.NewEncoder(input).Encode(request) }()
		select {
		case err := <-written:
			return err
		case <-wait.Done():
			cancel()
			return wait.Err()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return &Client{
		send: func(wait context.Context, request message) (message, error) {
			if err := write(wait, request); err != nil || len(request.ID) == 0 {
				return message{}, err
			}
			for {
				select {
				case <-wait.Done():
					cancel()
					return message{}, wait.Err()
				case <-ctx.Done():
					return message{}, ctx.Err()
				case next, ok := <-incoming:
					if !ok {
						return message{}, io.EOF
					}
					if next.err != nil || next.response.JSONRPC != "2.0" {
						return message{}, errors.New("invalid MCP stdio message")
					}
					if next.response.Method != "" {
						if len(next.response.ID) != 0 {
							reply := replyToServer(next.response)
							if err := write(wait, reply); err != nil {
								return message{}, err
							}
						}
						continue
					}
					if bytes.Equal(next.response.ID, request.ID) {
						return next.response, nil
					}
				}
			}
		},
		close: func() {
			defer cancel()
			close(drain)
			input.Close()
			stopped := make(chan struct{})
			go func() {
				_ = cmd.Wait()
				close(stopped)
			}()
			timer := time.NewTimer(time.Second)
			defer timer.Stop()
			select {
			case <-stopped:
			case <-timer.C:
				cancel()
				output.Close()
				<-stopped
			}
		},
	}, nil
}

func replyToServer(request message) message {
	reply := message{JSONRPC: "2.0", ID: request.ID}
	if request.Method == "ping" {
		reply.Result = json.RawMessage("{}")
	} else {
		reply.Error = &rpcError{Code: -32601, Message: "Client method not supported"}
	}
	return reply
}

func StreamableHTTP(httpClient *http.Client, endpoint, token string) *Client {
	client := &Client{cancelInFlight: true}
	var session string
	exchange := func(ctx context.Context, method string, body io.Reader, accept, lastEventID string) (*http.Response, error) {
		query, err := http.NewRequestWithContext(ctx, method, endpoint, body)
		if err != nil {
			return nil, err
		}
		if body != nil {
			query.Header.Set("Content-Type", "application/json")
		}
		if accept != "" {
			query.Header.Set("Accept", accept)
		}
		if token != "" {
			query.Header.Set("Authorization", "Bearer "+token)
		}
		if client.version != "" {
			query.Header.Set("MCP-Protocol-Version", client.version)
		}
		if session != "" {
			query.Header.Set("Mcp-Session-Id", session)
		}
		if lastEventID != "" {
			query.Header.Set("Last-Event-ID", lastEventID)
		}
		response, err := httpClient.Do(query)
		if err != nil {
			return nil, errors.New("could not connect to the MCP endpoint")
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			response.Body.Close()
			return nil, fmt.Errorf("MCP endpoint returned HTTP %d", response.StatusCode)
		}
		return response, nil
	}
	const mcpAccept = "application/json, text/event-stream"
	post := func(ctx context.Context, request message) (*http.Response, error) {
		return exchange(ctx, http.MethodPost, bytes.NewReader(payload(request)), mcpAccept, "")
	}
	client.send = func(ctx context.Context, request message) (message, error) {
		response, err := post(ctx, request)
		if err != nil {
			return message{}, err
		}
		if request.Method == "initialize" {
			session = response.Header.Get("Mcp-Session-Id")
		}
		if len(request.ID) == 0 || request.Method == "" {
			response.Body.Close()
			return message{}, nil
		}
		if !strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
			defer response.Body.Close()
			var reply message
			err := json.NewDecoder(io.LimitReader(response.Body, maxMessageSize)).Decode(&reply)
			return reply, err
		}
		respond := func(request message) error {
			response, err := post(ctx, replyToServer(request))
			if err == nil {
				response.Body.Close()
			}
			return err
		}
		var cursor string
		for attempt := 0; ; attempt++ {
			reply, eventID, err := eventResponse(response.Body, request.ID, cursor, respond)
			response.Body.Close()
			cursor = eventID
			if !errors.Is(err, io.ErrUnexpectedEOF) || cursor == "" || ctx.Err() != nil || attempt == 2 {
				return reply, err
			}
			// Resume the existing stream without submitting the tool call again.
			response, err = exchange(ctx, http.MethodGet, nil, "text/event-stream", cursor)
			if err != nil {
				return message{}, err
			}
			if !strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
				response.Body.Close()
				return message{}, errors.New("invalid MCP resume response")
			}
		}
	}
	client.close = func() {
		if session == "" {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if response, err := exchange(ctx, http.MethodDelete, nil, "", ""); err == nil {
			response.Body.Close()
		}
	}
	return client
}

func eventResponse(body io.Reader, id json.RawMessage, cursor string, respond func(message) error) (message, string, error) {
	scan := scanner(io.LimitReader(body, maxMessageSize))
	var data strings.Builder
	var eventID string
	var hasEventID bool
	for scan.Scan() {
		line := scan.Text()
		switch {
		case strings.HasPrefix(line, "data:"):
			if data.Len() != 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(line[5:], " "))
		case strings.HasPrefix(line, "id:"):
			value := strings.TrimPrefix(line[3:], " ")
			if !strings.ContainsRune(value, 0) {
				eventID, hasEventID = value, true
			}
		case line == "":
			if hasEventID {
				cursor, hasEventID = eventID, false
			}
			if data.Len() == 0 {
				continue
			}
			var reply message
			if err := json.Unmarshal([]byte(data.String()), &reply); err != nil || reply.JSONRPC != "2.0" {
				return message{}, cursor, errors.New("invalid MCP event")
			}
			data.Reset()
			if reply.Method != "" && len(reply.ID) != 0 {
				if err := respond(reply); err != nil {
					return message{}, cursor, err
				}
			} else if reply.Method == "" && bytes.Equal(reply.ID, id) {
				return reply, cursor, nil
			}
		}
	}
	if err := scan.Err(); err != nil {
		return message{}, cursor, err
	}
	return message{}, cursor, io.ErrUnexpectedEOF
}

func (client *Client) Close() {
	if client.close != nil {
		client.close()
		client.close = nil
	}
}

func (client *Client) request(ctx context.Context, method string, params, result any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	client.nextID++
	id := json.RawMessage(strconv.FormatUint(client.nextID, 10))
	reply, err := client.send(ctx, message{JSONRPC: "2.0", ID: id, Method: method, Params: payload(params)})
	if err != nil {
		if client.cancelInFlight && method != "initialize" && ctx.Err() != nil {
			notifyContext, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_, _ = client.send(notifyContext, message{
				JSONRPC: "2.0", Method: "notifications/cancelled",
				Params: payload(struct {
					RequestID json.RawMessage `json:"requestId"`
				}{RequestID: id}),
			})
			return ctx.Err()
		}
		return err
	}
	if reply.JSONRPC != "2.0" || !bytes.Equal(reply.ID, id) {
		return errors.New("MCP response does not match its request")
	}
	if reply.Error != nil {
		return fmt.Errorf("MCP error %d: %s", reply.Error.Code, reply.Error.Message)
	}
	return json.Unmarshal(reply.Result, result)
}

func (client *Client) Initialize(ctx context.Context, version string) error {
	var result initializeResult
	err := client.request(ctx, "initialize", initializeRequest{
		ProtocolVersion: ProtocolVersion,
		Capabilities:    map[string]any{},
		ClientInfo:      implementation{Name: "EditorX", Version: version},
	}, &result)
	if err != nil {
		return err
	}
	if !protocolSupported(result.ProtocolVersion) {
		return fmt.Errorf("unsupported MCP version %q", result.ProtocolVersion)
	}
	if _, ok := result.Capabilities["tools"]; !ok {
		return errors.New("MCP server does not provide tools")
	}
	client.version = result.ProtocolVersion
	_, err = client.send(ctx, message{JSONRPC: "2.0", Method: "notifications/initialized"})
	return err
}

func (client *Client) ListTools(ctx context.Context) ([]Tool, error) {
	var cursor string
	var tools []Tool
	for range 8 {
		var page toolPage
		params := struct {
			Cursor string `json:"cursor,omitempty"`
		}{Cursor: cursor}
		if err := client.request(ctx, "tools/list", params, &page); err != nil {
			return nil, err
		}
		tools = append(tools, page.Tools...)
		if page.NextCursor == "" {
			return tools, nil
		}
		if page.NextCursor == cursor {
			break
		}
		cursor = page.NextCursor
	}
	return nil, errors.New("MCP tool list exceeded the pagination limit")
}

func (client *Client) Call(ctx context.Context, call Call) (Result, error) {
	var result Result
	err := client.request(ctx, "tools/call", call, &result)
	return result, err
}
