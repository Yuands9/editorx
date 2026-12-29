package editor

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const (
	sessionTextVersion   = 2
	sessionMediumVersion = 3 // v2 readers reject references smaller than 256 KiB.
	sessionTextSuffix    = ".texts"
	sessionTextThreshold = 256 << 10
	sessionMediumText    = 64 << 10
	sessionInlineBudget  = 2 << 20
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
	return ref.readIntoContext(context.Background(), directory, path, out)
}

func (ref sessionTextRef) readIntoContext(ctx context.Context, directory, path string, out io.Writer) (os.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	expected, ok := historyDigest(ref.Digest)
	if !ok || ref.Size < sessionMediumText || ref.Size > maxSessionTextBytes {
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
	if value, ok := out.(*strings.Builder); ok {
		value.Grow(min(ref.Size, 4<<20))
	}
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(largeEditContextReader{ctx: ctx, Reader: reader}, int64(ref.Size)+1))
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
	if len(store.textFiles) >= 16 {
		// Bound concurrent file identity checks on larger sessions.
		return store.checkSessionTextFiles(path + sessionTextSuffix)
	}
	for name, info := range store.textFiles {
		if info == nil || !sessionFileUnchanged(filepath.Join(path+sessionTextSuffix, name), info) {
			return false
		}
	}
	return true
}

func (store *sessionStore) checkSessionTextFiles(directory string) bool {
	type snapshot struct {
		name string
		info os.FileInfo
	}
	var batches [4][]snapshot
	i := 0
	for name, info := range store.textFiles {
		if info == nil {
			return false
		}
		batches[i%len(batches)] = append(batches[i%len(batches)], snapshot{name, info})
		i++
	}
	var checks sync.WaitGroup
	var changed [4]bool
	for index, batch := range batches {
		checks.Go(func() {
			for _, item := range batch {
				if !sessionFileUnchanged(filepath.Join(directory, item.name), item.info) {
					changed[index] = true
					return
				}
			}
		})
	}
	checks.Wait()
	return !slices.Contains(changed[:], true)
}

func (store *sessionStore) decodeSession(path string, data []byte) (savedSession, error) {
	saved, err := decodeEditorSession(data)
	if err != nil {
		return savedSession{}, err
	}
	// Apply positions to the matching original entries before substituting
	// backup tabs. Positions from a newer document cannot describe an older one.
	digest := sha256.Sum256(data)
	restoreSessionLayout(path, digest, &saved)
	store.textFiles = map[string]os.FileInfo{}
	store.textRefs = map[string]*sessionTextRef{}
	var backup savedSession
	var notes []string
	var damaged []tabSession
	usable := 0
	var firstErr error
	for _, window := range saved.Windows {
		active := min(window.Active, len(window.Tabs)-1)
		if active < 0 && window.IDEActiveProject == "" {
			active = 0
		}
		for i := range window.Tabs {
			tab := &window.Tabs[i]
			if tab.SourceText == nil && tab.SavedText == nil {
				usable++
				continue
			}
			original := *tab
			if i != active && saved.Version >= sessionTextVersion && tab.SourceText != nil && tab.SavedText == nil &&
				tab.SavedMatchesSource && tab.Source.Content == "" && cleanSessionText(*tab) && !tab.Protected {
				// Validate background copies for recovery, without retaining
				// decompressed bytes before the file is selected.
				var info os.FileInfo
				info, err = tab.SourceText.readInto(path+sessionTextSuffix, tab.Path, io.Discard)
				if err == nil {
					store.textFiles[tab.SourceText.filename(tab.Path)] = info
				} else {
					err = store.readTabTexts(path, tab, saved.Version)
				}
			} else {
				err = store.readTabTexts(path, tab, saved.Version)
			}
			if err == nil {
				usable++
				continue
			}
			if firstErr == nil {
				firstErr = err
				if raw, readErr := os.ReadFile(path + ".bak"); readErr == nil {
					backup, _ = decodeEditorSession(raw)
				}
			}
			damaged = append(damaged, original)
			label := tab.Name
			if tab.DisplayName != "" {
				label = tab.DisplayName
			}
			// Preserve an intact unsaved source even if its comparison base was lost.
			if tab.SourceText == nil && !tab.SavedMatchesSource && tab.SavedText != nil && !tab.Protected {
				*tab = tabSession{Name: tab.Name, DisplayName: uiText("需另存 · ") + label, Source: tab.Source,
					EOL: tab.EOL, GroupID: tab.GroupID, Pinned: tab.Pinned}
				usable++
				notes = append(notes, uiText("原始版本无法恢复，草稿请另存：")+label)
				continue
			}
			previous, found := backup.matchingTextTab(original)
			if found && store.readTabTexts(path, &previous, backup.Version) == nil {
				previous.GroupID, previous.Pinned = tab.GroupID, tab.Pinned
				previous.DisplayName = uiText("备份 · ") + label
				*tab = previous
				usable++
				notes = append(notes, uiText("已从备份恢复，请核对：")+label)
				continue
			}
			notice := uiText("无法恢复正文，原记录已保留：") + label
			*tab = tabSession{Name: uiText("恢复提示") + ".txt", DisplayName: uiText("未恢复 · ") + label,
				GroupID: tab.GroupID, Pinned: tab.Pinned, EOL: "LF", RecoveryNotice: true}
			notes = append(notes, notice)
		}
	}
	if firstErr != nil && usable == 0 {
		return savedSession{}, firstErr
	}
	store.lastHash = digest
	store.recoveryNotes, store.damagedTabs = notes, damaged
	saved.Version = editorSessionVersion
	return saved, nil
}

func (saved savedSession) matchingTextTab(target tabSession) (tabSession, bool) {
	var result tabSession
	found := false
	for _, window := range saved.Windows {
		for _, tab := range window.Tabs {
			if tab.Protected || tab.Office != nil || tab.LargeTextPage != nil || tab.Picture || tab.BinaryPreviewOffset != nil {
				continue
			}
			if target.Path != "" {
				if tab.Path == "" || !editorPathsEqual(tab.Path, target.Path) {
					continue
				}
			} else if tab.Path != "" || target.DraftID == "" || tab.DraftID != target.DraftID {
				continue
			}
			if found {
				return tabSession{}, false
			}
			result, found = tab, true
		}
	}
	return result, found
}

func (store *sessionStore) readTabTexts(path string, tab *tabSession, version int) error {
	for _, field := range tab.textFields() {
		ref := *field.ref
		if ref == nil {
			continue
		}
		if version != sessionTextVersion && version != sessionMediumVersion || *field.value != "" || tab.Protected {
			return os.ErrInvalid
		}
		var value strings.Builder
		info, err := ref.readInto(path+sessionTextSuffix, tab.Path, &value)
		if err != nil {
			// Disk can reconstruct an exact base, never a different revision.
			if tab.Path == "" || field.value == &tab.Source.Content && !tab.SavedMatchesSource ||
				ref.Size < sessionMediumText || ref.Size > maxSessionTextBytes {
				return err
			}
			source, statErr := os.Stat(tab.Path)
			if statErr != nil || !source.Mode().IsRegular() || source.Size() > maxSessionTextBytes {
				return err
			}
			doc, readErr := readDocumentAs(tab.Path, tab.Encoding)
			if readErr != nil || doc.diskHash != tab.DiskHash || len(doc.saved) != ref.Size ||
				fmt.Sprintf("%x", sha256.Sum256([]byte(doc.saved))) != ref.Digest {
				return err
			}
			*field.value = doc.saved
		} else {
			*field.value = value.String()
		}
		store.textFiles[ref.filename(tab.Path)] = info
		*field.ref = nil
		store.textRefs[*field.value] = ref
	}
	return nil
}

// Retain the original entry and its immutable bodies across later autosaves.
// The owner prefix lets file protection purge these copies as well.
func (store *sessionStore) preserveDamagedTabs(directory string) error {
	for _, tab := range store.damagedTabs {
		if tab.Path != "" && registeredProtectedPath(tab.Path) {
			continue
		}
		if err := os.MkdirAll(directory, 0700); err != nil {
			return err
		}
		data, err := json.Marshal(tab)
		if err != nil {
			return err
		}
		name := fmt.Sprintf("%s-%x.recovery.json", localHistoryFileID(tab.Path), sha256.Sum256(data))
		if err := writeFile(filepath.Join(directory, name), data); err != nil {
			return err
		}
	}
	store.damagedTabs = nil
	return nil
}

// Keep the in-memory snapshot intact for layout-only saves and for the UI.
func (store *sessionStore) stageSessionTexts(path string, saved savedSession, intact bool) (savedSession, map[string]os.FileInfo, error) {
	directory := path + sessionTextSuffix
	// Small sessions stay in one file. Avoid rewriting several MiB of
	// unchanged medium documents when a single tab changes.
	inlineBytes := 0
	for _, window := range saved.Windows {
		for i := range window.Tabs {
			tab := &window.Tabs[i]
			if tab.Protected || tab.LargeEdit != nil || tab.Office != nil {
				continue
			}
			for _, field := range tab.textFields() {
				if size := len(*field.value); size < sessionTextThreshold {
					inlineBytes += size
				}
			}
		}
	}
	threshold := sessionTextThreshold
	// Keep medium snapshots while the total fluctuates around 2 MiB.
	if inlineBytes >= sessionInlineBudget {
		threshold = sessionMediumText
	} else if inlineBytes >= sessionInlineBudget*3/4 {
		for _, ref := range store.textRefs {
			if ref.Size < sessionTextThreshold {
				threshold = sessionMediumText
				break
			}
		}
	}
	files := map[string]os.FileInfo{}
	// Keys share the immutable strings in this snapshot. Drop older revisions
	// instead of hashing and copying every unchanged document on each save.
	refs := map[string]*sessionTextRef{}
	type snapshotWrite struct {
		ref         *sessionTextRef
		path, value string
		info        os.FileInfo
		err         error
	}
	var pending []snapshotWrite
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
				if deferred := *field.ref; deferred != nil && value == "" {
					name := deferred.filename(tab.Path)
					files[name] = store.textFiles[name]
					if deferred.Size < sessionTextThreshold {
						saved.Version = sessionMediumVersion
					} else {
						saved.Version = max(saved.Version, sessionTextVersion)
					}
					continue
				}
				if len(value) < threshold || len(value) > maxSessionTextBytes {
					continue
				}
				ref := store.textRefs[value]
				if ref == nil {
					ref = &sessionTextRef{Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(value))), Size: len(value)}
				}
				refs[value] = ref
				name := ref.filename(tab.Path)
				if _, seen := files[name]; !seen {
					info := store.textFiles[name]
					if info == nil || !intact && !sessionFileUnchanged(filepath.Join(directory, name), info) {
						pending = append(pending, snapshotWrite{ref: ref, path: tab.Path, value: value})
					}
					files[name] = info
				}
				if len(value) < sessionTextThreshold {
					saved.Version = sessionMediumVersion
				} else {
					saved.Version = max(saved.Version, sessionTextVersion)
				}
				*field.value, *field.ref = "", ref
			}
		}
	}
	if len(pending) > 0 {
		if err := os.MkdirAll(directory, 0700); err != nil {
			return savedSession{}, nil, err
		}
		// Reuse each compressor and cap the number of simultaneous syncs.
		var workers sync.WaitGroup
		count := min(4, len(pending))
		for worker := range count {
			workers.Go(func() {
				compressed, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
				for i := worker; i < len(pending); i += count {
					job := &pending[i]
					target := filepath.Join(directory, job.ref.filename(job.path))
					job.err = writeFileAtomically(target, func(out io.Writer) error {
						compressed.Reset(out)
						if _, err := io.Copy(compressed, strings.NewReader(job.value)); err != nil {
							return err
						}
						return compressed.Close()
					})
					if job.err != nil {
						return
					}
					job.info, job.err = job.ref.readInto(directory, job.path, io.Discard)
					if job.err != nil {
						return
					}
				}
			})
		}
		workers.Wait()
		for _, job := range pending {
			if job.err != nil {
				return savedSession{}, nil, job.err
			}
			files[job.ref.filename(job.path)] = job.info
		}
	}
	store.textRefs = refs
	return saved, files, nil
}

type recoveryFile struct {
	info    os.FileInfo
	bodies  []string
	damaged bool
}

func pruneSessionTexts(directory string, current, backup map[string]os.FileInfo, purgePath string, cache map[string]recoveryFile) error {
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	keep := make(map[string]bool)
	keepOwners := make(map[string]bool)
	for name, file := range cache {
		if !sessionFileUnchanged(filepath.Join(directory, name), file.info) {
			delete(cache, name)
		}
	}
	for _, entry := range entries {
		owner, ok := recoveryRecordOwner(entry.Name())
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		target := filepath.Join(directory, entry.Name())
		if purgePath != "" {
			if owner == localHistoryFileID(purgePath) {
				if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
					return err
				}
			}
			continue
		}
		if cached, ok := cache[entry.Name()]; ok {
			if cached.damaged {
				keepOwners[owner] = true
			}
			for _, name := range cached.bodies {
				keep[name] = true
			}
			continue
		}
		info, err := entry.Info()
		if err != nil {
			keepOwners[owner] = true
			continue
		}
		raw, err := os.ReadFile(target)
		if err != nil {
			keepOwners[owner] = true
			continue
		}
		tab, err := decodeRecoveryRecord(entry.Name(), raw)
		if err != nil {
			// The filename still identifies the only owner which might need
			// these snapshots. Leave other owners' cleanup independent.
			keepOwners[owner] = true
			cache[entry.Name()] = recoveryFile{info: info, damaged: true}
			continue
		}
		file := recoveryFile{info: info}
		for _, field := range tab.textFields() {
			if ref := *field.ref; ref != nil {
				name := ref.filename(tab.Path)
				keep[name] = true
				file.bodies = append(file.bodies, name)
			}
		}
		cache[entry.Name()] = file
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || keep[name] || current[name] != nil || backup[name] != nil {
			continue
		}
		stem, ok := strings.CutSuffix(name, ".gz")
		owner, digest, found := strings.Cut(stem, "-")
		if !ok || !found || keepOwners[owner] || purgePath != "" && owner != localHistoryFileID(purgePath) {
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
