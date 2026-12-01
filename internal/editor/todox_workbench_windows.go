package editor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
	"github.com/Yuands9/editorx/internal/todox/todo"
	"golang.org/x/sys/windows"
)

const embeddedTodoXDirectory = "todox-embedded"

var errTodoXInUse = errors.New("待办数据正在由其他进程使用。关闭占用数据的应用后重试。")

type todoXSnapshot struct {
	tasks     []todo.Task
	projects  []todo.Project
	stages    []todo.Stage
	settings  todo.Settings
	placement tododesktop.Placement
}

type todoXWorkResult struct {
	data todoXSnapshot
	err  error
}

type todoXWorkbench struct {
	directory, legacyDirectory string
	database                   *todo.Store
	release                    func()
	current                    *todoXSnapshot
	problem                    error
	pending                    chan todoXWorkResult
	cancel                     context.CancelFunc
	after                      func(error)
}

func (m *editorApp) todoWorkbench() *todoXWorkbench {
	if m.desktop != nil {
		return &m.desktop.todoWorkbench
	}
	return &m.localTodoWorkbench
}

func (m *editorApp) refreshTodoXWindows() {
	if desktop := m.desktop; desktop != nil {
		desktop.refreshTodoXViews()
	}
	if !m.windowClosed {
		m.invalidator.Invalidate()
	}
}

func (m *editorApp) submitTodoX(operation func(context.Context, *todo.Store) error, after func(error)) bool {
	if m.windowClosed || !m.todoXEnabled || m.desktop != nil && m.desktop.exiting {
		return false
	}
	service := m.todoWorkbench()
	if service.directory == "" && m.dataDirectory != "" {
		service.directory = filepath.Join(m.dataDirectory, embeddedTodoXDirectory)
		service.legacyDirectory = todoXDataDirectory()
	}
	if desktop := m.desktop; desktop != nil && desktop.application != nil {
		return desktop.submitTodoX(operation, after)
	}
	if !service.start(operation, after, m.invalidator.Invalidate) {
		return false
	}
	m.refreshTodoXWindows()
	return true
}

func (m *editorApp) hasTodoXView() bool {
	return m.todoPanel != nil || m.appSettings.open &&
		(m.appSettings.section == settingsShortcuts || m.appSettings.section == settingsTodoXBall)
}

func (d *editorDesktop) refreshTodoXViews() {
	for _, window := range d.store.windows {
		if !window.windowClosed && window.hasTodoXView() {
			window.invalidator.Invalidate()
		}
	}
	if d.ide != nil && !d.ide.windowClosed && d.ide.hasTodoXView() {
		d.ide.invalidator.Invalidate()
	}
	d.refreshTodoXPreview()
}

func (d *editorDesktop) submitTodoX(operation func(context.Context, *todo.Store) error, after func(error)) bool {
	service := &d.todoWorkbench
	if d.exiting || !d.preferences.TodoXEnabled || !service.start(operation, after, func() {
		d.application.Post(func() {
			if !d.preferences.TodoXEnabled {
				service.close()
				return
			}
			previous := service.current
			service.poll()
			if service.current != nil && (previous == nil || previous.settings.FocusEnd != service.current.settings.FocusEnd) {
				d.syncTodoXDesktop()
			}
			d.refreshTodoXViews()
		})
	}) {
		return false
	}
	d.refreshTodoXViews()
	return true
}

func (service *todoXWorkbench) start(operation func(context.Context, *todo.Store) error, after func(error), notify func()) bool {
	if service.pending != nil {
		return false
	}
	result := make(chan todoXWorkResult, 1)
	ctx, cancel := context.WithCancel(context.Background())
	service.pending, service.cancel, service.after, service.problem = result, cancel, after, nil
	go func() {
		response := todoXWorkResult{}
		if service.database == nil {
			service.database, service.release, response.err = openTodoXWorkbench(ctx, service.directory, service.legacyDirectory)
		}
		if response.err == nil && operation != nil {
			response.err = operation(ctx, service.database)
		}
		if response.err == nil {
			response.data, response.err = readTodoXSnapshot(service.database)
		}
		result <- response
		if notify != nil {
			notify()
		}
	}()
	return true
}

func (service *todoXWorkbench) poll() {
	if service.pending == nil {
		return
	}
	select {
	case result := <-service.pending:
		after := service.after
		service.cancel()
		service.pending, service.cancel, service.after = nil, nil, nil
		service.problem = result.err
		if result.err == nil {
			service.current = &result.data
		}
		if after != nil {
			after(result.err)
		}
	default:
	}
}

func (service *todoXWorkbench) close() {
	if service.pending != nil {
		service.cancel()
		<-service.pending
	}
	if service.database != nil {
		_ = service.database.Close()
		service.release()
	}
	*service = todoXWorkbench{}
}

func readTodoXSnapshot(store *todo.Store) (data todoXSnapshot, err error) {
	if data.tasks, err = store.Tasks(); err != nil {
		return data, err
	}
	if data.projects, err = store.Projects(); err != nil {
		return data, err
	}
	if data.stages, err = store.Stages(); err != nil {
		return data, err
	}
	if data.settings, err = store.Settings(); err != nil {
		return data, err
	}
	_ = store.GetJSON("ball_position", &data.placement)
	return data, nil
}

func openTodoXWorkbench(ctx context.Context, directory, legacyDirectory string) (*todo.Store, func(), error) {
	if directory == "" {
		return nil, nil, errors.New("无法定位 TodoX 数据目录。")
	}
	directory, err := filepath.Abs(directory)
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, nil, err
	}
	if resolved, err := filepath.EvalSymlinks(directory); err == nil {
		directory = resolved
	}
	mutexName, err := todoXMutexName(directory)
	if err != nil {
		return nil, nil, err
	}
	handle, err := windows.CreateMutex(nil, false, mutexName)
	if err != nil {
		if handle != 0 {
			_ = windows.CloseHandle(handle)
		}
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return nil, nil, errTodoXInUse
		}
		return nil, nil, err
	}
	release := func() { _ = windows.CloseHandle(handle) }
	if err := migrateSharedTodoX(ctx, directory, legacyDirectory); err != nil {
		release()
		return nil, nil, fmt.Errorf(uiText("无法复制旧待办数据：%w"), err)
	}
	store, err := todo.Open(directory)
	if err != nil {
		release()
		return nil, nil, err
	}
	if err := store.PrepareEditorLinks(); err != nil {
		_ = store.Close()
		release()
		return nil, nil, err
	}
	return store, release, nil
}

// Match TodoX's single-instance name so only one process owns its tasks and reminders.
func todoXMutexName(directory string) (*uint16, error) {
	digest := sha256.Sum256([]byte(strings.ToLower(directory)))
	return windows.UTF16PtrFromString(fmt.Sprintf(`Local\TodoX-%x`, digest[:12]))
}

func migrateSharedTodoX(ctx context.Context, directory, legacyDirectory string) error {
	if legacyDirectory == "" {
		return nil
	}
	destination := filepath.Join(directory, "todox.db")
	if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	source := filepath.Join(legacyDirectory, "todox.db")
	info, err := os.Stat(source)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return nil
	}
	// Publish the snapshot only after validation. An interrupted migration
	// leaves the destination absent, so the next open can retry.
	staging, err := os.MkdirTemp(directory, ".migration-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	snapshot := filepath.Join(staging, "todox.db")
	copied, err := todo.SnapshotSharedEditorData(ctx, source, snapshot)
	if err != nil || !copied {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return syscall.Rename(snapshot, destination)
}
