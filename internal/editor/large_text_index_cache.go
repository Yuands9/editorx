package editor

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
)

const (
	largeIndexCacheDirectory = "large-text-index"
	largeIndexCachePattern   = "index-*.bin"
	largeIndexCacheSlots     = 16
	largeIndexCacheMaxBytes  = 4 << 20
	largeIndexCacheHeader    = "EditorX UTF8 index v1\x00"
)

type largeIndexCache struct {
	path string
	key  [sha256.Size]byte
	size int
}

func openLargeIndexCache(directory, path string, file *os.File, info os.FileInfo, version largeFileVersion) largeIndexCache {
	count := info.Size()/largeEditIndexStride + 1
	size := len(largeIndexCacheHeader) + 3*sha256.Size + 16
	if directory == "" || info.Size() < largeTextThresholdFor(path) || count > int64((largeIndexCacheMaxBytes-size)/8) ||
		version == (largeFileVersion{}) {
		return largeIndexCache{}
	}
	identity := largeIndexFileIdentity(file, info, version, path)
	if identity == ([32]byte{}) {
		return largeIndexCache{}
	}
	var fingerprint [64]byte
	copy(fingerprint[:], identity[:])
	binary.LittleEndian.PutUint64(fingerprint[32:], uint64(info.Size()))
	binary.LittleEndian.PutUint64(fingerprint[40:], uint64(info.ModTime().UnixNano()))
	binary.LittleEndian.PutUint64(fingerprint[48:], uint64(version.change))
	binary.LittleEndian.PutUint64(fingerprint[56:], uint64(version.fraction))
	key := sha256.Sum256(fingerprint[:])
	// Fixed slots replace old generations without scanning a cache directory.
	name := "index-" + strconv.Itoa(int(key[0])%largeIndexCacheSlots) + ".bin"
	return largeIndexCache{filepath.Join(directory, largeIndexCacheDirectory, name), key, size + int(count)*8}
}

func (cache largeIndexCache) load(info os.FileInfo, version largeFileVersion) *largeUTF8Index {
	if cache.path == "" {
		return nil
	}
	data, err := readTextAsset(cache.path, int64(cache.size))
	if err != nil || len(data) != cache.size || string(data[:len(largeIndexCacheHeader)]) != largeIndexCacheHeader {
		return nil
	}
	payload := data[:len(data)-sha256.Size]
	checksum := sha256.Sum256(payload)
	if !bytes.Equal(data[len(payload):], checksum[:]) {
		return nil
	}
	data = payload[len(largeIndexCacheHeader):]
	if !bytes.Equal(data[:sha256.Size], cache.key[:]) {
		return nil
	}
	data = data[sha256.Size:]
	index := &largeUTF8Index{file: info, version: version, verified: true}
	copy(index.digest[:], data)
	data = data[sha256.Size:]
	total, crlf := binary.LittleEndian.Uint64(data), binary.LittleEndian.Uint64(data[8:])
	if total > uint64(info.Size()) || uint64(int(total)) != total || crlf > total {
		return nil
	}
	data = data[16:]
	index.total, index.crlf = int(total), int(crlf)
	index.breaks = make([]int, len(data)/8)
	var previous uint64
	for i := range index.breaks {
		count := binary.LittleEndian.Uint64(data[i*8:])
		if count < previous || count > total || count-previous > largeEditIndexStride || i == 0 && count != 0 {
			return nil
		}
		index.breaks[i] = int(count)
		previous = count
	}
	if total-previous > uint64(info.Size()%largeEditIndexStride) {
		return nil
	}
	return index
}

func (cache largeIndexCache) save(index *largeUTF8Index) {
	if cache.path == "" || !index.verified {
		return
	}
	data := make([]byte, 0, cache.size)
	data = append(data, largeIndexCacheHeader...)
	data = append(data, cache.key[:]...)
	data = append(data, index.digest[:]...)
	data = binary.LittleEndian.AppendUint64(data, uint64(index.total))
	data = binary.LittleEndian.AppendUint64(data, uint64(index.crlf))
	for _, count := range index.breaks {
		data = binary.LittleEndian.AppendUint64(data, uint64(count))
	}
	checksum := sha256.Sum256(data)
	data = append(data, checksum[:]...)
	_ = writeTextAsset(cache.path, data, largeIndexCacheMaxBytes)
}
