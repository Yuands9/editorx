package pluginworker

import (
	"encoding/json"
	"errors"
	"io"
	"runtime/debug"
	"unicode/utf8"

	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/dop251/goja"
)

// Run executes one request in the dedicated plugin subprocess.
func Run(input io.Reader, output io.Writer) {
	debug.SetMemoryLimit(64 << 20)
	const requestLimit = 4 << 20
	var request plugins.WorkerRequest
	data, err := io.ReadAll(io.LimitReader(input, requestLimit+1))
	if err == nil && len(data) > requestLimit {
		err = errors.New("plugin input exceeds size limit")
	}
	if err == nil {
		err = json.Unmarshal(data, &request)
	}
	var result plugins.WorkerResponse
	if err == nil && (len(request.Script) > plugins.MaxTextBytes || len(request.Input.Selection) > plugins.MaxTextBytes) {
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

func execute(script string, input plugins.Input) (string, error) {
	vm := goja.New()
	vm.SetMaxCallStackSize(128)
	// Only JSON data crosses the boundary. The VM gets no Go objects or host API.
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
	if len(result) > plugins.MaxTextBytes || !utf8.ValidString(result) {
		return "", errors.New("plugin must return a UTF-8 string within the output limit")
	}
	return result, nil
}
