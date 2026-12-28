package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rock-candy-labs/rock-candy/internal/launch"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// send presses one key and returns what it left running.
func send(m *Model, key string) tea.Cmd {
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	if key == "enter" {
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	}
	_, cmd := m.Update(msg)
	return cmd
}

func script(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "my ed")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOpenFolderAsksOnceForTheEditor(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	opened := filepath.Join(t.TempDir(), "opened")
	t.Setenv("OPENED", opened)
	ed := script(t, `printf '%s\n' "$@" >> "$OPENED"`)

	m := New(s, Workspace("one"))
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 60})
	press(m, "i")
	see(t, m, "Open folders with")
	press(m, "n", "Mine", "enter", `"`+ed+`" --new`, "enter")
	see(t, m, "Mine")
	press(m, "/", "Mine")
	cmd := send(m, "enter")
	if cmd == nil {
		t.Fatal("choosing did not open the folder")
	}
	if msg := cmd(); msg != nil {
		t.Fatalf("open = %v", msg)
	}
	docs := filepath.Join(s.ScopeDir("one"), "docs")
	if data, _ := os.ReadFile(opened); string(data) != "--new\n"+docs+"\n" {
		t.Errorf("opened %q", data)
	}

	cmd = send(m, "i") // the choice is saved
	if cmd == nil || cmd() != nil {
		t.Fatal("the second time did not open directly")
	}
	if data, _ := os.ReadFile(opened); strings.Count(string(data), docs) != 2 {
		t.Errorf("opened %q", data)
	}
	press(m, "?")
	see(t, m, "open folder in Mine")
	press(m, "?", "I")
	see(t, m, "in use")

	// Without the program, the choice comes back.
	press(m, "esc")
	if err := os.Remove(ed); err != nil {
		t.Fatal(err)
	}
	press(m, "i")
	see(t, m, "Open folders with")
	see(t, m, "not found")
}

func TestOpenFolderThatIsMissing(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	task, err := s.AddTask("one", "Limit loans", "", "")
	if err != nil {
		t.Fatal(err)
	}
	m := New(s, Task("one", task.ID))
	m.Update(tea.WindowSizeMsg{Width: 300, Height: 60})
	if dir := s.TaskDir(task); os.RemoveAll(dir) != nil {
		t.Fatal("could not remove the folder")
	}
	press(m, "i")
	see(t, m, "does not exist yet")
}

func TestEditorDoesNotBlock(t *testing.T) {
	bad := launch.FolderEditor{Name: "Bad", Command: []string{script(t, "exit 3")}}
	msg, ok := startEditor(bad, t.TempDir()).(launchFailed)
	if !ok || !strings.Contains(msg.err.Error(), "Bad did not open the folder (exit status 3)") {
		t.Errorf("failure = %v", msg)
	}

	// Pressing the key returns at once; the editor runs in the command.
	t.Setenv("HOME", t.TempDir())
	s := &store.Store{Root: t.TempDir()}
	if err := launch.SaveFolderEditor(s, store.FolderEditor{Name: "Slow", Command: `"` + script(t, "sleep 5") + `"`}); err != nil {
		t.Fatal(err)
	}
	if err := s.ChooseFolderEditor("slow"); err != nil {
		t.Fatal(err)
	}
	m := New(s, Home)
	start := time.Now()
	dir := t.TempDir()
	if cmd := openFolder(s, func() (string, error) { return dir, nil })(m); cmd == nil || time.Since(start) > 2*time.Second {
		t.Error("a slow editor held the interface")
	}
	m.Update(launchFailed{msg.err})
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	see(t, m, "Bad did not open")
}
