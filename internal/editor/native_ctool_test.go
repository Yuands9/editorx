//go:build windows || darwin

package editor

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/vivaui/viva/app"
)

type ctoolProbeFS struct {
	fs.FS
	report chan string
}

func (assets ctoolProbeFS) Open(path string) (fs.File, error) {
	if report, ok := strings.CutPrefix(path, "editorx-test-"); ok {
		select {
		case assets.report <- strings.TrimSuffix(report, ".gz"):
		default:
		}
		return nil, fs.ErrNotExist
	}
	return assets.FS.Open(path)
}

func TestNativeCtoolOfflineTools(t *testing.T) {
	path := os.Getenv("EDITORX_TEST_CTOOL_ARCHIVE")
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" || path == "" {
		t.Skip("set VIVA_NATIVE_SMOKE and EDITORX_TEST_CTOOL_ARCHIVE to test the packaged WebView")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	spec := doccomponents.Spec{Bytes: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	archive, err := readDocumentComponent(path, spec)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	setNativeWebViewProfile(t, root)
	t.Setenv("EDITORX_COMPONENT_SOURCE", "http://127.0.0.1:1")
	m := newEditorApp()
	m.dataDirectory = root
	m.cacheDocumentComponent(doccomponents.Ctool, archive)
	m.openCtool()
	report := make(chan string, 8)
	m.ctool.assets = ctoolProbeFS{FS: m.ctool.assets, report: report}
	done := make(chan struct{})
	defer close(done)
	var failure string
	err = runNativeTestApplication(func(application *app.Application) error {
		if err := openEditorWindow(application, m); err != nil {
			return err
		}
		deadline := time.Now().Add(40 * time.Second)
		finished := false
		go func() {
			ticker := time.NewTicker(150 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					application.Post(func() {
						if finished {
							return
						}
						finish := func(issue string) {
							failure, finished = issue, true
							m.closeCtool()
							application.Quit()
						}
						select {
						case result := <-report:
							if result == "ok" {
								finish("")
							} else {
								finish(result)
							}
							return
						default:
						}
						if m.ctool.issue != "" || time.Now().After(deadline) {
							finish(fmt.Sprintf("Ctool browser did not finish: ready=%v, view=%v, issue=%s", m.webReady, m.ctool.view != nil, m.ctool.issue))
							return
						}
						if m.ctool.view != nil {
							m.ctool.view.Eval(ctoolToolSmoke)
						}
					})
				}
			}
		}()
		return nil
	})
	if err != nil || failure != "" {
		t.Fatalf("Ctool native offline tools: %v, %s", err, failure)
	}
}

const ctoolToolSmoke = `(() => {
    // The Ctool home route redirects to its default tool after mounting.
    if (window.editorxCtoolTest || !location.hash.startsWith('#/tool/') ||
        !document.querySelector('.ctool-main-tool')?.firstElementChild) return;
    window.editorxCtoolTest = true;
    const wait = async (read, label) => {
        for (let attempt = 0; attempt < 80; attempt++) {
            const value = read();
            if (value) return value;
            await new Promise(resolve => setTimeout(resolve, 100));
        }
        throw new Error(label);
    };
    const result = expected => [...document.querySelectorAll('textarea')].some(area => area.value === expected);
    const output = expected => [...document.querySelectorAll('textarea[readonly]')].some(area => area.value === expected);
    const go = (tool, input) => { location.hash = '/tool/' + tool + '?input=' + encodeURIComponent(input); };
    const cipherOptions = async () => {
        await wait(() => document.querySelector('.ctool-page-option input'), 'aes-fields');
        for (const label of document.querySelectorAll('.ctool-page-option .ctool-input-label')) {
            const value = label.textContent.trim();
            if (value !== 'key' && value !== 'iv') continue;
            const field = label.closest('.ctool-input').querySelector('input');
            field.value = value === 'key' ? '0123456789abcdef' : 'fedcba9876543210';
            field.dispatchEvent(new Event('input', {bubbles:true}));
        }
    };
    const report = value => fetch('editorx-test-' + value).catch(() => {});
    (async () => {
        go('base64/encoder', 'abc');
        await wait(() => output('YWJj'), 'base64-encode');
        go('base64/decoder', 'YWJj');
        await wait(() => output('abc'), 'base64-decode');
        go('hash', 'abc');
        await wait(() => result('ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad'), 'sha256');
        go('encrypt/aes/encrypt', 'EditorX');
        await cipherOptions();
        const cipher = 'ud0aLeVYMTlrlJJMAsFS2A==';
        await wait(() => output(cipher), 'aes-encrypt');
        go('encrypt/aes/decrypt', cipher);
        await wait(() => !output(cipher), 'aes-decrypt-route');
        await cipherOptions();
        await wait(() => output('EditorX'), 'aes-decrypt');
        report('ok');
    })().catch(error => report(error.message));
})()`
