// Package updatedelta builds and applies copy/literal deltas for released executables.
package updatedelta

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

const magic = "EDXDELTA1"
const blockSize = 1024
const factor uint64 = 257

func Filename(executable string, base [sha256.Size]byte) string {
	return fmt.Sprintf("%s-update-%x.delta", strings.TrimSuffix(executable, ".exe"), base)
}

// The compressed stream starts with a target length, followed by commands.
// A literal stores its length and bytes. A copy stores its length and base offset.
const (
	literal   byte = 0
	copyBlock byte = 1
)

func Build(out io.Writer, base, target []byte) error {
	writer, err := gzip.NewWriterLevel(out, gzip.BestCompression)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(writer, magic); err != nil {
		return err
	}
	if err := writeNumber(writer, len(target)); err != nil {
		return err
	}
	index := make(map[uint64]int, len(base)/blockSize)
	for start := 0; start+blockSize <= len(base); start += blockSize {
		index[hashBlock(base[start:start+blockSize])] = start
	}
	var weight uint64 = 1
	for index := 1; index < blockSize; index++ {
		weight *= factor
	}
	literalStart := 0
	next := func(kind byte, length int) error {
		if _, err := writer.Write([]byte{kind}); err != nil {
			return err
		}
		return writeNumber(writer, length)
	}
	writeLiteral := func(end int) error {
		if end == literalStart {
			return nil
		}
		if err := next(literal, end-literalStart); err != nil {
			return err
		}
		_, err := writer.Write(target[literalStart:end])
		return err
	}
	var key uint64
	for position := 0; position+blockSize <= len(target); {
		if position == literalStart {
			key = hashBlock(target[position : position+blockSize])
		}
		offset, found := index[key]
		if !found || !bytes.Equal(target[position:position+blockSize], base[offset:offset+blockSize]) {
			if position+blockSize < len(target) {
				key = (key-uint64(target[position])*weight)*factor + uint64(target[position+blockSize])
			}
			position++
			continue
		}
		length := blockSize
		limit := min(len(base)-offset, len(target)-position)
		for length < limit && base[offset+length] == target[position+length] {
			length++
		}
		if err := writeLiteral(position); err != nil {
			return err
		}
		if err := next(copyBlock, length); err != nil {
			return err
		}
		if err := writeNumber(writer, offset); err != nil {
			return err
		}
		position += length
		literalStart = position
	}
	if err := writeLiteral(len(target)); err != nil {
		return err
	}
	return writer.Close()
}

func hashBlock(block []byte) uint64 {
	var result uint64
	for _, value := range block {
		result = result*factor + uint64(value)
	}
	return result
}

func writeNumber(out io.Writer, number int) error {
	var buffer [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buffer[:], uint64(number))
	_, err := out.Write(buffer[:n])
	return err
}

func Apply(out io.Writer, base io.ReaderAt, baseSize int64, patch io.Reader, maximum int64) (int64, error) {
	stream, err := gzip.NewReader(patch)
	if err != nil {
		return 0, err
	}
	defer stream.Close()
	reader := bufio.NewReader(stream)
	var header [len(magic)]byte
	if _, err := io.ReadFull(reader, header[:]); err != nil || string(header[:]) != magic {
		return 0, errors.New("invalid update delta header")
	}
	size, err := binary.ReadUvarint(reader)
	if err != nil || size == 0 || size > uint64(maximum) {
		return 0, errors.New("invalid update delta output size")
	}
	for remaining := size; remaining > 0; {
		kind, err := reader.ReadByte()
		if err != nil {
			return 0, err
		}
		length, err := binary.ReadUvarint(reader)
		if err != nil || length == 0 || length > remaining {
			return 0, errors.New("invalid update delta command length")
		}
		var input io.Reader = reader
		switch kind {
		case literal:
		case copyBlock:
			offset, err := binary.ReadUvarint(reader)
			if err != nil || offset > uint64(baseSize) || length > uint64(baseSize)-offset {
				return 0, errors.New("update delta copy exceeds base file")
			}
			input = io.NewSectionReader(base, int64(offset), int64(length))
		default:
			return 0, errors.New("invalid update delta command")
		}
		if _, err := io.CopyN(out, input, int64(length)); err != nil {
			return 0, err
		}
		remaining -= length
	}
	if _, err := reader.ReadByte(); err != io.EOF {
		return 0, errors.New("invalid update delta trailer")
	}
	return int64(size), nil
}
