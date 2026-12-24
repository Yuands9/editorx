package editor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/Yuands9/editorx/internal/version"
)

const (
	theiaExecutable  = "TheiaIDE.exe"
	theiaApplication = "resources/app.asar"
)

func theiaWorkbenchAvailable() bool {
	return runtime.GOOS == "windows" && runtime.GOARCH == "amd64" &&
		documentComponents()[doccomponents.TheiaWindows].ValidSize(doccomponents.TheiaMaxBytes)
}

func bundledTheiaArchive(spec doccomponents.Spec) string {
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	path := filepath.Join(filepath.Dir(executable), doccomponents.Folder, spec.Filename(doccomponents.TheiaWindows))
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		return path
	}
	return ""
}

func theiaRuntimePath(directory string, spec doccomponents.Spec) string {
	return filepath.Join(directory, "theia", spec.SHA256[:16])
}

func checkTheiaWorkbench(directory string) error {
	for _, name := range []string{theiaExecutable, theiaApplication} {
		path := filepath.Join(directory, name)
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf(uiText("Theia 组件缺少运行文件 %s"), name)
		}
	}
	return nil
}

func installTheiaWorkbench(ctx context.Context, directory string, spec doccomponents.Spec, bundled string, progress *dictionaryProgress) error {
	if !spec.ValidSize(doccomponents.TheiaMaxBytes) {
		return errors.New(uiText("Theia 组件清单无效"))
	}
	destination := theiaRuntimePath(directory, spec)
	if checkTheiaWorkbench(destination) == nil {
		return nil
	}
	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	archive := filepath.Join(stage, "runtime.zip")
	name := spec.Filename(doccomponents.TheiaWindows)
	if bundled != "" {
		file, err := os.Open(bundled)
		if err != nil {
			return err
		}
		err = saveVerifiedOfflineArchive(file, offlineArchive{SHA256: spec.SHA256, Bytes: spec.Bytes}, archive, progress)
		file.Close()
		if err != nil {
			return err
		}
	} else if err := downloadDocumentComponent(ctx, documentComponentSources(version.Number), name, spec, archive, progress); err != nil {
		return err
	}
	workbench := filepath.Join(stage, "workbench")
	if _, err := unpackOfflineArchive(ctx, archive, workbench, offlineComponent{MaxUnpackedBytes: 2 << 30}); err != nil {
		return err
	}
	if err := checkTheiaWorkbench(workbench); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(workbench, destination); err != nil && checkTheiaWorkbench(destination) != nil {
		return err
	}
	return nil
}

func (m *editorApp) openTheiaWorkbench() {
	if !theiaWorkbenchAvailable() {
		return
	}
	spec := documentComponents()[doccomponents.TheiaWindows]
	directory := theiaRuntimePath(m.dataDirectory, spec)
	if err := checkTheiaWorkbench(directory); err != nil {
		m.requestDocumentComponent(doccomponents.TheiaWindows, err, m.openTheiaWorkbench, func() {})
		return
	}
	profile := filepath.Join(filepath.Dir(directory), "profile")
	settings := filepath.Join(profile, "settings.json")
	if err := os.MkdirAll(profile, 0700); err != nil {
		m.fail(err)
		return
	}
	file, err := os.OpenFile(settings, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		_, writeErr := file.WriteString("{\"updates.checkForUpdates\":false}\n")
		err = errors.Join(writeErr, file.Close())
	}
	if err != nil && !errors.Is(err, os.ErrExist) {
		m.fail(err)
		return
	}
	command := exec.Command(filepath.Join(directory, theiaExecutable), "--hostname=127.0.0.1",
		"--electronUserData="+filepath.Join(profile, "electron"))
	command.Dir = directory
	for _, value := range os.Environ() {
		name, _, _ := strings.Cut(value, "=")
		switch strings.ToUpper(name) {
		case "THEIA_CONFIG_DIR", "THEIA_PLUGINS", "ELECTRON_RUN_AS_NODE":
			continue
		}
		command.Env = append(command.Env, value)
	}
	command.Env = append(command.Env, "THEIA_CONFIG_DIR="+profile)
	log, err := os.Create(filepath.Join(profile, "launch.log"))
	if err != nil {
		m.fail(err)
		return
	}
	command.Stdout, command.Stderr = log, log
	if err := command.Start(); err != nil {
		log.Close()
		m.fail(err)
		return
	}
	go func() {
		err := command.Wait()
		log.Close()
		if err != nil && m.post != nil {
			m.post(func() {
				if !m.windowClosed {
					m.fail(fmt.Errorf(uiText("Theia 工作台已退出。可查看启动日志 %s：%w"), log.Name(), err))
				}
			})
		}
	}()
}
