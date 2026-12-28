package main

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
)

// build compiles the program into dir and returns its path.
func build(t *testing.T, dir string) string {
	t.Helper()
	bin := dir + "/rock-candy"
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	return bin
}

// terminal is a program running in a pty, and what it has written.
type terminal struct {
	t    *testing.T
	pty  *os.File
	mu   sync.Mutex
	out  bytes.Buffer
	mark int // where the last expected text ended
}

func openTerminal(t *testing.T, c *exec.Cmd) *terminal {
	t.Helper()
	f, err := pty.StartWithSize(c, &pty.Winsize{Cols: 120, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	term := &terminal{t: t, pty: f}
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := f.Read(b)
			term.mu.Lock()
			term.out.Write(b[:n])
			term.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return term
}

// expect waits for a text after the last one expected.
func (term *terminal) expect(what string) {
	term.t.Helper()
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		term.mu.Lock()
		i := bytes.Index(term.out.Bytes()[term.mark:], []byte(what))
		if i >= 0 {
			term.mark += i + len(what)
		}
		term.mu.Unlock()
		if i >= 0 {
			return
		}
	}
	term.mu.Lock()
	tail := term.out.String()[max(term.mark-200, 0):]
	term.mu.Unlock()
	term.t.Fatalf("never saw %q after mark; output since:\n%q", what, tail)
}

func (term *terminal) send(s string) {
	term.pty.WriteString(s)
	time.Sleep(300 * time.Millisecond)
}

// TestAgentsInSessions drives the real program in a terminal, with a fake agent:
// open it, talk, come back with ctrl+], open it again with its history, hear
// it stop in the background, and quit closing it.
func TestAgentsInSessions(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and drives the program for a few seconds")
	}
	dir := t.TempDir()
	os.MkdirAll(dir+"/bin", 0o700)
	bin := build(t, dir)
	agent := `#!/bin/bash
echo $$ > ` + dir + `/agent.pid
echo "AGENT STARTED"
while IFS= read -r line; do
  if [ "$line" = work ]; then for i in $(seq 1 30); do printf .; sleep 0.1; done; echo " done working"; continue; fi
  echo "you said: $line"
done
`
	os.WriteFile(dir+"/bin/claude", []byte(agent), 0o700)
	env := append(os.Environ(), "ROCK_CANDY_HOME="+dir+"/home", "CLAUDE_CONFIG_DIR="+dir+"/claude",
		"PATH="+dir+"/bin:/usr/bin:/bin", "TERM=xterm-256color", "ROCK_CANDY_BELL=terminal")
	cli := func(args ...string) {
		c := exec.Command(bin, args...)
		c.Env = env
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(args, string(out))
		}
	}
	cli("workspace", "add", "One")
	cli("task", "add", "one", "Limit loans")
	cli("trust", "off") // answer the setup offer

	c := exec.Command(bin)
	c.Env = env
	screen := openTerminal(t, c)
	expect, send := screen.expect, screen.send

	expect("Open tasks")
	send("\r") // open the task
	expect("Plan")
	send("\r") // plan: starts the agent
	expect("AGENT STARTED")
	send("hello\r")
	expect("you said: hello")
	send("\x1d")                  // back to Rock Candy
	expect("Return to the agent") // back where it was: the task
	expect("agent waiting")
	send("\x1b[27u") // esc as the kitty keyboard protocol sends it: home lists the running agents
	expect("Running agents")
	send("\r")                // the first item: the running agent
	expect("you said: hello") // the history comes back
	send("again\r")
	expect("you said: again")
	send("work\r")
	time.Sleep(1800 * time.Millisecond) // working
	send("\x1d")
	expect("agent working")
	expect("\a") // it stopped in the background
	send("q")
	expect("Quit and close them?")
	send("\r")
	done := make(chan error)
	go func() { done <- c.Wait() }()
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		t.Fatal("rock candy did not quit")
	}
	pid, _ := os.ReadFile(dir + "/agent.pid")
	if err := exec.Command("kill", "-0", strings.TrimSpace(string(pid))).Run(); err == nil {
		t.Error("the agent is still running")
	}
}

// TestProgramsOwnTheTerminal opens an agent, a tool and an editor outside a
// session. Each must have the terminal as its input and receive every key, and
// the interface must return when it ends, without waiting for one more key.
func TestProgramsOwnTheTerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and drives the program for a few seconds")
	}
	dir := t.TempDir()
	os.MkdirAll(dir+"/bin", 0o700)
	os.MkdirAll(dir+"/repo", 0o700)
	bin := build(t, dir)
	probe := `#!/bin/bash
exec 3</dev/tty
old=$(stty -g <&3)
stty -icanon -echo <&3
if [ -t 0 ]; then echo "INPUT terminal"; else echo "INPUT not a terminal"; fi
n=0
while [ $n -lt 20 ] && IFS= read -r -n 1 -t 3 -u 3 key; do n=$((n + 1)); done
stty "$old" <&3
echo "RECEIVED $n keys"
`
	for _, name := range []string{"/bin/claude", "/bin/editor", "/probe.sh"} {
		if err := os.WriteFile(dir+name, []byte(probe), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	env := append(os.Environ(), "ROCK_CANDY_HOME="+dir+"/home", "CLAUDE_CONFIG_DIR="+dir+"/claude",
		"PATH="+dir+"/bin:/usr/bin:/bin", "TERM=xterm-256color", "VISUAL=", "EDITOR="+dir+"/bin/editor")
	run := func(name string, args ...string) {
		c := exec.Command(name, args...)
		c.Env = env
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(name, args, string(out))
		}
	}
	run("git", "init", "-q", dir+"/repo")
	run("git", "-C", dir+"/repo", "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "first")
	run(bin, "project", "add", dir+"/repo")
	run(bin, "tool", "add", "Probe", "--script", dir+"/probe.sh")
	run(bin, "trust", "off") // answer the setup offer

	for _, test := range []struct {
		name string
		open func(*terminal)
		back string // what shows the program has ended
	}{
		{"knowledge build", func(s *terminal) {
			s.send("\r") // the project
			s.expect("Knowledge base")
			s.send("\r")
			s.expect("Build the base now?")
			s.send("\r")
		}, "Knowledge base"},
		{"tool", func(s *terminal) {
			s.send("\x1b[B") // below the project
			s.send("\r")
			s.expect("Run script")
			s.send("\r")
		}, "Press enter to go back."},
		{"editor", func(s *terminal) {
			s.send("\x1b[B")
			s.send("\r")
			s.expect("Run script")
			s.send("\x1b[B") // the script's file
			s.send("\r")
		}, "Run script"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel() // each starts its own program
			c := exec.Command(bin)
			c.Env = env
			screen := openTerminal(t, c)
			defer func() {
				c.Process.Kill()
				c.Wait()
				screen.pty.Close()
			}()
			screen.expect("Global tools")
			test.open(screen)
			screen.expect("INPUT ")
			for range 20 {
				screen.pty.WriteString("x")
				time.Sleep(20 * time.Millisecond)
			}
			screen.expect("RECEIVED ")
			screen.expect(test.back)
			screen.mu.Lock()
			defer screen.mu.Unlock()
			for _, want := range []string{"INPUT terminal", "RECEIVED 20 keys"} {
				if !bytes.Contains(screen.out.Bytes(), []byte(want)) {
					t.Errorf("never saw %q; output:\n%q", want, screen.out.String())
				}
			}
		})
	}
}

// TestNewDocumentOpensInTheEditor writes a document from the workspace: the
// editor gets the new file, and the reader shows what was written.
func TestNewDocumentOpensInTheEditor(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and drives the program for a few seconds")
	}
	dir := t.TempDir()
	bin := build(t, dir)
	if err := os.WriteFile(dir+"/editor", []byte("#!/bin/sh\necho 'Charge per seat.' >> \"$1\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "ROCK_CANDY_HOME="+dir+"/home", "CLAUDE_CONFIG_DIR="+dir+"/claude",
		"PATH=/usr/bin:/bin", "TERM=xterm-256color", "ROCK_CANDY_EDITOR="+dir+"/editor")
	for _, args := range [][]string{{"workspace", "add", "Ideas"}, {"trust", "off"}} {
		c := exec.Command(bin, args...)
		c.Env = env
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(args, string(out))
		}
	}
	c := exec.Command(bin)
	c.Env = env
	screen := openTerminal(t, c)
	defer func() {
		c.Process.Kill()
		c.Wait()
		screen.pty.Close()
	}()
	screen.expect("Ideas")
	screen.send("\r")
	screen.expect("Documents and links")
	screen.send("l")
	screen.expect("A new document")
	screen.send("\r")
	screen.expect("Title:")
	screen.send("Preços")
	screen.send("\r")
	screen.expect("\x1b[?1049h") // the interface is back from the editor
	screen.expect("precos.md")
	screen.send("/")
	screen.send("precos")
	screen.send("\r")
	screen.expect("Charge per seat.")
}
