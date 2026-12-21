package tui

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"
	"github.com/rock-candy-labs/rock-candy/internal/launch"
	"github.com/rock-candy-labs/rock-candy/internal/session"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// agents holds the agents open in this Rock Candy. They close with it.
var agents = func() *session.Manager {
	m := session.NewManager()
	m.Bell = bell
	return m
}()

func taskKey(t store.Task) string { return "task:" + t.Workspace + "/" + t.ID }

// openSession shows an agent's session, starting it first when it is not open.
// start may write to the terminal, as preparing a task's worktrees does.
func openSession(key, title string, start func(in io.Reader, out io.Writer) (*exec.Cmd, error)) Effect {
	return func(*Model) tea.Cmd {
		job := &sessionJob{key: key, title: title, start: start}
		return tea.Exec(job, func(err error) tea.Msg {
			if job.exit == session.Switched {
				return submitted{err: err, next: switchAgents(job.key)}
			}
			return submitted{err: err}
		})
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

// runningItems lists the open agents, to move between them, rename them, and
// keep a skill's as a conversation.
func runningItems(st *store.Store) []Item {
	var items []Item
	for _, s := range agents.List() {
		item := Item{ID: s.Key, Label: s.Title, Session: s.Key, Enter: openSession(s.Key, s.Title, nil), Remove: closeSession(s.Key, s.Title),
			Keys: []Action{{"r", "rename", renameAgent(st, s.Key, s.Title)}}}
		if run, ok := skillRuns[s.Key]; ok {
			item.Keys = append(item.Keys, Action{"w", "keep as conversation", keepSkill(st, s.Key, s.Title, run)})
		}
		items = append(items, item)
	}
	return ordered(items, runningOrder)
}

// skillRun is what a skill's open session needs to be kept as a conversation.
type skillRun struct {
	workspace, agent, session string
	started                   time.Time
}

// skillRuns holds the skills' open sessions, by key.
var skillRuns = map[string]skillRun{}

// renameAgent names an open agent. A conversation keeps the name.
func renameAgent(s *store.Store, key, title string) Effect {
	name := title
	return Ask(Form{
		Title:  "Rename " + title,
		Fields: []string{"Name"},
		Values: []string{title},
		Submit: func(v []string, _ io.Reader, _ io.Writer) error {
			if name = strings.TrimSpace(v[0]); name == "" {
				return errors.New("enter a name")
			}
			if rest, ok := strings.CutPrefix(key, "conversation:"); ok {
				i := strings.LastIndex(rest, "/")
				c, err := s.Conversation(rest[:i], rest[i+1:])
				if err != nil {
					return err
				}
				c.Name = name
				return s.UpdateConversation(rest[:i], c)
			}
			return nil
		},
		Done: func(m *Model) tea.Cmd {
			if err := agents.Rename(key, key, name); err != nil {
				m.err = err
			}
			m.refresh()
			return nil
		},
	})
}

// keepSkill turns a skill's open session into a conversation of the scope it
// runs in, without closing it: the agent continues a session only in the
// folder where it started.
func keepSkill(s *store.Store, key, title string, run skillRun) Effect {
	where := "the global conversations"
	if run.workspace != "" {
		where = "the conversations of " + run.workspace
		if w, err := s.Workspace(run.workspace); err == nil {
			where = "the conversations of " + w.Name
		}
	}
	var c store.Conversation
	return Ask(Form{
		Title:  "Keep " + title + " in " + where,
		Fields: []string{"Name"},
		Values: []string{title},
		Submit: func(v []string, _ io.Reader, _ io.Writer) (err error) {
			c, err = s.KeepConversation(run.workspace, v[0], run.agent, run.session, run.started)
			return err
		},
		Done: func(m *Model) tea.Cmd {
			to := conversationKey(run.workspace, c.ID)
			if err := agents.Rename(key, to, c.Name); err != nil {
				m.err = err
			}
			delete(skillRuns, key)
			if i := slices.Index(runningOrder, key); i >= 0 {
				runningOrder[i] = to
			}
			m.refresh()
			return nil
		},
	})
}

type sessionJob struct {
	key, title string
	start      func(io.Reader, io.Writer) (*exec.Cmd, error)
	in         io.Reader
	out        io.Writer
	exit       session.Exit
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
	showing(s.Key)
	var err error
	j.exit, err = s.Show(in, out)
	if err != nil {
		return err
	}
	// A failed agent keeps its output visible; a normal exit returns.
	if j.exit == session.Closed && s.Err() != nil {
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
				run := skillRun{workspace: workspace, agent: k.Agent.ID, started: time.Now()}
				if k.Agent.ID == "claude" {
					run.session = store.NewUUID()
				}
				cmd, err := launch.RunSkill(s, workspace, k, args, run.session)
				if err == nil {
					skillRuns[key] = run
				}
				return cmd, err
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
