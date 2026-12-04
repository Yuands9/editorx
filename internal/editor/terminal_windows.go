package editor

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var terminalKernel = windows.NewLazySystemDLL("kernel32.dll")

func (size terminalSize) coord() windows.Coord {
	return windows.Coord{X: int16(min(512, max(2, size.cols))), Y: int16(min(256, max(2, size.rows)))}
}

type terminalProcess struct {
	shell     terminalShell
	consoleMu sync.Mutex
	in        *os.File
	out       *os.File
	con       windows.Handle
	proc      windows.Handle
	input     chan terminalInput
	stop      chan struct{}
	done      chan struct{}
}

func windowsTerminalShells() ([]terminalShell, error) {
	system, _ := windows.GetSystemDirectory()
	if system == "" {
		system = filepath.Join(os.Getenv("SystemRoot"), "System32")
	}
	shells := terminalShellCandidates(system, os.Getenv("ProgramFiles"), os.Getenv("ProgramW6432"), os.Getenv("COMSPEC"), exec.LookPath)
	if len(shells) == 0 {
		return nil, errors.New(uiText("找不到可以启动的本地终端"))
	}
	return shells, nil
}

func terminalShellCandidates(system, programFiles, nativeProgramFiles, comspec string, lookup func(string) (string, error)) []terminalShell {
	var shells []terminalShell
	seen := make(map[string]bool)
	add := func(name, path string, args []string) {
		path = filepath.Clean(strings.Trim(strings.TrimSpace(path), "\""))
		key := strings.ToLower(path)
		if !filepath.IsAbs(path) || seen[key] {
			return
		}
		seen[key] = true
		shells = append(shells, terminalShell{name, path, args})
	}
	powerShell := []string{"-NoLogo", "-NoProfile"}
	cmd := []string{"/D", "/K", "chcp 65001 >nul"}
	if pwsh, err := lookup("pwsh.exe"); err == nil {
		add("PowerShell 7", pwsh, powerShell)
	}
	for _, folder := range []string{nativeProgramFiles, programFiles} {
		path := filepath.Join(folder, "PowerShell", "7", "pwsh.exe")
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			add("PowerShell 7", path, powerShell)
		}
	}
	add("Windows PowerShell", filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"), powerShell)
	if path, err := lookup("powershell.exe"); err == nil {
		add("Windows PowerShell", path, powerShell)
	}
	add("cmd.exe", comspec, cmd)
	add("cmd.exe", filepath.Join(system, "cmd.exe"), cmd)
	if path, err := lookup("cmd.exe"); err == nil {
		add("cmd.exe", path, cmd)
	}
	return shells
}

func openSystemTerminal(directory string) error {
	shells, err := windowsTerminalShells()
	if err != nil {
		return err
	}
	var failures error
	for _, shell := range shells {
		command := exec.Command(shell.path, shell.args...)
		command.Dir = terminalDirectory(directory)
		command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
		if err := command.Start(); err == nil {
			go func() { _ = command.Wait() }()
			return nil
		} else {
			failures = errors.Join(failures, fmt.Errorf("%s: %w", shell.name, err))
		}
	}
	return failures
}

func startTerminalWithShell(directory string, size terminalSize, preferred terminalShell) (*terminalProcess, error) {
	for _, name := range []string{"CreatePseudoConsole", "ResizePseudoConsole", "ClosePseudoConsole"} {
		if err := terminalKernel.NewProc(name).Find(); err != nil {
			return nil, fmt.Errorf(uiText("内置终端需要 Windows 10 1809 或更新版本：%w"), err)
		}
	}
	shells := []terminalShell{preferred}
	if preferred.path == "" {
		var err error
		shells, err = windowsTerminalShells()
		if err != nil {
			return nil, err
		}
	}
	inReader, inWriter, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer inReader.Close()
	outReader, outWriter, err := os.Pipe()
	if err != nil {
		inWriter.Close()
		return nil, err
	}
	defer outWriter.Close()
	var console windows.Handle
	err = windows.CreatePseudoConsole(size.coord(), windows.Handle(inReader.Fd()), windows.Handle(outWriter.Fd()), 0, &console)
	if err != nil {
		inWriter.Close()
		outReader.Close()
		return nil, fmt.Errorf(uiText("创建 Windows 伪终端失败：%w"), err)
	}
	var process windows.Handle
	var selected terminalShell
	var failures error
	for _, shell := range shells {
		process, err = startInPseudoConsole(shell, terminalDirectory(directory), console)
		if err == nil {
			selected = shell
			break
		}
		failures = errors.Join(failures, err)
	}
	if process == 0 {
		inWriter.Close()
		outReader.Close()
		windows.ClosePseudoConsole(console)
		return nil, failures
	}
	return &terminalProcess{
		in: inWriter, out: outReader, con: console, proc: process, shell: selected,
		input: make(chan terminalInput, 128), stop: make(chan struct{}, 1), done: make(chan struct{}),
	}, nil
}

func startInPseudoConsole(shell terminalShell, directory string, console windows.Handle) (windows.Handle, error) {
	application, err := syscall.UTF16PtrFromString(shell.path)
	if err != nil {
		return 0, err
	}
	commandLine := windows.ComposeCommandLine(append([]string{shell.path}, shell.args...))
	command, err := syscall.UTF16PtrFromString(commandLine)
	if err != nil {
		return 0, err
	}
	var working *uint16
	if directory != "" {
		working, err = syscall.UTF16PtrFromString(directory)
		if err != nil {
			return 0, err
		}
	}
	attributes, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return 0, err
	}
	defer attributes.Delete()
	consoleValue := *(*unsafe.Pointer)(unsafe.Pointer(&console))
	if err := attributes.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, consoleValue, unsafe.Sizeof(console)); err != nil {
		return 0, err
	}
	startup := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	startup.Cb = uint32(unsafe.Sizeof(startup))
	// With redirected parent handles, ConPTY must supply the child's standard streams.
	startup.Flags = windows.STARTF_USESTDHANDLES
	var processInfo windows.ProcessInformation
	err = windows.CreateProcess(application, command, nil, nil, false, windows.EXTENDED_STARTUPINFO_PRESENT,
		nil, working, &startup.StartupInfo, &processInfo)
	if err != nil {
		return 0, fmt.Errorf(uiText("启动 %s 失败：%w"), shell.name, err)
	}
	windows.CloseHandle(processInfo.Thread)
	return processInfo.Process, nil
}

func (process *terminalProcess) run(output func([]byte), finished func()) {
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buffer := make([]byte, 8192)
		for {
			n, err := process.out.Read(buffer)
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
		go func() {
			_, _ = windows.WaitForSingleObject(process.proc, windows.INFINITE)
			close(exited)
		}()
		stopped := false
		select {
		case <-process.stop:
			stopped = true
			_ = windows.TerminateProcess(process.proc, 1)
		case <-exited:
		}
		close(process.done)
		_ = process.in.Close()
		// Windows versions before 11 24H2 may wait inside ClosePseudoConsole.
		// Closing a stopped session's reader releases the output pipe immediately.
		if stopped {
			_ = process.out.Close()
		}
		process.consoleMu.Lock()
		windows.ClosePseudoConsole(process.con)
		process.consoleMu.Unlock()
		drain := time.NewTimer(500 * time.Millisecond)
		defer drain.Stop()
		select {
		case <-readDone:
		case <-drain.C:
			_ = process.out.Close()
			<-readDone
		}
		_ = process.out.Close()
		<-exited
		_ = windows.CloseHandle(process.proc)
		finished()
	}()
}

func (process *terminalProcess) writeInput() {
	for {
		select {
		case <-process.done:
			return
		case message := <-process.input:
			if message.size.cols > 0 && message.size.rows > 0 {
				process.consoleMu.Lock()
				select {
				case <-process.done:
				default:
					_ = windows.ResizePseudoConsole(process.con, message.size.coord())
				}
				process.consoleMu.Unlock()
				continue
			}
			if _, err := io.WriteString(process.in, message.text); err != nil {
				return
			}
		}
	}
}
