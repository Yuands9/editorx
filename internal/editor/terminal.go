package editor

import "os"

type terminalShell struct {
	name, path string
	args       []string
}

func startTerminalProcess(directory string, size terminalSize) (*terminalProcess, error) {
	return startTerminalWithShell(directory, size, terminalShell{})
}

type terminalSize struct{ cols, rows int }
type terminalInput struct {
	text string
	size terminalSize
}

func terminalDirectory(directory string) string {
	if info, err := os.Stat(directory); err == nil && info.IsDir() {
		return directory
	}
	home, _ := os.UserHomeDir()
	if info, err := os.Stat(home); err == nil && info.IsDir() {
		return home
	}
	return ""
}

func (process *terminalProcess) enqueue(message terminalInput) bool {
	select {
	case <-process.done:
		return false
	default:
	}
	select {
	case process.input <- message:
		return true
	default:
		return false
	}
}

func (process *terminalProcess) close() {
	select {
	case process.stop <- struct{}{}:
	default:
	}
}
