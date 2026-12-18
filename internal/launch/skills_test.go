package launch

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/GuilhermeCaruso/rock-candy/internal/store"
)

func TestToolsWithPromptBecomeSkills(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	prompt := filepath.Join(t.TempDir(), "p.md")
	os.WriteFile(prompt, []byte("Check the loan limits.\n"), 0o600)
	if _, err := s.AddTool(store.NewTool{Workspace: "one", Name: "Loan check", When: "when limits look wrong",
		Params: []string{"user"}, ChangesData: true, Prompt: &prompt}); err != nil {
		t.Fatal(err)
	}
	script := ""
	if _, err := s.AddTool(store.NewTool{Workspace: "one", Name: "Only script", Script: &script}); err != nil {
		t.Fatal(err)
	}
	dir := s.ScopeDir("one")
	mine := filepath.Join(dir, ".claude", "skills", "mine")
	os.MkdirAll(mine, 0o700)
	os.WriteFile(filepath.Join(mine, "SKILL.md"), []byte("mine"), 0o600)

	if err := writeSkills(s, "one", dir); err != nil {
		t.Fatal(err)
	}
	for _, folder := range skillFolders {
		data, err := os.ReadFile(filepath.Join(dir, folder, "loan-check", "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"name: loan-check", "description: when limits look wrong", "Parameters: user", "wait for my confirmation", "Check the loan limits."} {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s misses %q:\n%s", folder, want, data)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, folder, "only-script")); err == nil {
			t.Error("a tool without a prompt became a skill")
		}
	}

	// A tool that goes away takes its skill along; the person's own stays.
	if err := s.RemoveTool("one", "loan-check"); err != nil {
		t.Fatal(err)
	}
	if err := writeSkills(s, "one", dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", "loan-check")); err == nil {
		t.Error("the removed tool's skill stayed")
	}
	if data, _ := os.ReadFile(filepath.Join(mine, "SKILL.md")); string(data) != "mine" {
		t.Error("the person's skill changed")
	}
}

func TestAgentSkillsAreListedAndRun(t *testing.T) {
	claude, _ := fakeAgents(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	skills := filepath.Join(filepath.Dir(claude), "skills")
	write := func(path, text string) {
		os.MkdirAll(filepath.Dir(path), 0o700)
		os.WriteFile(path, []byte(text), 0o600)
	}
	write(filepath.Join(skills, "review", "SKILL.md"), "---\ndescription: Reviews a change\nargument-hint: \"[pr]\"\n---\nbody")
	write(filepath.Join(skills, "hidden", "SKILL.md"), "---\nuser-invocable: false\n---\n")
	write(filepath.Join(home, ".agents", "skills", "deploy", "SKILL.md"), "---\nname: deploy\n---\n")

	got := AgentSkills()
	var names []string
	for _, k := range got {
		names = append(names, k.Agent.ID+":"+k.Name)
	}
	if !slices.Equal(names, []string{"codex:deploy", "claude:review"}) {
		t.Fatalf("skills = %v", names)
	}
	if got[1].Hint != "[pr]" || got[1].Description != "Reviews a change" {
		t.Errorf("review = %+v", got[1])
	}

	s := &store.Store{Root: t.TempDir()}
	for i, c := range [][2]string{{"", "$deploy"}, {" 42 ", "/review 42"}} {
		args, want := c[0], c[1]
		cmd, err := RunSkill(s, "", got[i], args, "")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(cmd.Args, want) {
			t.Errorf("args = %q, want %q", cmd.Args, want)
		}
	}
	cmd, err := RunSkill(s, "", got[1], "", "abc") // Claude Code takes the session id
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.Index(cmd.Args, "--session-id"); i < 0 || cmd.Args[i+1] != "abc" {
		t.Errorf("args = %q, want the session id", cmd.Args)
	}
	if cmd, _ := RunSkill(s, "", got[0], "", "abc"); slices.Contains(cmd.Args, "--session-id") {
		t.Errorf("codex args = %q", cmd.Args)
	}
}
