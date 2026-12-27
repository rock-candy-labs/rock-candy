package tui

import (
	"io"

	"github.com/rock-candy-labs/rock-candy/internal/launch"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

const noAgent = "No agent found. Install one, or add yours with b on the home screen."

// AgentList shows the agents Rock Candy can open, and registers others.
func AgentList(s *store.Store) (Screen, error) {
	screen := Screen{Title: "Agents", Subtitle: "Any program that runs in a terminal works. This list stays on this machine."}
	list, err := launch.ListAgents(s)
	if err != nil {
		return screen, err
	}
	var known, yours []Item
	for _, a := range list {
		detail := "not installed"
		if a.Installed {
			detail = "ready"
		}
		if r := a.Registered; r != nil {
			yours = append(yours, Item{Label: a.Name, Detail: detail + " · " + r.Command, Enter: agentForm(s, *r),
				Remove: confirm("Remove "+a.Name+" from the list? The program stays installed.", func() error { return s.RemoveAgent(r.ID) })})
		} else {
			known = append(known, Item{Label: a.Name, Detail: detail + " · " + a.ID})
		}
	}
	screen.Sections = []Section{
		{Title: "Yours", Empty: "None yet. Press n to add one.", Items: yours},
		{Title: "Ready to use once installed", Items: known},
	}
	screen.Actions = []Action{{"n", "add agent", agentForm(s, store.Agent{})}}
	return screen, nil
}

// agentForm registers an agent, or changes one that has an id.
func agentForm(s *store.Store, a store.Agent) Effect {
	title := "Add agent. {prompt} is where Rock Candy puts the request"
	if a.ID != "" {
		title = "Edit " + a.Name + ". {prompt} is where Rock Candy puts the request"
	}
	return Ask(Form{
		Title: title,
		Fields: []string{
			"Name",
			"Command, as in my-agent {prompt}",
			"Resume the folder's last conversation (optional)",
			"Access to other folders, as in --add-dir {dir} (optional)",
		},
		Values: []string{a.Name, a.Command, a.Resume, a.Folders},
		Submit: func(v []string, _ io.Reader, _ io.Writer) error {
			_, err := launch.SaveAgent(s, store.Agent{ID: a.ID, Name: v[0], Command: v[1], Resume: v[2], Folders: v[3]})
			return err
		},
	})
}
