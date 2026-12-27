package launch

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rock-candy-labs/rock-candy/internal/store"
)

type Agent struct{ ID, Name string }

// Agents are the ones Rock Candy knows. The person can register any other.
var Agents = []Agent{
	{"claude", "Claude Code"}, {"codex", "Codex"}, {"grok", "Grok Build"},
	{"opencode", "OpenCode"}, {"agy", "Antigravity"}, {"gemini", "Gemini CLI"},
}

// spec is how to run an agent. In its arguments, {prompt}, {dir} and {session}
// stand for the values.
type spec struct {
	command []string // the program, and what always goes with it
	prompt  []string // opens with a request; empty when the agent takes none
	folder  []string // gives access to one more folder
	resume  []string // the whole command that continues the folder's last conversation

	// For agents that take the id of a new conversation: how to start one,
	// how to continue it, and whether it exists.
	start, again []string
	has          func(session string) bool

	reads  string // the context file it reads, when that is not AGENTS.md
	custom bool   // registered by the person, so nothing about it is certain
}

var specs = map[string]spec{
	"claude": {
		command: []string{"claude"}, prompt: []string{"{prompt}"}, folder: []string{"--add-dir", "{dir}"},
		resume: []string{"claude", "--continue"},
		start:  []string{"--session-id", "{session}"}, again: []string{"--resume", "{session}"},
		has: func(id string) bool { return findClaude("", id) != "" },
	},
	"codex": {
		command: []string{"codex"}, prompt: []string{"{prompt}"}, folder: []string{"--add-dir", "{dir}"},
		resume: []string{"codex", "resume", "--last"},
	},
	// Grok reads any folder unless the person turns its sandbox on.
	"grok": {
		command: []string{"grok"}, prompt: []string{"{prompt}"},
		resume: []string{"grok", "--continue"},
		start:  []string{"--session-id", "{session}"}, again: []string{"--resume", "{session}"},
		has: grokHas,
	},
	// OpenCode reads any folder unless the person's settings say otherwise.
	"opencode": {
		command: []string{"opencode"}, prompt: []string{"--prompt", "{prompt}"},
		resume: []string{"opencode", "--continue"},
	},
	"agy": {
		command: []string{"agy"}, prompt: []string{"--prompt-interactive", "{prompt}"}, folder: []string{"--add-dir", "{dir}"},
		resume: []string{"agy", "--continue"},
	},
	"gemini": {
		command: []string{"gemini"}, prompt: []string{"--prompt-interactive", "{prompt}"}, folder: []string{"--include-directories", "{dir}"},
		resume: []string{"gemini", "--resume", "latest"},
		reads:  "GEMINI.md",
	},
}

// grokHas looks in sessions/<folder>/<session>.
func grokHas(id string) bool {
	home, _ := os.UserHomeDir()
	found, _ := filepath.Glob(filepath.Join(cmp.Or(os.Getenv("GROK_HOME"), filepath.Join(home, ".grok")), "sessions", "*", id, "summary.json"))
	return len(found) > 0
}

// allAgents lists the known and the registered agents, installed or not.
func allAgents(s *store.Store) []Agent {
	all := slices.Clone(Agents)
	registered, _ := s.Agents()
	for _, a := range registered {
		all = append(all, Agent{a.ID, a.Name})
	}
	return all
}

func specOf(s *store.Store, a Agent) (spec, error) {
	if sp, ok := specs[a.ID]; ok {
		return sp, nil
	}
	registered, err := s.Agents()
	if err != nil {
		return spec{}, err
	}
	for _, r := range registered {
		if r.ID == a.ID {
			return customSpec(r)
		}
	}
	return spec{}, fmt.Errorf("agent %q not found", a.ID)
}

func customSpec(a store.Agent) (spec, error) {
	sp := spec{custom: true}
	command, err := words(a.Command)
	if err != nil {
		return sp, fmt.Errorf("command: %w", err)
	}
	if len(command) == 0 {
		return sp, errors.New("enter the command that opens the agent")
	}
	if slices.ContainsFunc(command, func(w string) bool { return strings.Contains(w, "{prompt}") }) {
		sp.command, sp.prompt = command[:1], command[1:]
		if strings.Contains(command[0], "{prompt}") {
			return sp, errors.New("the command starts with the program, not with {prompt}")
		}
	} else {
		sp.command = command
	}
	if sp.resume, err = words(a.Resume); err != nil {
		return sp, fmt.Errorf("resume: %w", err)
	}
	if sp.folder, err = words(a.Folders); err != nil {
		return sp, fmt.Errorf("folder access: %w", err)
	}
	return sp, nil
}

// SaveAgent registers an agent, or changes it when it has an id.
func SaveAgent(s *store.Store, a store.Agent) (store.Agent, error) {
	if _, err := customSpec(a); err != nil {
		return a, err
	}
	if _, known := specs[cmp.Or(a.ID, store.Slug(a.Name))]; known {
		return a, fmt.Errorf("Rock Candy already knows %s; choose another name", strings.TrimSpace(a.Name))
	}
	return s.SaveAgent(a)
}

// words splits a command as a shell would, with quotes and backslashes, but
// expands only a leading ~/. No shell runs it.
func words(line string) ([]string, error) {
	var list []string
	var word strings.Builder
	var quote rune
	open, escaped := false, false
	for _, r := range line {
		switch {
		case escaped:
			word.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			open, escaped = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case r == '"' || r == '\'':
			open, quote = true, r
		case r == ' ' || r == '\t' || r == '\n':
			if open {
				list = append(list, word.String())
				word.Reset()
				open = false
			}
		default:
			open = true
			word.WriteRune(r)
		}
	}
	if quote != 0 || escaped {
		return nil, errors.New("a quote is not closed")
	}
	if open {
		list = append(list, word.String())
	}
	home, _ := os.UserHomeDir()
	for i, w := range list {
		if rest, ok := strings.CutPrefix(w, "~/"); ok {
			list[i] = filepath.Join(home, rest)
		}
	}
	return list, nil
}

// fill puts a value in the arguments. The value is never split or expanded.
func fill(args []string, name, value string) []string {
	filled := make([]string, len(args))
	for i, a := range args {
		filled[i] = strings.ReplaceAll(a, name, value)
	}
	return filled
}

// installed tells whether the agent's program is on this machine.
func installed(s *store.Store, a Agent) bool {
	sp, err := specOf(s, a)
	if err != nil {
		return false
	}
	_, err = exec.LookPath(sp.command[0])
	return err == nil
}

// Installed lists the agents found on this machine.
func Installed(s *store.Store) []Agent {
	return slices.DeleteFunc(allAgents(s), func(a Agent) bool { return !installed(s, a) })
}

// Analyzers lists the installed agents that can analyze an impact on their own,
// without changing anything.
func Analyzers(s *store.Store) []Agent {
	return slices.DeleteFunc(Installed(s), func(a Agent) bool { return !analyzes(a) })
}

func analyzes(a Agent) bool { return a.ID == "claude" || a.ID == "codex" }

const noAgent = "no agent found; install one, or register yours with rock-candy agent add"

// FindAgent resolves an id; empty means the first one installed.
func FindAgent(s *store.Store, id string) (Agent, error) {
	for _, a := range Installed(s) {
		if id == "" || a.ID == id {
			return a, nil
		}
	}
	if id == "" {
		return Agent{}, errors.New(noAgent)
	}
	return Agent{}, fmt.Errorf("agent %q not found on this machine", id)
}

// AgentInfo describes an agent in the list of all of them.
type AgentInfo struct {
	Agent
	Installed  bool
	Registered *store.Agent // nil for the ones Rock Candy knows
}

// ListAgents lists every agent, installed or not.
func ListAgents(s *store.Store) ([]AgentInfo, error) {
	registered, err := s.Agents()
	if err != nil {
		return nil, err
	}
	var list []AgentInfo
	for _, a := range allAgents(s) {
		info := AgentInfo{Agent: a, Installed: installed(s, a)}
		if i := slices.IndexFunc(registered, func(r store.Agent) bool { return r.ID == a.ID }); i >= 0 {
			info.Registered = &registered[i]
		}
		list = append(list, info)
	}
	return list, nil
}

// request prepares what the agent is asked and the context it reads. A
// registered agent may not read AGENTS.md by itself, so it is asked to; one
// that takes no request finds it in the context.
func (sp spec) request(content, prompt string) (string, string) {
	if len(sp.prompt) == 0 {
		if prompt != "" {
			content += "\n## What I want now\n" + prompt + "\nStart when I send the first message.\n"
		}
		return content, ""
	}
	if sp.custom {
		read := "Read AGENTS.md in this folder, if you have not yet, and follow it."
		if prompt == "" {
			return content, read + " Then wait for me."
		}
		return content, read + "\n" + prompt
	}
	return content, prompt
}
