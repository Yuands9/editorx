package editor

import (
	"bytes"
	"context"
	"os"
	"unicode/utf8"
)

func largeLogTailSample(file *os.File, size int64) ([]byte, error) {
	tail := make([]byte, min(4096, size))
	if len(tail) == 0 {
		return tail, nil
	}
	_, err := file.ReadAt(tail, size-int64(len(tail)))
	return tail, err
}

func readLargeLogTail(ctx context.Context, path string, encoding textEncoding, previous largeLineIndex) (largeTextPage, largeLineIndex, error) {
	file, err := openSharedTextFile(path)
	if err != nil {
		return largeTextPage{}, largeLineIndex{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return largeTextPage{}, largeLineIndex{}, err
	}
	version := largeTextVersion(file, info)
	size := info.Size()
	encoding, bom, err := inspectTextEncoding(file, size, encoding)
	if err != nil {
		return largeTextPage{}, largeLineIndex{}, err
	}
	end := size
	var tail []byte
	if encoding == utf8Encoding {
		tail, err = largeLogTailSample(file, size)
		if err != nil {
			return largeTextPage{}, largeLineIndex{}, err
		}
		last := len(tail) - 1
		for last > 0 && !utf8.RuneStart(tail[last]) {
			last--
		}
		if last >= 0 && !utf8.FullRune(tail[last:]) {
			end -= int64(len(tail) - last)
		}
	}
	page, err := readLargeTextChunk(file, end, -1, -1, "", encoding, bom)
	if err != nil {
		return largeTextPage{}, largeLineIndex{}, err
	}
	page.file, page.size = info, size
	if sameTextFile(previous.file, info) && bytes.Equal(previous.tail, tail) {
		return page, previous, nil
	}
	index, err := extendLargeLogIndex(ctx, file, info, previous, tail)
	if err != nil {
		return largeTextPage{}, largeLineIndex{}, err
	}
	current, err := file.Stat()
	if err != nil {
		return largeTextPage{}, largeLineIndex{}, err
	}
	if !sameTextFile(info, current) || version != largeTextVersion(file, current) {
		return page, largeLineIndex{}, nil
	}
	if end == size {
		page.version = version
	}
	return page, index, nil
}

func extendLargeLogIndex(ctx context.Context, file *os.File, info os.FileInfo, previous largeLineIndex, tail []byte) (largeLineIndex, error) {
	if tail == nil {
		return largeLineIndex{}, nil
	}
	appended, err := largeLogHasAppend(file, previous.file, info, previous.tail)
	if err != nil || !appended {
		return largeLineIndex{}, err
	}
	offset := previous.file.Size()
	index := largeLineIndex{file: info, breaks: previous.breaks, total: previous.total, tail: tail}
	pages := int(largeTextPageCount(info.Size()))
	if pages != len(index.breaks) {
		index.breaks = make([]int, len(previous.breaks), pages)
		copy(index.breaks, previous.breaks)
	}
	raw := make([]byte, min(info.Size()-offset, largeTextPageBytes))
	for offset < info.Size() {
		if err := ctx.Err(); err != nil {
			return largeLineIndex{}, err
		}
		boundary := int64(len(index.breaks)) * largeTextPageBytes
		if offset == boundary {
			index.breaks = append(index.breaks, index.total)
			boundary += largeTextPageBytes
		}
		end := min(boundary, info.Size())
		chunk := raw[:end-offset]
		if _, err := file.ReadAt(chunk, offset); err != nil {
			return largeLineIndex{}, err
		}
		index.total += bytes.Count(chunk, []byte{'\n'})
		offset = end
	}
	return index, nil
}

func growingLargeLog(before, after os.FileInfo) bool {
	return before != nil && after != nil && after.Size() > before.Size() && os.SameFile(before, after)
}

func largeLogHasAppend(file *os.File, before, after os.FileInfo, tail []byte) (bool, error) {
	if tail == nil || !growingLargeLog(before, after) {
		return false, nil
	}
	oldTail, err := largeLogTailSample(file, before.Size())
	return err == nil && bytes.Equal(tail, oldTail), err
}
