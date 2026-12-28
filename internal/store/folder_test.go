package store

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// folderFixture has a workspace with one project without git, and a task on it.
func folderFixture(t *testing.T) (*Store, Project, Task) {
	t.Helper()
	s := &Store{Root: filepath.Join(t.TempDir(), "home")}
	dir := filepath.Join(t.TempDir(), "proto")
	put(t, filepath.Join(dir, "a.txt"), "one\n")
	added, err := s.AddProjects(dir, "", none, io.Discard)
	must(t, err)
	if len(added) != 1 || !added[0].Unversioned() || added[0].Path != dir {
		t.Fatalf("added = %+v", added)
	}
	for _, name := range []string{"One", "Two"} {
		_, err = s.AddWorkspace(name, "")
		must(t, err)
		must(t, s.Attach(name, "proto"))
	}
	return s, added[0], folderTask(t, s, "First")
}

func folderTask(t *testing.T, s *Store, title string) Task {
	t.Helper()
	task, err := s.AddTask("one", title, "", "")
	must(t, err)
	must(t, s.AddTaskProject(task, "proto", none, io.Discard))
	task, err = s.Task("one", task.ID)
	must(t, err)
	return task
}

func commitAll(t *testing.T, dir string) {
	t.Helper()
	run(t, "git", "-C", dir, "add", ".")
	run(t, "git", "-C", dir, "commit", "-qm", "work")
}

func TestTaskWithoutGitWorksInTheFolder(t *testing.T) {
	s, p, task := folderFixture(t)
	must(t, s.SetSetup("proto", "touch setup-ran"))
	must(t, s.PrepareTask(task, none, io.Discard))
	if !s.InPlace(task, "proto") || exists(s.Worktree(task, "proto")) || exists(filepath.Join(p.Path, "setup-ran")) {
		t.Error("the task should work in the folder, without a worktree or setup")
	}
	put(t, filepath.Join(p.Path, "a.txt"), "two\n")
	if st := s.Status(task); st.Projects[0].State != NotVersioned {
		t.Errorf("status = %+v", st)
	}
	if found, err := s.Impacts(task); err != nil || len(found) != 0 {
		t.Errorf("impacts = %v, %v", found, err)
	}
	_, err := s.Diff(task, "proto")
	refuses(t, err, "no diff")

	other := folderTask(t, s, "Second")
	if same, err := s.SameFolder(task, "proto"); err != nil || len(same) != 1 || same[0].ID != other.ID {
		t.Errorf("same folder = %v, %v", same, err)
	}
	if kept, err := s.ArchiveTask(other); err != nil || len(kept) != 0 {
		t.Errorf("kept = %v, %v", kept, err)
	}
	if same, _ := s.SameFolder(task, "proto"); len(same) != 0 {
		t.Errorf("an archived task still counts: %v", same)
	}
	must(t, s.RemoveTask("one", other.ID))
	must(t, s.RemoveTask("one", task.ID))
	if content(t, filepath.Join(p.Path, "a.txt")) != "two\n" {
		t.Error("the project's files changed")
	}
	if l, _ := s.local(); len(l.InPlace) != 0 {
		t.Errorf("left behind: %v", l.InPlace)
	}
}

func TestGitStartedLaterServesOnlyNewTasks(t *testing.T) {
	s, p, old := folderFixture(t)
	must(t, s.StartGit("proto", none, io.Discard))
	refuses(t, s.StartGit("proto", none, io.Discard), "already uses git")
	if hasCommits(p.Path) {
		t.Error("starting git should not commit")
	}
	early := folderTask(t, s, "Before the first commit")
	if !s.InPlace(early, "proto") || s.Status(early).Projects[0].State != InProjectFolder {
		t.Errorf("without commits: %+v", s.Status(early))
	}
	commitAll(t, p.Path)
	fresh := folderTask(t, s, "Later")
	if s.InPlace(fresh, "proto") || !exists(filepath.Join(s.Worktree(fresh, "proto"), "a.txt")) {
		t.Error("a new task should have a worktree")
	}
	for _, task := range []Task{old, early} {
		must(t, s.PrepareTask(task, none, io.Discard))
		if !s.InPlace(task, "proto") || exists(s.Worktree(task, "proto")) {
			t.Errorf("%s left the folder", task.ID)
		}
	}
	must(t, s.RemoveTask("one", old.ID))
	if !exists(filepath.Join(p.Path, ".git")) {
		t.Error("the repository was deleted")
	}
	// Reopening is a new start, so the task gets a worktree.
	_, err := s.ArchiveTask(early)
	must(t, err)
	must(t, s.ReopenTask("one", early.ID))
	must(t, s.PrepareTask(early, none, io.Discard))
	if s.InPlace(early, "proto") {
		t.Error("the reopened task stayed in the folder")
	}
}

func TestRemoteAddedLaterIsSaved(t *testing.T) {
	s, p, _ := folderFixture(t)
	run(t, "git", "init", "-q", p.Path)
	run(t, "git", "-C", p.Path, "remote", "add", "origin", "https://user:secret@example.com/p.git")
	if got, _ := s.Project("proto"); got.Remote != "https://example.com/p.git" {
		t.Errorf("remote = %q", got.Remote)
	}
	_, unclonable, err := s.Export("one", filepath.Join(t.TempDir(), "one.zip"))
	must(t, err)
	if text := content(t, s.projectFile("proto")); len(unclonable) != 0 || !strings.Contains(text, "https://example.com/p.git") {
		t.Errorf("unclonable = %v, saved = %s", unclonable, text)
	}
}

func TestSyncWarnsAboutProjectsWithoutAddress(t *testing.T) {
	a, _, _ := folderFixture(t)
	bare := filepath.Join(t.TempDir(), "state.git")
	run(t, "git", "init", "-q", "--bare", "-b", "main", bare)
	var out strings.Builder
	must(t, a.SyncInit("file://"+bare, none, &out))
	if !strings.Contains(out.String(), "cannot clone: proto") {
		t.Errorf("no warning here:\n%s", out.String())
	}
	b := &Store{Root: filepath.Join(t.TempDir(), "b")}
	out.Reset()
	must(t, b.SyncClone("file://"+bare, none, &out))
	if !strings.Contains(out.String(), "proto has no git address") {
		t.Errorf("no warning there:\n%s", out.String())
	}
	task, err := b.Task("one", "first")
	must(t, err)
	refuses(t, b.PrepareTask(task, none, io.Discard), "not on this machine")
	// The folder was copied by hand: registering it finds the synced project.
	copied := filepath.Join(t.TempDir(), "proto")
	put(t, filepath.Join(copied, "a.txt"), "one\n")
	if p := add(t, b, copied, ""); p.ID != "proto" || p.Path != copied {
		t.Errorf("project = %+v", p)
	}
	must(t, b.PrepareTask(task, none, io.Discard))
}

func TestFoldersThatCannotBeProjects(t *testing.T) {
	s, p, task := folderFixture(t)
	within := filepath.Join(s.TaskDir(task), "idea")
	must(t, os.MkdirAll(within, 0o700))
	broken, bare := filepath.Join(t.TempDir(), "broken"), filepath.Join(t.TempDir(), "bare.git")
	put(t, filepath.Join(broken, ".git"), "gitdir: /nope")
	run(t, "git", "init", "-q", "--bare", bare)
	link := filepath.Join(t.TempDir(), "link")
	must(t, os.Symlink(p.Path, link))
	for path, want := range map[string]string{
		within:                         "own data",
		filepath.Dir(s.Root):           "own data",
		broken:                         "git cannot use",
		bare:                           "git cannot use",
		link:                           "already registered",
		filepath.Join(p.Path, "a.txt"): "not a folder",
	} {
		_, err := s.AddProject(path, "other", none, io.Discard)
		refuses(t, err, want)
	}
	// Inside a repository, the repository is still the project.
	top := repo(t, "auth", "")
	must(t, os.MkdirAll(filepath.Join(top, "sub"), 0o700))
	if got := add(t, s, filepath.Join(top, "sub"), ""); got.Path != top {
		t.Errorf("path = %q", got.Path)
	}
	// A project registered by hand inside the task's folder is not deleted.
	must(t, s.updateLocal(func(l *local) { l.Projects["proto"] = within }))
	refuses(t, s.RemoveTask("one", task.ID), "would be deleted")
}

func TestBaseNeedsGit(t *testing.T) {
	s, p, _ := folderFixture(t)
	// A repository around the folder must not answer for it.
	outer := filepath.Dir(p.Path)
	run(t, "git", "init", "-q", outer)
	commitAll(t, outer)
	c := ProjectScope("proto")
	if got := s.KnowledgeStatus(c); got != NeedsGit {
		t.Errorf("status = %q", got)
	}
	_, _, _, err := s.Checkout(p)
	refuses(t, err, "not versioned")
	must(t, s.StartGit("proto", none, io.Discard))
	if got := s.KnowledgeStatus(c); got != "not built" {
		t.Errorf("after git: %q", got)
	}
}

func TestRepositoryWithoutCommits(t *testing.T) {
	s, _ := fixture(t) // has a remote, also empty
	task, err := s.AddTask("one", "Begin", "", "")
	must(t, err)
	task = addProject(t, s, task)
	if !s.InPlace(task, "auth") || exists(s.Worktree(task, "auth")) {
		t.Error("the task should work in the folder")
	}
}

func TestAddOnlyTheFolder(t *testing.T) {
	s := &Store{Root: filepath.Join(t.TempDir(), "home")}
	top := repo(t, "company", "https://example.com/company.git")
	sub := filepath.Join(top, "proto")
	put(t, filepath.Join(sub, "a.txt"), "x")
	commitAll(t, top)
	if got := RepositoryAround(sub); got != top {
		t.Errorf("around = %q", got)
	}
	if got := RepositoryAround(top); got != "" {
		t.Errorf("the top is inside %q", got)
	}
	p, err := s.AddFolder(sub, "")
	must(t, err)
	// The repository around it answers for nothing.
	if p.Path != sub || !p.Unversioned() || p.Remote != "" || p.HasCommits() {
		t.Errorf("project = %+v", p)
	}
	if p, err := s.AddFolder(top, ""); err != nil || p.Unversioned() || p.Remote == "" {
		t.Errorf("a repository is still one: %+v, %v", p, err)
	}
	must(t, s.StartGit("proto", none, io.Discard))
	if RepositoryAround(sub) != "" {
		t.Error("the folder has its own repository now")
	}
}
