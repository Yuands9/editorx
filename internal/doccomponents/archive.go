package doccomponents

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"strings"
)

const (
	Excel         = "excel"
	PDF           = "pdf-preview"
	PDFFont       = "pdf-font"
	Excalidraw    = "excalidraw"
	Ctool         = "ctool"
	Drawio        = "drawio"
	TheiaWindows  = "theia-windows-amd64"
	TheiaMaxBytes = 512 << 20
	Folder        = "document-components"
	FontFile      = "NotoSansSC-Regular.ttf.zst"
	ExtensionHost = "extension-host"
	maxBytes      = 32 << 20
)

func ExtensionHostKind(os, arch string) string { return ExtensionHost + "-" + os + "-" + arch }

type Spec struct {
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

func (spec Spec) Valid() bool {
	return spec.ValidSize(maxBytes)
}

func (spec Spec) ValidSize(maximum int64) bool {
	digest, err := hex.DecodeString(spec.SHA256)
	return spec.Bytes > 0 && spec.Bytes <= maximum && err == nil && len(digest) == sha256.Size
}

func (spec Spec) Filename(kind string) string {
	return "EditorX-component-" + kind + "-" + spec.SHA256[:16] + ".zip"
}

type Archive struct {
	data  []byte
	zip   *zip.Reader
	files map[string]*zip.File
}

func (a *Archive) Size() int64 { return int64(len(a.data)) }

func Read(reader io.Reader, spec Spec) (*Archive, error) {
	if !spec.Valid() {
		return nil, errors.New("invalid document component manifest")
	}
	data := make([]byte, spec.Bytes)
	if _, err := io.ReadFull(reader, data); err != nil {
		return nil, err
	}
	var extra [1]byte
	if _, err := io.ReadFull(reader, extra[:]); err != io.EOF {
		return nil, errors.New("document component has trailing data")
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != spec.SHA256 {
		return nil, errors.New("document component checksum mismatch")
	}
	zipped, err := zip.NewReader(bytes.NewReader(data), spec.Bytes)
	if err != nil {
		return nil, err
	}
	archive := &Archive{data: data, zip: zipped, files: make(map[string]*zip.File, len(zipped.File))}
	for _, file := range zipped.File {
		if !fs.ValidPath(file.Name) || strings.ContainsAny(file.Name, "\\:") ||
			file.Method != zip.Store || file.CompressedSize64 != file.UncompressedSize64 ||
			file.Flags&1 != 0 || !file.Mode().IsRegular() || archive.files[file.Name] != nil {
			return nil, errors.New("invalid document component entry")
		}
		archive.files[file.Name] = file
	}
	return archive, nil
}

func (a *Archive) Open(name string) (fs.File, error) {
	file := a.files[name]
	if file == nil {
		return a.zip.Open(name)
	}
	data, err := a.Asset(name)
	if err != nil {
		return nil, err
	}
	return &storedFile{
		Reader: bytes.NewReader(data),
		info:   file.FileInfo(),
	}, nil
}

// Asset returns a read-only view of a stored file within the verified archive.
func (a *Archive) Asset(name string) ([]byte, error) {
	file := a.files[name]
	if file == nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	offset, err := file.DataOffset()
	if err != nil {
		return nil, err
	}
	size := int64(file.UncompressedSize64)
	if offset < 0 || size < 0 || offset > int64(len(a.data))-size {
		return nil, io.ErrUnexpectedEOF
	}
	return a.data[offset : offset+size : offset+size], nil
}

type storedFile struct {
	*bytes.Reader
	info fs.FileInfo
}

func (f *storedFile) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f *storedFile) Close() error               { return nil }
