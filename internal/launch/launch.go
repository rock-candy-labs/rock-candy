// Package launch builds the commands that run scripts, agents and editors.
package launch

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/rock-candy-labs/rock-candy/internal/store"
)

type Agent struct{ ID, Name string }

// Agents are the supported ones. Both take `<command> "<prompt>" --add-dir DIR`.
var Agents = []Agent{{"claude", "Claude Code"}, {"codex", "Codex"}}

// Installed lists the supported agents found on this machine.
func Installed() []Agent {
	var found []Agent
	for _, a := range Agents {
		if _, err := exec.LookPath(a.ID); err == nil {
			found = append(found, a)
		}
	}
	return found
}

// FindAgent resolves an id; empty means the first one installed.
func FindAgent(id string) (Agent, error) {
	for _, a := range Installed() {
		if id == "" || a.ID == id {
			return a, nil
		}
	}
	if id == "" {
		return Agent{}, errors.New("no agent found; install Claude Code or Codex")
	}
	return Agent{}, fmt.Errorf("agent %q not found on this machine", id)
}

// Script runs a tool without an agent, inside the tool's folder.
func Script(t store.Tool, values []string) (*exec.Cmd, error) {
	if err := check(t, values); err != nil {
		return nil, err
	}
	args := append(interpreter(t.ScriptPath()), values...)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = t.Dir
	return cmd, nil
}

// WithAgent opens an agent on the tool's prompt, in the workspace's folder or
// the global one.
func WithAgent(s *store.Store, workspace string, t store.Tool, a Agent, values []string) (*exec.Cmd, error) {
	if err := check(t, values); err != nil {
		return nil, err
	}
	return withContext(s, a, workspace, agentPrompt(t, values), t.Dir)
}

// agentPrompt stays short: the agent reads the routine from its file.
func agentPrompt(t store.Tool, values []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Run the routine %q by following %s.\n", t.Name, t.PromptPath())
	if t.Script != "" {
		fmt.Fprintf(&b, "Support script: %s\n", strings.Join(interpreter(t.ScriptPath()), " "))
	}
	for i, p := range t.Params {
		fmt.Fprintf(&b, "%s: %s\n", p, values[i])
	}
	if t.ChangesData {
		b.WriteString("This routine changes data: before changing anything, show what will be affected and wait for my confirmation.\n")
	}
	return b.String()
}

// Editor opens files in $VISUAL, $EDITOR or a common editor.
func Editor(files ...string) (*exec.Cmd, error) {
	editor := cmp.Or(os.Getenv("ROCK_CANDY_EDITOR"), os.Getenv("VISUAL"), os.Getenv("EDITOR"))
	for _, name := range []string{"nano", "vim", "vi"} {
		if _, err := exec.LookPath(name); editor == "" && err == nil {
			editor = name
		}
	}
	if editor == "" {
		return nil, errors.New("set ROCK_CANDY_EDITOR, or EDITOR, to your editor")
	}
	// The variable may hold arguments, as in "code --wait".
	return exec.Command("sh", append([]string{"-c", editor + ` "$@"`, "sh"}, files...)...), nil
}

func check(t store.Tool, values []string) error {
	if len(values) != len(t.Params) {
		return fmt.Errorf("%s takes %d parameter(s): %s", t.Name, len(t.Params), strings.Join(t.Params, ", "))
	}
	for i, v := range values {
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("enter %s", t.Params[i])
		}
	}
	return nil
}

// interpreter honors the script's #! line and falls back on its extension.
func interpreter(path string) []string {
	data, _ := os.ReadFile(path)
	if !bytes.HasPrefix(data, []byte("#!")) {
		switch filepath.Ext(path) {
		case ".py":
			return []string{"python3", path}
		case ".js":
			return []string{"node", path}
		case ".sh", "":
			return []string{"bash", path}
		}
	}
	return []string{path}
}

// ReadLine reads one line byte by byte, leaving the rest for the next reader.
func ReadLine(in io.Reader) string {
	var line []byte
	b := make([]byte, 1)
	for {
		n, err := in.Read(b)
		if n > 0 && b[0] == '\n' || err != nil {
			return string(line)
		}
		line = append(line, b[:n]...)
	}
}
