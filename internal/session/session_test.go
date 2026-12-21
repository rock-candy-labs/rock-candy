package session

import (
	"bytes"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fast shortens the timing so the tests take a fraction of a second.
func fast(m *Manager) *Manager {
	m.quiet, m.steady, m.tick = 300*time.Millisecond, 200*time.Millisecond, 50*time.Millisecond
	return m
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out waiting for " + what)
}

func TestSessionKeepsOutputAndLeavesWhenTheAgentCloses(t *testing.T) {
	m := NewManager()
	var rings atomic.Int32
	m.Bell = func() { rings.Add(1) }
	s, err := m.Start("task:one/a", "A", exec.Command("sh", "-c", "printf hello; sleep 0.2; printf world"), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start("task:one/a", "A", exec.Command("true"), 80, 24); err == nil {
		t.Error("opened the same session twice")
	}
	waitFor(t, "the agent to close", func() bool { return s.State() == Done })
	waitFor(t, "the session to leave the list", func() bool { return m.Get("task:one/a") == nil })
	if got := string(s.Output()); !strings.Contains(got, "helloworld") {
		t.Errorf("output = %q", got)
	}
	if rings.Load() != 1 {
		t.Errorf("rang %d times when the agent closed in the background", rings.Load())
	}
	select {
	case <-m.Changed:
	default:
		t.Error("no change was signaled")
	}
}

func TestBellRingsWhenAWorkingAgentStops(t *testing.T) {
	m := fast(NewManager())
	var rings atomic.Int32
	m.Bell = func() { rings.Add(1) }
	// Writes for half a second, then waits, as an agent finishing its turn.
	s, err := m.Start("agent:one", "One", exec.Command("sh", "-c", "for i in 1 2 3 4 5 6 7 8 9 10; do printf x; sleep 0.05; done; sleep 30"), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	waitFor(t, "work", func() bool { return s.State() == Working })
	waitFor(t, "the bell", func() bool { return rings.Load() == 1 })
	if s.State() != Waiting {
		t.Errorf("state = %v", s.State())
	}
}

func TestCloseEndsTheAgent(t *testing.T) {
	m := NewManager()
	s, err := m.Start("agent:x", "X", exec.Command("sleep", "30"), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	m.CloseAll()
	if s.State() != Done {
		t.Error("the agent is still running")
	}
}

func TestOldOutputLeavesItsModes(t *testing.T) {
	s := &Session{}
	s.buf = []byte("\x1b[?1049h\x1b[?2004h\x1b[>1u")
	s.buf = append(s.buf, bytes.Repeat([]byte("line\n"), limit/5+10)...)
	s.trim()
	if len(s.buf) > limit {
		t.Errorf("kept %d bytes", len(s.buf))
	}
	if !bytes.HasPrefix(s.buf, []byte("line\n")) {
		t.Error("cut inside a line")
	}
	if got := s.base.sequence(); got != "\x1b[?1049h\x1b[?2004h\x1b[>1u" {
		t.Errorf("modes = %q", got)
	}
	s.base.apply([]byte("\x1b[?2004l\x1b[<u"))
	if got := s.base.sequence(); got != "\x1b[?1049h\x1b[?2004l" {
		t.Errorf("modes after turning off = %q", got)
	}
}

func TestSwitchKey(t *testing.T) {
	for input, want := range map[string]int{
		"ab\x1c":        2,
		"\x1b[92;5u":    0,
		"x\x1b[92;5:1u": 1,
	} {
		if got, how := exitAt([]byte(input)); got != want || how != Switched {
			t.Errorf("exitAt(%q) = %d %v, want %d switched", input, got, how, want)
		}
	}
	if _, how := exitAt([]byte("\x1d")); how != Detached {
		t.Error("ctrl+] switches")
	}
}

func TestDetachKey(t *testing.T) {
	for input, want := range map[string]int{
		"ab\x1d":           2,
		"\x1b[93;5u":       0,
		"x\x1b[93;5:1u":    1,
		"\x1b[93;5:3u":     -1, // a release
		"\x1b[93u":         -1, // ] alone
		"plain text\r":     -1,
		"\x1b[93:125;5u..": 0,
	} {
		if got, _ := exitAt([]byte(input)); got != want {
			t.Errorf("detachAt(%q) = %d, want %d", input, got, want)
		}
	}
}

func TestKeyboardFlagsSetWithoutPushing(t *testing.T) {
	var m modes
	m.apply([]byte("\x1b[=1;1u"))
	if got := m.sequence(); got != "\x1b[=1;1u" {
		t.Errorf("modes = %q", got)
	}
	m.apply([]byte("\x1b[>3u\x1b[=5;1u"))
	if got := m.sequence(); got != "\x1b[=1;1u\x1b[>5u" {
		t.Errorf("modes after a push = %q", got)
	}
}
