package editor

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const pythonNodeVersion = "22.24.0"

type pythonNodeDistribution struct {
	folder, executable, npmDirectory string
	archive                          offlineArchive
}

func pythonNodeRelease(goos, goarch string) pythonNodeDistribution {
	platform := goos
	if platform == "windows" {
		platform = "win"
	}
	architecture := goarch
	if architecture == "amd64" {
		architecture = "x64"
	}
	target := platform + "-" + architecture
	var checksum string
	var bytes int64
	// https://nodejs.org/dist/v22.24.0/SHASUMS256.txt.asc
	switch target {
	case "win-x64":
		checksum, bytes = "4263b6f719b291ceec663d4416100e745429f3981e76eb97d362409e635e3366", 35732120
	case "win-arm64":
		checksum, bytes = "05f458a6f16a9f035b1ee8e007416892b081fc3e3ce89f8f60feba99a8efae61", 31377385
	case "darwin-x64":
		checksum, bytes = "c31d8e8e0312aa534472f9bbc08745cc00df11ec32038a29a52c34a486478741", 51311203
	case "darwin-arm64":
		checksum, bytes = "3c50870c74752340f1413be9b5005f1b1d71dbbe8e1a890a9425568614a75b5b", 50034294
	default:
		return pythonNodeDistribution{}
	}
	distro := pythonNodeDistribution{
		folder:     "node-v" + pythonNodeVersion + "-" + target,
		executable: "bin/node", npmDirectory: "lib/node_modules/npm",
	}
	extension := ".tar.gz"
	if goos == "windows" {
		extension = ".zip"
		distro.executable, distro.npmDirectory = "node.exe", "node_modules/npm"
	}
	distro.archive = offlineArchive{
		URL: "https://nodejs.org/dist/v" + pythonNodeVersion + "/" + distro.folder + extension, SHA256: checksum, Bytes: bytes,
	}
	return distro
}

func (distro pythonNodeDistribution) directory(data string) string {
	return filepath.Join(pythonToolDirectory(data), "node", distro.folder)
}

func (distro pythonNodeDistribution) installed(directory string) string {
	if distro.executable == "" {
		return ""
	}
	node := filepath.Join(directory, filepath.FromSlash(distro.executable))
	if info, err := os.Stat(node); err != nil || !runnableTool(node, info) || info.Size() == 0 {
		return ""
	}
	npm := filepath.Join(directory, filepath.FromSlash(distro.npmDirectory), "bin", "npm-cli.js")
	if info, err := os.Stat(npm); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return ""
	}
	return node
}

func findPythonNode(data, project string) string {
	preferred := readIDERuntimeToolPaths(data, project)["Node.js"]
	if preferred != "" {
		if info, err := os.Stat(preferred); err == nil && runnableTool(preferred, info) {
			return preferred
		}
	}
	if node, err := exec.LookPath(toolName("node.exe")); err == nil {
		return node
	}
	distro := pythonNodeRelease(runtime.GOOS, runtime.GOARCH)
	return distro.installed(distro.directory(data))
}

func downloadPythonNode(ctx context.Context, data string, progress *dictionaryProgress) (string, error) {
	distro := pythonNodeRelease(runtime.GOOS, runtime.GOARCH)
	if distro.folder == "" {
		return "", errors.New(uiText("当前平台不支持自动下载 Node.js"))
	}
	client := *editorUpdateHTTP
	client.Timeout = 3 * time.Minute
	client.CheckRedirect = func(request *http.Request, previous []*http.Request) error {
		if len(previous) >= 6 || request.URL.Scheme != "https" || request.URL.Host != "nodejs.org" {
			return errors.New(uiText("Node.js 下载跳转无效"))
		}
		return nil
	}
	return installPythonNode(ctx, &client, data, distro, progress)
}

func installPythonNode(ctx context.Context, client *http.Client, data string, distro pythonNodeDistribution, progress *dictionaryProgress) (string, error) {
	destination := distro.directory(data)
	if node := distro.installed(destination); node != "" {
		return node, nil
	}
	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(parent, ".node-install-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	archive := filepath.Join(stage, "node.archive")
	progress.total.Store(distro.archive.Bytes)
	if err := downloadOfflineArchive(ctx, client, distro.archive, archive, progress); err != nil {
		return "", fmt.Errorf(uiText("下载 Node.js 失败：%w"), err)
	}
	directory := filepath.Join(stage, "runtime")
	if err := os.Mkdir(directory, 0700); err != nil {
		return "", err
	}
	if err := unpackPythonNode(ctx, archive, directory, distro); err != nil {
		return "", fmt.Errorf(uiText("解压 Node.js 失败：%w"), err)
	}
	if distro.installed(directory) == "" {
		return "", errors.New(uiText("Node.js 下载包缺少运行文件"))
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := renameExclusive(directory, destination); err != nil {
		if node := distro.installed(destination); node != "" {
			return node, nil
		}
		return "", err
	}
	return filepath.Join(destination, filepath.FromSlash(distro.executable)), nil
}

func unpackPythonNode(ctx context.Context, archive, directory string, distro pythonNodeDistribution) error {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer root.Close()
	relativeName := func(name string) string {
		relative, ok := strings.CutPrefix(name, distro.folder+"/")
		if ok && (relative == distro.executable || relative == "LICENSE" || strings.HasPrefix(relative, distro.npmDirectory+"/")) {
			return relative
		}
		return ""
	}
	var total int64
	writeEntry := func(name string, size int64, content io.Reader) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if name != path.Clean(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, "\\:") {
			return errors.New(uiText("离线组件包含无效路径"))
		}
		total += size
		if size < 0 || size > 200<<20 || total > 300<<20 {
			return errors.New(uiText("离线组件解压超过大小限制"))
		}
		if err := root.MkdirAll(filepath.Dir(filepath.FromSlash(name)), 0700); err != nil {
			return err
		}
		mode := os.FileMode(0600)
		if name == distro.executable {
			mode = 0700
		}
		file, err := root.OpenFile(filepath.FromSlash(name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		_, err = io.CopyN(file, content, size)
		return errors.Join(err, file.Close())
	}
	if strings.HasSuffix(distro.archive.URL, ".zip") {
		zipped, err := zip.OpenReader(archive)
		if err != nil {
			return err
		}
		defer zipped.Close()
		for _, entry := range zipped.File {
			name := relativeName(entry.Name)
			if name == "" || !entry.Mode().IsRegular() {
				continue
			}
			reader, err := entry.Open()
			if err != nil {
				return err
			}
			if err := errors.Join(writeEntry(name, int64(entry.UncompressedSize64), reader), reader.Close()); err != nil {
				return err
			}
		}
		return nil
	}
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	stream, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer stream.Close()
	tarball := tar.NewReader(io.LimitReader(stream, 350<<20))
	for {
		entry, err := tarball.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if name := relativeName(entry.Name); name != "" && entry.Typeflag == tar.TypeReg {
			if err := writeEntry(name, entry.Size, tarball); err != nil {
				return err
			}
		}
	}
}
