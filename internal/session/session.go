// Package session runs agents in terminals of their own, so that several stay
// open at once and the person moves between them without leaving Rock Candy.
// It works on Linux and macOS.
//
// Each session keeps what its agent wrote. Showing a session again sends that
// output back to the terminal, which rebuilds the screen and the scrollback as
// they were, with no terminal emulator in between.
package session

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// State is what an agent seems to be doing, judged by its output.
type State int

const (
	Waiting State = iota // quiet: done with its turn, or asking something
	Working              // writing steadily, as while it thinks or runs tools
	Done                 // closed
)

func (s State) String() string {
	return [...]string{"waiting", "working", "done"}[s]
}

// Default timing. Each manager has its own, so tests can shorten it.
const (
	quiet  = 2 * time.Second         // silence that ends a burst of output
	steady = 1500 * time.Millisecond // output this long counts as working
	tick   = 500 * time.Millisecond  // how often the bell checks
)

// limit is how much output each session keeps for showing it again.
const limit = 4 << 20

type Session struct {
	Key, Title string

	m    *Manager
	cmd  *exec.Cmd
	pty  *os.File
	done chan struct{}
	err  error // how the agent ended, once done is closed

	mu    sync.Mutex
	buf   []byte
	base  modes     // terminal modes set by output no longer in buf
	live  *os.File  // the terminal, while the session is shown
	burst time.Time // when the current burst of output started
	last  time.Time // last output
	was   State     // state at the last check, to ring once per change
}

// Manager holds the open sessions.
type Manager struct {
	// Changed receives a value when a session opens or closes.
	Changed chan struct{}
	// Bell rings when an agent that is not shown stops working or closes.
	Bell func()

	quiet, steady, tick time.Duration

	mu       sync.Mutex
	ended    func(key string)
	list     []*Session
	watching bool
}

func NewManager() *Manager {
	return &Manager{Changed: make(chan struct{}, 1), Bell: func() {}, quiet: quiet, steady: steady, tick: tick}
}

// OnEnd sets what runs when an agent ends, before its session counts as closed,
// so that closing every agent waits for it.
func (m *Manager) OnEnd(do func(key string)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ended = do
}

func (m *Manager) changed() {
	select {
	case m.Changed <- struct{}{}:
	default:
	}
}

// Start runs the command in a new terminal of the given size.
func (m *Manager) Start(key, title string, cmd *exec.Cmd, cols, rows int) (*Session, error) {
	if m.Get(key) != nil {
		return nil, errors.New(title + " is already open")
	}
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return nil, err
	}
	s := &Session{Key: key, Title: title, m: m, cmd: cmd, pty: f, done: make(chan struct{})}
	m.mu.Lock()
	m.list = append(m.list, s)
	if !m.watching {
		m.watching = true
		go m.watch()
	}
	m.mu.Unlock()
	go s.read()
	go s.wait()
	m.changed()
	return s, nil
}

// Get finds an open session.
func (m *Manager) Get(key string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.list {
		if s.Key == key {
			return s
		}
	}
	return nil
}

// Rename gives an open session another title, and another key when it comes to
// belong to something else, as a skill kept as a conversation does.
func (m *Manager) Rename(key, to, title string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found *Session
	for _, s := range m.list {
		if s.Key == to && to != key {
			return errors.New(title + " is already open")
		}
		if s.Key == key {
			found = s
		}
	}
	if found == nil {
		return errors.New("the agent has closed")
	}
	found.Key, found.Title = to, title
	m.changed()
	return nil
}

// List returns the open sessions, oldest first.
func (m *Manager) List() []*Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]*Session(nil), m.list...)
}

// CloseAll ends every agent and waits a little for them.
func (m *Manager) CloseAll() {
	list := m.List()
	for _, s := range list {
		s.Close()
	}
	deadline := time.After(3 * time.Second)
	for _, s := range list {
		select {
		case <-s.done:
		case <-deadline:
			return
		}
	}
}

// watch rings when an agent in the background stops working.
func (m *Manager) watch() {
	for range time.Tick(m.tick) {
		for _, s := range m.List() {
			now := s.State()
			s.mu.Lock()
			ring := s.was == Working && now == Waiting && s.live == nil
			s.was = now
			s.mu.Unlock()
			if ring {
				m.Bell()
			}
		}
	}
}

func (s *Session) read() {
	chunk := make([]byte, 32<<10)
	for {
		n, err := s.pty.Read(chunk)
		if n > 0 {
			s.mu.Lock()
			now := time.Now()
			if now.Sub(s.last) > s.m.quiet {
				s.burst = now
			}
			s.last = now
			s.buf = append(s.buf, chunk[:n]...)
			s.trim()
			if s.live != nil {
				s.live.Write(chunk[:n])
			}
			s.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

// trim drops the oldest output past the limit, from a line break on, and
// remembers the modes it set.
func (s *Session) trim() {
	if len(s.buf) <= limit {
		return
	}
	cut := len(s.buf) - limit*3/4
	for cut < len(s.buf) && s.buf[cut-1] != '\n' {
		cut++
	}
	s.base.apply(s.buf[:cut])
	s.buf = append([]byte(nil), s.buf[cut:]...)
}

func (s *Session) wait() {
	err := s.cmd.Wait()
	s.mu.Lock()
	s.err = err
	shown := s.live != nil
	s.mu.Unlock()
	m := s.m
	m.mu.Lock()
	ended, key := m.ended, s.Key
	m.mu.Unlock()
	if ended != nil {
		ended(key)
	}
	close(s.done)
	s.pty.Close()
	m.mu.Lock()
	for i, other := range m.list {
		if other == s {
			m.list = append(m.list[:i], m.list[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	if !shown {
		m.Bell()
	}
	m.changed()
}

// State judges by the output: steady output is work, silence is a wait.
func (s *Session) State() State {
	select {
	case <-s.done:
		return Done
	default:
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.last) < s.m.quiet && s.last.Sub(s.burst) >= s.m.steady {
		return Working
	}
	return Waiting
}

// Output returns what the agent wrote and is still kept.
func (s *Session) Output() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.buf...)
}

// Err is how the agent ended; nil while it runs.
func (s *Session) Err() error {
	select {
	case <-s.done:
		return s.err
	default:
		return nil
	}
}

// Close asks the agent to end, as closing its terminal would, and forces it
// after a while.
func (s *Session) Close() {
	pid := s.cmd.Process.Pid
	syscall.Kill(-pid, syscall.SIGHUP)
	go func() {
		select {
		case <-s.done:
		case <-time.After(2 * time.Second):
			syscall.Kill(-pid, syscall.SIGKILL)
		}
	}()
}
