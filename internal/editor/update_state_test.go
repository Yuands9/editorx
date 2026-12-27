package editor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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

	"github.com/Yuands9/editorx/internal/version"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

type updateTestTransport func(*http.Request) (*http.Response, error)

func (transport updateTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func testEditorRelease(t *testing.T, patchOffset int) editorRelease {
	t.Helper()
	current, err := editorVersionParts(version.Number)
	if err != nil {
		t.Fatal(err)
	}
	offered := fmt.Sprintf("%d.%d.%d", current[0], current[1], current[2]+patchOffset)
	return editorRelease{
		Version: offered, Page: editorRepositoryURL + "/releases/tag/v" + offered,
		Download: editorRepositoryURL + "/releases/download/v" + offered + "/" + updateExecutable, Size: 38615552,
		Checksum: sha256.Sum256([]byte("fixture")), comparison: 1,
		Notes: "## 新功能\n\n- 支持中英双向离线整句翻译，组件按需下载。\n- 新版本在首页显示提示，查看说明后再下载。\n\n## 改进\n\n- 模板库和翻译面板跟随侧栏位置。\n- 下载时仍可继续编辑。\n\n## 修复\n\n- 修复首次打开时的白屏闪烁。\n- 修复未打开文件时侧栏按钮没有显示。",
	}
}

func TestUpdateWaitsForPlatformAndAcceptsSameVersion(t *testing.T) {
	const partial = "<!-- editorx-platforms:macos-arm64 -->"
	if editorPlatformPending(partial, "darwin", "arm64") || !editorPlatformPending(partial, "darwin", "amd64") ||
		!editorPlatformPending(partial, "windows", "arm64") || editorPlatformPending("legacy notes", "windows", "amd64") {
		t.Fatal("wrong platform availability")
	}
	release := testEditorRelease(t, 1)
	record := githubEditorRelease{Tag: "v" + release.Version, Body: partial}
	if manualPlatformUpdates {
		record.Body = "<!-- editorx-platforms:windows-amd64 -->"
	}
	client := &http.Client{Transport: updateTestTransport(func(request *http.Request) (*http.Response, error) {
		data, err := json.Marshal(record)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(data)))}, err
	})}
	cache := editorUpdateCache{ETag: "older"}
	got, err := fetchEditorRelease(t.Context(), client, latestReleaseAPI, version.Number, &cache)
	if err != nil || !got.Pending || got.comparison > 0 || got.Download != "" || cache.ETag != "" {
		t.Fatal("offered an unfinished platform", got, err)
	}
	cache.Release = got
	record.Body = "<!-- editorx-platforms:windows-amd64,windows-arm64,macos-amd64,macos-arm64 -->"
	record.Assets = []githubReleaseAsset{{
		Name: updateExecutable, Digest: "sha256:" + hex.EncodeToString(release.Checksum[:]), State: "uploaded", Size: release.Size, URL: release.Download,
	}}
	got, err = fetchEditorRelease(t.Context(), client, latestReleaseAPI, version.Number, &cache)
	if err != nil || got.Pending || got.comparison <= 0 || got.Version != release.Version || !manualPlatformUpdates && got.Checksum != release.Checksum {
		t.Fatal("same version did not become available", got, err)
	}
}

func TestUpdatePendingRetainsVerifiedPreviousPackage(t *testing.T) {
	if manualPlatformUpdates {
		t.Skip("Windows automatic updates")
	}
	previous, next := testEditorRelease(t, 1), testEditorRelease(t, 2)
	cache := editorUpdateCache{Release: previous, ETag: "stale"}
	hash := hex.EncodeToString(previous.Checksum[:])
	client := &http.Client{Transport: updateTestTransport(func(request *http.Request) (*http.Response, error) {
		var data string
		switch request.URL.String() {
		case latestReleaseAPI:
			data = fmt.Sprintf(`{"tag_name":"v%s","body":"<!-- editorx-platforms:macos-arm64 -->"}`, next.Version)
		case editorRepositoryURL + "/releases/expanded_assets/v" + previous.Version:
			data = fmt.Sprintf(`<li><a href="%s">Windows</a><clipboard-copy value="sha256:%s"></clipboard-copy></li>`, previous.Download, hash)
		default:
			t.Fatalf("unexpected request %s", request.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	got, err := checkEditorRelease(t.Context(), client, client, latestReleaseAPI, latestReleasePage, version.Number, &cache)
	if err != nil || !got.Pending || got.Version != previous.Version || got.Download != previous.Download || cache.ETag != "" {
		t.Fatal("lost verified update", got, err)
	}
	cache.Release = got
	hash = strings.Repeat("1", 64)
	got, err = checkEditorRelease(t.Context(), client, client, latestReleaseAPI, latestReleasePage, version.Number, &cache)
	if err != nil || !got.Pending || got.Download != "" {
		t.Fatal("offered a changed installer", got, err)
	}
}

func TestUpdateWaitsForPlatformOnPublicPages(t *testing.T) {
	release := testEditorRelease(t, 1)
	tag := "v" + release.Version
	body := "<!-- editorx-platforms:windows-amd64 -->"
	other := "EditorX.exe"
	if !manualPlatformUpdates {
		body, other = "<!-- editorx-platforms:macos-arm64 -->", "EditorX-macos-arm64.zip"
	}
	client := &http.Client{Transport: updateTestTransport(func(request *http.Request) (*http.Response, error) {
		data := fmt.Sprintf(`<li><a href="/Yuands9/editorx/releases/download/%s/%s">Another platform</a></li>`, tag, other)
		if request.URL.Host == "cnb.cool" {
			data = fmt.Sprintf(`<script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"releasesDetailData":{"release":{"tagRef":"refs/tags/%s","body":%q}}}}}</script>`, tag, body)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	mirrored, err := fetchCNBEditorRelease(t.Context(), client, version.Number, release)
	if err != nil || !mirrored.Pending || mirrored.Download != "" {
		t.Fatal("unexpected CNB offer", mirrored, err)
	}
	if err := fetchEditorReleaseDigest(t.Context(), client, latestReleasePage, version.Number, &release); err != nil || !release.Pending || release.Download != "" {
		t.Fatal("unexpected public page offer", release, err)
	}
}

func TestUpdateConditionalRequestAndPersistentCache(t *testing.T) {
	release := testEditorRelease(t, 1)
	record := githubEditorRelease{Tag: "v" + release.Version, Body: release.Notes, Assets: []githubReleaseAsset{{
		Name: updateExecutable, Digest: "sha256:" + hex.EncodeToString(release.Checksum[:]), State: "uploaded", Size: release.Size, URL: release.Download,
	}}}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("If-None-Match") == `"stable"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"stable"`)
		_ = json.NewEncoder(w).Encode(record)
	}))
	defer server.Close()
	directory := t.TempDir()
	state := editorUpdateState{}
	var err error
	state.cache.Release, err = fetchEditorRelease(context.Background(), server.Client(), server.URL, version.Number, &state.cache)
	if err != nil || state.cache.ETag != `"stable"` || state.cache.Release.Version != release.Version {
		t.Fatal("fresh release missing", state.cache, err)
	}
	state.cache.CheckedAt, state.cache.SkippedVersion = time.Now(), release.Version
	if err := state.save(directory); err != nil {
		t.Fatal(err)
	}
	cache, err := readEditorUpdateCache(directory, version.Number)
	if err != nil || cache.Release.comparison != 1 || cache.SkippedVersion != release.Version {
		t.Fatal(cache, err)
	}
	cached, err := fetchEditorRelease(context.Background(), server.Client(), server.URL, version.Number, &cache)
	if manualPlatformUpdates {
		release.Download, release.Size, release.Checksum, release.PageOnly = "", 0, [sha256.Size]byte{}, true
	}
	if err != nil || cached != release || requests.Load() != 2 {
		t.Fatal("conditional request lost cached notes", cached, err)
	}
	installed, err := readEditorUpdateCache(directory, release.Version)
	if err != nil || installed.Release.comparison != 0 {
		t.Fatal("installed version still offered", installed, err)
	}
	newState := editorUpdateState{}
	startedAt := cache.CheckedAt.Add(time.Minute)
	newState.initialize(directory, startedAt)
	if newState.available() || newState.cache.ETag != cache.ETag ||
		!newState.nextCheck.Equal(startedAt.Add(editorUpdateStartupDelay)) {
		t.Fatal("restart should keep the cache and skipped version and check after the startup delay", newState.nextCheck)
	}
	state.cache.Release.Download = "https://example.com/replacement.exe"
	if err := state.save(directory); err != nil {
		t.Fatal(err)
	}
	saved, err := readEditorUpdateCache(directory, version.Number)
	if manualPlatformUpdates {
		if err != nil || !saved.Release.PageOnly || saved.Release.Download != "" || saved.Release.Size != 0 {
			t.Fatal("Mac release cache must discard executable downloads", saved, err)
		}
	} else if err == nil {
		t.Fatal("untrusted cached download accepted")
	}
}

func TestUpdateAutomaticChecksShareWorkAndRespectOptOut(t *testing.T) {
	store, err := openSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	preferences, err := readApplicationPreferences(store.directory)
	if err != nil || preferences.DisableAutoUpdate {
		t.Fatal("automatic checks should default on", err)
	}
	desktop := &editorDesktop{store: store, preferences: preferences}
	first, second := newEditorApp(), newEditorApp()
	for _, window := range []*editorApp{first, second} {
		store.attach(window)
		window.desktop = desktop
	}
	session := openTestSession(t, second)
	started, finish, canceled := make(chan struct{}, 4), make(chan struct{}, 4), make(chan struct{}, 4)
	var requests atomic.Int32
	previous, previousMirror := editorUpdateHTTP, editorCNBHTTP
	editorCNBHTTP = unavailableUpdateMirror()
	editorUpdateHTTP = &http.Client{Transport: updateTestTransport(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() == latestReleasePage {
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		if request.URL.Path == "/repos/Yuands9/editorx/releases" {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("[]"))}, nil
		}
		requests.Add(1)
		started <- struct{}{}
		select {
		case <-finish:
		case <-request.Context().Done():
			canceled <- struct{}{}
			return nil, request.Context().Err()
		}
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	defer func() { desktop.update.close(); editorUpdateHTTP, editorCNBHTTP = previous, previousMirror }()
	now := time.Now()
	desktop.update = editorUpdateState{}
	desktop.update.initialize(store.directory, now)
	desktop.checkEditorUpdates(now.Add(9 * time.Second))
	if desktop.update.check != nil {
		t.Fatal("startup check was not delayed")
	}
	desktop.checkEditorUpdates(now.Add(10 * time.Second))
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("automatic check missing")
	}
	desktop.checkEditorUpdates(now.Add(11 * time.Second))
	if requests.Load() != 1 || first.update.open || second.update.open {
		t.Fatal("duplicate check or unsolicited dialog")
	}
	first.releaseWindowState()
	finish <- struct{}{}
	if err := session.WaitFor(func(app.Snapshot) bool { second.updateProgress(); return desktop.update.check == nil }, time.Second); err != nil {
		t.Fatal(err)
	}
	if desktop.update.problem != "" || desktop.update.cache.CheckedAt.IsZero() || desktop.update.cache.CheckedAt.Before(now) {
		t.Fatal("automatic failure was not quiet")
	}
	if !desktop.update.nextCheck.Equal(desktop.update.cache.CheckedAt.Add(editorUpdateInterval)) {
		t.Fatal("runtime check did not schedule the normal interval")
	}
	desktop.checkEditorUpdates(now.Add(time.Hour))
	if desktop.update.check != nil {
		t.Fatal("checking more than once per interval")
	}

	second.showSettings(settingsUpdate)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("switch:自动检查更新"); err != nil {
		t.Fatal(err)
	}
	saved, err := readApplicationPreferences(store.directory)
	if err != nil || !saved.DisableAutoUpdate || !desktop.preferences.DisableAutoUpdate {
		t.Fatal("opt-out not persisted", err)
	}
	desktop.checkEditorUpdates(now.Add(24 * time.Hour))
	if desktop.update.check != nil {
		t.Fatal("disabled checker started")
	}
	second.checkEditorUpdate()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("manual check disabled with auto check")
	}
	finish <- struct{}{}
	if err := session.WaitFor(func(app.Snapshot) bool { second.updateProgress(); return desktop.update.check == nil }, time.Second); err != nil {
		t.Fatal(err)
	}
	if !second.update.open || !strings.Contains(desktop.update.problem, "503") {
		t.Fatal("manual check did not report failure")
	}
	second.update.open = false
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("switch:自动检查更新"); err != nil {
		t.Fatal(err)
	}
	desktop.checkEditorUpdates(now.Add(24 * time.Hour))
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("re-enabling checks had no effect")
	}
	if err := session.ClickLabel("switch:自动检查更新"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("opt-out did not cancel the running automatic check")
	}
	if desktop.update.check != nil {
		t.Fatal("canceled automatic check remains active")
	}
}

func TestUpdateHomeIndicatorSkipAndManualCheck(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	offered := testEditorRelease(t, 1)
	indicator := "button:发现新版本 " + offered.Version
	dialogTitle := "EditorX " + offered.Version + " 可更新"
	m.update = editorUpdateState{initialized: true, cache: editorUpdateCache{Release: offered}}
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	click := func(label string) { t.Helper(); check(s.ClickLabel(label)) }
	check(s.Resize(900, 560))
	button, err := s.Locate(indicator)
	check(err)
	if len(m.tabs) != 0 || button.Bounds.X < 850 {
		t.Fatal("update indicator missing on empty home")
	}
	if directory := os.Getenv("VIVA_PREVIEW_DIR"); directory != "" {
		check(s.Screenshot(filepath.Join(directory, "update-home.png")))
	}
	click(indicator)
	if !m.update.open || m.appSettings.open || !s.HasText(dialogTitle) {
		t.Fatal("update details require settings")
	}
	check(s.Frame())
	if directory := os.Getenv("VIVA_PREVIEW_DIR"); directory != "" {
		check(s.Screenshot(filepath.Join(directory, "update-notes.png")))
	}
	check(s.Driver().Scroll(gfx.ScrollEvent{X: 450, Y: 300, DeltaY: 500}))
	check(s.Frame())
	if directory := os.Getenv("VIVA_PREVIEW_DIR"); directory != "" {
		check(s.Screenshot(filepath.Join(directory, "update-notes-scrolled.png")))
	}
	click("稍后")
	if _, err := s.Locate(indicator); err != nil {
		t.Fatal("Later removed the update indicator", err)
	}
	m.sidebarPrefs.Position = "left"
	check(s.Frame())
	button, err = s.Locate(indicator)
	check(err)
	if button.Bounds.X > 44 {
		t.Fatal("update indicator did not follow sidebar")
	}
	click(indicator)
	click("跳过此版本")
	if m.update.open || m.update.available() {
		t.Fatal("skip did not dismiss this version")
	}
	saved, err := readEditorUpdateCache(m.dataDirectory, version.Number)
	if err != nil || saved.SkippedVersion != offered.Version {
		t.Fatal("skip not persistent", err)
	}
	previous, previousMirror := editorUpdateHTTP, editorCNBHTTP
	editorCNBHTTP = unavailableUpdateMirror()
	editorUpdateHTTP = &http.Client{Transport: updateTestTransport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("offline")
	})}
	defer func() { m.update.close(); editorUpdateHTTP, editorCNBHTTP = previous, previousMirror }()
	m.checkEditorUpdate()
	check(s.WaitFor(func(app.Snapshot) bool { m.updateProgress(); return m.update.check == nil }, time.Second))
	check(s.Frame())
	if !m.update.open || !s.HasText(dialogTitle) {
		t.Fatal("manual check cannot open skipped cached release")
	}
	m.update.open = false
	next := testEditorRelease(t, 2)
	m.update.cache.Release = next
	check(s.Frame())
	if _, err := s.Locate("button:发现新版本 " + next.Version); err != nil {
		t.Fatal("skipping one version hid the next", err)
	}
}
