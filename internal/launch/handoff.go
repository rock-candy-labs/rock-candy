package launch

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// conversationFile, in the task's folder, is the text of the last conversation
// with an agent whose records Rock Candy reads.
const conversationFile = "conversation.md"

// notesFile, in the task's folder, is what any other agent writes as it works.
func notesFile(a Agent) string { return "handoff-" + a.ID + ".md" }

// readable tells whether Rock Candy reads the agent's own records.
func readable(a Agent) bool {
	_, ok := transcripts[a.ID]
	return ok
}

// notesRule asks an agent to leave notes, since its conversation cannot be read
// after it closes.
func notesRule(file, about string) string {
	return fmt.Sprintf(`
## Notes for whoever continues
Another agent may take over at any time, without warning. Keep %s up to date for %s, without asking me: write it after the first decision and rewrite it whenever something important changes. Up to 60 lines: what I asked for, decisions and why, what is done, what is missing, and what did not work. Never include credentials.
`, file, about)
}

func taskNotes(a Agent) string {
	if readable(a) {
		return ""
	}
	return notesRule(notesFile(a)+", in this folder,", "this task")
}

// saveTranscript writes an agent's conversation to a file. It reports false,
// and leaves the file alone, when there is nothing to save.
func saveTranscript(a Agent, dir, session, file string) (bool, error) {
	t, ok := transcripts[a.ID]
	if !ok {
		return false, nil
	}
	path := t.find(dir, session)
	if path == "" {
		return false, nil
	}
	in, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer in.Close()
	turns, err := t.read(in)
	if err != nil {
		return false, err
	}
	text := renderTranscript(a, turns)
	if text == "" {
		return false, nil
	}
	return true, replace(file, []byte(text))
}

func isFile(path string) bool { return !changedAt(path).IsZero() }

// changedAt is when a file with something in it changed; zero without one.
func changedAt(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return time.Time{}
	}
	return info.ModTime()
}

// handoffPrompt asks an agent to take over. It waits for the person, since the
// files have no outputs and the code may have changed since. The first file is
// the latest.
func handoffPrompt(files []string) string {
	older := ""
	if len(files) > 1 {
		older = " What came before it is in " + strings.Join(files[1:], ", ") + "."
	}
	return fmt.Sprintf("Continue a conversation I started before, maybe with another agent. It is in %s: read all of it, in parts if it is long. The end matters most.%s "+
		"It has no command outputs, so check the current state of the files, and of plan.md if there is one, instead of assuming it. Do not repeat what is already done. "+
		"Then tell me in a few lines where it stopped and what comes next, and wait. Follow the other instructions you were given.", files[0], older)
}

// TaskAgents lists the agents with a conversation about the task that Rock
// Candy can pass on, the latest first. They do not need to be installed.
func TaskAgents(s *store.Store, t store.Task) []Agent {
	dir := s.TaskDir(t)
	when := map[Agent]time.Time{}
	var found []Agent
	for _, a := range allAgents(s) {
		var at time.Time
		if r, ok := transcripts[a.ID]; ok {
			if path := r.find(dir, ""); path != "" {
				at = changedAt(path)
			} else if copied := filepath.Join(dir, conversationFile); savedFrom(copied, a) {
				// The agent may have deleted its record: the copy remains.
				at = changedAt(copied)
			}
		} else {
			at = changedAt(filepath.Join(dir, notesFile(a)))
		}
		if !at.IsZero() {
			when[a] = at
			found = append(found, a)
		}
	}
	slices.SortStableFunc(found, func(a, b Agent) int { return when[b].Compare(when[a]) })
	return found
}

// SaveTask keeps a copy of the task's last conversation, when its agent closes.
func SaveTask(s *store.Store, t store.Task) error {
	_, err := saveTranscript(Agent{ID: lastAgentID(s, t), Name: agentName(s, lastAgentID(s, t))}, s.TaskDir(t), "", filepath.Join(s.TaskDir(t), conversationFile))
	return err
}

func agentName(s *store.Store, id string) string {
	for _, a := range allAgents(s) {
		if a.ID == id {
			return a.Name
		}
	}
	return id
}

// ContinueTask opens another agent on the task with the conversation so far.
// Call PrepareTask before.
func ContinueTask(s *store.Store, t store.Task, to Agent) (*exec.Cmd, error) {
	have := TaskAgents(s, t)
	if len(have) == 0 {
		return nil, errors.New("no conversation to continue; start the task first")
	}
	if have[0] == to {
		return nil, fmt.Errorf("the conversation is already with %s; resume it", to.Name)
	}
	var files []string
	for _, a := range have {
		file := notesFile(a)
		if readable(a) {
			file = conversationFile
			if _, err := saveTranscript(a, s.TaskDir(t), "", filepath.Join(s.TaskDir(t), file)); err != nil {
				return nil, err
			}
		}
		if isFile(filepath.Join(s.TaskDir(t), file)) && !slices.Contains(files, file) {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("the conversation with %s has no messages", have[0].Name)
	}
	return openTask(s, t, to, handoffPrompt(files), nil)
}

// ConversationSource is the agent of a conversation that can go to another one.
func ConversationSource(s *store.Store, workspace string, c store.Conversation) (Agent, bool) {
	a := Agent{c.Agent, agentName(s, c.Agent)}
	if isFile(s.ConversationCopy(workspace, c.ID)) {
		return a, true
	}
	r, ok := transcripts[a.ID]
	return a, ok && c.Session != "" && r.find("", c.Session) != ""
}

// SaveConversation keeps a copy of a conversation, when its agent closes.
func SaveConversation(s *store.Store, workspace string, c store.Conversation) error {
	if c.Session == "" {
		return nil
	}
	_, err := saveTranscript(Agent{c.Agent, agentName(s, c.Agent)}, "", c.Session, s.ConversationCopy(workspace, c.ID))
	return err
}

// ContinueConversation adds a conversation with another agent that starts from
// c, which stays as it is. Open it with OpenConversation.
func ContinueConversation(s *store.Store, workspace string, c store.Conversation, to Agent) (store.Conversation, error) {
	if err := SaveConversation(s, workspace, c); err != nil {
		return store.Conversation{}, err
	}
	data, err := os.ReadFile(s.ConversationCopy(workspace, c.ID))
	if err != nil {
		return store.Conversation{}, errors.New(c.Name + " has no messages to continue")
	}
	// What c itself started from goes along, or it would be lost on the way.
	if before, err := os.ReadFile(s.ConversationStart(workspace, c.ID)); err == nil {
		data = slices.Concat(before, []byte("\n\n---\n\n"), data)
	}
	next, err := s.AddConversation(workspace, c.Name+" ("+to.Name+")", to.ID)
	if err != nil {
		return next, err
	}
	return next, replace(s.ConversationStart(workspace, next.ID), data)
}
