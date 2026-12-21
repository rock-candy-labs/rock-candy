package session

import (
	"os"
	"os/signal"
	"regexp"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"
	"github.com/muesli/cancelreader"
)

// DetachKey returns from an agent to Rock Candy, and SwitchKey to the list of
// open agents, to go to another. Neither Claude Code nor Codex uses them.
const (
	DetachKey = "ctrl+]"
	SwitchKey = "ctrl+\\"
)

// Exit is how the person left a session.
type Exit int

const (
	Detached Exit = iota // the detach key
	Switched             // the switch key
	Closed               // the agent closed
)

// The keys arrive as a byte, or encoded by the kitty keyboard protocol when the
// agent turned it on (a press, never a release): ] is 93 and \ is 92.
var exitSequence = regexp.MustCompile(`[\x1c\x1d]|\x1b\[9[23](:[0-9]*)*;5(:1)?u`)

// exitAt returns where a key that leaves starts in the input, or -1, and which
// one it is.
func exitAt(data []byte) (int, Exit) {
	loc := exitSequence.FindIndex(data)
	if loc == nil {
		return -1, Detached
	}
	if k := data[loc[0]:loc[1]]; k[0] == 0x1c || len(k) > 3 && k[3] == '2' {
		return loc[0], Switched
	}
	return loc[0], Detached
}

// clean is what a session's output starts from: the main screen, empty, with
// no scrollback from before.
const clean = "\x1b[?1049l\x1b[0m\x1b[H\x1b[2J\x1b[3J"

// reset undoes what an agent may have left on: alternate screen, scroll region,
// mouse, focus, paste and keyboard modes, hidden cursor.
const reset = "\x1b[0m\x1b[r\x1b[?1049l\x1b[?25h" +
	"\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?1015l\x1b[?1004l\x1b[?2004l" +
	"\x1b[=0;1u\x1b[<99u\x1b[=0;1u\x1b[>4;0m"

// settle is how long, after the output is sent again, the terminal's answers
// to old questions in it may still arrive. They are not passed to the agent.
const settle = 150 * time.Millisecond

// Show gives the terminal to the session until the person presses the detach
// or the switch key, or the agent closes. It reports which.
func (s *Session) Show(in, out *os.File) (exit Exit, err error) {
	state, err := term.MakeRaw(in.Fd())
	if err != nil {
		return Detached, err
	}
	defer term.Restore(in.Fd(), state)
	s.resize(out)

	reader, err := cancelreader.NewReader(in)
	if err != nil {
		return Detached, err
	}
	input, stop := make(chan []byte), make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		chunk := make([]byte, 4096)
		for {
			n, err := reader.Read(chunk)
			if n > 0 {
				select {
				case input <- append([]byte(nil), chunk[:n]...):
				case <-stop:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	defer func() {
		close(stop)
		reader.Cancel()
		<-finished
		reader.Close()
	}()

	s.mu.Lock()
	out.WriteString(clean + s.base.sequence())
	out.Write(s.buf)
	s.live = out
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.live = nil
		s.mu.Unlock()
		if exit == Closed { // keep its last words on the screen
			out.WriteString(reset + "\r\n")
		} else {
			out.WriteString(reset + "\x1b[H\x1b[2J")
		}
	}()

	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	defer signal.Stop(winch)
	shown := time.Now()
	for {
		select {
		case data := <-input:
			if time.Since(shown) < settle {
				continue
			}
			if i, how := exitAt(data); i >= 0 {
				s.pty.Write(data[:i])
				return how, nil
			}
			s.pty.Write(data)
		case <-winch:
			s.resize(out)
		case <-s.done:
			return Closed, nil
		}
	}
}

// resize gives the agent the terminal's size, which makes it draw again when
// the size changed.
func (s *Session) resize(out *os.File) {
	if cols, rows, err := term.GetSize(out.Fd()); err == nil {
		pty.Setsize(s.pty, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	}
}
