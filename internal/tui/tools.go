package tui

import (
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rock-candy-labs/rock-candy/internal/launch"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

func toolItems(s *store.Store, workspace string) ([]Item, error) {
	tools, err := s.AvailableTools(workspace)
	var items []Item
	for _, t := range tools {
		item := Item{Label: t.Name, Detail: t.Kind(), Enter: Open(Tool(workspace, t.ID))}
		if t.Workspace == workspace {
			item.Remove = confirm("Delete the tool "+t.Name+" and its files?", func() error { return s.RemoveTool(workspace, t.ID) })
		} else {
			item.Detail += ", global"
		}
		if t.When != "" {
			item.Detail += "  " + t.When
		}
		items = append(items, item)
	}
	return items, err
}

// Tool shows one tool. The first item runs it.
func Tool(workspace, id string) View {
	return func(s *store.Store) (Screen, error) {
		t, err := s.Tool(workspace, id)
		if err != nil {
			return Screen{Title: id}, err
		}
		var run, files []Item
		if t.Prompt == "" {
			run = append(run, Item{Label: "Run script", Enter: runTool(t, func(v []string) (*exec.Cmd, error) { return launch.Script(t, v) })})
		} else {
			for _, a := range launch.Installed(s) {
				run = append(run, Item{Label: "Open with " + a.Name, Enter: runTool(t, func(v []string) (*exec.Cmd, error) {
					return launch.WithAgent(s, workspace, t, a, v)
				})})
			}
		}
		for _, name := range []string{t.Prompt, t.Script, "tool.yaml"} {
			if name != "" {
				path := filepath.Join(t.Dir, name)
				files = append(files, Item{Label: name, Detail: path, Enter: Terminal(func(in io.Reader, out io.Writer) error { return edit(in, out, path) })})
			}
		}
		return Screen{
			Title:    t.Name,
			Subtitle: t.When,
			Sections: []Section{
				{Title: "Run", Empty: noAgent, Items: run},
				{Title: "Edit", Items: files},
			},
		}, nil
	}
}

// NewTool asks what kind of tool to add.
func NewTool(workspace string) View {
	return func(*store.Store) (Screen, error) {
		scope := "global"
		if workspace != "" {
			scope = workspace
		}
		return Screen{
			Title:    "ADD TOOL",
			Subtitle: scope,
			Sections: []Section{{Title: "Kind", Items: []Item{
				{Label: "Script", Detail: "fixed steps, runs in the terminal", Enter: newToolForm(workspace, true, false)},
				{Label: "Prompt", Detail: "a routine that an agent follows", Enter: newToolForm(workspace, false, true)},
				{Label: "Prompt + script", Detail: "the agent follows the routine and uses the script", Enter: newToolForm(workspace, true, true)},
			}}},
		}, nil
	}
}

func newToolForm(workspace string, script, prompt bool) Effect {
	fields := []string{"Name", "When to use it (optional)", "Parameters, separated by commas (optional)", "Changes data? (y/n, default y)"}
	if script {
		fields = append(fields, "Script file (empty creates one)")
	}
	if prompt {
		fields = append(fields, "Prompt file (empty creates one)")
	}
	blank := func(v string) bool { return strings.TrimSpace(v) == "" }
	return func(m *Model) tea.Cmd {
		return Ask(Form{
			Title:    "New tool",
			Complete: completeFiles(4, 5),
			Fields:   fields,
			Done:     Back,
			Terminal: func(v []string) bool {
				for _, file := range v[4:] {
					if blank(file) {
						return true
					}
				}
				return false
			},
			Submit: func(v []string, in io.Reader, out io.Writer) error {
				answer := strings.ToLower(strings.TrimSpace(v[3]))
				n := store.NewTool{
					Workspace: workspace, Name: v[0], When: v[1], Params: strings.Split(v[2], ","),
					ChangesData: answer != "n" && answer != "no",
				}
				paths := v[4:]
				if script {
					n.Script, paths = &paths[0], paths[1:]
				}
				if prompt {
					n.Prompt = &paths[0]
				}
				t, err := m.store.AddTool(n)
				if err != nil {
					return err
				}
				// Open only the files that were created from a template.
				var created []string
				if script && blank(*n.Script) {
					created = append(created, t.ScriptPath())
				}
				if prompt && blank(*n.Prompt) {
					created = append(created, t.PromptPath())
				}
				if len(created) == 0 {
					return nil
				}
				return edit(in, out, created...)
			},
		})(m)
	}
}

// runTool asks for parameters, and for a confirmation when a script changes data.
func runTool(t store.Tool, build func([]string) (*exec.Cmd, error)) Effect {
	run := func(values []string, in io.Reader, out io.Writer) error {
		cmd, err := build(values)
		if err != nil {
			return err
		}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, out
		err = cmd.Run()
		if t.Prompt != "" { // it opened an agent
			resetTerminal(out)
		}
		if t.Prompt == "" || err != nil {
			pause(in, out, err)
		}
		return nil
	}
	title := t.Name
	if t.ChangesData && t.Prompt == "" {
		title = t.Name + " changes data. Run it?"
	} else if len(t.Params) == 0 {
		return Terminal(func(in io.Reader, out io.Writer) error { return run(nil, in, out) })
	}
	return Ask(Form{Title: title, Fields: t.Params, Submit: run, Terminal: always})
}

// pause keeps a command's output visible until the person goes back.
func pause(in io.Reader, out io.Writer, err error) {
	status := "Done."
	if err != nil {
		status = "Failed: " + err.Error()
	}
	fmt.Fprintf(out, "\n%s Press enter to go back.", status)
	launch.ReadLine(in)
}

func edit(in io.Reader, out io.Writer, files ...string) error {
	cmd, err := launch.Editor(files...)
	if err != nil {
		return err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, out
	return cmd.Run()
}
