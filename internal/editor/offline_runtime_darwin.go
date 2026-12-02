package editor

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

var offlineRuntime = macOfflineRuntime()

func macOfflineRuntime() offlineComponent {
	var archives []offlineArchive
	switch runtime.GOARCH {
	case "arm64":
		archives = []offlineArchive{
			{"https://files.pythonhosted.org/packages/23/94/088a59d079422b2202b68c2f4d4fee5d244ac92c07a1782ea8724184fa48/ctranslate2-4.6.0-cp39-cp39-macosx_11_0_arm64.whl", "fbee3bc08f63b263b942631f1d49af9c27851ce1796ac8f69aa6c1048513878f", 1290099},
			{"https://files.pythonhosted.org/packages/79/91/b54a528e0789cd7986341ed3909bec56365c3b672daef8b10aa4098238f0/sentencepiece-0.2.0-cp39-cp39-macosx_11_0_arm64.whl", "3f1ec95aa1e5dab11f37ac7eff190493fd87770f7a8b81ebc9dd768d1a3c8704", 1181534},
		}
	case "amd64":
		archives = []offlineArchive{
			{"https://files.pythonhosted.org/packages/c7/d1/a2ae7263cda3e0a217133eeb511e2a6b69d71f569fa2c34833c5467c0e65/ctranslate2-4.6.0-cp39-cp39-macosx_10_13_x86_64.whl", "9bf6b954ca9a2d82d5d0f701eaf980c00ef58998aea71ce0b1c4f9ed3cc66c4d", 13300964},
			{"https://files.pythonhosted.org/packages/6e/a6/df28bc0b6a2a86416232c0a5f0d69a9cb7244bb95cb5dcdfcbf01cced8a6/sentencepiece-0.2.0-cp39-cp39-macosx_10_9_x86_64.whl", "298f21cc1366eb60311aedba3169d30f885c363ddbf44214b0a587d2908141ad", 1238898},
		}
	}
	return offlineComponent{ID: "runtime-darwin-cp39-" + runtime.GOARCH, Label: "运行时", Archives: archives, Required: []string{"ctranslate2/_ext.cpython-39-darwin.so", "sentencepiece/__init__.py"}}
}

func offlinePython39() (string, error) {
	// Prefer an explicitly versioned interpreter. The Python bundled with Ventura's
	// Command Line Tools is also 3.9. Avoid triggering the system's installer prompt.
	for _, path := range []string{"/opt/homebrew/bin/python3.9", "/usr/local/bin/python3.9", "/Library/Frameworks/Python.framework/Versions/3.9/bin/python3.9", "/Library/Developer/CommandLineTools/usr/bin/python3", "/Applications/Xcode.app/Contents/Developer/usr/bin/python3"} {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			verify, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			cmd := exec.CommandContext(verify, path, "-I", "-S", "-c", "import sys,platform;assert sys.version_info[:2]==(3,9) and platform.machine()==sys.argv[1]", map[string]string{"arm64": "arm64", "amd64": "x86_64"}[runtime.GOARCH])
			err := cmd.Run()
			cancel()
			if err == nil {
				return path, nil
			}
		}
	}
	return "", errors.New("离线翻译需要 CPython 3.9，请安装 Python 3.9 或包含该版本的 Xcode Command Line Tools。")
}
func offlineWorkerCommand(ctx context.Context, dir string) (*exec.Cmd, error) {
	python, err := offlinePython39()
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, python, "-I", "-B", "-c", offlineTranslationWorker, filepath.Clean(dir)), nil
}

func checkOfflineRuntime() error { _, err := offlinePython39(); return err }
