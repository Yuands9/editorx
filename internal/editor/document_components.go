package editor

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
	"weak"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/Yuands9/editorx/internal/markdownoutput/exportpdf"
	"github.com/Yuands9/editorx/internal/version"
	"github.com/vivaui/viva/ui"
)

// Set by the release packer. The executable pins the complete archive digests.
var documentComponentManifest, extensionHostManifest, ctoolComponentManifest, drawioComponentManifest, theiaComponentManifest string

const documentComponentTagPrefix = "components-v"
const documentResourceKeepBytes = 24 << 20
const documentResourceIdle = 45 * time.Second

type documentComponentSource struct {
	base   string
	client *http.Client
}

var documentComponents = sync.OnceValue(func() map[string]doccomponents.Spec {
	specs := make(map[string]doccomponents.Spec)
	for _, encoded := range []string{documentComponentManifest, extensionHostManifest, ctoolComponentManifest, drawioComponentManifest, theiaComponentManifest} {
		raw, err := base64.RawURLEncoding.DecodeString(encoded)
		var manifest map[string]doccomponents.Spec
		if err == nil && json.Unmarshal(raw, &manifest) == nil {
			for kind, spec := range manifest {
				specs[kind] = spec
			}
		}
	}
	return specs
})

type documentComponentRequest struct {
	kind, label, problem string
	localPackage         string
	spec                 doccomponents.Spec
	open                 bool
	resume, dismiss      func()
	progress             dictionaryProgress
	task                 *ui.EffectState[*doccomponents.Archive, int]
}

func documentComponentLabel(kind string) string {
	switch kind {
	case doccomponents.Excel:
		return uiText("Excel 编辑")
	case doccomponents.PDF:
		return uiText("PDF 预览")
	case doccomponents.Excalidraw:
		return uiText("Excalidraw 白板")
	case doccomponents.Ctool:
		return "Ctool"
	case doccomponents.Drawio:
		return "draw.io"
	case doccomponents.TheiaWindows:
		return uiText("Theia 扩展工作台（试用）")
	case extensionHostKind:
		return uiText("扩展运行环境")
	default:
		return uiText("中文 PDF 导出字体")
	}
}

func readDocumentComponent(path string, spec doccomponents.Spec) (*doccomponents.Archive, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return doccomponents.Read(file, spec)
}

// The per-window caches own the lifetime. A weak reference shares immutable
// verified bytes without keeping an expired component alive in the process.
type sharedDocumentArchive struct {
	info    os.FileInfo
	archive weak.Pointer[doccomponents.Archive]
}

var sharedDocumentArchives sync.Map // doccomponents.Spec -> sharedDocumentArchive

func sharedDocumentComponent(path string, spec doccomponents.Spec) (*doccomponents.Archive, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if previous, ok := sharedDocumentArchives.Load(spec); ok {
		entry := previous.(sharedDocumentArchive)
		if archive := entry.archive.Value(); archive != nil && info.Size() == spec.Bytes && info.ModTime().Equal(entry.info.ModTime()) && os.SameFile(info, entry.info) {
			return archive, nil
		}
	}
	archive, err := doccomponents.ReadInstalled(file, spec, path)
	if err == nil {
		sharedDocumentArchives.Store(spec, sharedDocumentArchive{info, weak.Make(archive)})
	}
	return archive, err
}

func bundledComponentDirectory(exe string) string {
	folder := filepath.Dir(exe)
	if runtime.GOOS == "darwin" {
		folder = filepath.Join(folder, "..", "Resources")
	}
	return filepath.Join(folder, doccomponents.Folder)
}

func (m *editorApp) documentComponent(kind string) (*doccomponents.Archive, error) {
	if archive := m.documentResources[kind]; archive != nil {
		if m.documentResourceUsed != nil {
			m.documentResourceUsed[kind] = time.Now()
		}
		return archive, nil
	}
	spec := documentComponents()[kind]
	if !spec.Valid() {
		return nil, errors.New(uiText("此版本缺少文档组件清单"))
	}
	name := spec.Filename(kind)
	archive, localErr := sharedDocumentComponent(filepath.Join(m.dataDirectory, doccomponents.Folder, name), spec)
	if archive == nil {
		if exe, err := os.Executable(); err == nil {
			if bundled, err := sharedDocumentComponent(filepath.Join(bundledComponentDirectory(exe), name), spec); err == nil {
				archive = bundled
			} else if !errors.Is(err, fs.ErrNotExist) {
				localErr = err
			}
		}
	}
	if archive != nil {
		m.cacheDocumentComponent(kind, archive)
		return archive, nil
	}
	return nil, localErr
}

func (m *editorApp) cacheDocumentComponent(kind string, archive *doccomponents.Archive) {
	if m.documentResources == nil {
		m.documentResources = make(map[string]*doccomponents.Archive)
	}
	if m.documentResourceUsed == nil {
		m.documentResourceUsed = make(map[string]time.Time)
	}
	m.documentResources[kind] = archive
	m.documentResourceUsed[kind] = time.Now()
	m.reclaimDocumentResources(time.Now())
}

func (m *editorApp) reclaimDocumentResources(now time.Time) time.Time {
	var retained int64
	for kind, archive := range m.documentResources {
		if used := m.documentResourceUsed[kind]; !used.IsZero() && now.Sub(used) >= documentResourceIdle {
			delete(m.documentResources, kind)
			delete(m.documentResourceUsed, kind)
		} else {
			retained += archive.Size()
		}
	}
	for {
		var oldest time.Time
		var first string
		for kind := range m.documentResources {
			if used := m.documentResourceUsed[kind]; first == "" || used.Before(oldest) {
				first, oldest = kind, used
			}
		}
		if retained <= documentResourceKeepBytes || len(m.documentResources) <= 1 {
			if first == "" || oldest.IsZero() {
				return time.Time{}
			}
			return oldest.Add(documentResourceIdle)
		}
		retained -= m.documentResources[first].Size()
		delete(m.documentResources, first)
		delete(m.documentResourceUsed, first)
	}
}

func (m *editorApp) viewerAssets(kind string) (fs.FS, error) {
	if !externalDocumentComponents {
		return fs.Sub(officeAssets, officeAssetDirectory)
	}
	return m.documentComponent(kind)
}

func documentPDFFont(archive *doccomponents.Archive) ([]byte, error) {
	compressed, err := archive.Asset(doccomponents.FontFile)
	if err != nil {
		return nil, err
	}
	return exportpdf.DecodeBundledFont(compressed)
}

func (m *editorApp) requestDocumentComponent(kind string, problem error, resume, dismiss func()) {
	if m.documentComponentDownload != nil {
		return
	}
	spec := documentComponents()[kind]
	valid := spec.Valid()
	if kind == doccomponents.TheiaWindows {
		valid = spec.ValidSize(doccomponents.TheiaMaxBytes)
	}
	if !valid {
		dismiss()
		m.fail(problem)
		return
	}
	request := &documentComponentRequest{
		kind: kind, label: documentComponentLabel(kind), spec: spec, open: true,
		resume: resume, dismiss: dismiss,
	}
	if kind == doccomponents.TheiaWindows {
		request.localPackage = bundledTheiaArchive(spec)
	}
	if !errors.Is(problem, fs.ErrNotExist) {
		request.problem = uiText("本地组件无法读取，可重新下载。")
	}
	m.documentComponentDownload = request
	m.invalidator.Invalidate()
}

func documentComponentSources(number string) []documentComponentSource {
	// A loopback mirror is useful for an offline installer or release verification.
	if local, err := url.Parse(os.Getenv("EDITORX_COMPONENT_SOURCE")); err == nil &&
		local.Scheme == "http" && local.Hostname() == "127.0.0.1" && local.User == nil &&
		local.RawQuery == "" && local.Fragment == "" && (local.Path == "" || local.Path == "/") {
		return []documentComponentSource{{"http://" + local.Host + "/", &http.Client{
			Timeout:       editorUpdateHTTP.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}}}
	}
	if release, err := editorReleaseForTag(number, "0.56.9"); err != nil || release.comparison <= 0 {
		return []documentComponentSource{{editorRepositoryURL + "/releases/download/v" + number + "/", editorUpdateHTTP}}
	}
	tag := documentComponentTagPrefix + number
	return []documentComponentSource{
		{editorRepositoryURL + "/releases/download/" + tag + "/", editorUpdateHTTP},
		{officialCNBRepository + "/-/releases/download/" + tag + "/", editorCNBHTTP},
	}
}

func downloadDocumentComponent(ctx context.Context, sources []documentComponentSource, name string, spec doccomponents.Spec, path string, progress *dictionaryProgress) error {
	var downloadErr error
	for index, source := range sources {
		attempt := ctx
		cancel := func() {}
		client := source.client
		timeout := time.Minute
		if spec.Bytes > 32<<20 {
			largeDownload := *client
			largeDownload.Timeout = 0
			client = &largeDownload
			timeout = 15 * time.Minute
		}
		if index < len(sources)-1 {
			attempt, cancel = context.WithTimeout(ctx, timeout)
		}
		err := downloadOfflineArchive(attempt, client, offlineArchive{URL: source.base + name, SHA256: spec.SHA256, Bytes: spec.Bytes}, path, progress)
		cancel()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var localErr *os.PathError
		if errors.As(err, &localErr) {
			return err
		}
		downloadErr = errors.Join(downloadErr, err)
		if index < len(sources)-1 {
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			progress.received.Store(0)
			progress.notified = 0
		}
	}
	return downloadErr
}

func installDocumentComponent(ctx context.Context, directory, kind string, spec doccomponents.Spec, progress *dictionaryProgress) (*doccomponents.Archive, error) {
	if !spec.Valid() {
		return nil, errors.New(uiText("此版本缺少文档组件清单"))
	}
	directory = filepath.Join(directory, doccomponents.Folder)
	name := spec.Filename(kind)
	target := filepath.Join(directory, name)
	if archive, err := sharedDocumentComponent(target, spec); err == nil {
		return archive, nil
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	temporary, err := os.MkdirTemp(directory, ".download-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(temporary)
	path := filepath.Join(temporary, name)
	if err := downloadDocumentComponent(ctx, documentComponentSources(version.Number), name, spec, path, progress); err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	archive, err := doccomponents.ReadInstalled(file, spec, target)
	file.Close()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := replaceSavedFile(path, target); err != nil {
		if installed, readErr := sharedDocumentComponent(target, spec); readErr == nil {
			return installed, nil
		}
		return nil, err
	}
	return archive, nil
}

func (m *editorApp) updateDocumentComponent(c ui.C) {
	request := m.documentComponentDownload
	if request == nil || request.task == nil {
		return
	}
	ui.Effect(c, request.task, 0)
	archive, err, done := request.task.Take()
	if !done {
		return
	}
	request.task = nil
	if err != nil {
		request.problem = err.Error()
		return
	}
	m.documentComponentDownload = nil
	if archive != nil {
		m.cacheDocumentComponent(request.kind, archive)
	}
	resume := func() {
		if m.windowClosed {
			return
		}
		request.resume()
		m.invalidator.Invalidate()
	}
	if m.post != nil {
		m.post(resume)
	} else {
		c.After(resume)
	}
}

func (m *editorApp) documentComponentDialog(c ui.C) {
	request := m.documentComponentDownload
	if request == nil {
		return
	}
	message, action := "首次使用需要下载 %.2f MiB。下载后可离线使用。", "下载并继续"
	if request.kind == doccomponents.TheiaWindows {
		message = "首次使用需要下载 %.2f MiB。工作台和已安装的离线扩展可以断网使用。"
		if request.localPackage != "" {
			message, action = "已找到 %.2f MiB 的本地组件包。安装后可打开独立的 Theia 工作台。", "安装并打开"
		}
	}
	ui.ModalWith(c, &request.open, request.label, ui.ModalSpec{Width: 405}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Wrap(c, fmt.Sprintf(uiText(message), float64(request.spec.Bytes)/(1<<20))).FillWidth()
			if request.task != nil {
				ui.Progress(c, min(1, float32(request.progress.received.Load())/float32(request.spec.Bytes))).FillWidth()
			}
			if request.problem != "" {
				ui.Wrap(c, request.problem).FillWidth().Color(m.theme.Danger)
			}
		})
	}, func() {
		if ui.Button(c, uiText("取消")).Ghost().Clicked() {
			request.open = false
		}
		if ui.Button(c, uiText(action)).Disabled(request.task != nil).Clicked() {
			request.problem = ""
			request.progress = dictionaryProgress{invalidate: m.invalidator.Invalidate}
			directory := m.dataDirectory
			request.task = ui.NewEffect[*doccomponents.Archive, int](func(ctx context.Context) (*doccomponents.Archive, error) {
				if request.kind == doccomponents.TheiaWindows {
					ctx, cancel := context.WithTimeout(ctx, 35*time.Minute)
					defer cancel()
					return nil, installTheiaWorkbench(ctx, directory, request.spec, request.localPackage, &request.progress)
				}
				ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
				defer cancel()
				return installDocumentComponent(ctx, directory, request.kind, request.spec, &request.progress)
			})
		}
	})
	if !request.open {
		m.documentComponentDownload = nil
		request.dismiss()
	}
}
