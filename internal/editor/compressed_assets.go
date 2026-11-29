package editor

import (
	"bytes"
	"compress/gzip"
	"html/template"
	"io"
	"sync"
)

func previewTemplate(name string, packed []byte) func() *template.Template {
	return sync.OnceValue(func() *template.Template {
		data, err := unpackEditorAsset(packed)
		if err != nil {
			panic(err)
		}
		return template.Must(template.New(name).Parse(string(data)))
	})
}

func unpackEditorAsset(data []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(reader)
}
