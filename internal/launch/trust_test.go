package launch

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GuilhermeCaruso/rock-candy/internal/store"
)

// fakeAgents puts claude and codex on the PATH and gives each a settings file
// that the person already uses.
func fakeAgents(t *testing.T) (claude, codex string) {
	t.Helper()
	bin, conf := t.TempDir(), t.TempDir()
	for _, name := range []string{"claude", "codex"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(conf, "claude"))
	t.Setenv("CODEX_HOME", filepath.Join(conf, "codex"))
	claude, codex = claudeSettings(), codexConfig()
	write := func(path, text string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(claude, `{"theme": "dark", "permissions": {"additionalDirectories": ["/mine"], "allow": ["Bash(ls)"]}}`)
	write(claudeState(), `{"userID": 12345678901234567890, "projects": {"/mine": {"hasTrustDialogAccepted": true, "lastCost": 0.5}}}`)
	write(codex, "model = \"o3\"\n")
	return claude, codex
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTrustAddsOnlyRockCandyFoldersAndRemovesThem(t *testing.T) {
	claude, codex := fakeAgents(t)
	s := &store.Store{Root: t.TempDir()}
	repo := t.TempDir() + "/auth"
	if err := exec.Command("git", "init", "-q", repo).Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddProjects(repo, "", nil, nil); err != nil {
		t.Fatal(err)
	}
	w, err := s.AddWorkspace("One", "")
	if err != nil {
		t.Fatal(err)
	}
	agent := Agent{"codex", "Codex"}

	// Nothing changes before the person chooses.
	if err := Allow(s, agent, s.ScopeDir(w.ID), nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, codex); got != "model = \"o3\"\n" {
		t.Fatalf("codex config changed before trust was on:\n%s", got)
	}

	if err := EnableTrust(s); err != nil {
		t.Fatal(err)
	}
	got := read(t, claude)
	for _, want := range []string{`"/mine"`, `"Bash(ls)"`, `"dark"`, `"` + s.Root + `"`, `"` + repo + `"`} {
		if !strings.Contains(got, want) {
			t.Errorf("claude settings miss %s:\n%s", want, got)
		}
	}

	state := read(t, claudeState())
	for _, want := range []string{"12345678901234567890", `"lastCost": 0.5`, `"` + repo + `": {`, `"` + s.Root + `": {`} {
		if !strings.Contains(state, want) {
			t.Errorf("~/.claude.json misses %s:\n%s", want, state)
		}
	}
	if strings.Count(state, `"hasTrustDialogAccepted": true`) != 3 {
		t.Errorf("trusted folders in ~/.claude.json:\n%s", state)
	}

	// Each folder Codex opens in is trusted once.
	dir := s.ScopeDir(w.ID)
	for range 2 {
		if err := Allow(s, agent, dir, nil); err != nil {
			t.Fatal(err)
		}
	}
	if got := read(t, codex); strings.Count(got, `[projects."`+dir+`"]`) != 1 || !strings.HasPrefix(got, "model = \"o3\"\n") {
		t.Errorf("codex config:\n%s", got)
	}

	if err := DisableTrust(s); err != nil {
		t.Fatal(err)
	}
	got = read(t, claude)
	if strings.Contains(got, s.Root) || strings.Contains(got, repo) || !strings.Contains(got, `"/mine"`) || !strings.Contains(got, `"Bash(ls)"`) {
		t.Errorf("claude settings after turning off:\n%s", got)
	}
	if got := read(t, codex); got != "model = \"o3\"\n" {
		t.Errorf("codex config after turning off:\n%q", got)
	}
	// Only the folder that was already trusted stays trusted.
	if state := read(t, claudeState()); strings.Count(state, `"hasTrustDialogAccepted": true`) != 1 || !strings.Contains(state, "12345678901234567890") {
		t.Errorf("~/.claude.json after turning off:\n%s", state)
	}
}

func TestAgentOpensWithTrustOn(t *testing.T) {
	claude, _ := fakeAgents(t)
	s := &store.Store{Root: t.TempDir()}
	if err := s.SetTrust(true); err != nil {
		t.Fatal(err)
	}
	if _, err := Workspace(s, "", Agent{"claude", "Claude Code"}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, claude); !strings.Contains(got, s.Root) {
		t.Errorf("opening an agent did not allow the data folder:\n%s", got)
	}
}
