package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

const WorkerArgument = "--editorx-plugin-worker"
const WorkerTimeout = 2 * time.Second

type Input struct {
	Selection string            `json:"selection"`
	Settings  map[string]string `json:"settings"`
	Command   string            `json:"command,omitempty"`
}
type WorkerRequest struct {
	Script string
	Input  Input
}
type WorkerResponse struct {
	Text  string
	Error string
}

func Run(ctx context.Context, script string, input Input) (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	return RunWorker(ctx, executable, script, input)
}

func RunWorker(ctx context.Context, executable, script string, input Input) (string, error) {
	data, err := json.Marshal(WorkerRequest{Script: script, Input: input})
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
	var reply WorkerResponse
	if err = json.Unmarshal(result, &reply); err != nil {
		return "", err
	}
	if reply.Error != "" {
		return "", errors.New(strings.TrimSpace(reply.Error))
	}
	return reply.Text, nil
}
