package editor

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAdminSaveConsentAndConflict(t *testing.T) {
	for _, result := range []string{"cancel", "changed", "approved", "helper-failed", "false-success"} {
		t.Run(result, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "样例 hosts")
			store := &localHistoryStore{directory: filepath.Join(dir, localHistoryDirectory)}
			before := []byte("\xef\xbb\xbf旧内容\r\n")
			if err := os.WriteFile(path, before, 0600); err != nil {
				t.Fatal(err)
			}
			doc, err := readDocument(path)
			if err != nil {
				t.Fatal(err)
			}
			const value = "保存时的内容\n"
			var temporary string
			want := before
			err = doc.saveWithApproval(t.Context(), value, store, func(target, payload string, original, expected [32]byte) (int, error) {
				temporary = payload
				lock := documentWriteLock(target)
				if !lock.TryLock() {
					t.Fatal("file write lock held while awaiting consent")
				}
				lock.Unlock()
				if _, err := writeDocumentBytes(target, []byte("another window"), nil, nil); err == nil {
					t.Fatal("another save was allowed during pending approval")
				}
				switch result {
				case "cancel":
					return adminSaveCanceled, nil
				case "helper-failed":
					return adminSaveFailed, nil
				case "false-success":
					return adminSaveOK, nil
				case "changed":
					want = []byte("external change")
					if err := os.WriteFile(target, want, 0600); err != nil {
						t.Fatal(err)
					}
				case "approved":
					want = []byte("\xef\xbb\xbf保存时的内容\r\n")
				}
				return replaceApprovedText(target, payload, original, expected), nil
			})
			if temporary == "" {
				t.Fatal("approval not reached", err)
			}
			if _, statErr := os.Stat(temporary); !os.IsNotExist(statErr) {
				t.Fatal("temporary content was retained")
			}
			if _, busy := pendingAdminSaves.Load(protectedPathID(path)); busy {
				t.Fatal("path is still reserved")
			}
			if data, readErr := os.ReadFile(path); readErr != nil || string(data) != string(want) {
				t.Fatalf("unexpected disk contents %q: %v", data, readErr)
			}
			catalog, readErr := store.catalog()
			if readErr != nil {
				t.Fatal(readErr)
			}
			if result == "approved" {
				if err != nil || doc.saved != value || doc.diskHash != sha256.Sum256(want) || catalog.count != 1 {
					t.Fatal("missing saved baseline or history", err)
				}
				return
			}
			if err == nil || doc.saved != "旧内容\n" || doc.diskHash != sha256.Sum256(before) || catalog.count != 0 {
				t.Fatal("unsuccessful save advanced the baseline or history", err)
			}
			if result == "cancel" && !errors.Is(err, errElevationCanceled) {
				t.Fatal(err)
			}
			var changed *documentVersionChanged
			if (result == "changed" || result == "false-success") && (!errors.As(err, &changed) || changed.digest != sha256.Sum256(want)) {
				t.Fatal("conflict lost disk baseline", err)
			}
		})
	}
}

func TestApprovedSaveOnlyReplacesMatchingFile(t *testing.T) {
	dir := t.TempDir()
	path, payload := filepath.Join(dir, "example.txt"), filepath.Join(dir, "editorx-save-test.tmp")
	before, after := []byte("original\r\n"), []byte("新内容\r\n")
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(payload, after, 0600); err != nil {
		t.Fatal(err)
	}
	if !localSaveTarget(path) || localSaveTarget(dir) || localSaveTarget(path+":data") || localSaveTarget(filepath.Join(dir, "missing")) {
		t.Fatal("unexpected save target eligibility")
	}
	digest, next := sha256.Sum256(before), sha256.Sum256(after)
	if replaceApprovedText(path, payload, next, next) != adminSaveConflict || replaceApprovedText(path, payload, digest, digest) != adminSaveFailed {
		t.Fatal("accepted stale or modified data")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != string(before) {
		t.Fatalf("original lost: %q %v", data, err)
	}
	if replaceApprovedText(path, payload, digest, next) != adminSaveOK {
		t.Fatal("approved replacement failed")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != string(after) {
		t.Fatalf("saved data: %q %v", data, err)
	}
}
