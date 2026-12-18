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

// DetachKey returns from an agent to Rock Candy. Neither Claude Code nor
// Codex uses it.
const DetachKey = "ctrl+]"

// The key arrives as a byte, or encoded by the kitty keyboard protocol when the
// agent turned it on (a press, never a release).
var detachSequence = regexp.MustCompile(`\x1d|\x1b\[93(:[0-9]*)*;5(:1)?u`)

// detachAt returns where the detach key starts in the input, or -1.
func detachAt(data []byte) int {
	if loc := detachSequence.FindIndex(data); loc != nil {
		return loc[0]
	}
	return -1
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
// key or the agent closes. It reports whether the agent closed.
func (s *Session) Show(in, out *os.File) (closed bool, err error) {
	state, err := term.MakeRaw(in.Fd())
	if err != nil {
		return false, err
	}
	defer term.Restore(in.Fd(), state)
	s.resize(out)

	reader, err := cancelreader.NewReader(in)
	if err != nil {
		return false, err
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
		if closed { // keep its last words on the screen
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
			if i := detachAt(data); i >= 0 {
				s.pty.Write(data[:i])
				return false, nil
			}
			s.pty.Write(data)
		case <-winch:
			s.resize(out)
		case <-s.done:
			return true, nil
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
