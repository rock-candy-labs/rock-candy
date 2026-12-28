package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	args = append([]string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", args, out)
	}
}

// protoFolder is a folder without git, by its real path, as git gives it.
func protoFolder(t *testing.T, parts ...string) string {
	t.Helper()
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(append([]string{tmp}, parts...)...)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestProjectWithoutGit(t *testing.T) {
	dir := protoFolder(t, "proto")
	s := &store.Store{Root: filepath.Join(t.TempDir(), "home")}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	m := New(s, Workspace("one"))
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	press(m, "p", "r", dir, "enter", "enter")
	see(t, m, "proto is not versioned")
	press(m, "enter", "esc") // keep it as a folder, leave the picker
	see(t, m, "not versioned · ")
	see(t, m, "needs git")

	for _, title := range []string{"Try login", "Try search"} {
		task, err := s.AddTask("one", title, "", "")
		if err != nil {
			t.Fatal(err)
		}
		m := New(s, PickTaskProject("one", task.ID))
		m.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
		press(m, "enter")
		see(t, m, "proto is not versioned. The task will change "+dir+" directly. Add it?")
		if err := s.AddTaskProject(task, "proto", strings.NewReader(""), os.Stderr); err != nil {
			t.Fatal(err)
		}
	}
	m = New(s, Task("one", "try-login"))
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	see(t, m, "not versioned · works in ")
	see(t, m, "no worktree, branch, diff or impact check")
	see(t, m, "Try search")
	see(t, m, "also changes proto")

	project := New(s, Project("proto"))
	project.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	see(t, project, "not versioned")
	see(t, project, "Start git")
	press(project, "enter")
	see(t, project, "commits nothing")
	press(project, "enter")
	see(t, project, "no remote")
	see(t, project, "not built")

	press(m, "r")
	see(t, m, "worktrees need a first commit")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "first")
	press(m, "r")
	see(t, m, "in the project's folder · new tasks use worktrees")
}

func TestStartGitWhenRegistering(t *testing.T) {
	dir := protoFolder(t, "proto")
	s := &store.Store{Root: filepath.Join(t.TempDir(), "home")}
	m := New(s, Home)
	press(m, "p", dir, "enter", "enter", "down", "enter")
	if p, err := s.Project("proto"); err != nil || p.Unversioned() {
		t.Errorf("project = %+v, %v", p, err)
	}
	see(t, m, "Open tasks") // back home
}

func TestFolderInsideARepository(t *testing.T) {
	for _, test := range []struct {
		keys []string
		want string
	}{{[]string{"enter"}, "company"}, {[]string{"down", "enter"}, "proto"}} {
		dir := protoFolder(t, "company", "proto")
		gitIn(t, filepath.Dir(dir), "init", "-q")
		s := &store.Store{Root: filepath.Join(t.TempDir(), "home")}
		if _, err := s.AddWorkspace("One", ""); err != nil {
			t.Fatal(err)
		}
		m := New(s, PickProject("one"))
		press(m, "r", dir, "enter", "enter")
		see(t, m, "proto is inside the repository")
		if all, _ := s.Projects(); len(all) != 0 {
			t.Fatalf("registered before the choice: %v", all)
		}
		press(m, test.keys...)
		w, _ := s.Workspace("one")
		if p, err := s.Project(test.want); err != nil || p.Unversioned() != (test.want == "proto") || !slices.Equal(w.Projects, []string{test.want}) {
			t.Errorf("%s: %+v, %v, %v", test.want, p, w.Projects, err)
		}
	}
}
