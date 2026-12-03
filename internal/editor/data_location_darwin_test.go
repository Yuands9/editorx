package editor

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"testing"
)

func TestMacDataLocationUsesAccountHome(t *testing.T) {
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	got, err := macAccountHome()
	if got != account.HomeDir || err != nil {
		t.Fatalf("account home = %q, %v, want %q", got, err, account.HomeDir)
	}
	override := filepath.Join(t.TempDir(), "editor profile")
	t.Setenv(editorDataDirectoryEnv, override)
	location, err := currentEditorDataLocation()
	if err != nil || location.Directory != override || location.path != "" {
		t.Fatalf("explicit override = %+v, %v", location, err)
	}
}

func TestMacDataLocationRecoversFreshInstallFromDeniedParent(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("requires an unprivileged account")
	}
	home := t.TempDir()
	support := filepath.Join(home, "Library", "Application Support")
	if err := os.MkdirAll(support, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(support, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(support, 0700) })
	standard := filepath.Join(support, "EditorX")
	if err := os.MkdirAll(standard, 0700); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("original startup should fail with permission denied, got %v", err)
	}
	alternate := filepath.Join(home, ".local", "share", "EditorX")
	if got, err := macAppDataRoot(home, "EditorX", true); got != alternate || err != nil {
		t.Fatalf("alternate data location = %q, %v", got, err)
	}
	location, err := readEditorDataLocation(filepath.Join(alternate, editorDataLocationFile))
	if err != nil || location.Directory != filepath.Join(alternate, "data") {
		t.Fatalf("alternate data record = %+v, %v", location, err)
	}
	if err := os.Chmod(support, 0700); err != nil {
		t.Fatal(err)
	}
	for _, create := range []bool{true, false} {
		if got, err := macAppDataRoot(home, "EditorX", create); got != alternate || err != nil {
			t.Fatalf("subsequent data location = %q, %v", got, err)
		}
	}
	if _, err := os.Stat(standard); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("primary directory should not have been created: %v", err)
	}
}

func TestMacDataLocationPreservesReadOnlyExistingData(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("requires an unprivileged account")
	}
	home := t.TempDir()
	standard := filepath.Join(home, "Library", "Application Support", "EditorX")
	data := filepath.Join(standard, "data")
	if err := os.MkdirAll(data, 0700); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(data, "session.json")
	if err := os.WriteFile(state, []byte("existing session"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(data, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(data, 0700) })
	if got, err := macAppDataRoot(home, "EditorX", true); got != standard || err != nil {
		t.Fatalf("existing data location = %q, %v", got, err)
	}
	release, err := claimEditorInstance(data, nil)
	if release != nil {
		release()
	}
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("existing read-only location error = %v", err)
	}
	got, err := os.ReadFile(state)
	if err != nil || string(got) != "existing session" {
		t.Fatalf("existing session = %q, %v", got, err)
	}
	alternate := filepath.Join(home, ".local", "share", "EditorX")
	if _, err = os.Stat(alternate); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("an alternate should not hide the existing session: %v", err)
	}
	if err := os.MkdirAll(alternate, 0700); err != nil {
		t.Fatal(err)
	}
	if got, err := macAppDataRoot(home, "EditorX", true); got != standard || err != nil {
		t.Fatalf("an unrelated private directory should not replace the standard location: %q, %v", got, err)
	}
}
