package tui

import (
	"io"
	"os/exec"
	"strings"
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
		if a, err := launch.FindAgent(s, c.Agent); err == nil {
			agent = a.Name
		}
		items = append(items, Item{
			ID: c.ID, Label: c.Name, Detail: agent + " · " + store.Ago(c.Used), Session: key,
			Enter: openConversation(s, workspace, c.ID),
			Keys:  continueKeys(s, workspace, c),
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

// continueKeys offers to take a conversation to another agent.
func continueKeys(s *store.Store, workspace string, c store.Conversation) []Action {
	from, ok := launch.ConversationSource(s, workspace, c)
	if !ok {
		return nil
	}
	return []Action{{"w", "continue with another agent", otherAgent(s, from, func(to launch.Agent) Effect {
		return func(m *Model) tea.Cmd {
			next, err := launch.ContinueConversation(s, workspace, c, to)
			if err != nil {
				m.err = err
				return nil
			}
			m.refresh()
			return openConversation(s, workspace, next.ID)(m)
		}
	})}}
}

// saveConversation keeps a copy of a task's or a named conversation when its
// agent ends. A failure is not shown: the agent's own record remains, and is
// read again when the conversation goes to another agent.
func saveConversation(s *store.Store, key string) {
	kind, rest, _ := strings.Cut(key, ":")
	i := strings.LastIndex(rest, "/")
	if i < 0 {
		return
	}
	switch workspace, id := rest[:i], rest[i+1:]; kind {
	case "task":
		if t, err := s.Task(workspace, id); err == nil {
			launch.SaveTask(s, t)
		}
	case "conversation":
		if c, err := s.Conversation(workspace, id); err == nil {
			launch.SaveConversation(s, workspace, c)
		}
	}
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
			Done:   agentEffect(s, startConversation(s, workspace, func() string { return name })),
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
	return agentEffect(s, func(a launch.Agent) Effect {
		return Preview("Agent with "+a.Name, func() (string, error) {
			return launch.WorkspacePreview(s, id, a)
		}, startConversation(s, id, func() string { return "Conversation " + time.Now().Format("2 Jan 15:04") })(a))
	})
}
