package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
)

const WorkerArgument = "--editorx-plugin-worker"
const WorkerTimeout = 2 * time.Second

type Input struct {
	Selection string            `json:"selection"`
	Settings  map[string]string `json:"settings"`
	Command   string            `json:"command,omitempty"`
}
type workerRequest struct {
	Script string
	Input  Input
}
type workerResponse struct {
	Text  string
	Error string
}

// Worker runs in a fresh EditorX subprocess and exchanges only bounded JSON.
func Worker(input io.Reader, output io.Writer) {
	debug.SetMemoryLimit(64 << 20)
	var request workerRequest
	data, err := readLimited(input, 4<<20)
	if err == nil {
		err = json.Unmarshal(data, &request)
	}
	var result workerResponse
	if err == nil && (len(request.Script) > MaxTextBytes || len(request.Input.Selection) > MaxTextBytes) {
		err = errors.New("plugin input exceeds size limit")
	}
	if err == nil {
		result.Text, err = execute(request.Script, request.Input)
	}
	if err != nil {
		result.Error = err.Error()
		if len(result.Error) > 4096 {
			result.Error = result.Error[:4096]
		}
	}
	_ = json.NewEncoder(output).Encode(result)
}

func execute(script string, input Input) (string, error) {
	vm := goja.New()
	vm.SetMaxCallStackSize(128)
	// Only JSON data is passed across the boundary. The VM gets no Go objects or host API.
	data, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	value, err := vm.RunString("(function(input){\n'use strict';\n" + script + "\n;return run(input);\n})(" + string(data) + ")")
	if err != nil {
		return "", err
	}
	if input.Command != "" {
		if promise, ok := value.Export().(*goja.Promise); ok {
			switch promise.State() {
			case goja.PromiseStateFulfilled:
				value = promise.Result()
			case goja.PromiseStateRejected:
				return "", errors.New(promise.Result().String())
			default:
				return "", errors.New("extension command requires an unsupported asynchronous API")
			}
		}
	}
	stringValue, ok := value.(goja.String)
	if !ok {
		return "", errors.New("plugin must return a string")
	}
	result := stringValue.String()
	if len(result) > MaxTextBytes || !utf8.ValidString(result) {
		return "", errors.New("plugin must return a UTF-8 string within the output limit")
	}
	return result, nil
}

func Run(ctx context.Context, script string, input Input) (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	return RunWorker(ctx, executable, script, input)
}

func RunWorker(ctx context.Context, executable, script string, input Input) (string, error) {
	data, err := json.Marshal(workerRequest{Script: script, Input: input})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, WorkerTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, executable, WorkerArgument)
	configureWorker(command)
	command.Env = []string{"GOMEMLIMIT=64MiB"}
	if systemRoot := os.Getenv("SystemRoot"); systemRoot != "" {
		command.Env = append(command.Env, "SystemRoot="+systemRoot)
	}
	command.Stdin = bytes.NewReader(data)
	command.WaitDelay = time.Second
	pipe, err := command.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err = command.Start(); err != nil {
		return "", err
	}
	result, err := readLimited(pipe, 2<<20)
	if err != nil {
		_ = command.Process.Kill()
	}
	waitErr := command.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", err
	}
	if waitErr != nil {
		return "", waitErr
	}
	var reply workerResponse
	if err = json.Unmarshal(result, &reply); err != nil {
		return "", err
	}
	if reply.Error != "" {
		return "", errors.New(strings.TrimSpace(reply.Error))
	}
	return reply.Text, nil
}
