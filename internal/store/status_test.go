package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStatusFollowsTheWork(t *testing.T) {
	s, task := taskFixture(t)
	state := func() string { t.Helper(); return s.Status(task).State }
	if got := state(); got != "new" {
		t.Errorf("new task: %q", got)
	}
	put(t, filepath.Join(s.TaskDir(task), "plan.md"), "plan")
	if got := state(); got != "planned" {
		t.Errorf("with a plan: %q", got)
	}
	task = addProject(t, s, task)
	dir := s.Worktree(task, "auth")
	put(t, filepath.Join(dir, "a.txt"), "two\n")
	if got := state(); got != "in progress" {
		t.Errorf("uncommitted: %q", got)
	}
	run(t, "git", "-C", dir, "commit", "-qam", "work")
	if got := state(); got != "commits not pushed" {
		t.Errorf("committed: %q", got)
	}
	run(t, "git", "-C", dir, "push", "-q", "origin", task.Branch())
	if got := state(); got != "pushed" {
		t.Errorf("pushed: %q", got)
	}

	other, err := s.AddTask("one", "Older", "", "")
	must(t, err)
	old := time.Now().Add(-48 * time.Hour)
	must(t, os.Chtimes(s.taskFile("one", other.ID), old, old))
	recent, err := s.RecentTasks("")
	must(t, err)
	if len(recent) != 2 || recent[0].ID != task.ID || Ago(recent[1].Status.Activity) != "2d ago" {
		t.Errorf("recent = %v, %v", recent, Ago(recent[1].Status.Activity))
	}
}
