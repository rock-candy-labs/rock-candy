package store

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newer(err error) bool { return err != nil && strings.Contains(err.Error(), "newer Rock Candy") }

func TestOpenRefusesNewerData(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ROCK_CANDY_HOME", dir)
	for content, ok := range map[string]bool{"": false, "1\n": true, "2\n": false, "x": false} {
		os.WriteFile(filepath.Join(dir, "format"), []byte(content), 0o600)
		if _, err := Open(); (err == nil) != ok {
			t.Errorf("format %q: %v", content, err)
		}
	}
	os.Remove(filepath.Join(dir, "format"))
	if _, err := Open(); err != nil {
		t.Errorf("data without a format file: %v", err)
	}
}

// Another machine updated first: nothing of the newer data comes in, and this
// machine's changes stay here.
func TestSyncRefusesNewerData(t *testing.T) {
	remote := filepath.Join(t.TempDir(), "state.git")
	if _, err := git(".", "init", "-q", "--bare", "-b", "main", remote); err != nil {
		t.Fatal(err)
	}
	a, b := &Store{Root: t.TempDir()}, &Store{Root: filepath.Join(t.TempDir(), "b")}
	add := func(s *Store, name string) {
		t.Helper()
		if _, err := s.AddWorkspace(name, ""); err != nil {
			t.Fatal(err)
		}
	}
	add(a, "One")
	if err := a.SyncInit("file://"+remote, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := b.SyncClone("file://"+remote, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(a.Root, "format"), []byte("2\n"), 0o600)
	add(a, "Two")
	if err := a.Sync(nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	add(b, "Three")
	if err := b.Sync(nil, io.Discard); !newer(err) {
		t.Fatalf("sync = %v", err)
	}
	if exists(b.workspaceFile("two")) || !exists(b.workspaceFile("three")) {
		t.Error("the refused sync changed this machine's data")
	}
	c := &Store{Root: filepath.Join(t.TempDir(), "c")}
	if err := c.SyncClone("file://"+remote, nil, io.Discard); !newer(err) {
		t.Errorf("clone = %v", err)
	}
}

func TestImportRefusesNewerData(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	file, _, err := s.export("one", filepath.Join(t.TempDir(), "one.zip"), 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(file, "Other"); !newer(err) {
		t.Errorf("import = %v", err)
	}
	if exists(s.workspaceFile("other")) {
		t.Error("the refused file was imported")
	}
}
