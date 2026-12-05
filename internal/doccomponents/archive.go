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
	Excel    = "excel"
	PDF      = "pdf-preview"
	PDFFont  = "pdf-font"
	Folder   = "document-components"
	FontFile = "NotoSansSC-Regular.ttf.zst"
	maxBytes = 32 << 20
)

type Spec struct {
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

func (spec Spec) Valid() bool {
	digest, err := hex.DecodeString(spec.SHA256)
	return spec.Bytes > 0 && spec.Bytes <= maxBytes && err == nil && len(digest) == sha256.Size
}

func (spec Spec) Filename(kind string) string {
	return "EditorX-component-" + kind + "-" + spec.SHA256[:16] + ".zip"
}

type Archive struct {
	source *bytes.Reader
	zip    *zip.Reader
	files  map[string]*zip.File
}

func Read(reader io.Reader, spec Spec) (*Archive, error) {
	if !spec.Valid() {
		return nil, errors.New("invalid document component manifest")
	}
	data, err := io.ReadAll(io.LimitReader(reader, spec.Bytes+1))
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	if int64(len(data)) != spec.Bytes || hex.EncodeToString(digest[:]) != spec.SHA256 {
		return nil, errors.New("document component checksum mismatch")
	}
	source := bytes.NewReader(data)
	zipped, err := zip.NewReader(source, int64(len(data)))
	if err != nil {
		return nil, err
	}
	archive := &Archive{source: source, zip: zipped, files: make(map[string]*zip.File, len(zipped.File))}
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
	offset, err := file.DataOffset()
	if err != nil {
		return nil, err
	}
	return &storedFile{
		SectionReader: io.NewSectionReader(a.source, offset, int64(file.UncompressedSize64)),
		info:          file.FileInfo(),
	}, nil
}

type storedFile struct {
	*io.SectionReader
	info fs.FileInfo
}

func (f *storedFile) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f *storedFile) Close() error               { return nil }
