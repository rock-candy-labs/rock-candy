package tui

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rock-candy-labs/rock-candy/internal/launch"
	"github.com/rock-candy-labs/rock-candy/internal/session"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// taskItems lists open tasks, most recently active first, with their state.
// An empty workspace lists those of every workspace.
func taskItems(s *store.Store, workspace string) ([]Item, error) {
	tasks, err := s.RecentTasks(workspace)
	var items []Item
	for _, t := range tasks {
		detail := t.Status.State + " · " + store.Ago(t.Status.Activity)
		if workspace == "" {
			detail = t.Workspace + " · " + detail
		}
		id := t.ID
		if workspace == "" {
			id = t.Workspace + "/" + t.ID
		}
		items = append(items, Item{
			ID: id, Label: t.Title, Detail: detail, Session: taskKey(t.Task),
			Enter: Open(Task(t.Workspace, t.ID)), Remove: removeTask(s, t.Task),
		})
	}
	return items, err
}

// newTask asks for a task and opens it.
func newTask(s *store.Store, workspace string) Effect {
	id := ""
	return Ask(Form{
		Title:  "New task in " + workspace,
		Fields: []string{"Title", "Description: what to do, in your words (optional)", "Card or document (optional)"},
		Long:   []int{1},
		Submit: func(v []string, _ io.Reader, _ io.Writer) error {
			t, err := s.AddTask(workspace, v[0], v[1], v[2])
			id = t.ID
			return err
		},
		Done: func(m *Model) tea.Cmd { return Open(Task(workspace, id))(m) },
	})
}

// pickWorkspace asks for a workspace: directly when there is only one.
func pickWorkspace(workspaces []store.Workspace, use func(id string) Effect) Effect {
	if len(workspaces) == 1 {
		return use(workspaces[0].ID)
	}
	var items []Item
	for _, w := range workspaces {
		items = append(items, Item{Label: w.Name, Detail: w.Description, Enter: func(m *Model) tea.Cmd {
			m.back()
			return use(w.ID)(m)
		}})
	}
	return Open(func(*store.Store) (Screen, error) {
		return Screen{Title: "Choose a workspace", Sections: []Section{{Title: "Workspaces", Empty: "None yet. Create one on the home screen.", Items: items}}}, nil
	})
}

func removeTask(s *store.Store, t store.Task) Effect {
	return confirm("Delete "+t.Title+" and its task folder? Branches that were not merged stay.", func() error {
		return s.RemoveTask(t.Workspace, t.ID)
	})
}

func Task(workspace, id string) View {
	return func(s *store.Store) (Screen, error) {
		t, err := s.Task(workspace, id)
		if err != nil {
			return Screen{Title: id}, err
		}
		status := s.Status(t)
		screen := Screen{Title: t.Title, Subtitle: strings.TrimPrefix(t.Source+" · ", " · ") + status.State}
		states := map[string]string{}
		for _, p := range status.Projects {
			states[p.ID] = p.State
		}
		impacts, err := s.Impacts(t)
		if err != nil {
			return screen, err
		}
		if t.Description != "" {
			screen.Sections = []Section{{Title: t.Description}}
		}
		var projects, affected []Item
		var shared []Section
		for _, pid := range t.Projects {
			state := states[pid]
			if state == "no worktree" {
				state = "worktree is created when the agent opens"
			}
			if s.InPlace(t, pid) {
				sec, detail, err := sharedFolder(s, t, pid, state)
				if err != nil {
					return screen, err
				}
				shared, state = append(shared, sec), detail
			}
			projects = append(projects, Item{Label: pid, Detail: state, Enter: Open(Project(pid))})
		}
		for _, i := range impacts {
			affected = append(affected, Item{
				Label: i.Project.Name + " is also used by " + i.Workspace.Name, Detail: reportState(s, t, i),
				Enter: Open(Impact(workspace, id, i)),
			})
		}
		key := taskKey(t)
		open := func(mode launch.Mode) Effect {
			return running(key, agentEffect(s, func(a launch.Agent) Effect {
				return openSession(key, t.Title, func(in io.Reader, out io.Writer) (*exec.Cmd, error) {
					if err := s.PrepareTask(t, in, out); err != nil {
						return nil, err
					}
					return launch.Task(s, t, a, mode)
				})
			}))
		}
		item := func(label, detail string, mode launch.Mode) Item {
			return Item{Label: label, Detail: detail, Enter: open(mode), Preview: agentEffect(s, func(a launch.Agent) Effect {
				return Preview(label+" with "+a.Name,
					func() (string, error) { return launch.TaskPreview(s, t, a, mode) }, open(mode))
			})}
		}
		var run []Item
		for _, mode := range launch.Modes {
			run = append(run, item(mode.Name, mode.Detail, mode))
		}
		resume := func(label string, a launch.Agent) Item {
			return Item{Label: label, Detail: "with " + a.Name, Enter: openSession(key, t.Title,
				func(io.Reader, io.Writer) (*exec.Cmd, error) { return launch.Resume(s, t, a) })}
		}
		var again []Item
		last, ok := launch.LastAgent(s, t)
		if ok && launch.CanResume(s, last) {
			again = append(again, resume("Resume the last conversation", last))
		}
		if had := launch.TaskAgents(s, t); len(had) > 0 {
			// After going to another agent, the earlier conversations are still there.
			for _, a := range had {
				if _, err := launch.FindAgent(s, a.ID); err == nil && a != last && launch.CanResume(s, a) {
					again = append(again, resume("Resume the earlier conversation", a))
				}
			}
			again = append(again, Item{Label: "Continue with another agent", Detail: "with the " + had[0].Name + " conversation",
				Enter: otherAgent(s, had[0], func(to launch.Agent) Effect {
					return openSession(key, t.Title, func(in io.Reader, out io.Writer) (*exec.Cmd, error) {
						if err := s.PrepareTask(t, in, out); err != nil {
							return nil, err
						}
						return launch.ContinueTask(s, t, to)
					})
				})})
		}
		run = append(again, run...)
		run = append(run, item("Just open", "the agent has the context and waits for you", launch.Mode{}))
		plan := filepath.Join(s.TaskDir(t), "plan.md")
		if _, err := os.Stat(plan); err == nil {
			run = append(run, Item{Label: "Read or edit the plan", Detail: plan, Enter: editFile(plan)})
		}
		if agents.Get(key) != nil { // one agent per task: go back to it
			run = []Item{
				{Label: "Return to the agent", Session: key, Enter: openSession(key, t.Title, nil)},
				{Label: "Close the agent", Enter: closeSession(key, t.Title)},
			}
		}
		screen.Sections = append(screen.Sections, Section{Title: "Run", Items: run})
		screen.Sections = append(screen.Sections, shared...)
		screen.Sections = append(screen.Sections, Section{Title: "Projects", Side: true, Empty: "None yet. Press p to add the ones this task changes.", Items: projects})
		if len(affected) > 0 {
			screen.Sections = append(screen.Sections, Section{Title: "Possible impact", Side: true, Items: affected})
		}
		screen.Actions = []Action{
			{"a", "agent", open(launch.Mode{})},
			{"p", "add project", Open(PickTaskProject(workspace, id))},
		}
		screen.More = []Group{{"Task", []Action{
			{"c", "edit title and description", Ask(Form{
				Title:  "Edit task (the branch name stays the same)",
				Fields: []string{"Title", "Description: what to do, in your words", "Card or document"},
				Long:   []int{1},
				Values: []string{t.Title, t.Description, t.Source},
				Submit: func(v []string, _ io.Reader, _ io.Writer) error { return s.EditTask(workspace, id, v[0], v[1], v[2]) },
			})},
			{"r", "refresh", Refresh},
			{"x", "archive", Ask(Form{
				Title:    "Archive? Clean worktrees are removed. Branches and unsaved changes stay.",
				Terminal: always,
				Submit: func(_ []string, in io.Reader, out io.Writer) error {
					kept, err := s.ArchiveTask(t)
					if err == nil && len(kept) > 0 {
						fmt.Fprintln(out, "Kept, because they have unsaved changes:\n"+strings.Join(kept, "\n"))
						pause(in, out, nil)
					}
					return err
				},
				Done: Back,
			})},
		}}, folderGroup(s, func() (string, error) {
			return existing(s.TaskDir(t), "does not exist yet: it is created when an agent opens the task")
		})}
		return screen, nil
	}
}

// ArchivedTasks lists the archived tasks, to reopen one.
func ArchivedTasks(workspace string) View {
	return func(s *store.Store) (Screen, error) {
		screen := Screen{Title: "Archived tasks", Subtitle: workspace}
		tasks, err := s.ArchivedTasks(workspace)
		var items []Item
		for _, t := range tasks {
			items = append(items, Item{Label: t.Title, Detail: strings.Join(t.Projects, ", "), Remove: removeTask(s, t), Enter: Ask(Form{
				Title:  "Reopen " + t.Title + "?",
				Submit: func([]string, io.Reader, io.Writer) error { return s.ReopenTask(workspace, t.ID) },
				Done:   Back,
			})})
		}
		screen.Sections = []Section{{Title: "Choose one to reopen", Empty: "None.", Items: items}}
		return screen, err
	}
}

// PickTaskProject lists the workspace's projects that the task does not change yet.
func PickTaskProject(workspace, id string) View {
	return func(s *store.Store) (Screen, error) {
		screen := Screen{Title: "Add project to the task"}
		t, err := s.Task(workspace, id)
		if err != nil {
			return screen, err
		}
		w, err := s.Workspace(workspace)
		if err != nil {
			return screen, err
		}
		var items []Item
		for _, pid := range w.Projects {
			if slices.Contains(t.Projects, pid) {
				continue
			}
			items = append(items, Item{Label: pid, Enter: Ask(Form{
				Title:    addProjectQuestion(s, t, pid),
				Terminal: always,
				Submit:   func(_ []string, in io.Reader, out io.Writer) error { return s.AddTaskProject(t, pid, in, out) },
			})})
		}
		screen.Subtitle = t.Title
		screen.Sections = []Section{{Title: "Press enter on each one to add, then esc", Empty: "All the workspace's projects are in this task.", Items: items}}
		return screen, nil
	}
}

// Impact lets the person analyze, signal or ignore a possible impact.
func Impact(workspace, id string, i store.Impact) View {
	return func(s *store.Store) (Screen, error) {
		screen := Screen{Title: "Possible impact", Subtitle: i.Project.Name + " in " + i.Workspace.Name}
		t, err := s.Task(workspace, id)
		if err != nil {
			return screen, err
		}
		items := []Item{
			{Label: "Analyze", Detail: "an agent checks where and why, in the background", Enter: pickAgent(func() []launch.Agent { return launch.Analyzers(s) }, "Install Claude Code or Codex: the others cannot analyze on their own.", func(a launch.Agent) Effect {
				return func(m *Model) tea.Cmd {
					m.err = launch.StartImpact(t, i, a)
					return nil
				}
			})},
			{Label: "Signal to " + i.Workspace.Name, Detail: "leaves a notice on the home screen", Enter: Save(func() error {
				_, err := s.Signal(t, i)
				return err
			})},
		}
		if state := reportState(s, t, i); state == "analysis ready" {
			report := s.ImpactReport(t, i)
			items = append([]Item{{Label: "Read the analysis", Detail: report, Enter: Terminal(func(in io.Reader, out io.Writer) error {
				return edit(in, out, report)
			})}}, items...)
		} else {
			screen.Subtitle += "  " + state
		}
		screen.Sections = []Section{{Title: "What to do", Items: items}}
		screen.Actions = []Action{{"r", "refresh", Refresh}}
		return screen, nil
	}
}

func reportState(s *store.Store, t store.Task, i store.Impact) string {
	report := s.ImpactReport(t, i)
	if _, err := os.Stat(report + ".running"); err == nil {
		return "analyzing"
	}
	if _, err := os.Stat(report); err == nil {
		return "analysis ready"
	}
	return "not analyzed"
}

// agentEffect picks the agent: directly when only one is installed.
func agentEffect(s *store.Store, open func(launch.Agent) Effect) Effect {
	return pickAgent(func() []launch.Agent { return launch.Installed(s) }, noAgent, open)
}

// otherAgent picks an agent to take over from another.
func otherAgent(s *store.Store, from launch.Agent, open func(launch.Agent) Effect) Effect {
	return pickAgent(func() []launch.Agent {
		return slices.DeleteFunc(launch.Installed(s), func(a launch.Agent) bool { return a == from })
	}, "No other agent installed. Install one, then come back: the conversation stays here.", open)
}

func pickAgent(list func() []launch.Agent, empty string, open func(launch.Agent) Effect) Effect {
	return func(m *Model) tea.Cmd {
		agents := list()
		if len(agents) == 1 {
			return open(agents[0])(m)
		}
		return Open(func(*store.Store) (Screen, error) {
			var items []Item
			for _, a := range agents {
				items = append(items, Item{Label: a.Name, Enter: func(m *Model) tea.Cmd {
					m.back()
					return open(a)(m)
				}})
			}
			return Screen{Title: "Agent", Sections: []Section{{Title: "Open with", Empty: empty, Items: items}}}, nil
		})(m)
	}
}

// runAgent takes the result of a launch function. A failed agent keeps its
// output visible; a normal exit returns straight to the interface.
func runAgent(cmd *exec.Cmd, err error, in io.Reader, out io.Writer) error {
	if err != nil {
		return err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, out
	err = cmd.Run()
	resetTerminal(out)
	if err != nil {
		pause(in, out, err)
	}
	return nil
}

// resetTerminal undoes the modes an agent that ended badly may have left on,
// which would otherwise last even after Rock Candy quits. The cursor stays
// where it was, after the agent's output.
func resetTerminal(out io.Writer) {
	io.WriteString(out, "\x1b[0m\x1b7"+session.Reset+"\x1b8")
}
