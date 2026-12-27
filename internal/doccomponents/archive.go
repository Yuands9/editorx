package doccomponents

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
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
	data      []byte
	zip       *zip.Reader
	files     map[string]*zip.File
	fontPath  string
	positions map[string]assetPosition
}

type assetPosition struct {
	offset int64
	font   bool
	digest [sha256.Size]byte
}

func (a *Archive) Size() int64 { return int64(len(a.data)) }

func Read(reader io.Reader, spec Spec) (*Archive, error) {
	return ReadInstalled(reader, spec, "")
}

// ReadInstalled verifies all bytes before indexing an offline component.
// Whiteboard font subsets stay in the installed ZIP and are checked again
// on demand. Readers without a permanent path retain the complete archive.
func ReadInstalled(reader io.Reader, spec Spec, installedPath string) (*Archive, error) {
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
	source := bytes.NewReader(data)
	zipped, err := zip.NewReader(source, spec.Bytes)
	if err != nil {
		return nil, err
	}
	archive := &Archive{data: data, zip: zipped, files: make(map[string]*zip.File, len(zipped.File))}
	var fontBytes int64
	for _, file := range zipped.File {
		if !fs.ValidPath(file.Name) || strings.ContainsAny(file.Name, "\\:") ||
			file.Method != zip.Store || file.CompressedSize64 != file.UncompressedSize64 ||
			file.Flags&1 != 0 || !file.Mode().IsRegular() || archive.files[file.Name] != nil {
			return nil, errors.New("invalid document component entry")
		}
		archive.files[file.Name] = file
		if installedPath != "" && strings.HasPrefix(file.Name, Excalidraw+"/") && strings.HasSuffix(file.Name, ".woff2") {
			fontBytes += int64(file.UncompressedSize64)
		}
	}
	if fontBytes > 0 && fontBytes < spec.Bytes {
		resident := make([]byte, 0, spec.Bytes-fontBytes)
		positions := make(map[string]assetPosition, len(zipped.File))
		for _, file := range zipped.File {
			entry, err := archive.Asset(file.Name)
			if err != nil {
				return nil, err
			}
			if strings.HasPrefix(file.Name, Excalidraw+"/") && strings.HasSuffix(file.Name, ".woff2") {
				offset, err := file.DataOffset()
				if err != nil {
					return nil, err
				}
				positions[file.Name] = assetPosition{offset: offset, font: true, digest: sha256.Sum256(entry)}
			} else {
				positions[file.Name] = assetPosition{offset: int64(len(resident))}
				resident = append(resident, entry...)
			}
		}
		archive.fontPath, archive.positions, archive.data = installedPath, positions, resident
		// The zip reader is still used for directory metadata.
		source.Reset(nil)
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
	size := int64(file.UncompressedSize64)
	if pos, ok := a.positions[name]; ok {
		if !pos.font {
			return a.data[pos.offset : pos.offset+size : pos.offset+size], nil
		}
		input, err := os.Open(a.fontPath)
		if err != nil {
			return nil, err
		}
		defer input.Close()
		data := make([]byte, size)
		if _, err := input.ReadAt(data, pos.offset); err != nil {
			return nil, err
		}
		if sha256.Sum256(data) != pos.digest {
			return nil, errors.New("document font checksum mismatch")
		}
		return data, nil
	}
	offset, err := file.DataOffset()
	if err != nil {
		return nil, err
	}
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
