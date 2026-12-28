package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// FolderEditor is a graphical editor the person added to open folders. With the
// id of a known editor, it gives that editor's command. The list is per
// machine, as the agents' is.
type FolderEditor struct {
	ID      string `yaml:"id"`
	Name    string `yaml:"name"`
	Command string `yaml:"command"` // {dir} is where the folder goes; without it, the end
}

// FolderEditors returns the id of the editor chosen to open folders, empty
// until the person chooses, and the editors the person added.
func (s *Store) FolderEditors() (chosen string, added []FolderEditor, err error) {
	l, err := s.local()
	return l.FolderEditor, l.FolderEditors, err
}

// ChooseFolderEditor records the editor that opens folders on this machine.
func (s *Store) ChooseFolderEditor(id string) error {
	return s.updateLocal(func(l *local) { l.FolderEditor = id })
}

// SaveFolderEditor adds an editor or, when it has an id, adds or changes the
// one with that id. Without an id, it comes from the name.
func (s *Store) SaveFolderEditor(e FolderEditor) error {
	e.Name, e.Command = strings.TrimSpace(e.Name), strings.TrimSpace(e.Command)
	added := e.ID == ""
	if added {
		e.ID = Slug(e.Name)
	}
	if e.Name == "" || e.ID == "" {
		return errors.New("enter a name")
	}
	if e.Command == "" {
		return errors.New("enter the command that opens the editor")
	}
	_, list, err := s.FolderEditors()
	if err != nil {
		return err
	}
	same := func(o FolderEditor) bool { return o.ID == e.ID }
	if added && slices.ContainsFunc(list, same) {
		return fmt.Errorf("%s already exists", e.ID)
	}
	return s.updateLocal(func(l *local) {
		if i := slices.IndexFunc(l.FolderEditors, same); i >= 0 {
			l.FolderEditors[i] = e
		} else {
			l.FolderEditors = append(l.FolderEditors, e)
		}
	})
}

// RemoveFolderEditor takes an added editor off the list. The program stays.
func (s *Store) RemoveFolderEditor(id string) error {
	return s.updateLocal(func(l *local) {
		l.FolderEditors = slices.DeleteFunc(l.FolderEditors, func(e FolderEditor) bool { return e.ID == id })
	})
}

// DocsFolder returns the workspace's documents folder, creating it when the
// workspace has no documents yet.
func (s *Store) DocsFolder(workspace string) (string, error) {
	w, err := s.Workspace(workspace)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(s.ScopeDir(w.ID), "docs")
	return dir, os.MkdirAll(dir, 0o700)
}
