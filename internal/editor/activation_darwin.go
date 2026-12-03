package editor

/*
#include <stdint.h>
#include <unistd.h>
int editorCollectLaunchFiles(uintptr_t handle);
void editorWatchSession(void);
void editorStopWatchingSession(void);
*/
import "C"
import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime/cgo"
	"syscall"
	"time"
)

const maxActivationBytes = 256 << 10

var errSessionDirectoryInUse = errors.New("此数据目录已由另一个 EditorX 进程使用")

func editorLaunchPaths(paths []string) ([]string, error) {
	// Launch Services can start a second process before the first registers with
	// AppKit. The document paths are in its initial Apple event, not in argv.
	if os.Getppid() != 1 {
		return paths, nil
	}
	handle := cgo.NewHandle(&paths)
	defer handle.Delete()
	if C.editorCollectLaunchFiles(C.uintptr_t(handle)) == 0 {
		return nil, errors.New(uiText("无法接收 Finder 的启动请求，请重新打开文件"))
	}
	return paths, nil
}

//export editorMacLaunchFile
func editorMacLaunchFile(handle C.uintptr_t, path *C.char) {
	if path != nil {
		paths := cgo.Handle(handle).Value().(*[]string)
		*paths = append(*paths, C.GoString(path))
	}
}

func lockSessionDirectory(directory string) (func(), error) {
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	if err := syscall.Access(directory, C.W_OK|C.X_OK); err != nil {
		return nil, &os.PathError{Op: "write", Path: directory, Err: err}
	}
	file, err := os.Open(directory)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errSessionDirectoryInUse
		}
		return nil, err
	}
	return func() { file.Close() }, nil
}

// Hash the directory identity so aliases and long paths use the same short socket.
func activationSocketPath(directory string) (string, error) {
	info, err := os.Stat(directory)
	if err != nil {
		return "", err
	}
	stat := info.Sys().(*syscall.Stat_t)
	hash := sha256.Sum256([]byte(fmt.Sprintf("%d/%d", stat.Dev, stat.Ino)))
	parent := fmt.Sprintf("/tmp/editorx-%d", os.Getuid())
	if err := os.Mkdir(parent, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	info, err = os.Lstat(parent)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return "", os.ErrPermission
	}
	return filepath.Join(parent, fmt.Sprintf("%x.sock", hash[:16])), nil
}
func claimEditorInstance(directory string, paths []string) (func(), error) {
	absolute := make([]string, len(paths))
	for i, p := range paths {
		var err error
		absolute[i], err = filepath.Abs(p)
		if err != nil {
			return nil, err
		}
	}
	payload, err := json.Marshal(absolute)
	if err != nil {
		return nil, err
	}
	if len(payload) > maxActivationBytes {
		return nil, errors.New(uiText("启动参数过长"))
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		release, err := lockSessionDirectory(directory)
		if !errors.Is(err, errSessionDirectoryInUse) {
			return release, editorDataPermissionError(directory, err)
		}
		path, err := activationSocketPath(directory)
		if err != nil {
			return nil, err
		}
		conn, err := net.DialTimeout("unix", path, 300*time.Millisecond)
		if err == nil {
			conn.SetDeadline(deadline)
			_, err = conn.Write(payload)
			if err == nil {
				err = conn.(*net.UnixConn).CloseWrite()
			}
			var ack [1]byte
			if err == nil {
				_, err = io.ReadFull(conn, ack[:])
			}
			conn.Close()
			if err == nil && ack[0] == 1 {
				return nil, nil
			}
		}
		if time.Now().After(deadline) {
			return nil, errSessionDirectoryInUse
		}
		time.Sleep(50 * time.Millisecond)
	}
}
func listenForEditorActivation(directory string, activate func([]string) bool, lockPasswords func()) (func(), func() bool, error) {
	path, err := activationSocketPath(directory)
	if err != nil {
		return nil, nil, err
	}
	// Only the process holding the directory lock can replace a stale socket.
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, nil, err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.SetReadDeadline(time.Now().Add(time.Second))
			data, err := io.ReadAll(io.LimitReader(conn, maxActivationBytes+1))
			var paths []string
			if err == nil && len(data) <= maxActivationBytes && json.Unmarshal(data, &paths) == nil && paths != nil {
				valid := true
				for _, path := range paths {
					if !filepath.IsAbs(path) {
						valid = false
						break
					}
				}
				if valid && activate(paths) {
					conn.SetWriteDeadline(time.Now().Add(time.Second))
					conn.Write([]byte{1})
				}
			}
			conn.Close()
		}
	}()
	macSessionLocked = lockPasswords
	return func() { ln.Close(); <-done; C.editorStopWatchingSession(); macSessionLocked = nil }, func() bool { C.editorWatchSession(); return true }, nil
}
