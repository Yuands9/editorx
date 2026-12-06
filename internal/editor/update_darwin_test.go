package editor

import (
	"testing"

	"github.com/Yuands9/editorx/internal/version"
)

func TestMacUpdateOpensReleasePageWithoutStagingExecutable(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	offered := testEditorRelease(t, 1) // An imported Windows cache can contain EXE metadata.
	m.update = editorUpdateState{cache: editorUpdateCache{Release: offered}}
	if err := m.update.save(m.dataDirectory); err != nil {
		t.Fatal(err)
	}
	cached, err := readEditorUpdateCache(m.dataDirectory, version.Number)
	if err != nil || !cached.Release.PageOnly || cached.Release.Download != "" {
		t.Fatal(cached.Release, err)
	}
	m.downloadEditorRelease()
	if m.update.download != nil || m.update.staged != "" {
		t.Fatal("staged Windows executable on Mac")
	}
	m.update.open = true
	s := openTestSession(t, m)
	if err := s.ClickLabel("button:打开发布页"); err != nil {
		t.Fatal(err)
	}
	if url, ok := s.Driver().LastOpenedURL(); !ok || url != offered.Page {
		t.Fatalf("release button opened %q", url)
	}
	if url := cached.Release.manualPage("https://cnb.cool/group/editorx"); url != "https://cnb.cool/group/editorx/-/releases/tag/v"+offered.Version {
		t.Fatal(url)
	}
	m.update.open = true
	if err := m.setUpdateSource(updateSourceCNB); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:打开 CNB 发布页"); err != nil {
		t.Fatal(err)
	}
	if url, ok := s.Driver().LastOpenedURL(); !ok || url != cached.Release.manualPage(officialCNBRepository) {
		t.Fatalf("release button did not follow the saved CNB source: %q", url)
	}
}
