package store

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// taskFixture adds a first commit to the project and shares it with a second workspace.
func taskFixture(t *testing.T) (*Store, Task) {
	t.Helper()
	s, _ := fixture(t)
	p, err := s.Project("auth")
	must(t, err)
	put(t, filepath.Join(p.Path, "a.txt"), "one\n")
	run(t, "git", "-C", p.Path, "add", ".")
	run(t, "git", "-C", p.Path, "commit", "-qm", "first")
	run(t, "git", "-C", p.Path, "push", "-q", "origin", "HEAD:main")
	_, err = s.AddWorkspace("Two", "")
	must(t, err)
	must(t, s.Attach("two", "auth"))
	task, err := s.AddTask("one", "Limit loans", "Up to 3 per user", "https://example.com/card")
	must(t, err)
	return s, task
}

var none = strings.NewReader("")

func addProject(t *testing.T, s *Store, task Task) Task {
	t.Helper()
	must(t, s.AddTaskProject(task, "auth", none, io.Discard))
	task, err := s.Task("one", task.ID)
	must(t, err)
	return task
}

func TestTaskLifecycle(t *testing.T) {
	s, task := taskFixture(t)
	must(t, s.SetSetup("auth", `cp "$ROCK_CANDY_SOURCE/.env" .`))
	p, _ := s.Project("auth")
	put(t, filepath.Join(p.Path, ".env"), "X=1")
	put(t, filepath.Join(p.Path, ".git", "info", "exclude"), ".env\n")

	task = addProject(t, s, task)
	dir := s.Worktree(task, "auth")
	if branch, _ := git(dir, "branch", "--show-current"); branch != "task/limit-loans" {
		t.Errorf("branch = %q", branch)
	}
	if content(t, filepath.Join(dir, ".env")) != "X=1" {
		t.Error("setup did not run")
	}
	if found, err := s.Impacts(task); err != nil || len(found) != 0 {
		t.Errorf("impact before any change: %v, %v", found, err)
	}

	put(t, filepath.Join(dir, "a.txt"), "two\n")
	put(t, filepath.Join(dir, "new.txt"), "x")
	found, err := s.Impacts(task)
	must(t, err)
	if len(found) != 1 || found[0].Workspace.ID != "two" {
		t.Fatalf("impacts = %+v", found)
	}
	diff, err := s.Diff(task, "auth")
	must(t, err)
	if !strings.Contains(diff, "+two") || !strings.Contains(diff, "new.txt") {
		t.Errorf("diff = %s", diff)
	}

	// Unsaved work survives archiving; committed work survives in the branch.
	kept, err := s.ArchiveTask(task)
	must(t, err)
	if len(kept) != 1 || !exists(filepath.Join(dir, "new.txt")) {
		t.Errorf("kept = %v", kept)
	}
	if open, _ := s.Tasks("one"); len(open) != 0 {
		t.Errorf("still open: %v", open)
	}
	run(t, "git", "-C", dir, "add", ".")
	run(t, "git", "-C", dir, "commit", "-qm", "work")
	if !s.Changed(task, "auth") {
		t.Error("committed change was not noticed")
	}
	if kept, _ := s.ArchiveTask(task); len(kept) != 0 || exists(dir) {
		t.Errorf("clean worktree stayed: %v", kept)
	}
	must(t, s.PrepareTask(task, none, io.Discard))
	if content(t, filepath.Join(dir, "a.txt")) != "two\n" {
		t.Error("the branch was not reused")
	}
}

func TestKnowledgeStatusAndLimits(t *testing.T) {
	s, _ := taskFixture(t)
	c, w := ProjectScope("auth"), WorkspaceScope("one")
	p, _ := s.Project("auth")
	src, commit, done, err := s.Checkout(p)
	must(t, err)
	if content(t, filepath.Join(src, "a.txt")) != "one\n" {
		t.Error("wrong checkout")
	}
	done()
	if exists(src) {
		t.Error("temporary copy stayed")
	}

	dir := s.KnowledgeDir(c)
	put(t, filepath.Join(dir, "index.md"), "nothing here")
	put(t, filepath.Join(dir, "big.md"), strings.Repeat("x", MaxTopicBytes+1))
	err = s.FinishKnowledge(c, commit)
	if err == nil || !strings.Contains(err.Error(), "split or trim") || !strings.Contains(err.Error(), "does not mention big.md") {
		t.Errorf("err = %v", err)
	}
	put(t, filepath.Join(dir, "big.md"), "ok")
	put(t, filepath.Join(dir, "index.md"), "- big.md: when needed")
	must(t, s.FinishKnowledge(c, commit))
	if got := s.KnowledgeStatus(c); got != "current" {
		t.Errorf("status = %q", got)
	}
	put(t, filepath.Join(s.KnowledgeDir(w), "index.md"), "relations")
	must(t, s.FinishKnowledge(w, ""))
	if got := s.KnowledgeStatus(w); got != "current" {
		t.Errorf("workspace status = %q", got)
	}

	put(t, filepath.Join(p.Path, "a.txt"), "three\n")
	run(t, "git", "-C", p.Path, "commit", "-qam", "second")
	run(t, "git", "-C", p.Path, "push", "-q", "origin", "HEAD:main")
	if got := s.KnowledgeStatus(c); !strings.Contains(got, "1 commit(s) behind") {
		t.Errorf("status = %q", got)
	}
	_, commit, done, err = s.Checkout(p)
	must(t, err)
	done()
	must(t, s.FinishKnowledge(c, commit))
	if got := s.KnowledgeStatus(w); got != "outdated: auth" {
		t.Errorf("workspace status = %q", got)
	}
}

func TestInbox(t *testing.T) {
	s, task := taskFixture(t)
	if _, err := s.Suggest(strings.Repeat("x", MaxLearning+1), "global", ""); err == nil {
		t.Error("accepted a long learning")
	}
	if _, err := s.Suggest("x", "workspace:nope", ""); err == nil {
		t.Error("accepted a missing scope")
	}
	for range 2 { // the same learning twice is stored once
		n, err := s.Suggest("Use  tabs\nalways", "workspace:one", "one/limit-loans")
		must(t, err)
		must(t, s.Approve(n.ID, Global, n.Text))
	}
	if text, _ := s.Learnings(Global); text != "- Use tabs always" {
		t.Errorf("learnings = %q", text)
	}
	task = addProject(t, s, task)
	put(t, filepath.Join(s.Worktree(task, "auth"), "a.txt"), "two\n")
	found, err := s.Impacts(task)
	must(t, err)
	_, err = s.Signal(task, found[0])
	must(t, err)
	notices, err := s.Inbox()
	must(t, err)
	if len(notices) != 1 || notices[0].Workspace != "two" {
		t.Errorf("inbox = %+v", notices)
	}
	if err := s.Dismiss("../projects"); err == nil {
		t.Error("dismissed a path outside the inbox")
	}
}

func TestSharedFilesCannotConfigureTheAgent(t *testing.T) {
	a, _ := fixture(t)
	must(t, a.SetSetup("auth", "echo hi"))
	put(t, filepath.Join(a.ScopeDir("one"), ".claude", "settings.json"), "{}")
	put(t, filepath.Join(a.ScopeDir("one"), "AGENTS.md"), "x")
	file, _, err := a.Export("one", filepath.Join(t.TempDir(), "one.zip"))
	must(t, err)
	b := &Store{Root: filepath.Join(t.TempDir(), "b")}
	_, err = b.Import(file, "")
	must(t, err)
	for _, name := range []string{".claude", "AGENTS.md"} {
		if _, err := os.Stat(filepath.Join(b.ScopeDir("one"), name)); err == nil {
			t.Errorf("%s was shared", name)
		}
	}
	if p, err := b.Project("auth"); err != nil || p.Setup != "" {
		t.Errorf("setup was shared: %+v, %v", p, err)
	}
}
