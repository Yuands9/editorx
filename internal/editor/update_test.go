package editor

import (
	"context"
	"crypto/sha256"
	"debug/pe"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWindowsUpdateAssetMatchesArchitecture(t *testing.T) {
	if name, machine := editorWindowsUpdateAsset("windows", "amd64"); name != "EditorX.exe" || machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		t.Fatalf("x64 update target = %q, %#x", name, machine)
	}
	if name, machine := editorWindowsUpdateAsset("windows", "arm64"); name != "EditorX-arm64.exe" || machine != pe.IMAGE_FILE_MACHINE_ARM64 {
		t.Fatalf("ARM64 update target = %q, %#x", name, machine)
	}
}

func TestUpdateChecksPublicPageWhenAPIIsLimited(t *testing.T) {
	var apiCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api":
			apiCalls.Add(1)
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusForbidden)
		case "/releases/latest":
			http.Redirect(w, r, "/releases/tag/v0.41.0", http.StatusFound)
		case "/redirect/latest":
			http.Redirect(w, r, "https://example.com/releases/tag/v0.42.0", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	cache := editorUpdateCache{}
	for range 2 {
		release, err := checkEditorRelease(context.Background(), server.Client(), unavailableUpdateMirror(), server.URL+"/api", server.URL+"/releases/latest", "0.40.0", &cache)
		if err != nil || !release.PageOnly || release.comparison != 1 || release.Version != "0.41.0" || release.Download != "" {
			t.Fatalf("unexpected fallback result: %+v, %v", release, err)
		}
		cache.Release = release
	}
	if apiCalls.Load() != 1 || time.Until(cache.APIRetryAfter) < time.Minute {
		t.Fatal("the client retried the API before its rate limit reset")
	}
	if _, err := fetchEditorReleasePage(context.Background(), server.Client(), server.URL+"/redirect/latest", "0.40.0"); err == nil {
		t.Fatal("accepted a release location on another host")
	}
	state := &editorUpdateState{cache: cache}
	dir := t.TempDir()
	if err := state.save(dir); err != nil {
		t.Fatal(err)
	}
	if saved, err := readEditorUpdateCache(dir, "0.40.0"); err != nil || !saved.Release.PageOnly || saved.Release.comparison != 1 {
		t.Fatalf("cached fallback could not be restored: %+v, %v", saved, err)
	}
}

func unavailableUpdateMirror() *http.Client {
	return &http.Client{Transport: updateTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
}

func TestUpdateChecksOfficialCNBWhenGitHubIsUnavailable(t *testing.T) {
	github := &http.Client{Transport: updateTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	checksum := sha256.Sum256([]byte("CNB release fixture"))
	const tag = "v0.45.0"
	mirror := &http.Client{Transport: updateTestTransport(func(request *http.Request) (*http.Response, error) {
		switch request.URL.String() {
		case officialCNBRepository + "/-/badge/release.link":
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {officialCNBRepository + "/-/releases/tag/" + tag}},
				Body: io.NopCloser(strings.NewReader(""))}, nil
		case officialCNBRepository + "/-/releases/tag/" + tag:
			body := fmt.Sprintf(`<script id="__NEXT_DATA__" type="application/json">
			{"props":{"pageProps":{"releasesDetailData":{"release":{"tagRef":"refs/tags/%s",
			"assets":[{"name":%q,"path":"/yuands9/editorx/-/releases/download/%s/%s",
			"hashAlgo":"sha256","hashValue":"%x","sizeInByte":100}]}}}}}
			</script>`, tag, updateExecutable, tag, updateExecutable, checksum)
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		default:
			return nil, fmt.Errorf("unexpected CNB request: %s", request.URL)
		}
	})}
	release, err := checkEditorRelease(context.Background(), github, mirror, latestReleaseAPI, latestReleasePage, "0.43.0", &editorUpdateCache{})
	if err != nil || !release.CNB || release.Version != "0.45.0" {
		t.Fatal(release, err)
	}
	if manualPlatformUpdates {
		if !release.PageOnly || release.Download != "" || release.Size != 0 || release.manualPage("") != officialCNBRepository+"/-/releases/tag/"+tag {
			t.Fatal("unexpected Mac mirror", release)
		}
	} else if release.PageOnly || release.Checksum != checksum || release.Size != 100 {
		t.Fatalf("official CNB release: %+v, %v", release, err)
	}
}
