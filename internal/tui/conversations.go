package tui

import (
	"io"
	"os/exec"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rock-candy-labs/rock-candy/internal/launch"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

func conversationKey(workspace, id string) string { return "conversation:" + workspace + "/" + id }

// conversationItems lists a scope's named conversations, to go back to them
// until the person removes them.
func conversationItems(s *store.Store, workspace string) []Item {
	list, err := s.Conversations(workspace)
	if err != nil {
		return nil
	}
	var items []Item
	for _, c := range list {
		key := conversationKey(workspace, c.ID)
		agent := c.Agent
		if a, err := launch.FindAgent(c.Agent); err == nil {
			agent = a.Name
		}
		items = append(items, Item{
			ID: c.ID, Label: c.Name, Detail: agent + " · " + store.Ago(c.Used), Session: key,
			Enter: openConversation(s, workspace, c.ID),
			Remove: confirm("Remove "+c.Name+" from the list? The agent keeps its history.", func() error {
				if open := agents.Get(key); open != nil {
					open.Close()
				}
				return s.RemoveConversation(workspace, c.ID)
			}),
		})
	}
	return items
}

// openConversation goes back to an open conversation, or opens it: new the
// first time, continued afterwards.
func openConversation(s *store.Store, workspace, id string) Effect {
	key := conversationKey(workspace, id)
	return func(m *Model) tea.Cmd {
		c, err := s.Conversation(workspace, id)
		if err != nil {
			m.err = err
			return nil
		}
		return running(key, openSession(key, c.Name, func(io.Reader, io.Writer) (*exec.Cmd, error) {
			cmd, c, err := launch.OpenConversation(s, workspace, c)
			if err != nil {
				return nil, err
			}
			return cmd, s.UpdateConversation(workspace, c)
		}))(m)
	}
}

// newConversation asks for a name, suggesting one, then the agent, and opens it.
func newConversation(s *store.Store, workspace string) Effect {
	return func(m *Model) tea.Cmd {
		name := "Conversation " + time.Now().Format("2 Jan 15:04")
		return Ask(Form{
			Title:  "New conversation, kept until you remove it",
			Fields: []string{"Name"},
			Values: []string{name},
			Submit: func(v []string, _ io.Reader, _ io.Writer) error { name = v[0]; return nil },
			Done:   agentEffect(startConversation(s, workspace, func() string { return name })),
		})(m)
	}
}

func startConversation(s *store.Store, workspace string, name func() string) func(launch.Agent) Effect {
	return func(a launch.Agent) Effect {
		return func(m *Model) tea.Cmd {
			c, err := s.AddConversation(workspace, name(), a.ID)
			if err != nil {
				m.err = err
				return nil
			}
			m.refresh()
			return openConversation(s, workspace, c.ID)(m)
		}
	}
}

// workspacePreview shows what a new conversation receives, and starts one.
func workspacePreview(s *store.Store, id string) Effect {
	return agentEffect(func(a launch.Agent) Effect {
		return Preview("Agent with "+a.Name, func() (string, error) {
			return launch.WorkspacePreview(s, id, a)
		}, startConversation(s, id, func() string { return "Conversation " + time.Now().Format("2 Jan 15:04") })(a))
	})
}
