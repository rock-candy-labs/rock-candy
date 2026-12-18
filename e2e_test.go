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

// TestAgentsInSessions drives the real program in a terminal, with a fake agent:
// open it, talk, come back with ctrl+], open it again with its history, hear
// it stop in the background, and quit closing it.
func TestAgentsInSessions(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and drives the program for a few seconds")
	}
	dir := t.TempDir()
	os.MkdirAll(dir+"/bin", 0o700)
	bin := dir + "/rock-candy"
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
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
	f, err := pty.StartWithSize(c, &pty.Winsize{Cols: 120, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var out bytes.Buffer
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := f.Read(b)
			mu.Lock()
			out.Write(b[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	mark := 0
	expect := func(what string) {
		t.Helper()
		for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			mu.Lock()
			i := bytes.Index(out.Bytes()[mark:], []byte(what))
			if i >= 0 {
				mark += i + len(what)
			}
			mu.Unlock()
			if i >= 0 {
				return
			}
		}
		mu.Lock()
		tail := out.String()[max(mark-200, 0):]
		mu.Unlock()
		t.Fatalf("never saw %q after mark; output since:\n%q", what, tail)
	}
	send := func(s string) { f.WriteString(s); time.Sleep(300 * time.Millisecond) }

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
