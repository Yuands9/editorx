package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == WorkerArgument {
		Worker(os.Stdin, os.Stdout)
		return
	}
	os.Exit(m.Run())
}

func TestPluginPackageAndWorker(t *testing.T) {
	pkg, err := ReadDirectory(filepath.Join("..", "..", "plugins", "examples", "selection-prefix"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := pkg.Archive()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := ReadPackage(data)
	if err != nil {
		t.Fatal(err)
	}
	output, err := Run(context.Background(), loaded.Scripts["prefix.js"], Input{Selection: "甲\n乙", Settings: map[string]string{"prefix": "> "}})
	if err != nil || output != "> 甲\n> 乙" {
		t.Fatalf("worker result %q: %v", output, err)
	}
	output, err = Run(context.Background(), `function run(){return typeof require+","+typeof fetch+","+typeof process;}`, Input{})
	if err != nil || output != "undefined,undefined,undefined" {
		t.Fatalf("worker exposed host APIs: %q %v", output, err)
	}
	if _, err := Run(context.Background(), `function run(){for (;;) {}}`, Input{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("worker did not stop after timeout: %v", err)
	}
	var bad bytes.Buffer
	archive := zip.NewWriter(&bad)
	if _, err := archive.Create("../manifest.json"); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPackage(bad.Bytes()); err == nil {
		t.Fatal("package traversal accepted")
	}
}

func TestPluginCatalogChecksSignatureAndPackage(t *testing.T) {
	pkg, err := ReadDirectory(filepath.Join("..", "..", "plugins", "examples", "selection-prefix"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := pkg.Archive()
	if err != nil {
		t.Fatal(err)
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(data)
	release := Release{Manifest: pkg.Manifest, Bytes: int64(len(data)), SHA256: hex.EncodeToString(hash[:]), URL: "https://example.com/plugin.zip"}
	payload, err := json.Marshal(Catalog{Schema: 1, Releases: []Release{release}})
	if err != nil {
		t.Fatal(err)
	}
	envelope := func(signature []byte) []byte {
		raw, err := json.Marshal(map[string][]byte{"payload": payload, "signature": signature})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	signed, err := VerifyCatalog(envelope(ed25519.Sign(key, payload)), pub)
	if err != nil || len(signed.Releases) != 1 {
		t.Fatalf("signing round trip %v: %v", signed, err)
	}
	if _, err := signed.Releases[0].Verify(data); err != nil {
		t.Fatal(err)
	}
	data[0] ^= 1
	if _, err := signed.Releases[0].Verify(data); err == nil {
		t.Fatal("modified package accepted")
	}
	if _, err := VerifyCatalog(envelope(make([]byte, ed25519.SignatureSize)), pub); err == nil {
		t.Fatal("invalid signature accepted")
	}
}

func TestPluginMarketFallsBackToGitHubContents(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"schema":1,"releases":[]}`)
	signed, err := json.Marshal(map[string][]byte{"payload": payload, "signature": ed25519.Sign(key, payload)})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/raw-down":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		case "/unsigned":
			_, _ = w.Write(payload)
		case "/contents":
			if r.Header.Get("Accept") != "application/vnd.github.raw+json" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write(signed)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	ctx := context.Background()
	for _, tt := range []struct {
		name, raw, contents string
		want                error
	}{
		{"connectivity", "/raw-down", "/contents", nil},
		{"invalid primary", "/unsigned", "/contents", nil},
		{"not published", "/raw-down", "/missing", ErrCatalogNotPublished},
		{"both down", "/raw-down", "/raw-down", pluginHTTPStatus(http.StatusServiceUnavailable)},
		{"reject unsigned fallback", "/raw-down", "/unsigned", ErrCatalogInvalid},
		{"preserve signature failure", "/unsigned", "/missing", ErrCatalogInvalid},
	} {
		t.Run(tt.name, func(t *testing.T) {
			catalog, err := fetchCatalog(ctx, server.Client(), server.URL+tt.raw, server.URL+tt.contents, pub)
			if !errors.Is(err, tt.want) || tt.want == nil && catalog.Schema != 1 {
				t.Fatalf("catalog=%+v error=%v, want %v", catalog, err, tt.want)
			}
		})
	}
}
