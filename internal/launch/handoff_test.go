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

const claudeLines = `{"type":"mode"}
{"type":"user","entrypoint":"cli","message":{"content":"Fix the login <system-reminder>hidden reminder</system-reminder>"}}
{"type":"user","isMeta":true,"message":{"content":"hidden meta"}}
{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"hidden thought"}]}}
{"type":"assistant","message":{"content":[{"type":"text","text":"Looking at it."}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"1","name":"Bash","input":{"command":"go test ./...\necho done"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"1","content":"hidden output"}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"2","name":"Edit","input":{"file_path":"/x/login.go","old_string":"hidden old"}}]}}
{"type":"attachment","attachment":{"type":"queued_command","origin":{"kind":"human"},"prompt":"And the logout"}}
{"type":"attachment","attachment":{"type":"queued_command","origin":{"kind":"task-notification"},"prompt":"hidden notice"}}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"3","name":"AskUserQuestion","input":{"questions":[]}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"3","content":"Keep sessions? Yes"}]}}
{"type":"user","isCompactSummary":true,"message":{"content":"hidden summary"}}
{"type":"user","message":{"content":"<command-message>review</command-message><command-name>/review</command-name><command-args>fast</command-args>"}}
{"type":"user","message":{"content":[{"type":"image"},{"type":"text","text":"like this"}]}}
{"type":"assistant","message":{"content":[{"type":"text","te`

func TestClaudeTranscriptKeepsWhatWasSaidAndDone(t *testing.T) {
	turns, err := readClaude(strings.NewReader(claudeLines))
	if err != nil {
		t.Fatal(err)
	}
	got := renderTranscript(Agents[0], turns)
	_, got, _ = strings.Cut(got, "output.\n")
	want := `
## Person

Fix the login

## Agent

Looking at it.

- ran go test ./... ...
- changed /x/login.go

## Person

And the logout

Keep sessions? Yes

/review fast

(image, not kept)

like this
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// record writes a Claude Code record of a conversation in dir.
func record(t *testing.T, dir, session, lines string, age time.Duration) string {
	t.Helper()
	path := filepath.Join(claudeDir(), "projects", notAlphanumeric.ReplaceAllString(dir, "-"), session+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-age)
	os.Chtimes(path, when, when)
	return path
}

func handoffTask(t *testing.T) (*store.Store, store.Task) {
	t.Helper()
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	task, err := s.AddTask("one", "Login", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(s.TaskDir(task), 0o700); err != nil {
		t.Fatal(err)
	}
	return s, task
}

func TestTaskGoesToAnotherAgentWithoutTheFirst(t *testing.T) {
	fakeAgents(t)
	s, task := handoffTask(t)
	claudeAgent, codex := Agents[0], Agents[1]
	if _, err := Task(s, task, claudeAgent, Mode{}); err != nil {
		t.Fatal(err)
	}
	if len(TaskAgents(s, task)) > 0 {
		t.Fatal("offers a conversation before there is one")
	}
	dir := s.TaskDir(task)
	record(t, dir, "old", `{"type":"user","entrypoint":"cli","message":{"content":"older"}}`, time.Hour)
	session := record(t, dir, "talk", claudeLines, time.Minute)
	record(t, dir, "impact", `{"type":"user","entrypoint":"sdk-cli","message":{"content":"analysis"}}`, 0)

	// Claude Code left the machine; its records did not.
	bin := strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))[0]
	if err := os.Remove(filepath.Join(bin, "claude")); err != nil {
		t.Fatal(err)
	}
	cmd, err := ContinueTask(s, task, codex)
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Args[0] != "codex" || cmd.Dir != dir || !strings.Contains(cmd.Args[1], "conversation.md") {
		t.Errorf("command %q in %s", cmd.Args, cmd.Dir)
	}
	copied := filepath.Join(dir, "conversation.md")
	if text, _ := os.ReadFile(copied); !strings.Contains(string(text), "Fix the login") || strings.Contains(string(text), "analysis") {
		t.Errorf("conversation.md:\n%s", text)
	}
	if a, _ := LastAgent(s, task); a != codex {
		t.Errorf("last agent = %v", a)
	}

	// If Codex could not start, the same choice still works, even from the copy.
	if err := os.RemoveAll(filepath.Dir(session)); err != nil {
		t.Fatal(err)
	}
	if err := SaveTask(s, task); err != nil { // Codex closing leaves the copy alone
		t.Fatal(err)
	}
	if had := TaskAgents(s, task); len(had) != 1 || had[0] != claudeAgent {
		t.Errorf("agents = %v", had)
	}
	if _, err := ContinueTask(s, task, codex); err != nil {
		t.Error(err)
	}
}

func TestEmptyConversationKeepsThePreviousCopy(t *testing.T) {
	fakeAgents(t)
	s, task := handoffTask(t)
	if _, err := Task(s, task, Agents[0], Mode{}); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(s.TaskDir(task), "conversation.md")
	record(t, s.TaskDir(task), "a", claudeLines, time.Minute)
	if err := SaveTask(s, task); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(copied)
	record(t, s.TaskDir(task), "b", `{"type":"user","entrypoint":"cli","isMeta":true,"message":{"content":"x"}}`, 0)
	if err := SaveTask(s, task); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(copied); len(before) == 0 || string(after) != string(before) {
		t.Errorf("copy changed to %q", after)
	}
}

func TestConversationGoesToAnotherAgent(t *testing.T) {
	_, codexConf := fakeAgents(t)
	s, _ := handoffTask(t)
	c, err := s.AddConversation("one", "Design", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ConversationSource(s, "one", c); ok {
		t.Fatal("offers a conversation before there is one")
	}
	record(t, s.ScopeDir("one"), c.Session, claudeLines, 0)
	next, err := ContinueConversation(s, "one", c, Agents[1])
	if err != nil {
		t.Fatal(err)
	}
	if next.Name != "Design (Codex)" || next.Agent != "codex" {
		t.Errorf("next = %+v", next)
	}
	start := s.ConversationStart("one", next.ID)
	cmd, next, err := OpenConversation(s, "one", next)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cmd.Args[1], start) || !slices.Contains(cmd.Args, filepath.Dir(start)) {
		t.Errorf("first open: %q", cmd.Args)
	}

	// Once Codex has the conversation, it continues it without asking again.
	id := "33333333-3333-4333-8333-333333333333"
	at := next.Created.Add(time.Second)
	day := filepath.Join(filepath.Dir(codexConf), "sessions", "2026", "12", "18")
	os.MkdirAll(day, 0o700)
	os.WriteFile(filepath.Join(day, "rollout-"+at.Format("2006-01-02T15-04-05")+"-"+id+".jsonl"),
		[]byte(`{"payload":{"cwd":"`+s.ScopeDir("one")+`"}}`+"\n"), 0o600)
	if cmd, _, err = OpenConversation(s, "one", next); err != nil {
		t.Fatal(err)
	}
	if cmd.Args[1] != "resume" || cmd.Args[2] != id || strings.Contains(strings.Join(cmd.Args, " "), "Continue a conversation") {
		t.Errorf("second open: %q", cmd.Args)
	}

	if err := s.RemoveConversation("one", next.ID); err != nil {
		t.Fatal(err)
	}
	if isFile(start) || !isFile(s.ConversationCopy("one", c.ID)) {
		t.Error("removing one should delete its own copy only")
	}
}
