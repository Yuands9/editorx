package editor

import (
	"bytes"
	"context"
	"encoding/xml"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/vivaui/viva/text"
)

func (m *editorApp) mybatisXMLTab(tab *editorTab) bool {
	return tab != nil && tab.protection == nil && strings.EqualFold(filepath.Ext(tab.doc.path), ".xml") &&
		tab.largeText == nil && tab.office == nil && !tab.readOnlyPreview() && len(tab.source.text.CommittedString()) <= 4<<20
}

func mybatisMapperAt(source string, caret int) (namespace, method string) {
	decoder := xml.NewDecoder(strings.NewReader(source))
	depth := 0
	for {
		start := int(decoder.InputOffset())
		if start > caret {
			return "", ""
		}
		token, err := decoder.Token()
		if err != nil {
			return "", ""
		}
		switch token := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				if token.Name.Local != "mapper" {
					return "", ""
				}
				namespace = mybatisXMLAttribute(token, "namespace")
				if namespace == "" {
					return "", ""
				}
			}
			end := int(decoder.InputOffset())
			if depth == 2 && caret <= end {
				name, span := mybatisStatementAt(source[start:end])
				if name != "" && start+span.Start <= caret && caret <= start+span.End {
					return namespace, name
				}
				return "", ""
			}
		case xml.EndElement:
			depth--
		}
	}
}

func (index *javaSourceIndex) mybatisMapperDefinition(namespace, method string) []lspLocation {
	var locations []javaSourceTarget
	for _, mapper := range index.types[namespace] {
		if mapper.kind == "interface" {
			for _, candidate := range index.sourceMethods(mapper.fullName, method, -1, make(map[string]bool)) {
				if candidate.owner.kind == "interface" && !candidate.method.generated {
					locations = append(locations, candidate)
				}
			}
		}
	}
	return javaUniqueLocations(locations)
}

func (index *javaSourceIndex) mybatisImplementations(ctx context.Context, path, source string, caret int, catalog *projectFileCatalog) ([]lspLocation, error) {
	file := index.files[index.paths.key(path)]
	if file == nil {
		return nil, nil
	}
	tokens := javaSourceTokens(source)
	targets := index.queryTargets(file, tokens, javaTokenAt(tokens, caret))
	namespaces := make(map[string]map[string]bool)
	var fileNames []string
	for _, target := range targets {
		if target.owner.kind != "interface" || target.method == nil || target.method.concrete || target.method.generated {
			continue
		}
		if namespaces[target.owner.fullName] == nil {
			namespaces[target.owner.fullName] = make(map[string]bool)
			fileNames = append(fileNames, strings.ToLower(target.owner.name)+".xml")
		}
		namespaces[target.owner.fullName][target.method.name] = true
	}
	if len(namespaces) == 0 {
		return nil, nil
	}

	var paths []string
	if catalog != nil {
		if snapshot, err := catalog.current(ctx); err == nil && !snapshot.partial {
			paths = snapshot.paths
		}
	}
	if paths == nil {
		err := filepath.WalkDir(index.root, func(path string, entry fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return nil
			}
			if entry.IsDir() && path != index.root &&
				(strings.HasPrefix(entry.Name(), ".") || javaSourceDirectoryExcluded(entry.Name())) {
				return filepath.SkipDir
			}
			if !entry.IsDir() && strings.EqualFold(filepath.Ext(path), ".xml") {
				paths = append(paths, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	var locations []lspLocation
	for _, preferred := range []bool{true, false} {
		for _, candidate := range paths {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			name := strings.ToLower(filepath.Base(candidate))
			if !strings.HasSuffix(name, ".xml") || slices.Contains(fileNames, name) != preferred {
				continue
			}
			value, err := readTextAsset(candidate, 4<<20)
			if err == nil {
				locations = append(locations, mybatisXMLLocations(candidate, value, namespaces)...)
			}
		}
		if len(locations) != 0 {
			break
		}
	}
	return locations, nil
}

func mybatisXMLLocations(path string, source []byte, namespaces map[string]map[string]bool) []lspLocation {
	decoder := xml.NewDecoder(bytes.NewReader(source))
	var locations []lspLocation
	var methods map[string]bool
	depth := 0
	for {
		offset := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err != nil {
			return locations
		}
		switch token := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				if token.Name.Local != "mapper" {
					return nil
				}
				methods = namespaces[mybatisXMLAttribute(token, "namespace")]
				if methods == nil {
					return nil
				}
				continue
			}
			if depth != 2 {
				continue
			}
			switch token.Name.Local {
			case "select", "insert", "update", "delete":
				if methods[mybatisXMLAttribute(token, "id")] {
					position := lspPositionAt(string(source), offset)
					locations = append(locations, lspLocation{URI: lspFileURI(path), Range: lspRange{Start: position, End: position}})
				}
			}
		case xml.EndElement:
			depth--
		}
	}
}

var mybatisIDAttribute = regexp.MustCompile(`\s+id\s*=\s*(?:"([^"]*)"|'([^']*)')`)

func mybatisStatementAt(source string) (string, text.Span) {
	decoder := xml.NewDecoder(strings.NewReader(source))
	token, err := decoder.Token()
	element, ok := token.(xml.StartElement)
	if err == nil && ok {
		switch element.Name.Local {
		case "select", "insert", "update", "delete":
			name := mybatisXMLAttribute(element, "id")
			if match := mybatisIDAttribute.FindStringSubmatchIndex(source[:decoder.InputOffset()]); name != "" && match != nil {
				if match[2] >= 0 {
					return name, text.Span{Start: match[2], End: match[3]}
				}
				return name, text.Span{Start: match[4], End: match[5]}
			}
		}
	}
	return "", text.Span{}
}

func mybatisXMLAttribute(token xml.StartElement, name string) string {
	for _, attr := range token.Attr {
		if attr.Name.Local == name {
			return attr.Value
		}
	}
	return ""
}
