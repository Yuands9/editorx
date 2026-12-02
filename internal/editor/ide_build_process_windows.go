package editor

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"
)

// A job bounds the entire build tree, including wrappers and forked compilers.
// PowerShell waits on stdin until assignment, so no JVM can escape the job by
// starting before AssignProcessToJobObject. Closing the job reaps leftover children
// after success, failure, cancellation and application shutdown.
func runIDEBuildCommand(command *exec.Cmd) error {
	if len(command.Args) < 2 || !strings.EqualFold(command.Args[len(command.Args)-2], "-Command") {
		return command.Run()
	}
	kernel := syscall.NewLazyDLL("kernel32.dll")
	create := kernel.NewProc("CreateJobObjectW")
	set := kernel.NewProc("SetInformationJobObject")
	assign := kernel.NewProc("AssignProcessToJobObject")
	handle, _, err := create.Call(0, 0)
	if handle == 0 {
		return fmt.Errorf("创建构建进程组失败: %w", err)
	}
	job := syscall.Handle(handle)
	defer syscall.CloseHandle(job)
	if cancel := command.Cancel; cancel != nil {
		terminate := kernel.NewProc("TerminateJobObject")
		command.Cancel = func() error {
			// Descendants may still hold stdout/stderr while Wait drains them.
			_, _, _ = terminate.Call(handle, 1)
			return cancel()
		}
	}
	type basicLimits struct {
		processTime, jobTime           int64
		flags                          uint32
		minWorkingSet, maxWorkingSet   uintptr
		activeProcessLimit             uint32
		affinity                       uintptr
		priorityClass, schedulingClass uint32
	}
	type extendedLimits struct {
		basic                                                      basicLimits
		io                                                         [6]uint64
		processMemory, jobMemory, peakProcessMemory, peakJobMemory uintptr
	}
	limits := extendedLimits{basic: basicLimits{flags: 0x2000}} // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if ok, _, err := set.Call(handle, 9, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits)); ok == 0 {
		return fmt.Errorf("配置构建进程组失败: %w", err)
	}
	command.Args[len(command.Args)-1] = "if ([Console]::In.ReadLine() -ne 'EditorX-build') { exit 1 }; " + command.Args[len(command.Args)-1]
	input, err := command.StdinPipe()
	if err != nil {
		return err
	}
	defer input.Close()
	if err := command.Start(); err != nil {
		return err
	}
	process, err := syscall.OpenProcess(0x0100|0x0001, false, uint32(command.Process.Pid)) // SET_QUOTA | TERMINATE
	if err != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		return err
	}
	ok, _, assignmentError := assign.Call(handle, uintptr(process))
	syscall.CloseHandle(process)
	if ok == 0 {
		_ = command.Process.Kill()
		_ = command.Wait()
		return fmt.Errorf("隔离构建进程失败: %w", assignmentError)
	}
	if _, err := input.Write([]byte("EditorX-build\n")); err != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		return err
	}
	input.Close()
	return command.Wait()
}

var ideBuildMultiByteToWide = syscall.NewLazyDLL("kernel32.dll").NewProc("MultiByteToWideChar")

// JDK 8 commonly writes using the Windows ANSI code page. Decode complete
// lines independently so UTF-8 tool output can coexist with legacy javac output.
func decodeIDEBuildText(value string) string {
	if utf8.ValidString(value) {
		return value
	}
	raw := []byte(value)
	length, _, _ := ideBuildMultiByteToWide.Call(0, 0, uintptr(unsafe.Pointer(&raw[0])), uintptr(len(raw)), 0, 0)
	if length == 0 {
		return strings.ToValidUTF8(value, "�")
	}
	wide := make([]uint16, length)
	written, _, _ := ideBuildMultiByteToWide.Call(0, 0, uintptr(unsafe.Pointer(&raw[0])), uintptr(len(raw)), uintptr(unsafe.Pointer(&wide[0])), length)
	if written == 0 {
		return strings.ToValidUTF8(value, "�")
	}
	return syscall.UTF16ToString(wide[:written])
}

func ideBuildToolCommand(ctx context.Context, executable string, args []string) (*exec.Cmd, error) {
	// Keep paths and arguments out of PowerShell source.
	payload, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	command := exec.CommandContext(ctx, shell, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command",
		"$ErrorActionPreference='Stop'; $items=@(ConvertFrom-Json -InputObject $env:EDITORX_BUILD_ARGS); & $env:EDITORX_BUILD_EXE @items; exit $LASTEXITCODE")
	command.Env = append(os.Environ(), "EDITORX_BUILD_EXE="+executable, "EDITORX_BUILD_ARGS="+string(payload))
	command.WaitDelay = 2 * time.Second
	configureCustomTool(command)
	return command, nil
}
