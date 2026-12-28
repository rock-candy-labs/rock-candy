package tui

import (
	"io"
	"strings"

	"github.com/rock-candy-labs/rock-candy/internal/launch"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

func knowledgeItems(s *store.Store, c store.Scope, label string) []Item {
	status := s.KnowledgeStatus(c)
	enter := buildBase(s, c)
	if p, err := s.Project(c.ID); status == store.NeedsGit && err == nil {
		enter = startGit(s, p)
	} else if status != "not built" {
		enter = Open(Browse(s.KnowledgeDir(c), browsing{
			title:   label,
			first:   map[string]string{"index.md": "the map"},
			extra:   learningsItems(s, c),
			actions: []Action{{"u", "update the base (" + status + ")", buildBase(s, c)}},
		}))
	}
	return append([]Item{{Label: label, Detail: status, Enter: enter}}, learningsItems(s, c)...)
}

func learningsItems(s *store.Store, c store.Scope) []Item {
	if text, err := s.Learnings(c); err == nil && text != "" {
		return []Item{{Label: "Learnings", Detail: count(strings.Count(text, "\n")+1, "item"), Enter: Open(Read(s.LearningsFile(c)))}}
	}
	return nil
}

// buildBase asks, then opens an agent that writes or updates a base.
func buildBase(s *store.Store, c store.Scope) Effect {
	return agentEffect(s, func(a launch.Agent) Effect {
		question := "Build the base now? An agent reads the code and uses your tokens."
		if status := s.KnowledgeStatus(c); status != "not built" {
			question = "Update the base now? (" + status + ")"
		}
		return Ask(Form{Title: question, Terminal: always, Submit: func(_ []string, in io.Reader, out io.Writer) error {
			cmd, done, err := launch.BuildKnowledge(s, c, a)
			if err != nil {
				return err
			}
			defer done()
			return runAgent(cmd, nil, in, out)
		}})
	})
}

func editFile(path string) Effect {
	return Terminal(func(in io.Reader, out io.Writer) error { return edit(in, out, path) })
}

func inboxItems(s *store.Store) ([]Item, error) {
	notices, err := s.Inbox()
	var items []Item
	for _, n := range notices {
		view, label, detail := Learning(n.ID), n.Text, n.Kind
		switch {
		case n.Kind == "impact":
			view = ImpactNotice(n.ID)
		case n.ProposesNew():
			view, label, detail = ProjectNotice(n.ID), "Create "+n.Name+" in "+n.Workspace+"?", "new project"
		case n.Kind == "project":
			view, label = ProjectNotice(n.ID), "Add "+store.DefaultName(n.Address)+" to "+n.Workspace+"?"
		}
		items = append(items, Item{
			Label: label, Detail: detail, Enter: Open(view),
			Remove: confirm("Discard? "+n.Text, func() error { return s.Dismiss(n.ID) }),
		})
	}
	return items, err
}

// Learning asks where a suggested learning applies. The suggestion comes first.
func Learning(id string) View {
	return func(s *store.Store) (Screen, error) {
		screen := Screen{Title: "Learning"}
		n, err := s.Notice(id)
		if err != nil {
			return screen, err
		}
		workspaces, err := s.Workspaces()
		if err != nil {
			return screen, err
		}
		projects, err := s.Projects()
		if err != nil {
			return screen, err
		}
		scopes := []store.Scope{store.Global}
		for _, w := range workspaces {
			scopes = append(scopes, store.WorkspaceScope(w.ID))
		}
		for _, p := range projects {
			scopes = append(scopes, store.ProjectScope(p.ID))
		}
		var items []Item
		for _, c := range scopes {
			item := Item{Label: c.String(), Enter: Save(func() error { return s.Approve(id, c, n.Text) })}
			if c.String() == n.Scope {
				item.Detail = "suggested"
				items = append([]Item{item}, items...)
			} else {
				items = append(items, item)
			}
		}
		screen.Subtitle = n.From
		screen.Sections = []Section{{Title: n.Text}, {Title: "Approve for", Items: items}}
		screen.Actions = []Action{
			{"e", "rewrite", Ask(Form{
				Title:  "Rewrite and approve for " + n.Scope,
				Fields: []string{"Learning"},
				Values: []string{n.Text},
				Submit: func(v []string, _ io.Reader, _ io.Writer) error {
					c, err := s.Scope(n.Scope)
					if err != nil {
						return err
					}
					return s.Approve(id, c, v[0])
				},
				Done: Back,
			})},
			{"x", "discard", Save(func() error { return s.Dismiss(id) })},
		}
		return screen, nil
	}
}

// ProjectNotice lets the person add a repository an agent found, or create a
// project it proposed, or discard it.
func ProjectNotice(id string) View {
	return func(s *store.Store) (Screen, error) {
		screen := Screen{Title: "Suggested project"}
		n, err := s.Notice(id)
		if err != nil {
			return screen, err
		}
		if n.ProposesNew() {
			return proposedProject(s, n), nil
		}
		screen.Subtitle = n.From
		screen.Sections = []Section{{Title: n.Address}, {Title: n.Text}, {Title: "What to do", Items: []Item{
			{Label: "Add to " + n.Workspace, Detail: "clones it if needed", Enter: Ask(Form{
				Title:    "Add " + n.Address + " to " + n.Workspace,
				Fields:   []string{"Name"},
				Values:   []string{store.DefaultName(n.Address)},
				Terminal: always,
				Submit: func(v []string, in io.Reader, out io.Writer) error {
					_, err := s.AcceptProject(id, v[0], in, out)
					return err
				},
				Done: Back,
			})},
			{Label: "Discard", Enter: Save(func() error { return s.Dismiss(id) })},
		}}}
		return screen, nil
	}
}

// ImpactNotice lets the person act on a signaled impact, or discard it.
func ImpactNotice(id string) View {
	return func(s *store.Store) (Screen, error) {
		screen := Screen{Title: "Signaled impact"}
		n, err := s.Notice(id)
		if err != nil {
			return screen, err
		}
		screen.Subtitle = n.From
		screen.Sections = []Section{{Title: n.Text}, {Title: "What to do", Items: []Item{
			{Label: "Create a task in " + n.Workspace, Enter: Save(func() error {
				if _, err := s.AddTask(n.Workspace, n.Text, "", n.From); err != nil {
					return err
				}
				return s.Dismiss(id)
			})},
			{Label: "Discard", Enter: Save(func() error { return s.Dismiss(id) })},
		}}}
		return screen, nil
	}
}
