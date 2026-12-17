package editor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yuands9/editorx/internal/updatedelta"
	"github.com/vivaui/viva/app"
)

func TestUpdateDownloadsDeltaAndFallsBack(t *testing.T) {
	old, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	current := append(bytes.Clone(old), []byte("new release")...)
	var delta bytes.Buffer
	if err := updatedelta.Build(&delta, old, current); err != nil {
		t.Fatal(err)
	}
	if delta.Len() > len(current)/20 {
		t.Fatalf("small change produced a large delta: %d bytes", delta.Len())
	}
	oldPath := filepath.Join(t.TempDir(), updateExecutable)
	if err := os.WriteFile(oldPath, old, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		patch    []byte
		wantFull int32
	}{
		{"matching base", delta.Bytes(), 0},
		{"damaged delta", delta.Bytes()[:delta.Len()-2], 1},
		{"older release without delta", nil, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var full, attempts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/" + updateExecutable:
					full.Add(1)
					_, _ = w.Write(current)
				case "/" + updatedelta.Filename(updateExecutable, sha256.Sum256(old)):
					attempts.Add(1)
					if tc.patch == nil {
						http.NotFound(w, r)
						return
					}
					_, _ = w.Write(tc.patch)
				default:
					t.Errorf("unexpected request: %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			release := editorRelease{Download: server.URL + "/" + updateExecutable, Size: int64(len(current)), Checksum: sha256.Sum256(current)}
			stage := filepath.Join(t.TempDir(), "staged.exe")
			if err := os.WriteFile(stage, nil, 0600); err != nil {
				t.Fatal(err)
			}
			if err := downloadEditorUpgrade(context.Background(), server.Client(), server.Client(), "", release, oldPath, stage, &dictionaryProgress{}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(stage)
			if err != nil || sha256.Sum256(data) != release.Checksum || attempts.Load() != 1 || full.Load() != tc.wantFull {
				t.Fatalf("update mismatch: error=%v delta=%d full=%d", err, attempts.Load(), full.Load())
			}
		})
	}
}

func TestUpdateUsesPublicAttachmentDigestAfterGitHub403(t *testing.T) {
	checksum := sha256.Sum256([]byte("release fixture"))
	path := "/Yuands9/editorx/releases/download/v0.45.0/" + updateExecutable
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api":
			w.WriteHeader(http.StatusForbidden)
		case "/releases/latest":
			http.Redirect(w, r, "/releases/tag/v0.45.0", http.StatusFound)
		case "/releases/expanded_assets/v0.45.0":
			fmt.Fprintf(w, `<ul><li><a href="https://example.org%s">EditorX.exe</a>
			<clipboard-copy value="sha256:%064d"></clipboard-copy></li>
			<li><a href="%s">EditorX.exe</a>
			<clipboard-copy value="sha256:%x"></clipboard-copy></li></ul>`, path, 0, path, checksum)
		default:
			t.Errorf("unexpected request: %v", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	var cache editorUpdateCache
	release, err := checkEditorRelease(context.Background(), server.Client(), unavailableUpdateMirror(),
		server.URL+"/api", server.URL+"/releases/latest", "0.43.0", &cache)
	if err != nil || release.PageOnly || release.Size != 0 || release.Checksum != checksum ||
		release.Download != "https://github.com"+path || release.comparison <= 0 {
		t.Fatalf("expected downloadable update after HTTP 403: %+v, %v", release, err)
	}
	cache.Release = release
	directory := t.TempDir()
	if err := (&editorUpdateState{cache: cache}).save(directory); err != nil {
		t.Fatal(err)
	}
	if saved, err := readEditorUpdateCache(directory, "0.43.0"); err != nil || saved.Release.Checksum != checksum {
		t.Fatalf("verified public attachment was not cached: %+v, %v", saved.Release, err)
	}
}

func TestUpdateDownloadsVerifiedExecutableAndPreservesPrevious(t *testing.T) {
	binary, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	checksum := sha256.Sum256(binary)
	record := githubEditorRelease{Tag: "v0.32.10", Assets: []githubReleaseAsset{{
		Name: updateExecutable, Digest: "sha256:" + hex.EncodeToString(checksum[:]), State: "uploaded", Size: int64(len(binary)),
		URL: editorRepositoryURL + "/releases/download/v0.32.10/" + updateExecutable,
	}}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file" {
			_, _ = w.Write(binary)
			return
		}
		_ = json.NewEncoder(w).Encode(record)
	}))
	defer server.Close()

	release, err := fetchEditorRelease(context.Background(), server.Client(), server.URL, "0.32.9", &editorUpdateCache{})
	if err != nil || release.comparison != 1 || release.Checksum != checksum {
		t.Fatalf("release = %+v, %v", release, err)
	}
	release.Download, release.Size = server.URL+"/file", 0
	directory := t.TempDir()
	current := filepath.Join(directory, updateExecutable)
	staged := filepath.Join(directory, "verified.exe")
	for _, file := range []string{current, staged} {
		if err := os.WriteFile(file, []byte("previous"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := downloadEditorUpdate(context.Background(), server.Client(), release, staged, io.Discard); err != nil {
		t.Fatal(err)
	}
	update, err := replaceEditorExecutable(current, staged)
	if err != nil {
		t.Fatal(err)
	}
	if prior, err := os.ReadFile(update.backup); err != nil || string(prior) != "previous" {
		t.Fatalf("update did not preserve the previous copy: %q, %v", prior, err)
	}

	invalid := filepath.Join(directory, "invalid.exe")
	if err := os.WriteFile(invalid, nil, 0600); err != nil {
		t.Fatal(err)
	}
	release.Checksum[0] ^= 1
	if err := downloadEditorUpdate(context.Background(), server.Client(), release, invalid, io.Discard); err == nil {
		t.Fatal("download accepted a file with a different SHA-256")
	}
	if _, err := os.Stat(invalid); !os.IsNotExist(err) {
		t.Fatalf("failed download left an executable behind: %v", err)
	}
	if _, err := replaceEditorExecutable(current, invalid); err == nil {
		t.Fatal("replacing with a missing download should fail")
	}
	if restored, err := os.ReadFile(current); err != nil || sha256.Sum256(restored) != checksum {
		t.Fatal("failed install did not restore the working binary")
	}
	if prior, err := os.ReadFile(update.backup); err != nil || string(prior) != "previous" {
		t.Fatal("failed install removed the previous backup")
	}
	cleanupPreviousEditorExecutable(current)
	if _, err := os.Stat(update.backup); !os.IsNotExist(err) {
		t.Fatalf("a successful startup kept the previous executable: %v", err)
	}
	if currentData, err := os.ReadFile(current); err != nil || sha256.Sum256(currentData) != checksum {
		t.Fatal("cleanup changed the current executable")
	}
}

func TestUpdateDownloadContinuesAcrossWindowsAndCleansCancellation(t *testing.T) {
	binary, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	allow := make(chan struct{}, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(binary[:512<<10])
		w.(http.Flusher).Flush()
		select {
		case <-allow:
			_, _ = w.Write(binary[512<<10:])
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	previous := editorUpdateHTTP
	editorUpdateHTTP = server.Client()
	defer func() { editorUpdateHTTP = previous }()
	store, err := openSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	desktop := &editorDesktop{store: store, update: editorUpdateState{initialized: true, cache: editorUpdateCache{Release: testEditorRelease(t, 1)}}}
	release := &desktop.update.cache.Release
	release.Download, release.Size, release.Checksum = server.URL, int64(len(binary)), sha256.Sum256(binary)
	desktop.update.cache.SkippedVersion = release.Version
	first, second := newEditorApp(), newEditorApp()
	for _, window := range []*editorApp{first, second} {
		store.attach(window)
		window.desktop = desktop
	}
	s := openTestSession(t, second)
	defer desktop.update.close()
	first.downloadEditorRelease()
	if !desktop.update.available() {
		t.Fatal("manual download of a skipped version has no progress entry")
	}
	path, job := desktop.update.staged, desktop.update.download
	second.downloadEditorRelease()
	if desktop.update.download != job {
		t.Fatal("second window started a duplicate download")
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return desktop.update.progress.received.Load() >= 512<<10 }, time.Second); err != nil {
		t.Fatal(err)
	}
	first.releaseWindowState()
	if desktop.update.download != job {
		t.Fatal("closing one window stopped the download")
	}
	allow <- struct{}{}
	if err := s.WaitFor(func(app.Snapshot) bool { second.updateProgress(); return desktop.update.download == nil }, 4*time.Second); err != nil {
		t.Fatal(err)
	}
	if desktop.update.problem != "" || desktop.update.staged != path {
		t.Fatal("download not ready", desktop.update.problem)
	}
	data, err := os.ReadFile(path)
	if err != nil || sha256.Sum256(data) != release.Checksum {
		t.Fatal("staged file not verified", err)
	}
	second.update.open = true
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Locate("button:安装并重启"); err != nil {
		t.Fatal(err)
	}
	if directory := os.Getenv("VIVA_PREVIEW_DIR"); directory != "" {
		if err := s.Screenshot(filepath.Join(directory, "update-ready.png")); err != nil {
			t.Fatal(err)
		}
	}
	second.cancelEditorDownload()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("discarding ready update left staged file", err)
	}
	second.downloadEditorRelease()
	path = desktop.update.staged
	if err := s.WaitFor(func(app.Snapshot) bool { return desktop.update.progress.received.Load() >= 512<<10 }, time.Second); err != nil {
		t.Fatal(err)
	}
	second.cancelEditorDownload()
	if err := s.WaitFor(func(app.Snapshot) bool { _, err := os.Stat(path); return os.IsNotExist(err) }, 2*time.Second); err != nil {
		t.Fatal("canceled download left a file", err)
	}
}

func TestUpdateOffersAndSavesCNBWhenGitHubDownloadIsBlocked(t *testing.T) {
	binary, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	release := testEditorRelease(t, 1)
	release.Size, release.Checksum = 0, sha256.Sum256(binary)
	var githubCalls, mirrorCalls atomic.Int32
	deltaName := updatedelta.Filename(updateExecutable, release.Checksum)
	github := &http.Client{Transport: updateTestTransport(func(request *http.Request) (*http.Response, error) {
		if strings.HasSuffix(request.URL.Path, "/"+deltaName) {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		githubCalls.Add(1)
		if request.URL.String() != release.Download {
			t.Errorf("wrong GitHub download: %s", request.URL)
		}
		return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	mirror := &http.Client{Transport: updateTestTransport(func(request *http.Request) (*http.Response, error) {
		if strings.HasSuffix(request.URL.Path, "/"+deltaName) {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		mirrorCalls.Add(1)
		expected := officialCNBRepository + "/-/releases/download/v" + release.Version + "/" + updateExecutable
		if request.URL.String() != expected {
			t.Errorf("wrong official mirror download: %s", request.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(binary))}, nil
	})}
	previous, previousMirror := editorUpdateHTTP, editorCNBHTTP
	editorUpdateHTTP, editorCNBHTTP = github, mirror
	t.Cleanup(func() { editorUpdateHTTP, editorCNBHTTP = previous, previousMirror })
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	state := m.editorUpdates()
	state.cache.Release = release
	t.Cleanup(state.close)
	s := openTestSession(t, m)
	m.update.open = true
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if !s.HasText("官方镜像（GitHub）") {
		t.Fatal("the update dialog did not display the default download source")
	}
	for _, option := range []string{"CNB", "官方镜像（GitHub）"} {
		if err := s.ClickLabel("combobox:更新源"); err != nil {
			t.Fatal(err)
		}
		if err := s.ClickLabel("option:" + option); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ClickLabel("button:下载更新"); err != nil {
		t.Fatal(err)
	}
	rejected := state.staged
	if err := s.WaitFor(func(app.Snapshot) bool { return state.downloadFallback && m.update.open }, 5*time.Second); err != nil {
		t.Fatal(err, state.problem)
	}
	if !s.HasText("官方镜像下载失败") || !s.HasText("CNB") || !s.HasText("中英双向离线整句翻译") ||
		githubCalls.Load() != 1 || mirrorCalls.Load() != 0 {
		t.Fatal("the update dialog should select CNB and wait before retrying")
	}
	if _, err := os.Stat(rejected); !os.IsNotExist(err) {
		t.Fatalf("failed GitHub download left an executable behind: %v", err)
	}
	if saved, err := readApplicationPreferences(m.dataDirectory); err != nil || saved.updateSource() != updateSourceCNB {
		t.Fatalf("CNB was not saved as the preferred download source: %v, %v", saved.UpdateSource, err)
	}
	if err := s.ClickLabel("button:从 CNB 下载"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return state.download == nil && state.staged != "" }, 5*time.Second); err != nil {
		t.Fatal(err, state.problem)
	}
	if data, err := os.ReadFile(state.staged); err != nil || sha256.Sum256(data) != release.Checksum {
		t.Fatal("the official mirror did not supply the verified executable", err)
	}
	second := newEditorApp()
	second.dataDirectory = m.dataDirectory
	reopened := second.editorUpdates()
	reopened.cache.Release = release
	t.Cleanup(reopened.close)
	second.downloadEditorRelease()
	if err := s.WaitFor(func(app.Snapshot) bool { second.updateProgress(); return reopened.download == nil }, 5*time.Second); err != nil {
		t.Fatal(err, reopened.problem)
	}
	if githubCalls.Load() != 1 || mirrorCalls.Load() != 2 || reopened.staged == "" {
		t.Fatal("another window did not begin its update with the saved CNB source")
	}
}

func TestEditorCNBMirrorVerificationAndFallback(t *testing.T) {
	repository, err := normalizeCNBRepository(" https://cnb.cool/group/sub/repository.git/ ")
	if err != nil || repository != "https://cnb.cool/group/sub/repository" {
		t.Fatalf("CNB URL = %q, %v", repository, err)
	}
	for _, address := range []string{"http://cnb.cool/group/repo", "https://cnb.cool.example/group/repo", "https://other@cnb.cool/group/repo", "https://cnb.cool/group/../repo", "https://cnb.cool/group/repo?id=1"} {
		if _, err := normalizeCNBRepository(address); err == nil {
			t.Fatalf("accepted CNB URL %s", address)
		}
	}
	binary, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	release := testEditorRelease(t, 1)
	release.Size, release.Checksum = int64(len(binary)), sha256.Sum256(binary)
	wantMirrorURL := repository + "/-/releases/download/v" + release.Version + "/" + updateExecutable
	for _, corrupted := range []bool{false, true} {
		t.Run(fmt.Sprintf("corrupted=%t", corrupted), func(t *testing.T) {
			var calls []string
			clientFor := func(expected string, payload []byte) *http.Client {
				return &http.Client{Transport: updateTestTransport(func(request *http.Request) (*http.Response, error) {
					calls = append(calls, request.URL.String())
					if request.URL.String() != expected {
						return nil, fmt.Errorf("unexpected URL: %v", request.URL)
					}
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(payload))}, nil
				})}
			}
			payload := binary
			if corrupted {
				payload = []byte("invalid mirror file")
			}
			path := filepath.Join(t.TempDir(), "staged.exe")
			if err := os.WriteFile(path, nil, 0600); err != nil {
				t.Fatal(err)
			}
			progress := &dictionaryProgress{invalidate: func() {}}
			err := downloadPreferredEditorUpdate(context.Background(), clientFor(release.Download, binary),
				clientFor(wantMirrorURL, payload), repository, release, path, progress)
			if err != nil {
				t.Fatal(err)
			}
			if len(calls) != 1 && !corrupted || len(calls) != 2 && corrupted || calls[0] != wantMirrorURL {
				t.Fatalf("unexpected source order: %v", calls)
			}
			if data, err := os.ReadFile(path); err != nil || sha256.Sum256(data) != release.Checksum ||
				progress.received.Load() != release.Size {
				t.Fatalf("staged update did not pass the intended verification: %v", err)
			}
		})
	}
}
