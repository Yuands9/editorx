package todo

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// The gzip header carries the data license into single-binary distributions.
//
//go:embed pinyin.gz
var compressedPinyin []byte

type pinyinEntry struct {
	character rune
	start     int32
}

type pinyinTable struct {
	text    []byte
	entries []pinyinEntry
}

var searchPinyin = sync.OnceValue(func() pinyinTable {
	reader, err := gzip.NewReader(bytes.NewReader(compressedPinyin))
	if err != nil {
		return pinyinTable{}
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		return pinyinTable{}
	}
	table := pinyinTable{text: data, entries: make([]pinyinEntry, 0, bytes.Count(data, []byte{'\n'}))}
	for offset := 0; offset < len(data); {
		character, width := utf8.DecodeRune(data[offset:])
		end := bytes.IndexByte(data[offset:], '\n')
		if end < width {
			break
		}
		table.entries = append(table.entries, pinyinEntry{character, int32(offset + width)})
		offset += end + 1
	}
	return table
})

func taskPronunciations(value string) (string, string) {
	var full, initials strings.Builder
	for _, character := range value {
		if character >= utf8.RuneSelf {
			table := searchPinyin()
			index := sort.Search(len(table.entries), func(i int) bool { return table.entries[i].character >= character })
			if index < len(table.entries) && table.entries[index].character == character {
				line, _, _ := bytes.Cut(table.text[table.entries[index].start:], []byte{'\n'})
				syllable, initial, _ := bytes.Cut(line, []byte{'\t'})
				full.Write(syllable)
				initials.Write(initial)
				continue
			}
		}
		if unicode.IsLetter(character) || unicode.IsDigit(character) {
			lower := unicode.ToLower(character)
			full.WriteRune(lower)
			initials.WriteRune(lower)
		}
	}
	return full.String(), initials.String()
}

// TaskPhonetics returns searchable full pinyin and initials for the title and source.
func TaskPhonetics(task Task) string {
	title, initials := taskPronunciations(task.Title)
	source, sourceInitials := taskPronunciations(task.Source)
	return title + "\n" + initials + "\n" + source + "\n" + sourceInitials
}
