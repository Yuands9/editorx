package editor

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/xuri/excelize/v2"
)

func delimitedFileName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".csv", ".tsv":
		return true
	}
	return false
}

func readRenamedWorkbook(path string) (document, *officeDocument, error) {
	input, err := openSharedTextFile(path)
	if err != nil {
		return document{}, nil, err
	}
	defer input.Close()

	var signature [4]byte
	if _, err := input.ReadAt(signature[:], 0); err != nil {
		if err == io.EOF {
			return document{}, nil, nil
		}
		return document{}, nil, err
	}
	if signature != [4]byte{'P', 'K', 3, 4} {
		return document{}, nil, nil
	}
	info, err := input.Stat()
	if err != nil {
		return document{}, nil, err
	}
	if !isWorkbookPackage(input, info.Size()) {
		return document{}, nil, nil
	}
	data, err := io.ReadAll(input)
	if err != nil {
		return document{}, nil, err
	}
	doc, workbook, err := decodeOffice(filepath.Base(path), "xlsx", data)
	if err == nil {
		doc.path = path
	}
	return doc, workbook, err
}

func isWorkbookPackage(input io.ReaderAt, size int64) bool {
	archive, err := zip.NewReader(input, size)
	if err != nil {
		return false
	}
	if _, err := fs.Stat(archive, "xl/workbook.xml"); err != nil {
		return false
	}
	types, err := archive.Open("[Content_Types].xml")
	if err != nil {
		return false
	}
	defer types.Close()
	var contents struct {
		Overrides []struct {
			Part string `xml:"PartName,attr"`
			Type string `xml:"ContentType,attr"`
		} `xml:"Override"`
	}
	if err := xml.NewDecoder(io.LimitReader(types, 256<<10)).Decode(&contents); err != nil {
		return false
	}
	for _, part := range contents.Overrides {
		if part.Part == "/xl/workbook.xml" {
			return part.Type == excelize.ContentTypeSheetML
		}
	}
	return false
}
