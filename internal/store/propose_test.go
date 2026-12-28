package store

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// realDir is a temporary folder by its real path, as projects record it.
func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	return dir
}

func TestProposedProjectIsCreatedOnlyWhenApproved(t *testing.T) {
	s, _ := taskFixture(t)
	parent := realDir(t)
	n, err := s.ProposeProject("one", " Payments  API ", "charges the loans", "one/limit-loans")
	must(t, err)
	if n.Name != "Payments API" || n.Address != "" || !n.ProposesNew() {
		t.Errorf("notice = %+v", n)
	}
	if again, err := s.ProposeProject("one", "payments-api", "same", ""); err != nil || again.ID != n.ID {
		t.Errorf("proposed twice: %+v, %v", again, err)
	}
	if other, err := s.ProposeProject("two", "Payments API", "same", ""); err != nil || other.ID == n.ID {
		t.Errorf("another workspace has its own proposal: %+v, %v", other, err)
	}
	_, err = s.AcceptProject(n.ID, "", none, io.Discard)
	refuses(t, err, "choose the folder")

	p, err := s.CreateProject(n.ID, "Billing", parent)
	must(t, err)
	if p.ID != "billing" || p.Path != filepath.Join(parent, "billing") || !p.Unversioned() {
		t.Errorf("project = %+v", p)
	}
	if entries, err := os.ReadDir(p.Path); err != nil || len(entries) != 0 {
		t.Errorf("folder = %v, %v", entries, err)
	}
	if w, _ := s.Workspace("one"); !slices.Contains(w.Projects, "billing") {
		t.Errorf("projects = %v", w.Projects)
	}
	if _, err := s.Notice(n.ID); err == nil {
		t.Error("the proposal stayed in the inbox")
	}
}

func TestProposalNeedsANewNameAndAReason(t *testing.T) {
	s, _ := taskFixture(t)
	must(t, s.RenameProject("auth", "Sign in"))
	_, err := s.AddWorkspace("Three", "")
	must(t, err)
	for _, test := range []struct{ workspace, name, why, want string }{
		{"one", "", "x", "letters or numbers"},
		{"one", "~/code/payments", "x", "only a name"},
		{"one", "https://example.com/payments.git", "x", "only a name"},
		{"one", "payments", " ", "explain why"},
		{"one", "auth", "x", "already in"},
		{"one", "Sign In", "x", "already in"},
		{"three", "auth", "x", "already registered"},
		{"none", "payments", "x", "not found"},
	} {
		_, err := s.ProposeProject(test.workspace, test.name, test.why, "")
		refuses(t, err, test.want)
	}
	_, err = s.SuggestProject("one", filepath.Join(t.TempDir(), "payments"), "x", "")
	refuses(t, err, "--new")
	if notices, _ := s.Inbox(); len(notices) != 0 {
		t.Errorf("inbox = %v", notices)
	}
}

func TestFolderOfANewProject(t *testing.T) {
	s, _ := taskFixture(t)
	parent := realDir(t)
	put(t, filepath.Join(parent, "full", "a.txt"), "x")
	put(t, filepath.Join(parent, "file"), "x")
	must(t, os.Mkdir(filepath.Join(parent, "empty"), 0o700))
	n, err := s.ProposeProject("one", "Payments", "x", "")
	must(t, err)
	for _, test := range []struct{ name, parent, want string }{
		{"", "", "enter the folder"},
		{"", "git@example.com:a/b.git", "this machine"},
		{"", filepath.Join(parent, "missing"), "does not exist"},
		{"", filepath.Join(parent, "file"), "not a folder"},
		{"", s.Root, "own data"},
		{"full", parent, "not empty"},
		{"file", parent, "not a folder"},
		{"!!", parent, "letters or numbers"},
		{"auth", parent, "already exists"},
	} {
		_, err := s.CreateProject(n.ID, test.name, test.parent)
		refuses(t, err, test.want)
	}
	if _, err := s.Notice(n.ID); err != nil {
		t.Errorf("a refusal lost the proposal: %v", err)
	}
	if exists(filepath.Join(parent, "payments")) || exists(filepath.Join(s.Root, "payments")) {
		t.Error("a refusal left a folder")
	}

	p, err := s.CreateProject(n.ID, "empty", parent)
	must(t, err)
	if p.Path != filepath.Join(parent, "empty") {
		t.Errorf("project = %+v", p)
	}
}

func TestNewProjectInsideARepositoryIsOnlyItsFolder(t *testing.T) {
	s, _ := taskFixture(t)
	top, err := filepath.EvalSymlinks(repo(t, "company", ""))
	must(t, err)
	n, err := s.ProposeProject("one", "payments", "x", "")
	must(t, err)
	p, err := s.CreateProject(n.ID, "", top)
	must(t, err)
	if p.Path != filepath.Join(top, "payments") || !p.Unversioned() {
		t.Errorf("project = %+v", p)
	}
}

func TestFailedApprovalLeavesNothing(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes anywhere")
	}
	for _, blocked := range []string{"projects", "workspaces/one"} {
		s, _ := taskFixture(t)
		parent := realDir(t)
		n, err := s.ProposeProject("one", "payments", "x", "")
		must(t, err)
		dir := filepath.Join(s.Root, blocked)
		must(t, os.Chmod(dir, 0o500))
		_, err = s.CreateProject(n.ID, "", parent)
		must(t, os.Chmod(dir, 0o700))
		refuses(t, err, "permission denied")
		if exists(filepath.Join(parent, "payments")) {
			t.Errorf("%s: the folder was left", blocked)
		}
		if _, err := s.Project("payments"); err == nil {
			t.Errorf("%s: the project was left", blocked)
		}
		if l, _ := s.local(); l.Projects["payments"] != "" {
			t.Errorf("%s: the place was left", blocked)
		}
		if _, err := s.CreateProject(n.ID, "", parent); err != nil {
			t.Errorf("%s: trying again: %v", blocked, err)
		}
	}
}
