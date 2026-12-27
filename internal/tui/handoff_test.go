package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/rock-candy-labs/rock-candy/internal/launch"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

func TestContinueWithAnotherAgent(t *testing.T) {
	bin := t.TempDir()
	install := func(name string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	install("claude")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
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
	if _, err := launch.Task(s, task, launch.Agents[0], launch.Mode{}); err != nil {
		t.Fatal(err)
	}
	c, err := s.AddConversation("one", "Design", "claude")
	if err != nil {
		t.Fatal(err)
	}
	record := func(dir, id string) {
		folder := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(dir, "-"))
		os.MkdirAll(folder, 0o700)
		os.WriteFile(filepath.Join(folder, id+".jsonl"), []byte(`{"type":"user","entrypoint":"cli","message":{"content":"hello"}}`+"\n"), 0o600)
	}
	record(s.TaskDir(task), "a")
	record(s.ScopeDir("one"), c.Session)

	m := New(s, Task("one", task.ID))
	see(t, m, "Resume the last conversation")
	see(t, m, "with the Claude Code conversation")
	press(m, "down", "enter")
	see(t, m, "No other agent installed")

	install("codex")
	m = New(s, Workspace("one"))
	press(m, "w")
	list, err := s.Conversations("one")
	if err != nil || len(list) != 2 {
		t.Fatalf("conversations = %+v, %v", list, err)
	}
	see(t, m, "Design (Codex)")

	// An agent that ends leaves a copy of its conversation.
	if err := os.Remove(filepath.Join(s.Root, "conversations", "one", c.ID+".md")); err != nil {
		t.Fatal(err)
	}
	key := conversationKey("one", c.ID)
	if _, err := agents.Start(key, "Design", exec.Command("sleep", "60"), 80, 24); err != nil {
		t.Fatal(err)
	}
	agents.CloseAll()
	if _, err := os.Stat(s.ConversationCopy("one", c.ID)); err != nil {
		t.Error("no copy after closing:", err)
	}
}

func TestRegisterAnAgent(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "mine"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	s := &store.Store{Root: t.TempDir()}
	m := New(s, Home)
	press(m, "b")
	see(t, m, "None yet. Press n to add one.")
	see(t, m, "Grok Build")
	press(m, "n", "My Agent", "tab", "mine {prompt}", "tab", "tab", "enter")
	see(t, m, "ready · mine {prompt}")
	if _, err := launch.FindAgent(s, "my-agent"); err != nil {
		t.Fatal(err)
	}
	press(m, "d", "enter")
	see(t, m, "None yet. Press n to add one.")
}
