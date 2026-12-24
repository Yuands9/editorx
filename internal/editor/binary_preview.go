package editor

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

const (
	binaryPreviewKind   = "二进制文件"
	heapDumpPreviewKind = "Java 堆转储"
	binaryPageBytes     = 4 << 10
	binaryRowBytes      = 16
	binaryOffsetColumns = 18
	binaryRowColumns    = binaryOffsetColumns + binaryRowBytes*4 + 3
)

type binaryPreview struct {
	page    binaryPreviewPage
	pane    *editorPane
	offset  ui.Field
	target  int64
	request *ui.EffectState[binaryPreviewPage, int]
	problem string
}

type binaryPreviewPage struct {
	size, start int64
	value       string
	heapVersion string
	heapIDBytes uint32
	heapTime    time.Time
}

func binaryPreviewFile(path string) bool {
	if wordDocument(path) {
		return true
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".hprof", ".xls", ".bin", ".exe", ".dll", ".so", ".dylib", ".class", ".jar", ".zip", ".7z", ".rar", ".tar", ".gz", ".xz":
		return true
	}
	return false
}

func readBinaryPreview(path string, offset int64) (*documentPreview, error) {
	page, err := readBinaryPreviewPage(path, offset)
	kind := binaryPreviewKind
	if javaHeapDumpFile(path) || page.heapVersion != "" {
		kind = heapDumpPreviewKind
	}
	return &documentPreview{kind: kind, binary: &binaryPreview{page: page}}, err
}

func readBinaryEditorFile(path string) (openedEditorFile, error) {
	preview, err := readBinaryPreview(path, 0)
	return openedEditorFile{doc: document{path: path}, preview: preview}, err
}

func readBinaryPreviewPage(path string, offset int64) (binaryPreviewPage, error) {
	file, err := openSharedTextFile(path)
	if err != nil {
		return binaryPreviewPage{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return binaryPreviewPage{}, err
	}
	if !info.Mode().IsRegular() {
		return binaryPreviewPage{}, errors.New(uiText("请选择普通文件"))
	}
	size := info.Size()
	start := min(max(offset, 0), max(size-1, 0)) / binaryPageBytes * binaryPageBytes
	page := binaryPreviewPage{size: size, start: start}
	data := make([]byte, min(size-start, binaryPageBytes))
	if len(data) == 0 {
		return page, nil
	}
	if _, err := file.ReadAt(data, start); err != nil {
		return binaryPreviewPage{}, err
	}
	page.value = formatBinaryPage(data, start)
	header := data[:min(len(data), 64)]
	if start != 0 {
		header = make([]byte, 64)
		if _, err := file.ReadAt(header, 0); err != nil {
			return binaryPreviewPage{}, err
		}
	}
	version, metadata, ok := bytes.Cut(header, []byte{0})
	if ok && bytes.HasPrefix(version, []byte("JAVA PROFILE 1.0.")) && len(version) == len("JAVA PROFILE 1.0.2") && len(metadata) >= 12 {
		page.heapVersion = string(version)
		page.heapIDBytes = binary.BigEndian.Uint32(metadata)
		page.heapTime = time.UnixMilli(int64(binary.BigEndian.Uint64(metadata[4:])))
	}
	return page, nil
}

func formatBinaryPage(data []byte, start int64) string {
	var out strings.Builder
	for offset := 0; offset < len(data); offset += binaryRowBytes {
		row := data[offset:min(offset+binaryRowBytes, len(data))]
		if offset != 0 {
			out.WriteByte('\n')
		}
		fmt.Fprintf(&out, "%016X  ", start+int64(offset))
		for _, value := range row {
			fmt.Fprintf(&out, "%02X ", value)
		}
		out.WriteString(strings.Repeat("   ", binaryRowBytes-len(row)))
		out.WriteString(" |")
		for _, value := range row {
			if value < 32 || value > 126 {
				value = '.'
			}
			out.WriteByte(value)
		}
		out.WriteByte('|')
	}
	return out.String()
}

func (preview *binaryPreview) loadPage(path string, offset int64) {
	preview.problem = ""
	preview.target = offset
	preview.request = ui.NewEffect[binaryPreviewPage, int](func(ctx context.Context) (binaryPreviewPage, error) {
		if err := ctx.Err(); err != nil {
			return binaryPreviewPage{}, err
		}
		return readBinaryPreviewPage(path, offset)
	})
}

func (m *editorApp) binaryPreviewView(c ui.C, tab *editorTab, blocked bool) {
	preview := tab.preview.binary
	if preview.request != nil {
		ui.Effect(c.Part("read-page"), preview.request, 0)
		if page, err, done := preview.request.Take(); done {
			preview.request = nil
			if err != nil {
				preview.problem = err.Error()
			} else {
				preview.page = page
				preview.pane.setResult(page.value)
				target := min(preview.target, max(page.size-1, 0))
				if page.size > 0 {
					index := int(target - page.start)
					column := index/binaryRowBytes*(binaryRowColumns+1) + binaryOffsetColumns + index%binaryRowBytes*3
					preview.pane.text.SetSelection(text.Range{Start: column, End: column + 2})
					preview.pane.view.Code.Reveal(column)
				}
				preview.offset.SetText(fmt.Sprintf("0x%X", target))
				tab.preview.issue = ""
			}
		}
	}
	page := preview.page
	if preview.pane == nil {
		preview.pane = newEditorPane(page.value, true)
		preview.offset.SetText(fmt.Sprintf("0x%X", page.start))
	}
	ui.Row(c.Part("summary")).FillWidth().Height(34).PadX(12).Gap(12).Items(ui.Center).Children(func() {
		ui.Text(c, uiText(tab.preview.kind)).Bold().FontSize(13)
		ui.Text(c, fmt.Sprintf(uiText("%d 字节"), page.size)).Muted().FontSize(12)
		if page.heapVersion != "" {
			ui.Text(c, fmt.Sprintf(uiText("%s · 标识符 %d 字节 · %s"), page.heapVersion, page.heapIDBytes,
				page.heapTime.Local().Format("2006-01-02 15:04:05"))).Grow(1).MinWidth(0).Ellipsis().Muted().FontSize(12)
		}
	})
	busy := blocked || preview.request != nil
	last := max(page.size-1, 0) / binaryPageBytes
	ui.Row(c.Part("navigation")).FillWidth().PadX(12).Gap(6).Items(ui.Center).Children(func() {
		if ui.Button(c, uiText("上一页")).Secondary().Height(28).Disabled(busy || page.start == 0).Clicked() {
			c.After(func() { preview.loadPage(tab.doc.path, page.start-binaryPageBytes) })
		}
		if ui.Button(c, uiText("下一页")).Secondary().Height(28).Disabled(busy || page.start/binaryPageBytes >= last).Clicked() {
			c.After(func() { preview.loadPage(tab.doc.path, page.start+binaryPageBytes) })
		}
		if ui.Button(c, uiText("到末尾")).Ghost().Height(28).Disabled(busy || page.size == 0).Clicked() {
			c.After(func() { preview.loadPage(tab.doc.path, page.size-1) })
		}
		ui.Text(c, fmt.Sprintf(uiText("%d / %d 页"), page.start/binaryPageBytes+1, last+1)).Muted().FontSize(12).Ellipsis()
		field := ui.TextField(c.Part("offset"), &preview.offset, uiText("字节偏移"), "0x0").Grow(1).MinWidth(64).MaxWidth(138).Height(28).Disabled(busy)
		if ui.Button(c, uiText("跳转")).Secondary().Height(28).Disabled(busy).Clicked() || !busy && field.Submitted() {
			value := strings.TrimSpace(preview.offset.Text())
			base := 10
			if strings.HasPrefix(value, "0x") || strings.HasPrefix(value, "0X") {
				base, value = 16, value[2:]
			}
			offset, err := strconv.ParseInt(value, base, 64)
			if err != nil || offset < 0 || offset > max(page.size-1, 0) {
				preview.problem = uiText("请输入文件范围内的字节偏移。")
			} else {
				c.After(func() { preview.loadPage(tab.doc.path, offset) })
			}
		}
	})
	if issue := tab.preview.issue; issue != "" {
		ui.Wrap(c, issue).FillWidth().PadX(12).Color(m.theme.Danger)
	}
	if preview.problem != "" {
		ui.Wrap(c, preview.problem).FillWidth().PadX(12).Color(m.theme.Danger)
	}
	pane := preview.pane
	pane.applyEditorPreferences(m.editorPrefs)
	pane.light = m.light
	pane.view.Snapshot.Wrap, pane.view.Snapshot.LineNumbers = false, false
	pane.declare(c.Part("hex-bytes"), "十六进制与 ASCII", !blocked).FillWidth().Grow(1).MinHeight(0)
}
