package editor

/*
#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <stdint.h>
#include <stdlib.h>
#include <sys/ioctl.h>
#include <sys/stat.h>
#include <unistd.h>
#include <util.h>
#include <libproc.h>

static int editorx_openpty(int *master, int *slave, uint32_t *device, int cols, int rows) {
	struct winsize size = {.ws_col = cols, .ws_row = rows};
	if (openpty(master, slave, NULL, NULL, &size) < 0) return errno;
	struct stat st;
	if (fcntl(*master, F_SETFD, FD_CLOEXEC) < 0 || fcntl(*slave, F_SETFD, FD_CLOEXEC) < 0 ||
	    fcntl(*master, F_SETFL, O_NONBLOCK) < 0 || fstat(*slave, &st) < 0) {
		int e = errno; close(*master); close(*slave); return e;
	}
	*device = (uint32_t)st.st_rdev;
	return 0;
}
static void editorx_winsize(int fd, int cols, int rows) {
	struct winsize size = {.ws_col = cols, .ws_row = rows};
	ioctl(fd, TIOCSWINSZ, &size);
}
// Interactive shells start foreground and background jobs in separate groups.
static void editorx_end_terminal(pid_t sid, uint32_t tty) {
	int bytes = proc_listpids(PROC_TTY_ONLY, tty, NULL, 0);
	if (bytes > 0 && bytes < 4*1024*1024) {
		bytes += 32*sizeof(pid_t);
		pid_t *pids = malloc(bytes);
		if (pids) {
			int n = proc_listpids(PROC_TTY_ONLY, tty, pids, bytes) / sizeof(pid_t);
			for (int i=0; i<n; i++) {
				if (pids[i] > 0 && getsid(pids[i]) == sid) kill(pids[i], SIGKILL);
			}
			free(pids);
		}
	}
	if (getsid(sid) == sid) kill(sid, SIGKILL);
}
*/
import "C"

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

type terminalProcess struct {
	shell   terminalShell
	pty     *os.File
	device  C.uint32_t
	command *exec.Cmd
	input   chan terminalInput
	stop    chan struct{}
	done    chan struct{}
}

func openSystemTerminal(directory string) error {
	return exec.Command("/usr/bin/open", "-a", "Terminal", terminalDirectory(directory)).Run()
}

func startTerminalWithShell(directory string, size terminalSize, shell terminalShell) (*terminalProcess, error) {
	var master, slave C.int
	var device C.uint32_t
	syscall.ForkLock.RLock()
	errno := C.editorx_openpty(&master, &slave, &device, C.int(min(512, max(2, size.cols))), C.int(min(256, max(2, size.rows))))
	syscall.ForkLock.RUnlock()
	if errno != 0 {
		return nil, syscall.Errno(errno)
	}
	pty := os.NewFile(uintptr(master), "pty-master")
	tty := os.NewFile(uintptr(slave), "pty-slave")
	defer tty.Close()
	if shell.path == "" {
		path := os.Getenv("SHELL")
		if !filepath.IsAbs(path) {
			path = "/bin/zsh"
		}
		shell = terminalShell{name: filepath.Base(path), path: path, args: []string{"-l"}}
	}
	command := exec.Command(shell.path, shell.args...)
	command.Dir = terminalDirectory(directory)
	command.Env = append(command.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	command.Stdin, command.Stdout, command.Stderr = tty, tty, tty
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := command.Start(); err != nil {
		pty.Close()
		return nil, err
	}
	return &terminalProcess{shell: shell, pty: pty, device: device, command: command,
		input: make(chan terminalInput, 128), stop: make(chan struct{}, 1), done: make(chan struct{})}, nil
}

func (process *terminalProcess) run(output func([]byte), finished func()) {
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buffer := make([]byte, 8192)
		for {
			n, err := process.pty.Read(buffer)
			if n > 0 {
				output(buffer[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	go process.writeInput()
	go func() {
		exited := make(chan struct{})
		go func() { _ = process.command.Wait(); close(exited) }()
		select {
		case <-process.stop:
			C.editorx_end_terminal(C.pid_t(process.command.Process.Pid), process.device)
			_ = process.command.Process.Kill()
			<-exited
		case <-exited:
		}
		close(process.done)
		// Closing the master sends SIGHUP to foreground jobs. Give buffered
		// terminal output a short window to drain after a normal exit.
		_ = process.pty.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
		<-readDone
		_ = process.pty.Close()
		finished()
	}()
}

func (process *terminalProcess) writeInput() {
	control, err := process.pty.SyscallConn()
	if err != nil {
		return
	}
	for {
		select {
		case <-process.done:
			return
		case msg := <-process.input:
			if msg.size.cols > 0 && msg.size.rows > 0 {
				_ = control.Control(func(fd uintptr) {
					C.editorx_winsize(C.int(fd), C.int(min(512, max(2, msg.size.cols))), C.int(min(256, max(2, msg.size.rows))))
				})
			} else if _, err := io.WriteString(process.pty, msg.text); err != nil {
				return
			}
		}
	}
}
