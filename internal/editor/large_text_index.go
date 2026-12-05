package editor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"hash"
	"os"
	"runtime"
	"sync"
	"unicode/utf8"
)

const largeTextScanBytes = 1 << 20

type largeFileVersion struct {
	change, fraction int64
}

type largeUTF8Index struct {
	file      os.FileInfo
	version   largeFileVersion
	breaks    []int
	total     int
	crlf      int
	digest    [sha256.Size]byte
	verified  bool
	textError error
}

func prepareUTF8WhileIndexing(path string, encoding textEncoding, following bool) bool {
	return encoding == utf8Encoding && !following &&
		(runtime.GOOS == "darwin" || runtime.GOOS == "windows" && documentFormat(path) != "日志")
}

type largeUTF8Block struct {
	buffer         []byte
	data           []byte
	counts         [largeTextScanBytes / largeEditIndexStride]int
	crlf           int
	textError, err error
}

func (b *largeUTF8Block) read(file *os.File, offset, size int64, countLines, validate bool) {
	end := min(offset+largeTextScanBytes, size)
	left, right := offset, end
	if validate {
		left, right = max(0, offset-4), min(end+1, size)
	}
	window := b.buffer[:right-left]
	_, b.err = file.ReadAt(window, left)
	if b.err != nil {
		return
	}
	first, last := int(offset-left), int(end-left)
	b.data = window[first:last]
	if countLines {
		for start := 0; start < len(b.data); start += largeEditIndexStride {
			b.counts[start/largeEditIndexStride] = bytes.Count(b.data[start:min(start+largeEditIndexStride, len(b.data))], []byte{'\n'})
		}
	}
	if !validate {
		return
	}
	b.crlf = bytes.Count(b.data, []byte("\r\n"))
	if first > 0 && window[first-1] == '\r' && window[first] == '\n' {
		b.crlf++
	}
	// Count and hash the raw bytes. For UTF-8 validation, shift adjacent
	// blocks to the same character boundary within the overlap.
	for first > 0 && !utf8.RuneStart(window[first]) {
		first--
	}
	if last < len(window) {
		for last > first && !utf8.RuneStart(window[last]) {
			last--
		}
	}
	b.textError = nil
	if !utf8.Valid(window[first:last]) {
		b.textError = errTextEncoding
	} else if bytes.IndexByte(b.data, 0) >= 0 {
		b.textError = errTextHasNUL
	}
}

func scanLargeUTF8(ctx context.Context, file *os.File, info os.FileInfo, known *largeUTF8Index, digest hash.Hash, appendTail []byte) (*largeUTF8Index, error) {
	size := info.Size()
	version := largeTextVersion(file, info)
	index := &largeUTF8Index{file: info, version: version}
	if known == nil {
		index.breaks = make([]int, 1, size/largeEditIndexStride+1)
	} else {
		index.breaks, index.total = known.breaks, known.total
	}
	workers := min(max(1, int(size/(32<<20))), runtime.GOMAXPROCS(0), 4)
	readers := openLargeScanReaders(file, info, version, workers)
	defer closeLargeScanReaders(readers)
	blocks := make([]largeUTF8Block, workers)
	for i := range blocks {
		blocks[i].buffer = make([]byte, min(size, largeTextScanBytes)+5)
	}
	var pending []largeUTF8Block
	var hashing sync.WaitGroup
	defer hashing.Wait()
	if digest != nil && size > int64(workers)*largeTextScanBytes {
		pending = make([]largeUTF8Block, workers)
		for i := range pending {
			pending[i].buffer = make([]byte, largeTextScanBytes+5)
		}
	}
	for offset := int64(0); offset < size; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		count := min(workers, int((size-offset-1)/largeTextScanBytes)+1)
		if count == 1 {
			blocks[0].read(file, offset, size, known == nil, digest != nil)
		} else {
			var group sync.WaitGroup
			for i := range count {
				segmentFile := file
				if readers != nil {
					segmentFile = readers[i]
				}
				group.Go(func() {
					blocks[i].read(segmentFile, offset+int64(i)*largeTextScanBytes, size, known == nil, digest != nil)
				})
			}
			group.Wait()
		}
		for _, block := range blocks[:count] {
			if block.err != nil {
				return nil, block.err
			}
			if digest != nil {
				if index.textError == nil {
					index.textError = block.textError
				}
				index.crlf += block.crlf
			}
			if known == nil {
				for end := largeEditIndexStride; end-largeEditIndexStride < len(block.data); end += largeEditIndexStride {
					index.total += block.counts[end/largeEditIndexStride-1]
					if end <= len(block.data) {
						index.breaks = append(index.breaks, index.total)
					}
				}
			}
			offset += int64(len(block.data))
		}
		if digest != nil {
			if pending == nil {
				for _, block := range blocks[:count] {
					_, _ = digest.Write(block.data)
				}
			} else {
				// Hash in file order while the next batch fills the other buffers.
				hashing.Wait()
				batch := blocks[:count]
				hashing.Go(func() {
					for _, block := range batch {
						_, _ = digest.Write(block.data)
					}
				})
				blocks, pending = pending, blocks
			}
		}
	}
	hashing.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	current, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !sameTextFile(info, current) || version != largeTextVersion(file, current) {
		appended, err := largeLogHasAppend(file, info, current, appendTail)
		if err != nil {
			return nil, err
		}
		if !appended {
			return nil, errors.New(uiText("文件已变化，请重新读取"))
		}
	}
	if digest != nil && index.textError == nil {
		copy(index.digest[:], digest.Sum(nil))
		index.verified = true
	}
	return index, nil
}

func (index *largeUTF8Index) matches(info os.FileInfo, version largeFileVersion) bool {
	return index != nil && version != (largeFileVersion{}) && index.version == version && sameTextFile(index.file, info)
}

func closeLargeScanReaders(readers []*os.File) {
	for _, reader := range readers {
		reader.Close()
	}
}
