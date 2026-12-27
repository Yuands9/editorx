package editor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Yuands9/editorx/internal/markdownoutput/markdownsyntax"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

const maxMarkdownImageBytes = 20 << 20
const maxMarkdownPreviewImageMemory = 24 << 20

var markdownImageHTTP = func() *http.Client {
	dialer := &net.Dialer{
		Control: func(_, address string, _ syscall.RawConn) error {
			host, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			ip := host.Addr().Unmap()
			if !ip.IsGlobalUnicast() || ip.IsPrivate() {
				return os.ErrPermission
			}
			return nil
		},
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// Check the actual destination address for every connection, including redirects.
	transport.Proxy = nil
	transport.DialContext = dialer.DialContext
	return &http.Client{Transport: transport, CheckRedirect: linkedFileHTTP.CheckRedirect}
}()

type markdownImageCache struct {
	path, root, source string
	owner              *editorApp
	entries            map[string]gfx.Bitmap
	queued             map[string]bool
	pending            []markdownImageRequest
	request            *ui.EffectState[[]markdownLoadedImage, int]
	bytes              int
	missing            map[string]bool
	full               bool
}

type markdownImageRequest struct {
	key, destination string
	remote           *url.URL
}

type markdownLoadedImage struct {
	key    string
	bitmap gfx.Bitmap
}

func markdownImageKey(destination string) (string, *url.URL) {
	key, local := markdownsyntax.LocalImagePath(destination)
	if local {
		return key, nil
	}
	address, err := linkedFileURL(destination)
	if err != nil {
		return "", nil
	}
	return address.String(), address
}

func (tab *editorTab) syncMarkdownImages() {
	cache := &tab.markdownImages
	if cache.source == tab.markdown.Source {
		return
	}
	cache.source = tab.markdown.Source
	if cache.bytes == 0 && len(cache.queued) == 0 && len(cache.missing) == 0 {
		return
	}
	cache.full = false
	used := make(map[string]bool)
	tab.markdown.ParsedDocument().VisitImages(func(span markdown.Span) {
		key, _ := markdownImageKey(span.Image)
		if _, loaded := cache.entries[key]; loaded || cache.queued[key] {
			used[key] = true
		}
	})
	for key, bitmap := range cache.entries {
		if !used[key] {
			cache.bytes -= bitmap.Width * bitmap.Height * 4
			delete(cache.entries, key)
			delete(cache.missing, key)
		}
	}
	for key := range cache.queued {
		if !used[key] {
			delete(cache.queued, key)
		}
	}
	cache.pending = slices.DeleteFunc(cache.pending, func(request markdownImageRequest) bool {
		return !used[request.key]
	})
}

func (cache *markdownImageCache) image(destination string) (gfx.Bitmap, bool) {
	key, remote := markdownImageKey(destination)
	if key == "" || remote == nil && cache.path == "" {
		return gfx.Bitmap{}, false
	}
	if bitmap, found := cache.entries[key]; found {
		if bitmap.Width == 0 && !cache.missing[key] && cache.owner != nil {
			if cache.missing == nil {
				cache.missing = make(map[string]bool)
			}
			cache.missing[key] = true
			cache.owner.invalidator.Invalidate()
		}
		return bitmap, bitmap.Width != 0
	}
	if cache.owner == nil || cache.queued[key] {
		return gfx.Bitmap{}, false
	}
	if len(cache.entries)+len(cache.queued) >= 128 || cache.bytes >= maxMarkdownPreviewImageMemory || cache.full {
		if !cache.full {
			cache.full = true
			cache.owner.invalidator.Invalidate()
		}
		return gfx.Bitmap{}, false
	}
	if cache.queued == nil {
		cache.queued = make(map[string]bool)
	}
	cache.queued[key] = true
	cache.pending = append(cache.pending, markdownImageRequest{key: key, destination: destination, remote: remote})
	cache.owner.invalidator.Invalidate()
	return gfx.Bitmap{}, false
}

func (tab *editorTab) updateMarkdownImages(c ui.C) {
	cache := &tab.markdownImages
	if cache.request == nil && len(cache.pending) > 0 {
		count := min(3, len(cache.pending))
		batch := slices.Clone(cache.pending[:count])
		cache.pending = slices.Delete(cache.pending, 0, count)
		path, root := cache.path, cache.root
		cache.request = ui.NewEffect[[]markdownLoadedImage, int](func(ctx context.Context) ([]markdownLoadedImage, error) {
			loaded := make([]markdownLoadedImage, 0, len(batch))
			for _, imageRequest := range batch {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				result := markdownLoadedImage{key: imageRequest.key}
				var raw []byte
				var err error
				if imageRequest.remote != nil {
					raw, err = readMarkdownRemoteImage(ctx, markdownImageHTTP, imageRequest.remote)
				} else {
					raw, err = readMarkdownImage(path, root, imageRequest.destination)
				}
				if err == nil {
					decoded, err := decodeImageAtSize(bytes.NewReader(raw), int64(len(raw)), image.Pt(1600, 1600))
					if err == nil {
						result.bitmap = decoded.bitmap
					}
				}
				loaded = append(loaded, result)
			}
			return loaded, nil
		})
	}
	if cache.request == nil {
		return
	}
	ui.Effect(c, cache.request, 0)
	loaded, _, done := cache.request.Take()
	if !done {
		return
	}
	cache.request = nil
	if cache.entries == nil {
		cache.entries = make(map[string]gfx.Bitmap, len(loaded))
	}
	for _, file := range loaded {
		if !cache.queued[file.key] {
			continue
		}
		delete(cache.queued, file.key)
		bitmap := file.bitmap
		size := bitmap.Width * bitmap.Height * 4
		if size > maxMarkdownPreviewImageMemory-cache.bytes {
			cache.full = true
			continue
		}
		cache.bytes += size
		cache.entries[file.key] = bitmap
	}
	if cache.bytes >= maxMarkdownPreviewImageMemory && len(cache.pending) != 0 {
		cache.full = true
		clear(cache.queued)
		cache.pending = nil
	}
	tab.anchorMarkdownImageLayout()
	tab.markdown.Relayout()
	if len(cache.pending) > 0 {
		cache.owner.invalidator.Invalidate()
	}
}

func (tab *editorTab) anchorMarkdownImageLayout() {
	if tab.previewJump < 0 && tab.previewRestoreY == 0 && tab.markdown.Offset > 0 {
		if pos := tab.readingPosition(); pos != nil {
			tab.previewJump, tab.previewDelta = pos.Source, pos.Delta
		}
	}
}

func (tab *editorTab) refreshMarkdownImages() {
	tab.anchorMarkdownImageLayout()
	cache := &tab.markdownImages
	*cache = markdownImageCache{path: cache.path, root: cache.root, owner: cache.owner}
	tab.markdown.Relayout()
}

func (tab *editorTab) reloadVisibleMarkdownImages() {
	source := tab.markdown.Source
	first, last := len(source), 0
	for _, anchor := range tab.markdown.View.Anchors() {
		if anchor.Top > tab.markdown.Offset+tab.previewHeight {
			break
		}
		if anchor.Bottom >= tab.markdown.Offset {
			first, last = min(first, anchor.Start), anchor.End
		}
	}
	tab.refreshMarkdownImages()
	tab.markdownImages.source = source
	tab.markdown.ParsedDocument().VisitImages(func(span markdown.Span) {
		at := int(span.ImageSource) - 1
		if at >= first && at <= last {
			tab.markdownImages.image(span.Image)
		}
	})
}

func readMarkdownRemoteImage(ctx context.Context, client *http.Client, address *url.URL) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(request)
	// An interrupted connection can fail before any HTTP response arrives.
	var requestError *url.Error
	if errors.As(err, &requestError) && !requestError.Timeout() && ctx.Err() == nil && !errors.Is(err, os.ErrPermission) {
		response, err = client.Do(request)
	}
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.ContentLength > maxMarkdownImageBytes {
		return nil, os.ErrInvalid
	}
	return readMarkdownImageBytes(response.Body)
}

func readMarkdownImage(documentPath, projectRoot, destination string) ([]byte, error) {
	local, valid := markdownsyntax.LocalImagePath(destination)
	if documentPath == "" || !valid {
		return nil, os.ErrInvalid
	}
	path := filepath.FromSlash(local)
	if filepath.IsAbs(path) || filepath.VolumeName(path) != "" || strings.HasPrefix(path, string(filepath.Separator)) {
		return nil, os.ErrInvalid
	}
	directory := filepath.Dir(documentPath)
	if projectRoot == "" {
		projectRoot = directory
	}
	relative, err := filepath.Rel(projectRoot, filepath.Join(directory, path))
	if err != nil || !filepath.IsLocal(relative) {
		return nil, os.ErrInvalid
	}
	root, err := os.OpenRoot(projectRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return readMarkdownAsset(root, relative)
}

func readMarkdownAsset(root *os.Root, path string) ([]byte, error) {
	info, err := root.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxMarkdownImageBytes {
		return nil, os.ErrInvalid
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readMarkdownImageBytes(file)
}

func readMarkdownImageBytes(source io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(source, maxMarkdownImageBytes+1))
	if len(data) > maxMarkdownImageBytes {
		return nil, os.ErrInvalid
	}
	return data, err
}

func (m *editorApp) pasteMarkdownImage(tab *editorTab, preview bool) bool {
	if tab == nil || tab != m.active || tab.format() != "Markdown" || tab.protection != nil ||
		m.interactionBlocked() || !app.HasClipboardImage() {
		return false
	}
	live := &tab.markdownInput.live
	if preview && !live.available() || !preview && !editableTextSource(tab) {
		return false
	}
	target, err := capturePaneTextTarget(tab, false, maxMarkdownImageBytes)
	if err != nil {
		m.fail(err)
		return true
	}
	raw, err := app.ClipboardImagePNG()
	if err != nil {
		m.fail(err)
		return true
	}
	insert := func() {
		if m.active != tab {
			return
		}
		relative, start, err := insertMarkdownImage(tab, target, raw, preview)
		if err != nil {
			m.fail(fmt.Errorf(uiText("无法粘贴 Markdown 图片：%w"), err))
			return
		}
		tab.refreshMarkdownImages()
		m.setMarkdownImageNotice(tab, relative, start, tab.source.text.ByteOffset(tab.source.text.Caret()))
		m.invalidator.Invalidate()
	}
	if tab.doc.path == "" {
		m.saveTextTabWithCallback(tab, true, func(saved bool) {
			if saved {
				insert()
			}
		})
		return true
	}
	insert()
	return true
}

func insertMarkdownImage(tab *editorTab, target textEditTarget, raw []byte, preview bool) (string, int, error) {
	if tab.doc.path == "" || len(raw) > maxMarkdownImageBytes {
		return "", 0, os.ErrInvalid
	}
	source, start, end, err := target.currentPane(tab)
	if err != nil {
		return "", 0, err
	}
	digest := sha256.Sum256(raw)
	relative := fmt.Sprintf("assets/image-%x.png", digest[:12])
	link := "![](" + relative + ")"
	if preview {
		live := &tab.markdownInput.live
		block := markdownLiveBlock(live.document(), start)
		if block != nil && block.Kind == markdown.Code || !live.canReplace(source, start, end, link) {
			return "", 0, errors.New(uiText("请在正文中选择图片的插入位置"))
		}
	}
	config, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 24_000_000 {
		return "", 0, os.ErrInvalid
	}
	root, err := os.OpenRoot(filepath.Dir(tab.doc.path))
	if err != nil {
		return "", 0, err
	}
	defer root.Close()
	if err := root.Mkdir("assets", 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", 0, err
	}
	if err := writeMarkdownImage(root, relative, raw); err != nil {
		return "", 0, err
	}
	tab.source.text.BreakUndoGroup()
	tab.source.text.ReplaceRange(target.span, link)
	tab.source.text.BreakUndoGroup()
	return relative, start, nil
}

// writeMarkdownImage reuses an identical file and protects a different file
// at the selected path from being overwritten.
func writeMarkdownImage(root *os.Root, relative string, raw []byte) error {
	file, err := root.OpenFile(relative, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if errors.Is(err, os.ErrExist) {
		existing, err := readMarkdownAsset(root, relative)
		if err != nil {
			return err
		}
		if !bytes.Equal(existing, raw) {
			return errors.New(uiText("同名图片文件已存在，内容不同"))
		}
	} else {
		if err != nil {
			return err
		}
		_, writeErr := file.Write(raw)
		err := errors.Join(writeErr, file.Sync(), file.Close())
		if err != nil {
			return errors.Join(err, root.Remove(relative))
		}
	}
	return nil
}
