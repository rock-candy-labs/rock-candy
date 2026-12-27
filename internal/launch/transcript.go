package launch

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A transcript is an agent's own record of a conversation. Reading it needs no
// agent, so a conversation outlives a subscription or an uninstalled agent.
type transcript struct {
	// find returns the record of a session or, with no session, the latest
	// conversation in dir. Empty when there is none.
	find func(dir, session string) string
	read func(io.Reader) ([]turn, error)
}

// transcripts holds the agents whose conversations can go to another one. To
// support one more, add how to find and read its records.
var transcripts = map[string]transcript{
	"claude": {findClaude, readClaude},
}

// turn is something said, or done when who is empty.
type turn struct{ who, text string }

const person, agent = "Person", "Agent"

// renderTranscript writes a conversation for another agent to read: what was
// said, the files changed and the commands run. It is empty when the person
// said nothing.
func renderTranscript(a Agent, turns []turn) string {
	if !slices.ContainsFunc(turns, func(t turn) bool { return t.who == person }) {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\nSaved by Rock Candy. It has what was said, the files changed and the commands run, without their output.\n", transcriptTitle(a))
	last := "-"
	for _, t := range turns {
		if t.who == "" {
			if last != "" {
				b.WriteString("\n")
			}
			fmt.Fprintf(&b, "- %s\n", t.text)
		} else {
			if t.who != last {
				fmt.Fprintf(&b, "\n## %s\n", t.who)
			}
			fmt.Fprintf(&b, "\n%s\n", t.text)
		}
		last = t.who
	}
	return b.String()
}

func transcriptTitle(a Agent) string { return "# Conversation with " + a.Name }

// savedFrom tells whether a file is a copy of a conversation with the agent.
func savedFrom(path string, a Agent) bool {
	data, err := os.ReadFile(path)
	return err == nil && bytes.HasPrefix(data, []byte(transcriptTitle(a)+"\n"))
}

func claudeDir() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

var notAlphanumeric = regexp.MustCompile(`[^a-zA-Z0-9]`)

// findClaude looks in projects/<folder>/<session>.jsonl, where the folder's
// name is its path with dashes, cut and followed by a hash when it is long.
func findClaude(dir, session string) string {
	projects := filepath.Join(claudeDir(), "projects")
	if session != "" {
		found, _ := filepath.Glob(filepath.Join(projects, "*", session+".jsonl"))
		if len(found) == 0 {
			return ""
		}
		return found[0]
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	name := notAlphanumeric.ReplaceAllString(dir, "-")
	if len(name) > 200 {
		name = name[:200] + "-*"
	}
	found, _ := filepath.Glob(filepath.Join(projects, name, "*.jsonl"))
	changed := map[string]time.Time{}
	for _, f := range found {
		if info, err := os.Stat(f); err == nil {
			changed[f] = info.ModTime()
		}
	}
	slices.SortFunc(found, func(a, b string) int { return changed[b].Compare(changed[a]) })
	for _, f := range found {
		if claudeInteractive(f, dir) {
			return f
		}
	}
	return ""
}

// claudeRecord is a line of Claude Code's record, with only what is used here.
type claudeRecord struct {
	Type       string `json:"type"`
	Cwd        string `json:"cwd"`
	Entrypoint string `json:"entrypoint"`
	Meta       bool   `json:"isMeta"`
	Sidechain  bool   `json:"isSidechain"`
	Compact    bool   `json:"isCompactSummary"`
	Message    struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Attachment struct {
		Type   string          `json:"type"`
		Prompt json.RawMessage `json:"prompt"`
		Meta   bool            `json:"isMeta"`
		Origin struct {
			Kind string `json:"kind"`
		} `json:"origin"`
	} `json:"attachment"`
}

type claudeBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	Input     struct {
		Command      string `json:"command"`
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
		Plan         string `json:"plan"`
	} `json:"input"`
}

// claudeInteractive tells a conversation in dir from an analysis that ran on
// its own, such as an impact's, which is recorded in the same folder.
func claudeInteractive(path, dir string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	found := false
	eachLine(f, func(line []byte) bool {
		var r claudeRecord
		if json.Unmarshal(line, &r) != nil || r.Type != "user" {
			return true
		}
		found = !strings.HasPrefix(r.Entrypoint, "sdk") && (r.Cwd == "" || r.Cwd == dir)
		return false
	})
	return found
}

// eachLine calls do with each line, of any length, until it returns false.
func eachLine(r io.Reader, do func([]byte) bool) error {
	in := bufio.NewReaderSize(r, 1<<20)
	for {
		line, err := in.ReadBytes('\n')
		if len(line) > 0 && !do(line) {
			return nil
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// readClaude skips what it does not know, including a last line still being
// written.
func readClaude(in io.Reader) ([]turn, error) {
	var turns []turn
	questions := map[string]bool{}
	add := func(who, text string) {
		if text = strings.TrimSpace(text); text != "" {
			turns = append(turns, turn{who, text})
		}
	}
	err := eachLine(in, func(line []byte) bool {
		var r claudeRecord
		if json.Unmarshal(line, &r) != nil || r.Meta || r.Sidechain || r.Compact {
			return true
		}
		switch r.Type {
		case "attachment": // a message sent while the agent worked
			a := r.Attachment
			if a.Type == "queued_command" && a.Origin.Kind == "human" && !a.Meta {
				for _, b := range claudeBlocks(a.Prompt) {
					add(person, personText(b))
				}
			}
		case "user":
			for _, b := range claudeBlocks(r.Message.Content) {
				if b.Type == "tool_result" {
					if questions[b.ToolUseID] {
						for _, answer := range claudeBlocks(b.Content) {
							add(person, answer.Text)
						}
					}
					continue
				}
				add(person, personText(b))
			}
		case "assistant":
			for _, b := range claudeBlocks(r.Message.Content) {
				switch {
				case b.Type == "text":
					add(agent, b.Text)
				case b.Type != "tool_use":
				case b.Name == "AskUserQuestion":
					questions[b.ID] = true
				case b.Name == "ExitPlanMode":
					add(agent, b.Input.Plan)
				case b.Name == "Bash":
					add("", "ran "+oneLine(b.Input.Command))
				case b.Name == "Write" || b.Name == "Edit" || b.Name == "MultiEdit":
					add("", "changed "+b.Input.FilePath)
				case b.Name == "NotebookEdit":
					add("", "changed "+b.Input.NotebookPath)
				}
			}
		}
		return true
	})
	return turns, err
}

// claudeBlocks reads a content, which is a text or a list of blocks.
func claudeBlocks(raw json.RawMessage) []claudeBlock {
	var text string
	if bytes.HasPrefix(raw, []byte(`"`)) && json.Unmarshal(raw, &text) == nil {
		return []claudeBlock{{Type: "text", Text: text}}
	}
	var blocks []claudeBlock
	json.Unmarshal(raw, &blocks)
	return blocks
}

var (
	reminder    = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
	commandName = regexp.MustCompile(`(?s)<command-name>(.*?)</command-name>`)
	commandArgs = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
)

// personText keeps what the person wrote, without what Claude Code adds to it.
func personText(b claudeBlock) string {
	if b.Type == "image" || b.Type == "document" {
		return "(" + b.Type + ", not kept)"
	}
	text := strings.TrimSpace(reminder.ReplaceAllString(b.Text, ""))
	if name := commandName.FindStringSubmatch(text); name != nil && strings.HasPrefix(text, "<command-") {
		text = name[1]
		if args := commandArgs.FindStringSubmatch(b.Text); args != nil {
			text += " " + args[1]
		}
		return text
	}
	for _, added := range []string{"<task-notification", "<local-command-", "<bash-stdout", "<bash-stderr"} {
		if strings.HasPrefix(text, added) {
			return ""
		}
	}
	return text
}

// oneLine shortens a command, which may write a whole file.
func oneLine(command string) string {
	first, rest, more := strings.Cut(strings.TrimSpace(command), "\n")
	runes := []rune(first)
	if len(runes) > 200 {
		return string(runes[:200]) + "..."
	}
	if more && strings.TrimSpace(rest) != "" {
		first += " ..."
	}
	return first
}
