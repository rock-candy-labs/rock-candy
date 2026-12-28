package launch

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// FolderEditor is a graphical editor that opens folders. It is separate from
// Editor, which opens files in the terminal and waits for them.
type FolderEditor struct {
	ID, Name string
	Command  []string            // how to run it; empty when it is not on this machine
	Added    *store.FolderEditor // set when the person gave the command
}

func (e FolderEditor) Found() bool { return len(e.Command) > 0 }

// knownFolderEditors lists the commands each editor may have, and the name of
// its macOS app.
var knownFolderEditors = []struct {
	id, name string
	commands []string
	app      string
}{
	{"cursor", "Cursor", []string{"cursor"}, "Cursor.app"},
	{"vscode", "VS Code", []string{"code"}, "Visual Studio Code.app"},
	{"zed", "Zed", []string{"zed", "zeditor"}, "Zed.app"}, // some Linux packages call it zeditor
	{"windsurf", "Windsurf", []string{"windsurf", "devin-desktop"}, "Windsurf.app"},
	{"vscodium", "VSCodium", []string{"codium"}, "VSCodium.app"},
	{"sublime-text", "Sublime Text", []string{"subl"}, "Sublime Text.app"},
}

// programFolders are where editors put their commands, for when the PATH that
// Rock Candy received does not have them.
var programFolders = func() []string {
	folders := []string{"/usr/local/bin", "/opt/homebrew/bin", "/snap/bin"}
	if home, err := os.UserHomeDir(); err == nil {
		folders = append([]string{filepath.Join(home, ".local", "bin")}, folders...)
		folders = append(folders, filepath.Join(home, ".codeium", "windsurf", "bin"))
	}
	return folders
}

// appFolders are where macOS keeps apps. Other systems have none.
var appFolders = func() []string {
	if runtime.GOOS != "darwin" {
		return nil
	}
	folders := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil {
		folders = append(folders, filepath.Join(home, "Applications"))
	}
	return folders
}

// findProgram looks for a command in the PATH, then in the usual folders.
func findProgram(name string) string {
	if path, err := exec.LookPath(name); err == nil {
		return path
	}
	if strings.Contains(name, "/") {
		return ""
	}
	for _, folder := range programFolders() {
		if path, err := exec.LookPath(filepath.Join(folder, name)); err == nil {
			return path
		}
	}
	return ""
}

// FolderEditors lists the known editors, found or not, and the added ones. An
// added editor with a known id takes its place.
func FolderEditors(s *store.Store) ([]FolderEditor, error) {
	_, added, err := s.FolderEditors()
	if err != nil {
		return nil, err
	}
	var list []FolderEditor
	for _, k := range knownFolderEditors {
		if slices.ContainsFunc(added, func(a store.FolderEditor) bool { return a.ID == k.id }) {
			continue
		}
		e := FolderEditor{ID: k.id, Name: k.name}
		for _, name := range k.commands {
			if path := findProgram(name); path != "" && !e.Found() {
				e.Command = []string{path}
			}
		}
		// An app may be installed without its command.
		for _, folder := range appFolders() {
			app := filepath.Join(folder, k.app)
			if _, err := os.Stat(app); err == nil && !e.Found() {
				e.Command = []string{"open", "-a", app}
			}
		}
		list = append(list, e)
	}
	for _, a := range added {
		e := FolderEditor{ID: a.ID, Name: a.Name, Added: &a}
		if command, err := folderCommand(a.Command); err == nil {
			if path := findProgram(command[0]); path != "" {
				e.Command = append([]string{path}, command[1:]...)
			}
		}
		list = append(list, e)
	}
	return list, nil
}

// ChosenFolderEditor returns the editor the person chose. It is not Found
// before a choice, or when the editor left this machine.
func ChosenFolderEditor(s *store.Store) (FolderEditor, error) {
	chosen, _, err := s.FolderEditors()
	if err != nil || chosen == "" {
		return FolderEditor{}, err
	}
	list, err := FolderEditors(s)
	for _, e := range list {
		if e.ID == chosen {
			return e, err
		}
	}
	return FolderEditor{}, err
}

// SaveFolderEditor adds or changes an editor, after checking its command.
func SaveFolderEditor(s *store.Store, e store.FolderEditor) error {
	if _, err := folderCommand(e.Command); err != nil {
		return err
	}
	return s.SaveFolderEditor(e)
}

func folderCommand(line string) ([]string, error) {
	command, err := words(line)
	if err != nil {
		return nil, fmt.Errorf("command: %w", err)
	}
	if len(command) == 0 {
		return nil, errors.New("enter the command that opens the editor")
	}
	if strings.Contains(command[0], "{dir}") {
		return nil, errors.New("the command starts with the program, not with {dir}")
	}
	return command, nil
}

// Folder builds the command that opens a folder in an editor. It has no
// terminal and a session of its own, so the editor neither draws over the
// interface nor closes with it.
func Folder(e FolderEditor, dir string) (*exec.Cmd, error) {
	if !e.Found() {
		return nil, fmt.Errorf("%s was not found on this machine", e.Name)
	}
	args := fill(e.Command[1:], "{dir}", dir)
	if slices.Equal(args, e.Command[1:]) {
		args = append(args, dir)
	}
	cmd := exec.Command(e.Command[0], args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd, nil
}
