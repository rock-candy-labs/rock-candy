package launch

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/GuilhermeCaruso/rock-candy/internal/store"
)

func TestClaudeConversationStartsThenContinues(t *testing.T) {
	claude, _ := fakeAgents(t)
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	c, err := s.AddConversation("one", "Design", "claude")
	if err != nil {
		t.Fatal(err)
	}
	cmd, _, err := OpenConversation(s, "one", c)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.Index(cmd.Args, "--session-id"); i < 0 || cmd.Args[i+1] != c.Session {
		t.Fatalf("first open: %q", cmd.Args)
	}
	// Claude keeps the conversation once it has started.
	history := filepath.Join(filepath.Dir(claude), "projects", "-x", c.Session+".jsonl")
	os.MkdirAll(filepath.Dir(history), 0o700)
	os.WriteFile(history, []byte("{}\n"), 0o600)
	cmd, _, err = OpenConversation(s, "one", c)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.Index(cmd.Args, "--resume"); i < 0 || cmd.Args[i+1] != c.Session {
		t.Errorf("second open: %q", cmd.Args)
	}
}

func TestCodexConversationIsFoundInItsSessions(t *testing.T) {
	_, codex := fakeAgents(t)
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	dir := s.ScopeDir("one")
	c, err := s.AddConversation("one", "Sync", "codex")
	if err != nil {
		t.Fatal(err)
	}
	cmd, c, err := OpenConversation(s, "one", c)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(cmd.Args, "resume") || c.Session != "" {
		t.Fatalf("a new conversation resumed: %q", cmd.Args)
	}

	day := filepath.Join(filepath.Dir(codex), "sessions", "2026", "12", "18")
	os.MkdirAll(day, 0o700)
	write := func(start time.Time, id, cwd string) {
		name := "rollout-" + start.Format("2006-01-02T15-04-05") + "-" + id + ".jsonl"
		os.WriteFile(filepath.Join(day, name), []byte(`{"type":"session_meta","payload":{"id":"`+id+`","cwd":"`+cwd+`"}}`+"\n"), 0o600)
	}
	before := c.Created.Add(-time.Hour)
	write(before, "11111111-1111-4111-8111-111111111111", dir)                          // an older one here
	write(c.Created.Add(time.Second), "22222222-2222-4222-8222-222222222222", "/other") // another folder
	write(c.Created.Add(2*time.Second), "33333333-3333-4333-8333-333333333333", dir)    // this one
	write(c.Created.Add(3*time.Second), "44444444-4444-4444-8444-444444444444", dir)    // a later one

	cmd, c, err = OpenConversation(s, "one", c)
	if err != nil {
		t.Fatal(err)
	}
	if want := "33333333-3333-4333-8333-333333333333"; c.Session != want || !slices.Contains(cmd.Args, want) {
		t.Errorf("found %q, args %q", c.Session, cmd.Args)
	}
}

func TestEditorPrefersItsOwnVariable(t *testing.T) {
	t.Setenv("ROCK_CANDY_EDITOR", "mine --wait")
	t.Setenv("VISUAL", "theirs")
	t.Setenv("EDITOR", "other")
	cmd, err := Editor("a.md")
	if err != nil {
		t.Fatal(err)
	}
	if got := cmd.Args[2]; got != `mine --wait "$@"` {
		t.Errorf("command = %q", got)
	}
	t.Setenv("ROCK_CANDY_EDITOR", "")
	if cmd, _ := Editor("a.md"); cmd.Args[2] != `theirs "$@"` {
		t.Errorf("without it: %q", cmd.Args[2])
	}
}
