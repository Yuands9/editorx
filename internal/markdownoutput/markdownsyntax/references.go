package markdownsyntax

import (
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode"
)

// HeadingAnchors assigns stable IDs in document order, including repeated titles.
type HeadingAnchors struct {
	used   map[string]bool
	suffix map[string]int
}

func (anchors *HeadingAnchors) Add(title string) string {
	var slug strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		switch {
		case unicode.IsSpace(r):
			slug.WriteByte('-')
		case unicode.IsLetter(r), unicode.IsNumber(r), unicode.IsMark(r), r == '-', r == '_':
			slug.WriteRune(r)
		}
	}
	base := slug.String()
	if base == "" {
		base = "heading"
	}
	if anchors.used == nil {
		anchors.used = make(map[string]bool)
		anchors.suffix = make(map[string]int)
	}
	id := base
	for anchors.used[id] {
		anchors.suffix[base]++
		id = base + "-" + strconv.Itoa(anchors.suffix[base])
	}
	anchors.used[id] = true
	return id
}

func HeadingFragment(destination string) (string, bool) {
	raw, fragment := strings.CutPrefix(destination, "#")
	if !fragment || raw == "" {
		return "", false
	}
	value, err := url.PathUnescape(raw)
	return value, err == nil
}

// LocalImagePath normalizes relative image paths, including Windows separators.
// The loader checks that the path stays inside the document folder or project.
func LocalImagePath(destination string) (string, bool) {
	link, err := url.Parse(destination)
	if err != nil || link.IsAbs() || link.Host != "" || link.RawQuery != "" || link.ForceQuery ||
		link.Fragment != "" || link.Path == "" ||
		strings.ContainsRune(link.Path, ':') || strings.IndexFunc(link.Path, unicode.IsControl) >= 0 {
		return "", false
	}
	local := strings.ReplaceAll(link.Path, "\\", "/")
	if path.IsAbs(local) {
		return "", false
	}
	relative := path.Clean(local)
	return relative, relative != "." && relative != ".."
}
