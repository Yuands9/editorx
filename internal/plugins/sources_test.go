package plugins

import (
	"context"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

type pluginSourceTransport func(*http.Request) (*http.Response, error)

func (transport pluginSourceTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestBoopPinnedScripts(t *testing.T) {
	samples := os.Getenv("EDITORX_TEST_PLUGIN_SAMPLES")
	if samples == "" {
		t.Skip("set EDITORX_TEST_PLUGIN_SAMPLES to the directory with the pinned Boop scripts")
	}
	original := pluginHTTPClient
	t.Cleanup(func() { pluginHTTPClient = original })
	inputs := []string{"甲\n乙", "甲\n乙\n甲", "a%20b", "a b"}
	want := []string{"甲乙", "甲\n乙", "a b", "a%20b"}
	for index, script := range BoopScripts {
		t.Run(script.ID, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(samples, path.Base(script.Path)))
			if err != nil {
				t.Fatal(err)
			}
			pluginHTTPClient = &http.Client{Transport: pluginSourceTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Scheme != "https" || r.URL.Host != "raw.githubusercontent.com" || r.URL.Path != "/IvanMathy/Boop/"+boopRevision+"/"+script.Path {
					t.Fatalf("Boop request targeted an unpinned source: %s", r.URL)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
			})}
			pkg, err := script.Download(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			archive, err := pkg.Archive()
			if err != nil {
				t.Fatal(err)
			}
			pkg, err = ReadPackage(archive)
			if err != nil {
				t.Fatal(err)
			}
			actual, err := Run(context.Background(), pkg.Scripts["boop.js"], Input{Selection: inputs[index]})
			if err != nil || actual != want[index] {
				t.Fatalf("Boop command: %q, %v", actual, err)
			}
			data[0] ^= 1
			if _, err = script.Download(context.Background()); err == nil {
				t.Fatal("Boop accepted a script with a different checksum")
			}
		})
	}
}

func TestOpenVSXSearchAndDownload(t *testing.T) {
	original := pluginHTTPClient
	t.Cleanup(func() { pluginHTTPClient = original })
	const download = "https://open-vsx.org/api/Example/text-tools/1.0.0/file/Example.text-tools-1.0.0.vsix"
	pluginHTTPClient = &http.Client{Transport: pluginSourceTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/-/search":
			if r.URL.Query().Get("query") != "text tools & test" {
				t.Fatalf("query was not preserved: %s", r.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"extensions":[{"namespace":"Example","name":"text-tools","version":"1.0.0","files":{"download":"` + download + `"}}]}`))}, nil
		case "/api/Example/text-tools/1.0.0/file/Example.text-tools-1.0.0.vsix":
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("test archive"))}, nil
		default:
			t.Fatalf("unexpected request: %s", r.URL)
			return nil, nil
		}
	})}
	entries, err := SearchOpenVSX(context.Background(), "text tools & test")
	if err != nil || len(entries) != 1 || entries[0].ID() != "example.text-tools" {
		t.Fatalf("unexpected search result: %+v, %v", entries, err)
	}
	data, err := DownloadOpenVSX(context.Background(), entries[0])
	if err != nil || string(data) != "test archive" {
		t.Fatalf("unexpected download: %q, %v", data, err)
	}
	entries[0].Files["download"] = strings.Replace(download, "open-vsx.org", "example.com", 1)
	if _, err := DownloadOpenVSX(context.Background(), entries[0]); err == nil {
		t.Fatal("accepted a VSIX download outside Open VSX")
	}
}
