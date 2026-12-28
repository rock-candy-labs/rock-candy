package launch

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rock-candy-labs/rock-candy/internal/store"
)

func file(t *testing.T, name, content string) *string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return &path
}

func TestScriptReceivesValuesUntouched(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	tool, err := s.AddTool(store.NewTool{Name: "Echo", Params: []string{"a", " ", "b"}, Script: file(t, "x.sh", `printf '%s|' "$@"`)})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := Script(tool, []string{"$(id); x", "--flag"})
	if err != nil {
		t.Fatal(err)
	}
	if out, err := cmd.Output(); err != nil || string(out) != "$(id); x|--flag|" {
		t.Errorf("output = %q, %v", out, err)
	}
	if _, err := Script(tool, []string{"one"}); err == nil {
		t.Error("ran with a missing value")
	}
}

func TestAgentGetsPromptAndProjects(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	tool, err := s.AddTool(store.NewTool{
		Workspace: "one", Name: "Fix", Params: []string{"File"}, ChangesData: true,
		Prompt: file(t, "p.md", "x"), Script: file(t, "x.py", "x"),
	})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := WithAgent(s, "one", tool, Agents[0], []string{"data.csv"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{tool.PromptPath(), "python3 " + tool.ScriptPath(), "File: data.csv", "confirmation"} {
		if !strings.Contains(cmd.Args[1], want) {
			t.Errorf("prompt lacks %q:\n%s", want, cmd.Args[1])
		}
	}
	if cmd.Dir != s.ScopeDir("one") {
		t.Errorf("Dir = %s", cmd.Dir)
	}
}

func TestGlobalAndWorkspaceTools(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	for _, ws := range []string{"", "one"} {
		if _, err := s.AddTool(store.NewTool{Workspace: ws, Name: "Same", Script: new(string)}); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.Tool("one", "same"); err != nil || got.Workspace != "one" {
		t.Errorf("Tool = %+v, %v", got, err)
	}
	if err := s.RemoveTool("one", "same"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Tool("one", "same"); err != nil || got.Workspace != "" {
		t.Errorf("after removal: %+v, %v", got, err)
	}
	missing := "/nope.sh"
	if _, err := s.AddTool(store.NewTool{Name: "Bad", Script: &missing}); err == nil {
		t.Error("accepted a missing script")
	}
	if tools, _ := s.Tools(""); slices.ContainsFunc(tools, func(t store.Tool) bool { return t.ID == "bad" }) {
		t.Error("left a broken tool behind")
	}
}

func TestReadLineLeavesTheRest(t *testing.T) {
	in := strings.NewReader("s\nrest")
	if line := ReadLine(in); line != "s" || in.Len() != 4 {
		t.Errorf("line = %q, left = %d", line, in.Len())
	}
}

func TestContextCarriesRulesAndPointsToTheRest(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	repo := filepath.Join(t.TempDir(), "auth")
	if err := exec.Command("git", "init", "-q", repo).Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddProject(repo, "", strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"One", "Two"} {
		if _, err := s.AddWorkspace(name, ""); err != nil {
			t.Fatal(err)
		}
		if err := s.Attach(name, "auth"); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(s.ScopeDir(""), "instructions.md"), "# Start\nGLOBAL")
	write(filepath.Join(s.ScopeDir("one"), "instructions.md"), "# Start\nLOCAL")
	write(s.LearningsFile(store.ProjectScope("auth")), "- PROJECT RULE")
	write(filepath.Join(s.KnowledgeDir(store.ProjectScope("auth")), "index.md"), "INDEX BODY")
	write(filepath.Join(s.KnowledgeDir(store.WorkspaceScope("one")), "index.md"), "RELATIONS")
	write(filepath.Join(repo, "handbook", "x.md"), "x")
	if err := s.SetDocs("one", []string{"handbook"}); err != nil {
		t.Fatal(err)
	}

	task := store.Task{ID: "t", Workspace: "one", Title: "T", Description: "FREE TEXT", Projects: []string{"auth"}}
	if err := os.MkdirAll(s.Worktree(task, "auth"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(s.Worktree(task, "auth"), "handbook", "x.md"), "x")
	text, err := Context(s, "one", &task)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"FREE TEXT", "project suggest <git address> --workspace one", `project suggest --new "<name>" --workspace one`, "docs: ./auth/handbook", "./auth (worktree", "also used by: Two", "RELATIONS", "PROJECT RULE", "knowledge/index.md", "--from one/t"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Index(text, "GLOBAL") > strings.Index(text, "LOCAL") || !strings.Contains(text, "GLOBAL") {
		t.Error("global instructions should come first")
	}
	if strings.Contains(text, "INDEX BODY") {
		t.Error("the project's index should be linked, not included")
	}
	// Without a task, a project's learnings are linked, not included.
	for _, workspace := range []string{"one", ""} {
		text, err := Context(s, workspace, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text, s.LearningsFile(store.ProjectScope("auth"))) || strings.Contains(text, "PROJECT RULE") {
			t.Errorf("workspace %q:\n%s", workspace, text)
		}
	}
}

func TestWorkspaceBaseCanUseRepositoryDocs(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	repo := filepath.Join(t.TempDir(), "auth")
	if err := exec.Command("git", "init", "-q", repo).Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddProject(repo, "", strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Attach("one", "auth"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := BuildKnowledge(s, store.WorkspaceScope("one"), Agents[0]); err == nil || !strings.Contains(err.Error(), "no documentation") {
		t.Errorf("err = %v", err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "knowledge"), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd, _, err := BuildKnowledge(s, store.WorkspaceScope("one"), Agents[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cmd.Args[1], "docs "+filepath.Join(repo, "knowledge")) {
		t.Errorf("prompt:\n%s", cmd.Args[1])
	}
}

func TestResumeUsesTheLastAgent(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	task, err := s.AddTask("one", "Limit loans", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := LastAgent(s, task); ok {
		t.Fatal("nothing ran yet")
	}
	for _, a := range []Agent{{"claude", "Claude Code"}, {"codex", "Codex"}} {
		if _, err := Task(s, task, a, Mode{}); err != nil {
			t.Fatal(err)
		}
		cmd, err := Resume(s, task, a)
		if err != nil {
			t.Fatal(err)
		}
		args := strings.Join(cmd.Args, " ")
		want := map[string]string{"claude": "claude --continue --add-dir", "codex": "codex resume --last --add-dir"}[a.ID]
		if !strings.HasPrefix(args, want) || cmd.Dir != s.TaskDir(task) {
			t.Errorf("%s: %s in %s", a.ID, args, cmd.Dir)
		}
	}
}

func TestContextOfAProjectWithoutGit(t *testing.T) {
	s := &store.Store{Root: filepath.Join(t.TempDir(), "home")}
	dir := filepath.Join(t.TempDir(), "proto")
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	p, err := s.AddProject(dir, "", strings.NewReader(""), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Attach("one", "proto"); err != nil {
		t.Fatal(err)
	}
	var task store.Task
	for _, title := range []string{"First", "Second"} {
		added, err := s.AddTask("one", title, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AddTaskProject(added, "proto", strings.NewReader(""), io.Discard); err != nil {
			t.Fatal(err)
		}
		if task, err = s.Task("one", added.ID); err != nil {
			t.Fatal(err)
		}
	}
	text, err := Context(s, "one", &task)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{p.Path + " (not versioned", "no worktree or branch", `same files: "First"`, "docs: " + filepath.Join(p.Path, "docs")} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "./proto") {
		t.Errorf("points to a worktree that does not exist:\n%s", text)
	}
	cmd, err := Task(s, task, Agents[0], Mode{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(cmd.Args, p.Path) {
		t.Errorf("the agent has no access to the folder: %v", cmd.Args)
	}
	if text, err := Context(s, "", nil); err != nil || !strings.Contains(text, "(not versioned)") {
		t.Errorf("global context: %v\n%s", err, text)
	}
	if err := os.RemoveAll(filepath.Join(dir, "docs")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := BuildKnowledge(s, store.WorkspaceScope("one"), Agents[0]); err != nil {
		t.Errorf("a project without git holds back the workspace's base: %v", err)
	}
}
