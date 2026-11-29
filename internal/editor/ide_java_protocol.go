package editor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
)

const idePacketLimit = 16 << 20

func readIDEPacket(input *bufio.Reader) ([]byte, error) {
	size := -1
	for header := 0; header < 16; header++ {
		line, err := input.ReadSlice('\n')
		if err != nil {
			return nil, err
		}
		value := strings.TrimSpace(string(line))
		if value == "" {
			if size <= 0 || size > idePacketLimit {
				return nil, errors.New("invalid IDE protocol message size")
			}
			body := make([]byte, size)
			_, err = io.ReadFull(input, body)
			return body, err
		}
		name, value, ok := strings.Cut(value, ":")
		if ok && strings.EqualFold(name, "Content-Length") {
			if size != -1 {
				return nil, errors.New("duplicate IDE protocol message size")
			}
			size, err = strconv.Atoi(strings.TrimSpace(value))
			if err != nil {
				return nil, err
			}
		}
	}
	return nil, errors.New("too many IDE protocol headers")
}

func writeIDEPacket(output io.Writer, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(body) > idePacketLimit {
		return errors.New("IDE protocol message exceeds 16 MiB")
	}
	if _, err := fmt.Fprintf(output, "Content-Length: %d\r\n\r\n", len(body)); err != nil {
		return err
	}
	_, err = output.Write(body)
	return err
}

type ideProtocolResponse struct {
	body json.RawMessage
	err  error
}

type ideProtocol struct {
	input    *bufio.Reader
	output   io.Writer
	dap      bool
	tsserver bool
	mu       sync.Mutex
	writeMu  sync.Mutex
	next     int
	pending  map[int]chan ideProtocolResponse
	done     chan struct{}
	event    func(string, json.RawMessage)
	handle   func(string, json.RawMessage) any
	reverse  func(string, json.RawMessage) bool
	failure  error
}

func newIDEProtocol(in io.Reader, out io.Writer, dap bool) *ideProtocol {
	return &ideProtocol{input: bufio.NewReader(in), output: out, dap: dap, pending: make(map[int]chan ideProtocolResponse), done: make(chan struct{})}
}

func (p *ideProtocol) write(value any) error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	if !p.tsserver {
		return writeIDEPacket(p.output, value)
	}
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(body) > idePacketLimit {
		return errors.New("IDE protocol message exceeds 16 MiB")
	}
	_, err = p.output.Write(append(body, '\n'))
	return err
}

func (p *ideProtocol) call(ctx context.Context, method string, params, result any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	p.next++
	id := p.next
	response := make(chan ideProtocolResponse, 1)
	p.pending[id] = response
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
	}()
	var message map[string]any
	if p.dap || p.tsserver {
		message = map[string]any{"seq": id, "type": "request", "command": method, "arguments": params}
	} else {
		message = map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
	}
	if err := p.write(message); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		if !p.dap && !p.tsserver {
			_ = p.notify("$/cancelRequest", map[string]int{"id": id})
		}
		return ctx.Err()
	case <-p.done:
		return p.failure
	case reply := <-response:
		if reply.err != nil || result == nil || p.tsserver && len(reply.body) == 0 {
			return reply.err
		}
		return json.Unmarshal(reply.body, result)
	}
}

func (p *ideProtocol) notify(method string, params any) error {
	return p.write(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (p *ideProtocol) read() {
	defer close(p.done)
	for {
		if p.tsserver {
			// tsserver counts one byte for the trailing newline, including on Windows.
			if next, err := p.input.Peek(1); err == nil && next[0] == '\n' {
				_, _ = p.input.Discard(1)
			}
		}
		raw, err := readIDEPacket(p.input)
		if err != nil {
			p.failure = err
			return
		}
		var message struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
			Type       string          `json:"type"`
			Seq        int             `json:"seq"`
			RequestSeq int             `json:"request_seq"`
			Event      string          `json:"event"`
			Command    string          `json:"command"`
			Success    bool            `json:"success"`
			Message    string          `json:"message"`
			Body       json.RawMessage `json:"body"`
			Arguments  json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(raw, &message); err != nil {
			p.failure = err
			return
		}
		if p.dap || p.tsserver {
			switch message.Type {
			case "event":
				if p.event != nil {
					p.event(message.Event, message.Body)
				}
			case "response":
				var err error
				if !message.Success && !(p.tsserver && message.Message == "No content available.") {
					err = fmt.Errorf("%s: %s", message.Command, message.Message)
				}
				p.deliver(message.RequestSeq, ideProtocolResponse{message.Body, err})
			case "request":
				p.mu.Lock()
				p.next++
				id := p.next
				p.mu.Unlock()
				response := map[string]any{"seq": id, "type": "response", "request_seq": message.Seq, "command": message.Command}
				response["success"] = p.reverse != nil && p.reverse(message.Command, message.Arguments)
				if response["success"] == false {
					response["message"] = "Client request not supported"
				}
				_ = p.write(response)
			}
			continue
		}
		if message.Method != "" {
			if len(message.ID) != 0 {
				var result any
				if p.handle != nil {
					result = p.handle(message.Method, message.Params)
				}
				_ = p.write(map[string]any{"jsonrpc": "2.0", "id": message.ID, "result": result})
			} else if p.event != nil {
				p.event(message.Method, message.Params)
			}
			continue
		}
		var id int
		if json.Unmarshal(message.ID, &id) == nil {
			var err error
			if message.Error != nil {
				err = errors.New(message.Error.Message)
			}
			p.deliver(id, ideProtocolResponse{message.Result, err})
		}
	}
}

func (p *ideProtocol) deliver(id int, reply ideProtocolResponse) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if waiting := p.pending[id]; waiting != nil {
		select {
		case waiting <- reply:
		default:
		}
	}
}
