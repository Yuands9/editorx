package editor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"hash/maphash"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

func writeDocumentBytes(path string, data []byte, original os.FileInfo, history *localHistoryStore) ([sha256.Size]byte, error) {
	return writeDocumentAtomically(context.Background(), path, original, history, func(output io.Writer) error {
		_, err := output.Write(data)
		return err
	})
}

var documentWriteLocks [64]sync.Mutex
var documentWriteSeed = maphash.MakeSeed()
var pendingAdminSaves sync.Map

func documentWriteLock(path string) *sync.Mutex {
	key := maphash.String(documentWriteSeed, protectedPathID(path))
	return &documentWriteLocks[key%uint64(len(documentWriteLocks))]
}

// The old contents are staged before replacement and become visible in history
// only after the document has been saved successfully.
func writeDocumentAtomically(ctx context.Context, path string, original os.FileInfo, history *localHistoryStore, write func(io.Writer) error) ([sha256.Size]byte, error) {
	return writeDocumentWithHistory(ctx, path, original, history, false, replaceSavedFile, write)
}

func writeDocumentWithHistory(ctx context.Context, path string, original os.FileInfo, history *localHistoryStore, automatic bool, replace func(string, string) error, write func(io.Writer) error) ([sha256.Size]byte, error) {
	var digest [sha256.Size]byte
	// Separate EditorX windows can save the same file at once. Keep the
	// version check and replacement in one writer's critical section.
	lock := documentWriteLock(path)
	lock.Lock()
	defer lock.Unlock()
	if _, busy := pendingAdminSaves.Load(protectedPathID(path)); busy {
		return digest, errors.New(uiText("请等待当前输入或保存完成。"))
	}
	if err := ctx.Err(); err != nil {
		return digest, err
	}
	if protectedFileOnDisk(path) {
		return digest, errFileProtected
	}
	var draft *localHistoryDraft
	var historyErr error
	outputHash := sha256.New()

	err := writeFileAtomicallyWith(path, replace, func(output io.Writer) error {
		if err := write(io.MultiWriter(output, outputHash)); err != nil {
			return err
		}
		if protectedFileOnDisk(path) {
			return errFileProtected
		}
		now := time.Now()
		if history != nil && (!automatic || history.automaticSnapshotDue(path, now)) {
			var observed os.FileInfo
			draft, observed, historyErr = history.stage(ctx, path, now)
			if draft != nil {
				draft.automatic = automatic
			}
			if errors.Is(historyErr, errDocumentChanged) {
				return historyErr
			}
			if original == nil {
				original = observed
			}
		}
		if original != nil {
			current, err := os.Stat(path)
			if err != nil || !sameTextFile(original, current) {
				return errDocumentChanged
			}
		}
		return ctx.Err()
	})
	if draft != nil {
		defer os.Remove(draft.temporary)
	}
	if err != nil {
		// If the file changed during the atomic write, identify the version
		// that an explicit overwrite could replace on the next attempt.
		if original != nil && errors.Is(err, errDocumentChanged) {
			if current, readErr := inspectDiskFile(ctx, path); readErr == nil && !current.missing {
				err = &documentVersionChanged{digest: current.digest}
			}
		}
		return digest, err
	}
	copy(digest[:], outputHash.Sum(nil))
	if draft != nil && draft.version.digest != digest {
		historyErr = history.commit(draft)
	}
	if history != nil && (draft != nil || historyErr != nil) {
		history.noteProblem(historyErr)
	}
	return digest, nil
}

func (s *localHistoryStore) recordExternalChange(ctx context.Context, doc document) error {
	lock := documentWriteLock(doc.path)
	lock.Lock()
	defer lock.Unlock()
	if registeredProtectedPath(doc.path) || protectedFileOnDisk(doc.path) {
		return nil
	}
	now := time.Now()
	if len(doc.saved) > localHistoryFileSizeLimit || gitPathWithin(s.directory, doc.path) || !s.automaticSnapshotDue(doc.path, now) {
		return nil
	}
	s.mu.Lock()
	epoch := s.epoch
	s.mu.Unlock()
	data, err := doc.fileBytes(doc.saved)
	if err != nil {
		return err
	}
	if len(data) > localHistoryFileSizeLimit || sha256.Sum256(data) != doc.diskHash {
		return nil
	}
	draft, err := s.stageHistorySnapshot(ctx, doc.path, now, bytes.NewReader(data), int64(len(data)), epoch)
	if err != nil {
		return err
	}
	defer os.Remove(draft.temporary)
	draft.automatic = true
	return s.commit(draft)
}

func (m *editorApp) documentHistory() *localHistoryStore {
	if m.dataDirectory == "" {
		return nil
	}
	directory := filepath.Join(m.dataDirectory, localHistoryDirectory)
	if m.desktop != nil {
		if m.desktop.history == nil {
			m.desktop.history = &localHistoryStore{directory: directory, policy: m.desktop.preferences.LocalHistory}
		}
		return m.desktop.history
	}
	if m.localHistory == nil || m.localHistory.directory != directory {
		preferences, _ := m.applicationPreferences()
		m.localHistory = &localHistoryStore{directory: directory, policy: preferences.LocalHistory}
	}
	return m.localHistory
}

func (d *editorDesktop) maintainLocalHistory(now time.Time) {
	if d.history == nil || d.exiting || now.Before(d.nextHistoryCleanup) {
		return
	}
	d.nextHistoryCleanup = now.Add(time.Hour)
	d.historyWork.Go(func() {
		if _, err := d.history.clean(now, false); err != nil {
			d.history.noteProblem(err)
		}
	})
}
