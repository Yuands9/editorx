package editor

import (
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	sessionTextVersion   = 2
	sessionTextSuffix    = ".texts"
	sessionTextThreshold = 256 << 10
	maxSessionTextBytes  = 256 << 20
)

// Each immutable file belongs to a single path. Encrypting a document can purge
// all its plaintext revisions without removing another document's recovery copy.
type sessionTextRef struct {
	Digest string
	Size   int
}

func (ref sessionTextRef) filename(path string) string {
	return localHistoryFileID(path) + "-" + ref.Digest + ".gz"
}

func (ref sessionTextRef) readInto(directory, path string, out io.Writer) (os.FileInfo, error) {
	expected, ok := historyDigest(ref.Digest)
	if !ok || ref.Size < sessionTextThreshold || ref.Size > maxSessionTextBytes {
		return nil, os.ErrInvalid
	}
	file, err := os.Open(filepath.Join(directory, ref.filename(path)))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	reader, err := gzip.NewReader(file)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(reader, int64(ref.Size)+1))
	if err != nil {
		return nil, err
	}
	if size != int64(ref.Size) || [32]byte(hash.Sum(nil)) != expected {
		return nil, errors.New(uiText("会话文本校验失败"))
	}
	return info, nil
}

type sessionTextField struct {
	value *string
	ref   **sessionTextRef
}

func (tab *tabSession) textFields() [2]sessionTextField {
	return [2]sessionTextField{{&tab.Source.Content, &tab.SourceText}, {&tab.Saved, &tab.SavedText}}
}

func (store *sessionStore) sessionTextsIntact(path string) bool {
	for name, info := range store.textFiles {
		if info == nil || !sessionFileUnchanged(filepath.Join(path+sessionTextSuffix, name), info) {
			return false
		}
	}
	return true
}

func (store *sessionStore) decodeSession(path string, data []byte) (savedSession, error) {
	saved, err := decodeEditorSession(data)
	if err != nil {
		return savedSession{}, err
	}
	files := map[string]os.FileInfo{}
	refs := map[string]*sessionTextRef{}
	for _, window := range saved.Windows {
		for i := range window.Tabs {
			tab := &window.Tabs[i]
			for _, field := range tab.textFields() {
				ref := *field.ref
				if ref == nil {
					continue
				}
				if saved.Version != sessionTextVersion || *field.value != "" || tab.Protected {
					return savedSession{}, os.ErrInvalid
				}
				var value strings.Builder
				info, err := ref.readInto(path+sessionTextSuffix, tab.Path, &value)
				if err != nil {
					// An unchanged base may be shared by both indexes. Recover only
					// an exact copy from disk, never a newer revision in its place.
					if tab.Path == "" || field.value == &tab.Source.Content && !tab.SavedMatchesSource ||
						ref.Size < sessionTextThreshold || ref.Size > maxSessionTextBytes {
						return savedSession{}, err
					}
					source, statErr := os.Stat(tab.Path)
					if statErr != nil || !source.Mode().IsRegular() || source.Size() > maxSessionTextBytes {
						return savedSession{}, err
					}
					doc, readErr := readDocumentAs(tab.Path, tab.Encoding)
					if readErr != nil || doc.diskHash != tab.DiskHash || len(doc.saved) != ref.Size ||
						fmt.Sprintf("%x", sha256.Sum256([]byte(doc.saved))) != ref.Digest {
						return savedSession{}, err
					}
					*field.value = doc.saved
				} else {
					*field.value = value.String()
				}
				files[ref.filename(tab.Path)] = info
				*field.ref = nil
				refs[*field.value] = ref
			}
		}
	}
	saved.Version, store.textFiles, store.textRefs = editorSessionVersion, files, refs
	return saved, nil
}

// Keep the in-memory snapshot intact for layout-only saves and for the UI.
func (store *sessionStore) stageSessionTexts(path string, saved savedSession) (savedSession, map[string]os.FileInfo, error) {
	directory := path + sessionTextSuffix
	files := map[string]os.FileInfo{}
	// Keys share the immutable strings in this snapshot. Drop older revisions
	// instead of hashing and copying every unchanged document on each save.
	refs := map[string]*sessionTextRef{}
	saved.Windows = slices.Clone(saved.Windows)
	for wi := range saved.Windows {
		window := &saved.Windows[wi]
		window.Tabs = slices.Clone(window.Tabs)
		for i := range window.Tabs {
			tab := &window.Tabs[i]
			if tab.Protected || tab.LargeEdit != nil || tab.Office != nil {
				continue
			}
			for _, field := range tab.textFields() {
				value := *field.value
				if len(value) < sessionTextThreshold || len(value) > maxSessionTextBytes {
					continue
				}
				ref := store.textRefs[value]
				if ref == nil {
					ref = &sessionTextRef{Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(value))), Size: len(value)}
				}
				refs[value] = ref
				name := ref.filename(tab.Path)
				target := filepath.Join(directory, name)
				info := files[name]
				if info == nil {
					info = store.textFiles[name]
				}
				if info == nil || !sessionFileUnchanged(target, info) {
					if err := os.MkdirAll(directory, 0700); err != nil {
						return savedSession{}, nil, err
					}
					err := writeFileAtomically(target, func(out io.Writer) error {
						compressed, err := gzip.NewWriterLevel(out, gzip.BestSpeed)
						if err != nil {
							return err
						}
						if _, err = io.Copy(compressed, strings.NewReader(value)); err != nil {
							return err
						}
						return compressed.Close()
					})
					if err != nil {
						return savedSession{}, nil, err
					}
					// Verify new content before publishing the index that references it.
					info, err = ref.readInto(directory, tab.Path, io.Discard)
					if err != nil {
						return savedSession{}, nil, err
					}
				}
				files[name] = info
				saved.Version = sessionTextVersion
				*field.value, *field.ref = "", ref
			}
		}
	}
	store.textRefs = refs
	return saved, files, nil
}

func pruneSessionTexts(directory string, current, backup map[string]os.FileInfo, purgePath string) error {
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || current[name] != nil || backup[name] != nil {
			continue
		}
		stem, ok := strings.CutSuffix(name, ".gz")
		owner, digest, found := strings.Cut(stem, "-")
		if !ok || !found || purgePath != "" && owner != localHistoryFileID(purgePath) {
			continue
		}
		if _, ok := historyDigest(owner); !ok {
			continue
		}
		if _, ok := historyDigest(digest); !ok {
			continue
		}
		if err := os.Remove(filepath.Join(directory, name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
