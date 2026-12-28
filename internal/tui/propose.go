package tui

import (
	"cmp"
	"io"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// proposedProject shows a project that an agent proposes to create.
func proposedProject(s *store.Store, n store.Notice) Screen {
	var next Effect // the confirmation, after the form
	return Screen{Title: "Proposed project", Subtitle: n.From, Sections: []Section{{Title: n.Name}, {Title: n.Text}, {Title: "What to do", Items: []Item{
		{Label: "Create in " + n.Workspace, Detail: "you choose the folder", Enter: Ask(Form{
			Title:  "Create " + n.Name + " in " + n.Workspace,
			Fields: []string{"Name", "Folder to create it in"},
			Values: []string{n.Name},
			Complete: func(field int, v string) []string {
				if field == 1 {
					return completeFolder(field, v)
				}
				return nil
			},
			Submit: func(v []string, _ io.Reader, _ io.Writer) error {
				name := cmp.Or(strings.TrimSpace(v[0]), n.Name)
				if _, err := s.NewFolder(v[1], name); err != nil {
					return err
				}
				next = Open(createProject(n, name, v[1]))
				return nil
			},
			Done: func(m *Model) tea.Cmd { return next(m) },
		})},
		{Label: "Discard", Enter: Save(func() error { return s.Dismiss(n.ID) })},
	}}}}
}

// createProject shows the folder that the approval creates, and asks.
func createProject(n store.Notice, name, parent string) View {
	return func(s *store.Store) (Screen, error) {
		screen := Screen{Title: "Create " + name}
		path, err := s.NewFolder(parent, name)
		if err != nil {
			return screen, err
		}
		_, missing := os.Stat(path)
		detail := "an empty folder"
		if missing == nil {
			detail = "uses the empty folder that is already there"
		}
		if around := store.RepositoryOver(path); around != "" {
			detail += " inside the repository " + home(around) + ", registered alone"
		} else if missing != nil {
			detail += ", without git"
		}
		screen.Sections = []Section{{Title: home(path), Items: []Item{
			{Label: "Create it", Detail: detail + ", added to " + n.Workspace, Enter: func(m *Model) tea.Cmd {
				p, err := s.CreateProject(n.ID, name, parent)
				if m.err = err; err != nil {
					return nil
				}
				// The proposal is gone, so its screen goes with this one.
				m.stack = m.stack[:max(len(m.stack)-2, 1)]
				return Open(withoutGit(p.ID))(m)
			}},
			{Label: "Go back", Detail: "nothing is created", Enter: Back},
		}}}
		return screen, nil
	}
}
