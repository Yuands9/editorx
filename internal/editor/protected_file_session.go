package editor

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// A save job may already have captured an older, plaintext session when a
// tab is encrypted. Redact those snapshots before they can become backups.
var protectedSessionPaths sync.Map

func (tab tabSession) protectedMetadata() tabSession {
	return tabSession{Name: tab.Name, Path: tab.Path, DisplayName: tab.DisplayName,
		Pinned: tab.Pinned, GroupID: tab.GroupID, Protected: true}
}

func redactProtectedSession(saved savedSession, protected func(string) bool) (savedSession, bool) {
	changed := false
	for i, window := range saved.Windows {
		var tabIDs map[int]bool
		for j, tab := range window.Tabs {
			if tab.Path == "" || !protected(tab.Path) {
				continue
			}
			if tabIDs == nil {
				window.Tabs = slices.Clone(window.Tabs)
				tabIDs = map[int]bool{}
			}
			tabIDs[j+1] = true
			window.Tabs[j] = tab.protectedMetadata()
		}
		if window.AI != nil {
			ai := *window.AI
			clean := func(conversation aiConversationSession) (aiConversationSession, bool) {
				matches := func(id int, path string) bool {
					return tabIDs[id] || path != "" && protected(path)
				}
				for _, attachment := range conversation.Attachments {
					if matches(attachment.Tab, attachment.Path) {
						// Related prompts and replies may quote the attachment.
						return aiConversationSession{}, true
					}
				}
				for _, turn := range conversation.Turns {
					for _, change := range turn.Changes {
						if matches(change.FileRef, change.Path) {
							return aiConversationSession{}, true
						}
					}
				}
				return conversation, false
			}
			var aiChanged bool
			ai.Current, aiChanged = clean(ai.Current)
			ai.History = slices.DeleteFunc(slices.Clone(ai.History), func(conversation aiConversationSession) bool {
				_, remove := clean(conversation)
				aiChanged = aiChanged || remove
				return remove
			})
			if aiChanged {
				window.AI = &ai
				if tabIDs == nil {
					tabIDs = map[int]bool{}
				}
			}
		}
		if tabIDs != nil {
			if !changed {
				saved.Windows = slices.Clone(saved.Windows)
				changed = true
			}
			saved.Windows[i] = window
		}
	}
	return saved, changed
}

func (m *editorApp) redactProtectedAI(path string, id int, sameWindow bool) {
	matches := func(candidate string, tabID int) bool {
		return sameWindow && tabID == id || candidate != "" && protectedPathID(candidate) == protectedPathID(path)
	}
	contains := func(conversation aiConversation) bool {
		for _, attachment := range conversation.attachments {
			if matches(attachment.path, attachment.tabID) {
				return true
			}
		}
		for _, turn := range conversation.turns {
			for _, change := range turn.changes {
				if matches(change.target.path, change.target.file.ID) {
					return true
				}
			}
		}
		return false
	}
	if contains(m.ai.aiConversation) {
		m.ai.stopRequest()
		m.ai.attachments = nil
		m.ai.resetConversation()
		m.ai.reviewOpen = false
	}
	m.ai.history = slices.DeleteFunc(m.ai.history, contains)
}

func registeredProtectedPath(path string) bool {
	_, ok := protectedSessionPaths.Load(protectedPathID(path))
	return ok
}

func (m *editorApp) purgeProtectedSessions(path string) error {
	if m.dataDirectory == "" {
		return nil
	}
	for _, name := range []string{"session.json", ideSessionFile} {
		var store *sessionStore
		for _, window := range m.protectionWindows() {
			s := window.store
			if s != nil && (s.fileName == name || s.fileName == "" && name == "session.json") {
				store = s
				break
			}
		}
		if err := purgeProtectedSessionFiles(m.dataDirectory, name, path, store); err != nil {
			return err
		}
	}
	return nil
}

func purgeProtectedSessionFiles(directory, name, path string, store *sessionStore) error {
	if store != nil {
		store.mu.Lock()
		defer store.mu.Unlock()
	}
	matches := func(candidate string) bool { return protectedPathID(candidate) == protectedPathID(path) }
	for _, filename := range []string{name, name + ".bak"} {
		target := filepath.Join(directory, filename)
		raw, err := os.ReadFile(target)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		saved, err := decodeEditorSession(raw)
		if err != nil {
			return err
		}
		updated, changed := redactProtectedSession(saved, matches)
		if !changed {
			continue
		}
		data, err := json.Marshal(updated)
		if err != nil {
			return err
		}
		if err := writeFile(target, data); err != nil {
			return err
		}
		if store != nil && filename == name {
			store.lastHash = sha256.Sum256(data)
			store.lastSnapshot, err = store.decodeSession(target, data)
			if err != nil {
				return err
			}
			store.primaryInfo, _ = os.Stat(target)
		}
	}
	return pruneSessionTexts(filepath.Join(directory, name+sessionTextSuffix), nil, nil, path, nil)
}
