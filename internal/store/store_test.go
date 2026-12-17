package store

import (
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func repo(t *testing.T, name, remote string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	run(t, "git", "init", "-q", dir)
	if remote != "" {
		run(t, "git", "-C", dir, "remote", "add", "origin", remote)
	}
	return dir
}

func run(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func add(t *testing.T, s *Store, source, name string) Project {
	t.Helper()
	p, err := s.AddProject(source, name, strings.NewReader(""), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Café à la carte": "cafe-a-la-carte",
		"../../etc":       "etc",
		" a -- b ":        "a-b",
		"!!!":             "",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProjectSharedByWorkspaces(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	p := add(t, s, repo(t, "auth", ""), "")
	for _, name := range []string{"One", "Two"} {
		if _, err := s.AddWorkspace(name, ""); err != nil {
			t.Fatal(err)
		}
		if err := s.Attach(name, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Attach("one", "auth"); err == nil {
		t.Error("attached the same project twice")
	}
	if using, err := s.WorkspacesUsing(p.ID); err != nil || len(using) != 2 {
		t.Errorf("WorkspacesUsing = %v, %v", using, err)
	}
	if err := s.Detach("one", "auth"); err != nil {
		t.Fatal(err)
	}
	if using, _ := s.WorkspacesUsing(p.ID); len(using) != 1 || using[0].Name != "Two" {
		t.Errorf("after detach: %v", using)
	}
}

func TestAddProjectRejects(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	dir := repo(t, "auth", "")
	add(t, s, dir, "")
	for label, args := range map[string][2]string{
		"same name":   {repo(t, "auth", ""), ""},
		"same folder": {dir, "other"},
		"not a repo":  {t.TempDir(), ""},
		"empty":       {"", ""},
	} {
		if _, err := s.AddProject(args[0], args[1], strings.NewReader(""), io.Discard); err == nil {
			t.Errorf("%s: accepted", label)
		}
	}
}

func TestRemoteCredentialsAreNotStored(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	p := add(t, s, repo(t, "auth", "https://user:secret@example.com/a.git"), "")
	if p.Remote != "https://example.com/a.git" {
		t.Errorf("Remote = %q", p.Remote)
	}
}

func TestClone(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	p := add(t, s, "file://"+repo(t, "source", ""), "")
	if p.ID != "source" || p.Path != filepath.Join(s.Root, "repos", "source") {
		t.Errorf("project = %+v", p)
	}
	if _, err := s.AddProject("file:///nope", "", strings.NewReader(""), io.Discard); err == nil {
		t.Error("cloned a missing repository")
	}
}

func TestLinks(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AddLink("one", "Doc", "https://example.com/a"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddLink("one", "", "/does/not/exist"); err == nil {
		t.Error("accepted a missing file")
	}
	put(t, filepath.Join(s.ScopeDir("one"), "docs", "new.md"), "x")
	w, _ := s.Workspace("one")
	if links, err := s.Links(w); err != nil || len(links) != 2 || links[1].Target != "docs/new.md" {
		t.Errorf("new document was not found: %v, %v", links, err)
	}
	if err := s.RemoveLink("one", "docs/../workspace.yaml"); err == nil {
		t.Error("removed a file outside docs")
	}
	if err := s.RemoveLink("one", "docs/new.md"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveLink("one", "https://example.com/a"); err != nil {
		t.Fatal(err)
	}
	if w, _ := s.Workspace("one"); len(w.Links) != 0 {
		t.Errorf("links = %v", w.Links)
	}
}

func TestAddEveryRepositoryInAFolder(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	folder := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		run(t, "git", "init", "-q", filepath.Join(folder, name))
	}
	put(t, filepath.Join(folder, "notes", "x.md"), "x")
	add(t, s, filepath.Join(folder, "a"), "")
	added, err := s.AddProjects(folder, "", strings.NewReader(""), io.Discard)
	if err != nil || len(added) != 2 {
		t.Fatalf("added = %v, %v", added, err)
	}
	if _, err := s.AddProjects(folder, "", strings.NewReader(""), io.Discard); err == nil {
		t.Error("nothing new should be an error")
	}
	if _, err := s.AddProjects(t.TempDir(), "", strings.NewReader(""), io.Discard); err == nil {
		t.Error("an empty folder should be an error")
	}
}
