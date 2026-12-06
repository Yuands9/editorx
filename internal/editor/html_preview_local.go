package editor

import (
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

type localHTMLPreview struct {
	root    *os.Root
	server  *http.Server
	address string
	source  atomic.Pointer[string]
}

// A file base URL resolves paths in WKWebView's in-memory HTML but gives it
// no read access. Serve the draft and its assets at the same loopback origin.
func serveHTMLPreview(path, source string) (*localHTMLPreview, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	preview := &localHTMLPreview{root: root}
	preview.source.Store(&source)
	name := filepath.Base(path)
	server, address, err := serveLocalDocument(nil, func(w http.ResponseWriter, r *http.Request, relative string) bool {
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return true
		}
		if relative == name {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			http.ServeContent(w, r, name, time.Time{}, strings.NewReader(*preview.source.Load()))
			return true
		}
		return preview.serveAsset(w, r, relative)
	})
	if err != nil {
		root.Close()
		return nil, err
	}
	preview.server = server
	preview.address = address + url.PathEscape(name)
	return preview, nil
}

func (preview *localHTMLPreview) serveAsset(w http.ResponseWriter, r *http.Request, path string) bool {
	if !fs.ValidPath(path) {
		return false
	}
	info, err := preview.root.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	file, err := preview.root.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if contentType := scriptAssetContentType(filepath.Ext(path)); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	http.ServeContent(w, r, path, info.ModTime(), file)
	return true
}

func (preview *localHTMLPreview) close() {
	preview.server.Close()
	preview.root.Close()
}
