package tui

import (
	"io"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// withoutGit offers to start git in a project just registered without it.
func withoutGit(id string) View {
	return func(s *store.Store) (Screen, error) {
		screen := Screen{Title: id}
		p, err := s.Project(id)
		if err != nil {
			return screen, err
		}
		screen.Title, screen.Subtitle = p.Name, home(p.Path)
		screen.Sections = []Section{{Title: p.Name + " is not versioned", Items: []Item{
			{Label: "Keep it as a folder", Detail: "tasks work directly in it, without worktrees or diffs", Enter: Back},
			{Label: "Start git", Detail: "creates the repository; you make the first commit", Enter: Save(func() error {
				return s.StartGit(id, strings.NewReader(""), io.Discard)
			})},
		}}}
		return screen, nil
	}
}

// startGit asks before it creates the repository.
func startGit(s *store.Store, p store.Project) Effect {
	return confirm("Start git in "+home(p.Path)+"? It creates the repository and commits nothing. Open tasks stay in the folder.", func() error {
		return s.StartGit(p.ID, strings.NewReader(""), io.Discard)
	})
}

// insideRepository asks what to register when the folder typed is part of a
// repository. Nothing was registered yet.
func insideRepository(workspace, folder, name, around string) View {
	return func(s *store.Store) (Screen, error) {
		label := filepath.Base(strings.TrimSpace(folder))
		register := func(add func() (store.Project, error)) Effect {
			return func(m *Model) tea.Cmd {
				p, err := add()
				if err == nil && workspace != "" {
					err = s.Attach(workspace, p.ID)
				}
				if m.err = err; err != nil {
					return nil
				}
				m.back()
				if p.Unversioned() {
					return Open(withoutGit(p.ID))(m)
				}
				return nil
			}
		}
		return Screen{Title: "Register project", Subtitle: label, Sections: []Section{{
			Title: label + " is inside the repository " + home(around),
			Items: []Item{
				{Label: "Use the repository", Detail: "registers " + home(around) + "; tasks get worktrees", Enter: register(func() (store.Project, error) {
					return s.AddProject(around, name, strings.NewReader(""), io.Discard)
				})},
				{Label: "Use only this folder", Detail: "registers " + label + " as not versioned; tasks work directly in it", Enter: register(func() (store.Project, error) {
					return s.AddFolder(folder, name)
				})},
			},
		}}}, nil
	}
}

// addProjectQuestion says what adding the project to the task does.
func addProjectQuestion(s *store.Store, t store.Task, id string) string {
	p, err := s.Project(id)
	if err != nil || !s.InPlace(t, id) {
		return "Create a worktree of " + id + " on branch " + t.Branch() + "?"
	}
	why := " is not versioned."
	if !p.Unversioned() {
		why = " has no commits yet."
	}
	return id + why + " The task will change " + home(p.Path) + " directly. Add it?"
}

// sharedFolder describes a project that the task changes in its own folder, and
// the other tasks that change the same files.
func sharedFolder(s *store.Store, t store.Task, id, state string) (sec Section, detail string, err error) {
	p, err := s.Project(id)
	if err != nil {
		return sec, state, err
	}
	switch {
	case p.Path == "":
		detail = place(p)
	case p.Unversioned():
		detail = state + " · works in " + home(p.Path)
	case p.HasCommits():
		detail = state + " · new tasks use worktrees"
	default:
		detail = state + " · worktrees need a first commit"
	}
	others, err := s.SameFolder(t, id)
	sec = Section{Title: "Shared folder", Items: []Item{{Label: id, Detail: "no worktree, branch, diff or impact check"}}}
	for _, o := range others {
		sec.Items = append(sec.Items, Item{Label: o.Title, Detail: "also changes " + id, Enter: Open(Task(o.Workspace, o.ID))})
	}
	return sec, detail, err
}
