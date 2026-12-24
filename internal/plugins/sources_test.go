package plugins

import (
	"context"
	"errors"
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

func TestOpenVSXDownloadReportsOversizedPackage(t *testing.T) {
	original := pluginHTTPClient
	t.Cleanup(func() { pluginHTTPClient = original })
	pluginHTTPClient = &http.Client{Transport: pluginSourceTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, ContentLength: maxVSIXBytes + 1,
			Body: io.NopCloser(strings.NewReader("large archive")),
		}, nil
	})}
	entry := VSXEntry{Namespace: "example", Name: "oversized", Version: "1.0.0", Files: map[string]string{
		"download": "https://open-vsx.org/api/example/oversized/1.0.0/file/example.oversized-1.0.0.vsix",
	}}
	if _, err := DownloadOpenVSX(context.Background(), entry); !errors.Is(err, ErrVSIXPackageTooLarge) {
		t.Fatalf("oversized package error = %v", err)
	}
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
	const icon = "https://open-vsx.org/api/Example/text-tools/1.0.0/file/icon.png"
	pluginHTTPClient = &http.Client{Transport: pluginSourceTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/-/search":
			query := r.URL.Query()
			if query.Get("query") == "" {
				if query.Get("offset") != "0" || query.Get("size") != "12" || query.Get("sortBy") != "downloadCount" {
					t.Fatalf("invalid default page: %s", r.URL)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"offset":0,"totalSize":0,"extensions":[]}`))}, nil
			}
			if query.Get("query") != "text tools & test" || query.Get("offset") != "12" || query.Get("size") != "12" {
				t.Fatalf("query or page was not preserved: %s", r.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"offset":0,"totalSize":13,"extensions":[{"namespace":"Example","name":"text-tools","version":"1.0.0","averageRating":4.5,"reviewCount":2,"files":{"download":"` + download + `","icon":"` + icon + `"}}]}`))}, nil
		case "/api/Example/text-tools/1.0.0":
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"namespace":"Example","name":"text-tools","version":"1.0.0","publishedBy":{"fullName":"Example Developer"},"license":"MIT"}`))}, nil
		case "/api/Example/text-tools/1.0.0/file/icon.png":
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://openvsx.eclipsecontent.org/Example/text-tools/icon.png"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
		case "/Example/text-tools/icon.png":
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("test icon"))}, nil
		case "/api/Example/text-tools/1.0.0/file/Example.text-tools-1.0.0.vsix":
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("test archive"))}, nil
		default:
			t.Fatalf("unexpected request: %s", r.URL)
			return nil, nil
		}
	})}
	ctx := context.Background()
	if page, err := SearchOpenVSX(ctx, "", 0, 12); err != nil || page.Total != 0 {
		t.Fatalf("unexpected default page: %+v, %v", page, err)
	}
	page, err := SearchOpenVSX(ctx, "text tools & test", 12, 12)
	if err != nil || len(page.Extensions) != 1 || page.Offset != 12 || page.Total != 13 || page.Extensions[0].ID() != "example.text-tools" {
		t.Fatalf("unexpected search result: %+v, %v", page, err)
	}
	entry := page.Extensions[0]
	if entry.AverageRating == nil || *entry.AverageRating != 4.5 || entry.ReviewCount != 2 {
		t.Fatalf("unexpected rating: %+v", entry)
	}
	if details, err := OpenVSXDetails(ctx, entry); err != nil || details.PublishedBy.FullName != "Example Developer" || details.License != "MIT" {
		t.Fatalf("unexpected details: %+v, %v", details, err)
	}
	if image, err := OpenVSXIcon(ctx, entry); err != nil || string(image) != "test icon" {
		t.Fatalf("unexpected icon: %q, %v", image, err)
	}
	data, err := DownloadOpenVSX(ctx, entry)
	if err != nil || string(data) != "test archive" {
		t.Fatalf("unexpected download: %q, %v", data, err)
	}
	entry.Files["download"] = strings.Replace(download, "open-vsx.org", "example.com", 1)
	if _, err := DownloadOpenVSX(ctx, entry); err == nil {
		t.Fatal("accepted a VSIX download outside Open VSX")
	}
	entry.Files["icon"] = strings.Replace(icon, "open-vsx.org", "example.com", 1)
	if _, err := OpenVSXIcon(ctx, entry); err == nil {
		t.Fatal("accepted an icon outside Open VSX")
	}
}
