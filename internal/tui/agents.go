package tui

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/GuilhermeCaruso/rock-candy/internal/launch"
	"github.com/GuilhermeCaruso/rock-candy/internal/session"
	"github.com/GuilhermeCaruso/rock-candy/internal/store"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"
)

// agents holds the agents open in this Rock Candy. They close with it.
var agents = func() *session.Manager {
	m := session.NewManager()
	m.Bell = bell
	return m
}()

func taskKey(t store.Task) string      { return "task:" + t.Workspace + "/" + t.ID }
func agentKey(workspace string) string { return "agent:" + workspace }

func agentTitle(s *store.Store, workspace string) string {
	if w, err := s.Workspace(workspace); err == nil {
		return w.Name + " agent"
	}
	return "Global agent"
}

// openSession shows an agent's session, starting it first when it is not open.
// start may write to the terminal, as preparing a task's worktrees does.
func openSession(key, title string, start func(in io.Reader, out io.Writer) (*exec.Cmd, error)) Effect {
	return func(*Model) tea.Cmd {
		job := &sessionJob{key: key, title: title, start: start}
		return tea.Exec(job, func(err error) tea.Msg { return submitted{err} })
	}
}

// running opens the session when it is open, or does the effect.
func running(key string, otherwise Effect) Effect {
	return func(m *Model) tea.Cmd {
		if agents.Get(key) != nil {
			return openSession(key, "", nil)(m)
		}
		return otherwise(m)
	}
}

func closeSession(key, title string) Effect {
	return confirm("Close "+title+"? The agent ends, as if you quit it.", func() error {
		if s := agents.Get(key); s != nil {
			s.Close()
		}
		return nil
	})
}

// runningItems lists the open agents, to move between them.
func runningItems() []Item {
	var items []Item
	for _, s := range agents.List() {
		items = append(items, Item{Label: s.Title, Session: s.Key, Enter: openSession(s.Key, s.Title, nil), Remove: closeSession(s.Key, s.Title)})
	}
	return items
}

type sessionJob struct {
	key, title string
	start      func(io.Reader, io.Writer) (*exec.Cmd, error)
	in         io.Reader
	out        io.Writer
}

func (j *sessionJob) SetStdin(r io.Reader)  { j.in = r }
func (j *sessionJob) SetStdout(w io.Writer) { j.out = w }
func (j *sessionJob) SetStderr(io.Writer)   {}

func (j *sessionJob) Run() error {
	if k, ok := j.in.(keyInput); ok {
		j.in = k.File
	}
	in, ok := j.in.(*os.File)
	out, ok2 := j.out.(*os.File)
	if !ok || !ok2 {
		return errors.New("agents need a terminal")
	}
	s := agents.Get(j.key)
	if s == nil {
		if j.start == nil {
			return errors.New("the agent has closed")
		}
		cmd, err := j.start(in, out)
		if err != nil {
			return err
		}
		cols, rows, err := term.GetSize(out.Fd())
		if err != nil {
			cols, rows = 80, 24
		}
		if s, err = agents.Start(j.key, j.title, cmd, cols, rows); err != nil {
			return err
		}
	}
	closed, err := s.Show(in, out)
	if err != nil {
		return err
	}
	// A failed agent keeps its output visible; a normal exit returns.
	if closed && s.Err() != nil {
		pause(in, out, fmt.Errorf("%s: %w", cmp.Or(s.Title, "agent"), s.Err()))
	}
	return nil
}

type tickMsg struct{}
type sessionsChanged struct{}

// tick draws the agents' states again.
func tick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

func listen() tea.Cmd {
	return func() tea.Msg {
		<-agents.Changed
		return sessionsChanged{}
	}
}

// quit asks first when agents are open, since they close with Rock Candy.
func (m *Model) quit() tea.Cmd {
	n := len(agents.List())
	if n == 0 {
		return tea.Quit
	}
	m.quitting = true
	return Ask(Form{
		Title:  fmt.Sprintf("%s open. Quit and close them?", count(n, "agent")),
		Submit: func([]string, io.Reader, io.Writer) error { agents.CloseAll(); return nil },
		Done:   func(*Model) tea.Cmd { return tea.Quit },
	})(m)
}

// skillItems lists the agents' own skills. Enter opens an agent with the
// screen's context running it, asking first for what to pass when it takes
// arguments.
func skillItems(s *store.Store, workspace string) []Item {
	var items []Item
	for _, k := range launch.AgentSkills() {
		key := "skill:" + workspace + "/" + k.Agent.ID + "/" + k.Name
		title := "/" + k.Name
		if k.Agent.ID == "codex" {
			title = "$" + k.Name
		}
		run := func(args string) Effect {
			return openSession(key, title, func(io.Reader, io.Writer) (*exec.Cmd, error) {
				return launch.RunSkill(s, workspace, k, args)
			})
		}
		enter := run("")
		if k.Hint != "" {
			args := ""
			enter = Ask(Form{
				Title:  title + " " + k.Hint,
				Fields: []string{"Arguments (optional)"},
				Submit: func(v []string, _ io.Reader, _ io.Writer) error { args = v[0]; return nil },
				Done:   func(m *Model) tea.Cmd { return run(args)(m) },
			})
		}
		detail := k.Agent.Name
		if k.Description != "" {
			detail += " · " + k.Description
		}
		items = append(items, Item{Label: title, Detail: detail, Session: key, Enter: running(key, enter)})
	}
	return items
}
