package tui

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/GuilhermeCaruso/rock-candy/internal/store"
	tea "github.com/charmbracelet/bubbletea"
)

// press sends keys and applies the result of submitted forms.
func press(m *Model, keys ...string) {
	special := map[string]tea.KeyType{"enter": tea.KeyEnter, "esc": tea.KeyEsc, "down": tea.KeyDown}
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if t, ok := special[k]; ok {
			msg = tea.KeyMsg{Type: t}
		}
		submitting := m.form != nil && k == "enter" && m.focused >= len(m.inputs)-1
		_, cmd := m.Update(msg)
		if submitting && cmd != nil {
			m.Update(cmd())
		}
	}
}

func see(t *testing.T, m *Model, want string) {
	t.Helper()
	if !strings.Contains(m.View(), want) {
		t.Fatalf("missing %q in:\n%s", want, m.View())
	}
}

func TestBuildWorkspaceFromTheInterface(t *testing.T) {
	dir := t.TempDir() + "/auth"
	if err := exec.Command("git", "init", "-q", dir).Run(); err != nil {
		t.Fatal(err)
	}
	s := &store.Store{Root: t.TempDir()}
	m := New(s, Home)
	see(t, m, "None yet")

	press(m, "p", dir, "enter", "enter") // register project
	press(m, "n", "Team q", "enter", "enter")
	see(t, m, "Team q")

	press(m, "enter", "p", "enter") // open workspace, pick the project
	see(t, m, "TEAM Q")
	see(t, m, dir)

	press(m, "enter") // open project
	see(t, m, "Used in")
	press(m, "esc", "d", "esc") // cancel removal
	if w, _ := s.Workspace("team-q"); len(w.Projects) != 1 {
		t.Fatal("cancel removed the project")
	}
	press(m, "d", "enter")
	if w, _ := s.Workspace("team-q"); len(w.Projects) != 0 {
		t.Fatal("project was not removed")
	}
}

func TestFormKeepsValuesOnError(t *testing.T) {
	m := New(&store.Store{Root: t.TempDir()}, Home)
	press(m, "p", "/nope", "enter", "enter")
	see(t, m, "/nope")
	see(t, m, "is not a git repository")
}

func TestSelectedLineStaysVisible(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	for _, r := range "abcdefghijklmnopqrst" {
		if _, err := s.AddWorkspace("ws "+string(r), ""); err != nil {
			t.Fatal(err)
		}
	}
	m := New(s, Home)
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	for range 19 {
		press(m, "down")
	}
	see(t, m, "> ws t")
	see(t, m, "q quit")
	if n := strings.Count(m.View(), "\n") + 1; n > 10 {
		t.Errorf("view has %d lines", n)
	}
}

func TestTaskAndInbox(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	m := New(s, Home)
	press(m, "enter", "n", "Limit loans", "enter", "enter") // creating opens the task
	see(t, m, "LIMIT LOANS")
	press(m, "esc")
	see(t, m, "Limit loans")
	press(m, "esc")
	see(t, m, "Open tasks")

	if _, err := s.Suggest("Use tabs", "workspace:one", "one/limit-loans"); err != nil {
		t.Fatal(err)
	}
	press(m, "enter", "esc") // leave and return to read again
	see(t, m, "Needs you")
	press(m, "k", "k", "enter")
	see(t, m, "suggested")
	press(m, "enter")
	if text, _ := s.Learnings(store.WorkspaceScope("one")); text != "- Use tabs" {
		t.Errorf("learnings = %q", text)
	}
}
