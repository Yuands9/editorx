package windows

import (
	"testing"

	"github.com/vivaui/viva/internal/input"
	"github.com/vivaui/viva/internal/platform"
)

func TestTextFieldClipboardShortcuts(t *testing.T) {
	for _, field := range []platform.TextInput{
		{},
		{CopyOverride: true, CopyCutShortcut: true},
		{CopyOverride: true, CopyCutShortcut: true, Secure: true},
	} {
		state := windowState{textEnabled: true, textInput: field}
		var offered string
		state.config.OnShortcut = func(event platform.KeyEvent) (platform.Frame, bool, error) {
			offered = event.Text
			return platform.Frame{}, true, nil
		}
		for _, key := range []byte{'A', 'C', 'V', 'X'} {
			offered = ""
			handled := state.offerShortcut(uintptr(key), 0, input.ModifierControl)
			want := field.CopyCutShortcut && !field.Secure && (key == 'C' || key == 'X')
			if handled != want || want && offered != string(key+'a'-'A') || !want && offered != "" {
				t.Errorf("Ctrl+%c with scoped=%t, masked=%t: handled=%t, offered=%q",
					key, field.CopyCutShortcut, field.Secure, handled, offered)
			}
		}
	}
}
