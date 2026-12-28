package tui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rock-candy-labs/rock-candy/internal/launch"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// folderWait is how long an editor may take to fail and still be reported.
// Some commands only end when the editor closes.
const folderWait = 10 * time.Second

// folderGroup has the keys that open a screen's folder in a graphical editor.
func folderGroup(s *store.Store, folder func() (string, error)) Group {
	label := "open folder in your editor"
	if e, err := launch.ChosenFolderEditor(s); err == nil && e.Found() {
		label = "open folder in " + e.Name
	}
	return Group{"Folder", []Action{
		{"i", label, openFolder(s, folder)},
		{"I", "choose the editor for folders", Open(folderEditors(nil))},
	}}
}

// openFolder opens the folder in the chosen editor, asking for one the first
// time and when the chosen one is gone.
func openFolder(s *store.Store, folder func() (string, error)) Effect {
	return func(m *Model) tea.Cmd {
		dir, err := folder()
		if err != nil {
			m.err = err
			return nil
		}
		e, err := launch.ChosenFolderEditor(s)
		if err != nil {
			m.err = err
			return nil
		}
		open := func(e launch.FolderEditor) tea.Cmd {
			return func() tea.Msg { return startEditor(e, dir) }
		}
		if e.Found() {
			return open(e)
		}
		return Open(folderEditors(open))(m)
	}
}

// startEditor runs the editor on its own. Only an early failure is reported.
func startEditor(e launch.FolderEditor, dir string) tea.Msg {
	cmd, err := launch.Folder(e, dir)
	if err == nil {
		err = cmd.Start()
	}
	if err == nil {
		ended := make(chan error, 1)
		go func() { ended <- cmd.Wait() }()
		select {
		case err = <-ended:
		case <-time.After(folderWait):
		}
	}
	if err != nil {
		return launchFailed{fmt.Errorf("%s did not open the folder (%w); press I to choose another editor", e.Name, err)}
	}
	return nil
}

// folderEditors lists the editors to choose one, and then does what comes
// next, if anything.
func folderEditors(next func(launch.FolderEditor) tea.Cmd) View {
	return func(s *store.Store) (Screen, error) {
		screen := Screen{Title: "Open folders with", Subtitle: "Used on this machine. Files still open in your terminal editor."}
		list, err := launch.FolderEditors(s)
		if err != nil {
			return screen, err
		}
		chosen, _, err := s.FolderEditors()
		var found, yours, missing []Item
		for _, e := range list {
			choose := func(m *Model) tea.Cmd {
				if m.err = s.ChooseFolderEditor(e.ID); m.err != nil {
					return nil
				}
				m.back()
				if next == nil {
					return nil
				}
				return next(e)
			}
			detail := strings.Join(e.Command, " ")
			if e.Added != nil {
				detail = e.Added.Command
			}
			if e.ID == chosen && e.Found() {
				detail = "in use · " + detail
			}
			switch {
			case e.Added != nil:
				edit := folderEditorForm(s, "Edit "+e.Name, *e.Added)
				item := Item{Label: e.Name, Detail: detail, Enter: choose, Keys: []Action{{"e", "edit its command", edit}},
					Remove: confirm("Remove "+e.Name+" from the list? The program stays installed.", func() error { return s.RemoveFolderEditor(e.ID) })}
				if !e.Found() {
					item.Detail, item.Enter = "not found · "+detail, edit
				}
				yours = append(yours, item)
			case e.Found():
				found = append(found, Item{Label: e.Name, Detail: detail, Enter: choose})
			default:
				missing = append(missing, Item{Label: e.Name, Detail: "enter to give its command",
					Enter: folderEditorForm(s, "Add "+e.Name, store.FolderEditor{ID: e.ID, Name: e.Name})})
			}
		}
		screen.Sections = []Section{
			{Title: "Found", Empty: "None. Press n to add yours.", Items: found},
			{Title: "Yours", Empty: "None yet. Press n to add one.", Items: yours},
			{Title: "Not found", Empty: "None.", Items: missing},
		}
		screen.Actions = []Action{{"n", "add editor", folderEditorForm(s, "Add editor", store.FolderEditor{})}}
		return screen, err
	}
}

func folderEditorForm(s *store.Store, title string, e store.FolderEditor) Effect {
	return Ask(Form{
		Title:  title + ". {dir} is where the folder goes; without it, the end",
		Fields: []string{"Name", "Command, as in my-editor --new-window {dir}"},
		Values: []string{e.Name, e.Command},
		Submit: func(v []string, _ io.Reader, _ io.Writer) error {
			return launch.SaveFolderEditor(s, store.FolderEditor{ID: e.ID, Name: v[0], Command: v[1]})
		},
	})
}

// existing returns a folder, or an error that says why it is not there.
func existing(dir, problem string) (string, error) {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s %s", dir, problem)
	}
	return dir, nil
}
