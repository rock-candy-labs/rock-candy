package store

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func put(t *testing.T, path, content string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o700))
	must(t, os.WriteFile(path, []byte(content), 0o600))
}

func content(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, err)
	return string(data)
}

// fixture has one project with a real remote, a document and a script tool.
func fixture(t *testing.T) (s *Store, doc string) {
	t.Helper()
	for k, v := range map[string]string{
		"GIT_AUTHOR_NAME": "T", "GIT_AUTHOR_EMAIL": "t@example.com",
		"GIT_COMMITTER_NAME": "T", "GIT_COMMITTER_EMAIL": "t@example.com",
	} {
		t.Setenv(k, v)
	}
	origin := filepath.Join(t.TempDir(), "auth.git")
	run(t, "git", "init", "-q", "--bare", origin)
	s = &Store{Root: filepath.Join(t.TempDir(), "a")}
	add(t, s, repo(t, "auth", "file://"+origin), "")
	_, err := s.AddWorkspace("One", "")
	must(t, err)
	must(t, s.Attach("one", "auth"))
	doc = filepath.Join(t.TempDir(), "doc.md")
	put(t, doc, "v1")
	must(t, s.AddLink("one", "Doc", doc))
	_, err = s.AddTool(NewTool{Workspace: "one", Name: "Routine", Script: new(string)})
	must(t, err)
	return s, doc
}

func checkRestored(t *testing.T, s *Store) {
	t.Helper()
	p, err := s.Project("auth")
	must(t, err)
	if p.Path != s.cloneDir("auth") {
		t.Errorf("project path = %q", p.Path)
	}
	tool, err := s.Tool("one", "routine")
	must(t, err)
	if info, err := os.Stat(tool.ScriptPath()); err != nil || info.Mode()&0o100 == 0 {
		t.Errorf("script is not executable: %v, %v", info, err)
	}
}

func TestSyncBetweenMachines(t *testing.T) {
	a, doc := fixture(t)
	bare := filepath.Join(t.TempDir(), "state.git")
	run(t, "git", "init", "-q", "--bare", "-b", "main", bare)
	remote := "file://" + bare
	must(t, a.SyncInit(remote, none, io.Discard))

	b := &Store{Root: filepath.Join(t.TempDir(), "b")}
	must(t, b.SyncClone(remote, none, io.Discard))
	checkRestored(t, b)
	if exists(filepath.Join(b.Root, "local.yaml")) {
		t.Error("machine paths were versioned")
	}

	// Changes to different files join.
	put(t, doc, "v2")
	must(t, a.Sync(none, io.Discard))
	_, err := b.AddWorkspace("Two", "")
	must(t, err)
	must(t, b.Sync(none, io.Discard))
	if got := content(t, filepath.Join(b.Root, "workspaces/one/docs/doc.md")); got != "v2" {
		t.Errorf("document = %q", got)
	}
	must(t, a.Sync(none, io.Discard))
	if _, err := a.Workspace("two"); err != nil {
		t.Error(err)
	}

	// The same line changed on both: keep both sides and say so.
	setName := func(s *Store, d string) {
		must(t, s.update("two", func(w *Workspace) error { w.Description = d; return nil }))
	}
	setName(a, "from a")
	setName(b, "from b")
	must(t, a.Sync(none, io.Discard))
	if err := b.Sync(none, io.Discard); err == nil || !strings.Contains(err.Error(), "two/workspace.yaml") {
		t.Errorf("conflict error = %v", err)
	}
	if w, err := b.Workspace("two"); err != nil || w.Description != "from b" {
		t.Errorf("after conflict: %+v, %v", w, err)
	}
}

func TestShareWorkspace(t *testing.T) {
	a, doc := fixture(t)
	_, err := a.AddWorkspace("Private", "")
	must(t, err)
	put(t, doc, "v2")
	file, unclonable, err := a.Export("one", filepath.Join(t.TempDir(), "one.zip"))
	must(t, err)
	if len(unclonable) != 0 {
		t.Errorf("unclonable = %v", unclonable)
	}

	b := &Store{Root: filepath.Join(t.TempDir(), "b")}
	w, err := b.Import(file, "")
	must(t, err)
	must(t, b.CloneMissing(w.Projects, strings.NewReader(""), io.Discard))
	checkRestored(t, b)
	if got := content(t, filepath.Join(b.Root, "workspaces/one/docs/doc.md")); got != "v2" {
		t.Errorf("document = %q", got)
	}
	if all, _ := b.Workspaces(); len(all) != 1 {
		t.Errorf("shared more than asked: %v", all)
	}
	if _, err := b.Import(file, ""); err == nil {
		t.Error("replaced an existing workspace")
	}
	if _, err := b.Import(file, "Other"); err != nil {
		t.Error(err)
	}
	if left, _ := filepath.Glob(filepath.Join(b.Root, ".import-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestImportRejectsPathsOutsideTheFolder(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bad.zip")
	f, err := os.Create(file)
	must(t, err)
	z := zip.NewWriter(f)
	_, err = z.Create("workspace/../../../evil")
	must(t, err)
	must(t, z.Close())
	must(t, f.Close())
	s := &Store{Root: t.TempDir()}
	if _, err := s.Import(file, ""); err == nil {
		t.Error("accepted a path outside the folder")
	}
}

func TestSameRemote(t *testing.T) {
	if !sameRemote("git@github.com:a/b.git", "https://github.com/a/b") || !sameRemote("ssh://git@github.com/a/b.git", "git@github.com:a/b") {
		t.Error("ssh and https should match")
	}
	if sameRemote("git@github.com:a/b.git", "git@github.com:a/c.git") || sameRemote("", "") {
		t.Error("different or missing addresses should not match")
	}
}

func TestLocateSyncedProject(t *testing.T) {
	a, _ := fixture(t)
	p, err := a.Project("auth")
	must(t, err)
	other := repo(t, "auth", p.Remote)
	must(t, os.RemoveAll(p.Path))
	if got := add(t, a, other, ""); got.Path != other {
		t.Errorf("path = %q", got.Path)
	}
}

func TestSyncIgnoresWhatThePersonChooses(t *testing.T) {
	a, _ := fixture(t)
	bare := filepath.Join(t.TempDir(), "state.git")
	run(t, "git", "init", "-q", "--bare", "-b", "main", bare)
	must(t, a.SyncInit("file://"+bare, none, io.Discard))
	if !strings.Contains(content(t, a.IgnoreFile()), "Rock Candy does not sync") {
		t.Fatal("the ignore file was not started")
	}
	put(t, filepath.Join(a.Root, "workspaces/one/docs/big file.pdf"), "pdf")
	must(t, a.Sync(none, io.Discard)) // sent before the rule

	put(t, a.IgnoreFile(), "workspaces/*/docs/*.pdf\n*\n")
	put(t, filepath.Join(a.Root, "workspaces/one/docs/new.md"), "new")
	var status strings.Builder
	must(t, a.SyncStatus(&status))
	for _, want := range []string{"Leaves the repository", "workspaces/one/docs/big file.pdf", "Ignored:", "local.yaml"} {
		if !strings.Contains(status.String(), want) {
			t.Errorf("status lacks %q:\n%s", want, status.String())
		}
	}
	put(t, a.IgnoreFile(), "workspaces/*/docs/*.pdf\n")
	must(t, a.Sync(none, io.Discard))
	tracked, _ := gitPaths(a.Root, "ls-files", "-z")
	if slices.Contains(tracked, "workspaces/one/docs/big file.pdf") || !slices.Contains(tracked, "ignore") || !slices.Contains(tracked, "workspaces/one/docs/new.md") {
		t.Errorf("tracked = %q", tracked)
	}
	if !exists(filepath.Join(a.Root, "workspaces/one/docs/big file.pdf")) {
		t.Error("the ignored file left this machine")
	}
}

func TestExportLeavesSetupOut(t *testing.T) {
	a, _ := fixture(t)
	must(t, a.SetSetup("auth", "TOKEN=secret make"))
	before, err := a.Project("auth")
	must(t, err)
	file, _, err := a.Export("one", filepath.Join(t.TempDir(), "one.zip"))
	must(t, err)
	z, err := zip.OpenReader(file)
	must(t, err)
	defer z.Close()
	f, err := z.Open("projects/auth/project.yaml")
	must(t, err)
	defer f.Close()
	data, err := io.ReadAll(f)
	must(t, err)
	if text := string(data); strings.Contains(text, "secret") || !strings.Contains(text, before.Remote) {
		t.Errorf("exported project = %q", text)
	}
	if p, _ := a.Project("auth"); p != before {
		t.Errorf("the export changed the project: %+v", p)
	}
}

func TestImportDropsSetupOfOlderFiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "old.zip")
	f, err := os.Create(file)
	must(t, err)
	z := zip.NewWriter(f)
	for name, text := range map[string]string{
		"workspace/workspace.yaml":   "name: One\nprojects: [auth]\n",
		"projects/auth/project.yaml": "name: auth\nsetup: echo hi\n",
	} {
		w, err := z.Create(name)
		must(t, err)
		_, err = io.WriteString(w, text)
		must(t, err)
	}
	must(t, z.Close())
	must(t, f.Close())
	s := &Store{Root: t.TempDir()}
	_, err = s.Import(file, "")
	must(t, err)
	if p, err := s.Project("auth"); err != nil || p.Setup != "" {
		t.Errorf("setup was imported: %+v, %v", p, err)
	}
}
