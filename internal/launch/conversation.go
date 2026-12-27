package launch

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// OpenConversation opens a named conversation of a workspace, or the global
// one: new the first time, continued afterwards. It returns the conversation
// with what was learned, such as the id Codex gave it.
func OpenConversation(s *store.Store, workspace string, c store.Conversation) (*exec.Cmd, store.Conversation, error) {
	a, err := FindAgent(s, c.Agent)
	if err != nil {
		return nil, c, err
	}
	sp, err := specOf(s, a)
	if err != nil {
		return nil, c, err
	}
	var program []string // set when the agent has the conversation
	isNew := sp.command
	switch {
	case len(sp.start) > 0:
		if c.Session == "" {
			c.Session = store.NewUUID()
		}
		if sp.has(c.Session) {
			program = slices.Concat(sp.command, fill(sp.again, "{session}", c.Session))
		} else {
			isNew = slices.Concat(sp.command, fill(sp.start, "{session}", c.Session))
		}
	case a.ID == "codex":
		if c.Session == "" {
			others, err := s.Conversations(workspace)
			if err != nil {
				return nil, c, err
			}
			var taken []string
			for _, o := range others {
				taken = append(taken, o.Session)
			}
			c.Session = findCodex(s.ScopeDir(workspace), c.Created, taken)
		}
		if c.Session != "" {
			program = []string{"codex", "resume", c.Session}
		}
	}
	content, err := Context(s, workspace, nil)
	if err != nil {
		return nil, c, err
	}
	notes := s.ConversationCopy(workspace, c.ID)
	var extra []string
	if !readable(a) {
		if err := os.MkdirAll(filepath.Dir(notes), 0o700); err != nil {
			return nil, c, err
		}
		content += notesRule(notes, "the conversation \""+c.Name+"\"")
		extra = []string{filepath.Dir(notes)}
	}
	prompt := ""
	if program == nil {
		// It may continue one that another agent had or, with an agent that
		// cannot go back to a conversation, its own notes about it.
		var files []string
		for _, f := range []string{notes, s.ConversationStart(workspace, c.ID)} {
			if isFile(f) {
				files = append(files, f)
			}
		}
		if len(files) > 0 {
			prompt, extra = handoffPrompt(files), []string{filepath.Dir(notes)}
		}
		content, prompt = sp.request(content, prompt)
		program = isNew
	}
	cmd, err := open(s, a, workspace, s.ScopeDir(workspace), content, prompt, program, extra...)
	if err != nil {
		return nil, c, err
	}
	c.Used = time.Now()
	return cmd, c, nil
}

// startedAfter reads the start from the name, as in rollout-2025-01-02T15-04-05-<id>,
// and falls back on the last change.
func startedAfter(name string, d fs.DirEntry, after time.Time) bool {
	if len(name) > len("rollout-2006-01-02T15-04-05") {
		if t, err := time.ParseInLocation("2006-01-02T15-04-05", name[len("rollout-"):len("rollout-2006-01-02T15-04-05")], time.Local); err == nil {
			return !t.Before(after.Add(-5 * time.Second).Truncate(time.Second))
		}
	}
	info, err := d.Info()
	return err == nil && !info.ModTime().Before(after)
}

var codexID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// findCodex finds the first Codex conversation that started in dir after the
// time given and belongs to no other conversation. Codex keeps each one in
// sessions/YYYY/MM/DD/rollout-<time>-<id>.jsonl, whose first line holds the
// folder it ran in. Empty when there is none.
func findCodex(dir string, after time.Time, taken []string) string {
	home, _ := os.UserHomeDir()
	root := filepath.Join(home, ".codex")
	if d := os.Getenv("CODEX_HOME"); d != "" {
		root = d
	}
	folder, _ := json.Marshal(dir)
	var found []string
	filepath.WalkDir(filepath.Join(root, "sessions"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		if !startedAfter(filepath.Base(path), d, after) {
			return nil
		}
		id := codexID.FindString(strings.TrimSuffix(filepath.Base(path), ".jsonl"))
		if id == "" || slices.Contains(taken, id) {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		first := bufio.NewScanner(f)
		first.Buffer(make([]byte, 64<<10), 1<<20)
		if first.Scan() && strings.Contains(strings.ReplaceAll(first.Text(), " ", ""), `"cwd":`+string(folder)) {
			found = append(found, filepath.Base(path)+"\x00"+id) // names start with the time
		}
		return nil
	})
	if len(found) == 0 {
		return ""
	}
	slices.Sort(found)
	return found[0][strings.IndexByte(found[0], 0)+1:]
}
