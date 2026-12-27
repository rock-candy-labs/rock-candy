package launch

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rock-candy-labs/rock-candy/internal/store"
)

func TestWordsSplitsLikeAShellWithoutRunningOne(t *testing.T) {
	home, _ := os.UserHomeDir()
	got, err := words(`~/bin/x --a "two words" 'it''s' b\ c "" $HOME;`)
	want := []string{filepath.Join(home, "bin/x"), "--a", "two words", "its", "b c", "", "$HOME;"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("words = %q, %v", got, err)
	}
	if _, err := words(`x "open`); err == nil {
		t.Error("accepted an open quote")
	}
}

// putOnPath installs fake agents.
func putOnPath(t *testing.T, names ...string) {
	t.Helper()
	bin := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestKnownAgentsOpenAndResumeATask(t *testing.T) {
	const ask = "Execute this task."
	for id, want := range map[string]struct{ open, resume []string }{
		"claude":   {[]string{"claude", ask}, []string{"claude", "--continue"}},
		"codex":    {[]string{"codex", ask}, []string{"codex", "resume", "--last"}},
		"grok":     {[]string{"grok", ask}, []string{"grok", "--continue"}},
		"opencode": {[]string{"opencode", "--prompt", ask}, []string{"opencode", "--continue"}},
		"agy":      {[]string{"agy", "--prompt-interactive", ask}, []string{"agy", "--continue"}},
		"gemini":   {[]string{"gemini", "--prompt-interactive", ask}, []string{"gemini", "--resume", "latest"}},
	} {
		t.Run(id, func(t *testing.T) {
			putOnPath(t, id)
			s, task := handoffTask(t)
			a, err := FindAgent(s, "")
			if err != nil || a.ID != id {
				t.Fatalf("found %v, %v", a, err)
			}
			mode, _ := FindMode("execute")
			cmd, err := Task(s, task, a, mode)
			if err != nil {
				t.Fatal(err)
			}
			for i, w := range want.open {
				if !strings.HasPrefix(cmd.Args[i], w) {
					t.Errorf("open: %q", cmd.Args)
				}
			}
			if cmd, err = Resume(s, task, a); err != nil || !slices.Equal(cmd.Args[:len(want.resume)], want.resume) {
				t.Errorf("resume: %q, %v", cmd.Args, err)
			}
			context, _ := os.ReadFile(filepath.Join(s.TaskDir(task), "AGENTS.md"))
			if notes := strings.Contains(string(context), "handoff-"+id+".md"); notes == (id == "claude") {
				t.Errorf("asks for notes: %v", notes)
			}
			if _, err := os.Stat(filepath.Join(s.TaskDir(task), "GEMINI.md")); (err == nil) != (id == "gemini") {
				t.Errorf("GEMINI.md: %v", err)
			}
		})
	}
}

func TestRegisteredAgent(t *testing.T) {
	putOnPath(t, "mine", "plain")
	s, task := handoffTask(t)
	for _, bad := range []store.Agent{
		{Name: "Codex", Command: "x"}, {Name: "", Command: "x"}, {Name: "A"},
		{Name: "A", Command: `x "`}, {Name: "A", Command: "{prompt}"}, {Name: "A", Command: "x", Folders: "--add-dir"},
	} {
		if _, err := SaveAgent(s, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	saved, err := SaveAgent(s, store.Agent{Name: "My Agent", Command: "mine --ask {prompt} --fast", Resume: "mine back", Folders: "--dir={dir}"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SaveAgent(s, store.Agent{Name: "my agent", Command: "x"}); err == nil {
		t.Error("accepted the same name twice")
	}
	a, err := FindAgent(s, "my-agent")
	if err != nil {
		t.Fatal(err)
	}
	mode, _ := FindMode("plan")
	cmd, err := Task(s, task, a, mode)
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Args[0] != "mine" || cmd.Args[1] != "--ask" || cmd.Args[3] != "--fast" || !strings.HasPrefix(cmd.Args[4], "--dir="+s.Root) ||
		!strings.Contains(cmd.Args[2], "Read AGENTS.md") || !strings.Contains(cmd.Args[2], "Plan this task") {
		t.Errorf("open: %q", cmd.Args)
	}
	if cmd, err = Resume(s, task, a); err != nil || !slices.Equal(cmd.Args[:2], []string{"mine", "back"}) || strings.Contains(strings.Join(cmd.Args, " "), "AGENTS.md") {
		t.Errorf("resume: %q, %v", cmd.Args, err)
	}

	// Without {prompt} the request waits in the context.
	saved.Command, saved.Resume, saved.Folders = "plain", "", ""
	if _, err := SaveAgent(s, saved); err != nil {
		t.Fatal(err)
	}
	if cmd, err = Task(s, task, a, mode); err != nil || len(cmd.Args) != 1 {
		t.Errorf("plain: %q, %v", cmd.Args, err)
	}
	if text, _ := os.ReadFile(filepath.Join(s.TaskDir(task), "AGENTS.md")); !strings.Contains(string(text), "Plan this task") {
		t.Error("the request is not in the context")
	}
	if CanResume(s, a) {
		t.Error("offers to resume without a command")
	}
	if err := s.RemoveAgent("my-agent"); err != nil {
		t.Fatal(err)
	}
	if _, err := FindAgent(s, "my-agent"); err == nil {
		t.Error("still found")
	}
}

func TestNotesGoFromAnyAgentToAnother(t *testing.T) {
	putOnPath(t, "claude", "codex", "opencode")
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	s, task := handoffTask(t)
	claude, codex, opencode := Agents[0], Agents[1], Agents[3]
	record(t, s.TaskDir(task), "a", claudeLines, time.Hour)
	if _, err := ContinueTask(s, task, codex); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.TaskDir(task), "handoff-codex.md"), []byte("done: login"), 0o600); err != nil {
		t.Fatal(err)
	}
	if had := TaskAgents(s, task); !slices.Equal(had, []Agent{codex, claude}) {
		t.Fatalf("agents = %v", had)
	}
	cmd, err := ContinueTask(s, task, opencode)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cmd.Args[2], "It is in handoff-codex.md") || !strings.Contains(cmd.Args[2], "before it is in conversation.md") {
		t.Errorf("request: %q", cmd.Args[2])
	}
	if _, err := ContinueTask(s, task, claude); err != nil { // and back to the first
		t.Error(err)
	}
}

func TestConversationWithoutASessionStartsFromItsNotes(t *testing.T) {
	putOnPath(t, "opencode", "grok")
	s, _ := handoffTask(t)
	c, err := s.AddConversation("one", "Design", "opencode")
	if err != nil {
		t.Fatal(err)
	}
	cmd, c, err := OpenConversation(s, "one", c)
	if err != nil || slices.Contains(cmd.Args, "--prompt") {
		t.Fatalf("first open: %q, %v", cmd.Args, err)
	}
	notes := s.ConversationCopy("one", c.ID)
	if text, _ := os.ReadFile(filepath.Join(s.ScopeDir("one"), "AGENTS.md")); !strings.Contains(string(text), notes) {
		t.Error("the agent is not told where the notes go")
	}
	if err := os.WriteFile(notes, []byte("decided: blue"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cmd, c, err = OpenConversation(s, "one", c); err != nil || !strings.Contains(strings.Join(cmd.Args, " "), notes) {
		t.Errorf("second open: %q, %v", cmd.Args, err)
	}

	next, err := ContinueConversation(s, "one", c, Agent{"grok", "Grok Build"})
	if err != nil {
		t.Fatal(err)
	}
	cmd, next, err = OpenConversation(s, "one", next)
	if err != nil || cmd.Args[1] != "--session-id" || cmd.Args[2] != next.Session || !strings.Contains(cmd.Args[3], s.ConversationStart("one", next.ID)) {
		t.Fatalf("grok: %q, %v", cmd.Args, err)
	}
	session := filepath.Join(os.Getenv("GROK_HOME"), "sessions", "x", next.Session)
	os.MkdirAll(session, 0o700)
	os.WriteFile(filepath.Join(session, "summary.json"), []byte("{}"), 0o600)
	if cmd, _, err = OpenConversation(s, "one", next); err != nil || !slices.Equal(cmd.Args, []string{"grok", "--resume", next.Session}) {
		t.Errorf("grok again: %q, %v", cmd.Args, err)
	}
}
