package launch

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rock-candy-labs/rock-candy/internal/store"
)

func fakeProgram(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

// onlyIn makes detection look nowhere but in the given folders.
func onlyIn(t *testing.T, path, programs, apps string) {
	t.Helper()
	t.Setenv("PATH", path)
	oldPrograms, oldApps := programFolders, appFolders
	programFolders = func() []string { return []string{programs} }
	appFolders = func() []string { return []string{apps} }
	t.Cleanup(func() { programFolders, appFolders = oldPrograms, oldApps })
}

func TestFindFolderEditors(t *testing.T) {
	path, programs, apps := t.TempDir(), t.TempDir(), t.TempDir()
	onlyIn(t, path, programs, apps)
	fakeProgram(t, path+"/cursor")
	fakeProgram(t, programs+"/zeditor")
	for _, app := range []string{"Cursor.app", "Visual Studio Code.app"} {
		if err := os.Mkdir(filepath.Join(apps, app), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	list, err := FolderEditors(&store.Store{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"cursor": {path + "/cursor"}, // the command comes before the app
		"vscode": {"open", "-a", apps + "/Visual Studio Code.app"},
		"zed":    {programs + "/zeditor"},
	}
	for _, e := range list {
		if !slices.Equal(e.Command, want[e.ID]) {
			t.Errorf("%s = %q, want %q", e.ID, e.Command, want[e.ID])
		}
	}
}

func TestChosenFolderEditor(t *testing.T) {
	dir := t.TempDir()
	onlyIn(t, dir, dir, dir)
	s := &store.Store{Root: t.TempDir()}
	if e, err := ChosenFolderEditor(s); err != nil || e.Found() {
		t.Fatalf("before choosing: %v, %v", e, err)
	}
	own := filepath.Join(dir, "with space", "ed")
	fakeProgram(t, own)
	// A known editor in an unusual place keeps its id.
	if err := SaveFolderEditor(s, store.FolderEditor{ID: "zed", Name: "Zed", Command: `"` + own + `" --new`}); err != nil {
		t.Fatal(err)
	}
	if err := s.ChooseFolderEditor("zed"); err != nil {
		t.Fatal(err)
	}
	e, err := ChosenFolderEditor(s)
	if err != nil || !slices.Equal(e.Command, []string{own, "--new"}) {
		t.Fatalf("chosen = %v, %v", e, err)
	}
	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	if e, _ := ChosenFolderEditor(s); e.Found() {
		t.Error("an editor that is gone was found")
	}
	for _, command := range []string{"", "{dir}", `ed "open`} {
		if err := SaveFolderEditor(s, store.FolderEditor{Name: "Bad", Command: command}); err == nil {
			t.Errorf("%q was accepted", command)
		}
	}
	if err := SaveFolderEditor(s, store.FolderEditor{Name: "Zed", Command: "zed"}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("same name: %v", err)
	}
}

func TestFolderCommand(t *testing.T) {
	dir := "/a folder/$HOME"
	for _, c := range []struct{ command, want []string }{
		{[]string{"ed"}, []string{"ed", dir}},
		{[]string{"ed", "--new"}, []string{"ed", "--new", dir}},
		{[]string{"ed", "--folder={dir}", "--new"}, []string{"ed", "--folder=" + dir, "--new"}},
	} {
		cmd, err := Folder(FolderEditor{Command: c.command}, dir)
		if err != nil || !slices.Equal(cmd.Args, c.want) {
			t.Errorf("%q = %q, %v", c.command, cmd.Args, err)
		}
	}
	if _, err := Folder(FolderEditor{Name: "Zed"}, dir); err == nil {
		t.Error("a missing editor was run")
	}
}
