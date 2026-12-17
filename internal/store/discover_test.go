package store

import (
	"io"
	"path/filepath"
	"testing"
)

func TestSuggestedProjectIsClonedOnlyWhenAccepted(t *testing.T) {
	s, _ := taskFixture(t)
	origin := filepath.Join(t.TempDir(), "payments.git")
	source := repo(t, "payments", "")
	put(t, filepath.Join(source, "a.txt"), "x")
	run(t, "git", "-C", source, "add", ".")
	run(t, "git", "-C", source, "commit", "-qm", "first")
	run(t, "git", "clone", "-q", "--bare", source, origin)
	address := "file://" + origin

	n, err := s.SuggestProject("one", address, "loans calls /payments in server.js:lend", "one/limit-loans")
	must(t, err)
	again, err := s.SuggestProject("one", address+"/", "same", "")
	must(t, err)
	if again.ID != n.ID {
		t.Error("the same repository was suggested twice")
	}
	if exists(s.cloneDir("payments")) {
		t.Fatal("cloned before approval")
	}
	refuses(t, func() error { _, err := s.SuggestProject("one", "", "x", ""); return err }(), "git address")
	auth, _ := s.Project("auth")
	refuses(t, func() error { _, err := s.SuggestProject("one", auth.Remote, "x", ""); return err }(), "already in")

	p, err := s.AcceptProject(n.ID, "", none, io.Discard)
	must(t, err)
	if p.ID != "payments" || !exists(filepath.Join(p.Path, "a.txt")) {
		t.Errorf("project = %+v", p)
	}
	if w, _ := s.Workspace("one"); len(w.Projects) != 2 {
		t.Errorf("projects = %v", w.Projects)
	}
	if notices, _ := s.Inbox(); len(notices) != 0 {
		t.Errorf("inbox = %v", notices)
	}

	// A project that is registered but outside the workspace is reused.
	n, err = s.SuggestProject("two", address, "events calls /payments too", "")
	must(t, err)
	if again, err := s.AcceptProject(n.ID, "", none, io.Discard); err != nil || again.Path != p.Path {
		t.Errorf("reused = %+v, %v", again, err)
	}
}
