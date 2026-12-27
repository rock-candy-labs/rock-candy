package store

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Conversation is a named agent conversation of a workspace, or of the global
// scope, kept until the person removes it, to come back to it later. The list
// is per machine, since the conversations live where the agent ran.
type Conversation struct {
	ID      string    `yaml:"id"`
	Name    string    `yaml:"name"`
	Agent   string    `yaml:"agent"`
	Session string    `yaml:"session,omitempty"` // the agent's own id for it
	Created time.Time `yaml:"created"`
	Used    time.Time `yaml:"used"`
}

func conversationScope(workspace string) string {
	return cmp.Or(Slug(workspace), "global")
}

// ConversationCopy is where the text of a conversation is kept, for another
// agent to continue it. It stays out of the workspace's folder, which is
// shared, and is not synced.
func (s *Store) ConversationCopy(workspace, id string) string {
	return filepath.Join(s.Root, "conversations", conversationScope(workspace), id+".md")
}

// ConversationStart is the text a conversation starts from, when it continues
// one that another agent had.
func (s *Store) ConversationStart(workspace, id string) string {
	return filepath.Join(s.Root, "conversations", conversationScope(workspace), id+"-start.md")
}

// Conversations lists a scope's conversations, most recently used first.
func (s *Store) Conversations(workspace string) ([]Conversation, error) {
	l, err := s.local()
	list := slices.Clone(l.Conversations[conversationScope(workspace)])
	slices.SortStableFunc(list, func(a, b Conversation) int { return b.Used.Compare(a.Used) })
	return list, err
}

// Conversation finds one by its id.
func (s *Store) Conversation(workspace, id string) (Conversation, error) {
	list, err := s.Conversations(workspace)
	if err != nil {
		return Conversation{}, err
	}
	i := slices.IndexFunc(list, func(c Conversation) bool { return c.ID == id })
	if i < 0 {
		return Conversation{}, fmt.Errorf("conversation %q not found", id)
	}
	return list[i], nil
}

// AddConversation names a new conversation. Claude Code takes the session id
// chosen here; Codex chooses its own, which is found later.
func (s *Store) AddConversation(workspace, name, agent string) (Conversation, error) {
	session := ""
	if agent == "claude" {
		session = NewUUID()
	}
	return s.KeepConversation(workspace, name, agent, session, time.Now())
}

// KeepConversation names a conversation that already started, as a skill's
// does, so it is kept like the others. An empty session is found later, from
// when it started, as with Codex.
func (s *Store) KeepConversation(workspace, name, agent, session string, started time.Time) (Conversation, error) {
	if name = strings.TrimSpace(name); name == "" {
		return Conversation{}, errors.New("enter a name")
	}
	if workspace != "" {
		if _, err := s.Workspace(workspace); err != nil {
			return Conversation{}, err
		}
	}
	now := time.Now()
	c := Conversation{ID: fmt.Sprintf("%d", now.UnixNano()), Name: name, Agent: agent, Session: session, Created: started, Used: now}
	return c, s.updateLocal(func(l *local) {
		if l.Conversations == nil {
			l.Conversations = map[string][]Conversation{}
		}
		scope := conversationScope(workspace)
		l.Conversations[scope] = append(l.Conversations[scope], c)
	})
}

// UpdateConversation changes a conversation, such as when it is used.
func (s *Store) UpdateConversation(workspace string, c Conversation) error {
	return s.updateLocal(func(l *local) {
		list := l.Conversations[conversationScope(workspace)]
		if i := slices.IndexFunc(list, func(o Conversation) bool { return o.ID == c.ID }); i >= 0 {
			list[i] = c
		}
	})
}

// RemoveConversation takes it off the list and deletes its copy. The agent
// keeps its history.
func (s *Store) RemoveConversation(workspace, id string) error {
	for _, file := range []string{s.ConversationCopy(workspace, id), s.ConversationStart(workspace, id)} {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return s.updateLocal(func(l *local) {
		scope := conversationScope(workspace)
		l.Conversations[scope] = slices.DeleteFunc(l.Conversations[scope], func(c Conversation) bool { return c.ID == id })
		if len(l.Conversations[scope]) == 0 {
			delete(l.Conversations, scope)
		}
	})
}

func NewUUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40 // version 4
	b[8] = b[8]&0x3f | 0x80 // variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
