package editor

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestTerminalNewDuplicateSwitchAndEnd(t *testing.T) {
	for _, ide := range []bool{false, true} {
		t.Run(fmt.Sprintf("IDE=%t", ide), func(t *testing.T) {
			m := newEditorApp()
			if ide {
				m = newIDEEditorApp()
			}
			directory := t.TempDir()
			m.dataDirectory = filepath.Join(directory, "profile")
			m.openLocalShell(directory)
			first := m.tools.terminal
			session := openTestSession(t, m)
			click := func(label string) {
				t.Helper()
				if err := session.ClickLabel(label); err != nil {
					t.Fatal(err)
				}
			}
			click("button:新建终端")
			second := m.tools.terminal
			click("button:终端操作")
			click("menuitem:复制终端会话")
			third := m.tools.terminal
			if len(m.tools.terminals) != 3 || first.id == second.id || third.id == second.id || third.directory != second.directory {
				t.Fatal("same-directory terminal sessions were not kept independent")
			}
			click("button:终端 1 · " + filepath.Base(directory))
			if m.tools.terminal != first {
				t.Fatal("selecting a terminal tab changed the wrong session")
			}
			click("button:结束终端")
			click("button:结束终端")
			click("button:结束终端")
			if m.tools.terminal != nil || m.tools.terminalOpen || m.ideToolVisible(ideTerminal) {
				t.Fatal("ending the last session left the terminal panel marked open")
			}
			m.useTool("终端")
			if shell := m.tools.terminal; shell == nil || shell.id <= third.id || !m.tools.terminalOpen {
				t.Fatal("one open action did not create a fresh terminal")
			}
		})
	}
}
