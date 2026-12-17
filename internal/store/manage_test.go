package store

import (
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func refuses(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func TestRenameKeepsTheID(t *testing.T) {
	s, task := taskFixture(t)
	must(t, s.RenameWorkspace("one", "Books", "d"))
	must(t, s.RenameProject("auth", "Sign in"))
	must(t, s.EditTask("one", task.ID, "Other title", "", ""))
	w, err := s.Workspace("one")
	must(t, err)
	p, err := s.Project("auth")
	must(t, err)
	got, err := s.Task("one", task.ID)
	must(t, err)
	if w.Name != "Books" || len(w.Projects) != 1 || p.Name != "Sign in" || p.Path == "" || got.Title != "Other title" || got.Branch() != task.Branch() {
		t.Errorf("%+v %+v %+v", w, p, got)
	}
	refuses(t, s.RenameWorkspace("one", " ", ""), "enter a name")
}

func TestRemoveNeverHidesWork(t *testing.T) {
	s, task := taskFixture(t)
	task = addProject(t, s, task)
	file := filepath.Join(s.Worktree(task, "auth"), "new.txt")
	put(t, file, "x")

	refuses(t, s.RemoveWorkspace("one"), "open task")
	_, err := s.ArchiveTask(task)
	must(t, err)
	refuses(t, s.RemoveWorkspace("one"), "unsaved changes")
	must(t, s.ReopenTask("one", task.ID))
	refuses(t, s.RemoveProject("auth"), "is used in One")
	must(t, s.Detach("one", "auth"))
	must(t, s.Detach("two", "auth"))
	refuses(t, s.RemoveProject("auth"), "used in the task")
	if !exists(file) {
		t.Fatal("work was lost")
	}

	run(t, "git", "-C", filepath.Dir(file), "add", ".")
	run(t, "git", "-C", filepath.Dir(file), "commit", "-qm", "work")
	_, err = s.ArchiveTask(task)
	must(t, err)
	p, err := s.Project("auth")
	must(t, err)
	must(t, s.RemoveProject("auth"))
	if !exists(p.Path) {
		t.Error("the repository was deleted")
	}
	// A task whose project is gone can still be reopened.
	must(t, s.ReopenTask("one", task.ID))
	if got, _ := s.Task("one", task.ID); len(got.Projects) != 0 || got.Archived {
		t.Errorf("reopened = %+v", got)
	}
	_, err = s.ArchiveTask(task)
	must(t, err)
	must(t, s.RemoveWorkspace("one"))
	if l, _ := s.local(); len(l.Documents) != 0 || len(l.Projects) != 0 {
		t.Errorf("local = %+v", l)
	}
}

func TestRemovedCloneIsReused(t *testing.T) {
	s, _ := taskFixture(t)
	p, err := s.Project("auth")
	must(t, err)
	b := &Store{Root: t.TempDir()}
	clone := add(t, b, p.Remote, "")
	put(t, filepath.Join(clone.Path, "mine.txt"), "x")
	must(t, b.RemoveProject("auth"))
	if again := add(t, b, p.Remote, ""); !exists(filepath.Join(again.Path, "mine.txt")) {
		t.Error("the clone was replaced")
	}
}

func TestFetchRevealsAnOutdatedBase(t *testing.T) {
	s, _ := taskFixture(t)
	p, err := s.Project("auth")
	must(t, err)
	must(t, s.Fetch(nil, none, io.Discard))
	c := ProjectScope("auth")
	put(t, filepath.Join(s.KnowledgeDir(c), "index.md"), "x")
	commit, err := git(p.Path, "rev-parse", "origin/main")
	must(t, err)
	must(t, s.FinishKnowledge(c, commit))

	// Someone else pushes.
	other := filepath.Join(t.TempDir(), "other")
	run(t, "git", "clone", "-q", "-b", "main", p.Remote, other)
	put(t, filepath.Join(other, "b.txt"), "x")
	run(t, "git", "-C", other, "add", ".")
	run(t, "git", "-C", other, "commit", "-qm", "theirs")
	run(t, "git", "-C", other, "push", "-q", "origin", "main")
	if got := s.KnowledgeStatus(c); got != "current" {
		t.Errorf("before fetch: %q", got)
	}
	must(t, s.Fetch([]string{"auth"}, none, io.Discard))
	if got := s.KnowledgeStatus(c); !strings.HasPrefix(got, "outdated") {
		t.Errorf("after fetch: %q", got)
	}
}

func TestRemoveTask(t *testing.T) {
	s, task := taskFixture(t)
	p, err := s.Project("auth")
	must(t, err)
	hasBranch := func() bool {
		_, err := git(p.Path, "rev-parse", "--verify", "-q", "refs/heads/"+task.Branch())
		return err == nil
	}
	task = addProject(t, s, task)
	dir := s.Worktree(task, "auth")
	put(t, filepath.Join(dir, "new.txt"), "x")
	refuses(t, s.RemoveTask("one", task.ID), "unsaved changes")
	if !exists(filepath.Join(dir, "new.txt")) {
		t.Fatal("work was lost")
	}

	run(t, "git", "-C", dir, "add", ".")
	run(t, "git", "-C", dir, "commit", "-qm", "work")
	must(t, s.RemoveTask("one", task.ID))
	if exists(s.TaskDir(task)) || !hasBranch() {
		t.Error("the folder should go and the branch with work should stay")
	}
	if _, err := s.Task("one", task.ID); err == nil {
		t.Error("the task is still there")
	}

	run(t, "git", "-C", p.Path, "branch", "-D", task.Branch())
	task, err = s.AddTask("one", "Limit loans", "", "")
	must(t, err)
	addProject(t, s, task)
	must(t, s.RemoveTask("one", task.ID))
	if hasBranch() {
		t.Error("an empty branch stayed")
	}
}

func TestDocsAddUpAcrossScopes(t *testing.T) {
	s, _ := taskFixture(t)
	p, err := s.Project("auth")
	must(t, err)
	for _, f := range []string{"AGENTS.md", "handbook/a.md", "svc/guides/b.md", "other/c.md"} {
		put(t, filepath.Join(p.Path, f), "x")
	}
	refuses(t, s.SetDocs("", []string{"../outside"}), "inside the repository")
	must(t, s.SetDocs("", []string{" handbook/ ", "handbook"}))
	must(t, s.SetDocs("two", []string{"*/guides"}))

	find := func(workspace string) string {
		patterns, err := s.DocPatterns("auth", workspace)
		must(t, err)
		return strings.Join(FindDocs(p.Path, patterns), ",")
	}
	if got := find("one"); got != "AGENTS.md,handbook" {
		t.Errorf("one: %s", got)
	}
	if got := find("two"); got != "AGENTS.md,handbook,svc/guides" {
		t.Errorf("two: %s", got)
	}
	if got := find(""); got != "AGENTS.md,handbook,svc/guides" {
		t.Errorf("all: %s", got)
	}
	if list, _ := s.DocsList(""); strings.Join(list, ",") != "handbook" {
		t.Errorf("global list: %v", list)
	}
}
