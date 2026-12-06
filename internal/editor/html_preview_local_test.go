package editor

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalHTMLPreviewServesDraftAndRelativeAssets(t *testing.T) {
	workspace := t.TempDir()
	directory := filepath.Join(workspace, "site")
	if err := os.MkdirAll(filepath.Join(directory, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	name := "页面 #1.html"
	original := filepath.Join(directory, name)
	for path, data := range map[string]string{
		original: "<p>saved</p>",
		filepath.Join(directory, "assets", "样式.css"): "body{color:blue}",
		filepath.Join(directory, "logic.mjs"):        "export const ready = true;",
		filepath.Join(workspace, "outside.txt"):      "outside",
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	preview, err := serveHTMLPreview(original, "<p>draft</p>")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(preview.close)
	address, err := url.Parse(preview.address)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 3 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	check := func(path string, status int, mime, body string) {
		t.Helper()
		reference, err := url.Parse(path)
		if err != nil {
			t.Fatal(err)
		}
		response, err := client.Get(address.ResolveReference(reference).String())
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != status || !strings.HasPrefix(response.Header.Get("Content-Type"), mime) ||
			(body != "" && string(data) != body) {
			t.Fatalf("%s: %s, %v, %q, %v", path, response.Status, response.Header, data, err)
		}
	}
	check("", http.StatusOK, "text/html; charset=utf-8", "<p>draft</p>")
	check("assets/样式.css?v=1", http.StatusOK, "text/css", "body{color:blue}")
	check("logic.mjs", http.StatusOK, "text/javascript", "export const ready = true;")
	check("assets/", http.StatusNotFound, "", "")
	check("../outside.txt", http.StatusNotFound, "", "")
	if err := os.Symlink(filepath.Join(workspace, "outside.txt"), filepath.Join(directory, "linked.txt")); err == nil {
		check("linked.txt", http.StatusNotFound, "", "")
	}
	updated := "<p>updated draft</p>"
	preview.source.Store(&updated)
	check("", http.StatusOK, "text/html; charset=utf-8", updated)
	if data, err := os.ReadFile(original); err != nil || string(data) != "<p>saved</p>" {
		t.Fatalf("preview changed original: %q, %v", data, err)
	}
	preview.close()
	if response, err := client.Get(preview.address); err == nil {
		response.Body.Close()
		t.Fatal("preview still serves requests after closing")
	}
}
