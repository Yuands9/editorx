package editor

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/crypto/argon2"
)

const (
	protectedMagic      = "\x00EditorX File\x00"
	protectedVersion    = 1
	protectedHeaderSize = len(protectedMagic) + 1 + 16
	protectedTextLimit  = 16 << 20
)

var (
	errFileProtected     = errors.New("文件已加密")
	errProtectedFormat   = errors.New("加密文件格式无效或版本不受支持")
	errProtectedPassword = errors.New("密码错误或加密文件已损坏")
	errProtectedSize     = errors.New("加密文件仅支持不超过 16 MiB 的文本")
	protectedDerivation  = make(chan struct{}, 1)
)

func hasProtectedMagic(data []byte) bool {
	return bytes.HasPrefix(data, []byte(protectedMagic))
}

func protectedFileOnDisk(path string) bool {
	protected, _ := probeProtectedFile(path)
	return protected
}

func probeProtectedFile(path string) (bool, error) {
	if path == "" {
		return false, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	var prefix [len(protectedMagic)]byte
	if _, err := io.ReadFull(file, prefix[:]); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return false, nil
		}
		return false, err
	}
	return hasProtectedMagic(prefix[:]), nil
}

func readProtectedBytes(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	const limit = 128 << 20
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if len(data) > limit {
		return nil, errProtectedSize
	}
	return data, err
}

type protectedKey struct {
	header [protectedHeaderSize]byte
	key    [32]byte
}

func newProtectedHeader() ([protectedHeaderSize]byte, error) {
	var header [protectedHeaderSize]byte
	copy(header[:], protectedMagic)
	header[len(protectedMagic)] = protectedVersion
	_, err := rand.Read(header[len(protectedMagic)+1:])
	return header, err
}

func deriveProtectedKey(ctx context.Context, file, password []byte) (*protectedKey, error) {
	if len(file) < protectedHeaderSize || !hasProtectedMagic(file) || file[len(protectedMagic)] != protectedVersion {
		return nil, errProtectedFormat
	}
	select {
	case protectedDerivation <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-protectedDerivation }()
	key := &protectedKey{}
	copy(key.header[:], file)
	raw := argon2.IDKey(password, key.header[len(protectedMagic)+1:], 3, 64*1024, 4, uint32(len(key.key)))
	defer clear(raw)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	copy(key.key[:], raw)
	return key, nil
}

func (k *protectedKey) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(k.key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Drafts authenticate the hash of the disk version they were based on.
func (k *protectedKey) seal(data []byte, encoding textEncoding, baseline [32]byte) ([]byte, error) {
	aead, err := k.aead()
	if err != nil {
		return nil, err
	}
	payload := make([]byte, 0, len(baseline)+len(encoding)+1+len(data))
	payload = append(payload, baseline[:]...)
	payload = append(payload, string(encoding)...)
	payload = append(payload, 0)
	payload = append(payload, data...)
	defer clear(payload)
	return aead.Seal(bytes.Clone(k.header[:]), nil, payload, k.header[:]), nil
}

func (k *protectedKey) open(data []byte) (docBytes []byte, encoding textEncoding, baseline [32]byte, err error) {
	if len(data) < len(k.header) || !bytes.Equal(k.header[:], data[:len(k.header)]) {
		return nil, "", baseline, errProtectedFormat
	}
	aead, err := k.aead()
	if err != nil {
		return nil, "", baseline, err
	}
	payload, err := aead.Open(nil, nil, data[len(k.header):], k.header[:])
	if err != nil {
		return nil, "", baseline, errProtectedPassword
	}
	defer clear(payload)
	if len(payload) <= len(baseline) {
		return nil, "", baseline, errProtectedFormat
	}
	name, content, ok := bytes.Cut(payload[len(baseline):], []byte{0})
	if !ok || len(name) > 48 {
		return nil, "", baseline, errProtectedFormat
	}
	copy(baseline[:], payload)
	return bytes.Clone(content), textEncoding(name), baseline, nil
}

func replaceProtectedFile(path string, expected [32]byte, data []byte) error {
	lock := documentWriteLock(path)
	lock.Lock()
	defer lock.Unlock()
	return replaceProtectedFileLocked(path, expected, data)
}

func replaceProtectedFileLocked(path string, expected [32]byte, data []byte) error {
	return writeFileAtomically(path, func(out io.Writer) error {
		if _, err := out.Write(data); err != nil {
			return err
		}
		current, err := inspectDiskFile(context.Background(), path)
		if err != nil {
			return err
		}
		if current.missing || current.digest != expected {
			return errDocumentChanged
		}
		return nil
	})
}

func writeNewProtectedFile(path string, data []byte) error {
	// Publish the prepared ciphertext without overwriting a file that appeared
	// after the save dialog closed.
	file, err := os.CreateTemp(filepath.Dir(path), ".editorx-protected-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return publishNewProtectedFile(file.Name(), path)
}

func protectedDraftPath(directory, path string) string {
	if directory == "" {
		return ""
	}
	draft := func(key string) string {
		digest := sha256.Sum256([]byte(key))
		return filepath.Join(directory, "protected-drafts", fmt.Sprintf("%x.lock", digest))
	}
	key := protectedPathID(path)
	if prior := editorPathKey(path); prior != key {
		// Recover drafts created before macOS alias normalization.
		old := draft(prior)
		if _, err := os.Stat(old); err == nil {
			return old
		}
	}
	return draft(key)
}

func writeProtectedDraft(path string, data []byte) error {
	if path == "" {
		return errors.New("加密草稿目录不可用")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return writeFile(path, data)
}
