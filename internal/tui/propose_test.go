package tui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

func proposal(t *testing.T) (*store.Store, *Model) {
	t.Helper()
	s := &store.Store{Root: filepath.Join(t.TempDir(), "home")}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProposeProject("one", "Payments", "charges the loans", "one/t"); err != nil {
		t.Fatal(err)
	}
	m := New(s, Home)
	m.Update(tea.WindowSizeMsg{Width: 250, Height: 50})
	return s, m
}

func TestCreateAProposedProject(t *testing.T) {
	parent := protoFolder(t, "code")
	s, m := proposal(t)
	see(t, m, "Create Payments in one?")
	see(t, m, "new project")
	press(m, "enter")
	see(t, m, "charges the loans")
	press(m, "enter", "enter", parent+"/missing", "enter")
	see(t, m, "does not exist")
	see(t, m, "Folder to create it in") // the form stays open
	press(m, "ctrl+u", parent, "enter")
	see(t, m, filepath.Join(parent, "payments"))
	see(t, m, "an empty folder, without git, added to one")
	if _, err := os.Stat(filepath.Join(parent, "payments")); err == nil {
		t.Fatal("created before the approval")
	}
	press(m, "down", "enter") // go back
	see(t, m, "Proposed project")
	press(m, "up", "enter", "enter", parent, "enter", "enter")
	see(t, m, "Payments is not versioned")
	w, _ := s.Workspace("one")
	if p, err := s.Project("payments"); err != nil || p.Path != filepath.Join(parent, "payments") || !slices.Equal(w.Projects, []string{"payments"}) {
		t.Errorf("project = %+v, %v, %v", p, w.Projects, err)
	}
	press(m, "enter")
	see(t, m, "Open tasks") // back home, not in the proposal
	if notices, _ := s.Inbox(); len(notices) != 0 || m.err != nil {
		t.Errorf("inbox = %v, err = %v", notices, m.err)
	}
}

func TestProposedProjectSaysWhatItUses(t *testing.T) {
	parent := protoFolder(t, "code")
	_, m := proposal(t)
	if err := os.Mkdir(filepath.Join(parent, "payments"), 0o700); err != nil {
		t.Fatal(err)
	}
	press(m, "enter", "enter", "enter", parent, "enter")
	see(t, m, "uses the empty folder that is already there, added to one")

	parent = protoFolder(t, "company")
	gitIn(t, parent, "init", "-q")
	_, m = proposal(t)
	press(m, "enter", "enter", "enter", parent, "enter")
	see(t, m, "an empty folder inside the repository "+parent+", registered alone, added to one")
}

func TestDiscardAProposedProject(t *testing.T) {
	s, m := proposal(t)
	press(m, "enter", "down", "enter")
	if notices, _ := s.Inbox(); len(notices) != 0 {
		t.Errorf("inbox = %v", notices)
	}
}
