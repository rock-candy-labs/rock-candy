package store

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ProposesNew reports whether the notice proposes a project that does not exist
// yet. It has a name and no address: the person chooses the folder.
func (n Notice) ProposesNew() bool { return n.Kind == "project" && n.Name != "" }

// ProposeProject records an agent's idea of a new project for a workspace.
// Nothing is created before the person approves it.
func (s *Store) ProposeProject(workspace, name, why, from string) (Notice, error) {
	w, err := s.Workspace(workspace)
	if err != nil {
		return Notice{}, err
	}
	name = strings.Join(strings.Fields(name), " ")
	if IsRemote(name) || strings.ContainsAny(name, `/\`) {
		return Notice{}, errors.New("give a new project only a name; the person chooses its folder")
	}
	if Slug(name) == "" {
		return Notice{}, errors.New("enter a name with letters or numbers")
	}
	if why, err = learning(why); err != nil {
		return Notice{}, fmt.Errorf("explain why the project is needed: %w", err)
	}
	if p, ok, err := s.projectNamed(name); err != nil {
		return Notice{}, err
	} else if ok && slices.Contains(w.Projects, p.ID) {
		return Notice{}, fmt.Errorf("%s is already in %s", p.Name, w.Name)
	} else if ok {
		return Notice{}, fmt.Errorf("%s is already registered; suggest it by its address: %s", p.Name, cmp.Or(p.Remote, p.Path, "not known on this machine"))
	}
	notices, err := s.Inbox()
	if err != nil {
		return Notice{}, err
	}
	for _, n := range notices {
		if n.ProposesNew() && n.Workspace == w.ID && Slug(n.Name) == Slug(name) {
			return n, nil // already proposed
		}
	}
	return s.notify(Notice{Kind: "project", Workspace: w.ID, Name: name, Text: why, From: from})
}

// projectNamed finds a registered project by its id or by the name it shows.
func (s *Store) projectNamed(name string) (Project, bool, error) {
	all, err := s.Projects()
	i := slices.IndexFunc(all, func(p Project) bool { return p.ID == Slug(name) || Slug(p.Name) == Slug(name) })
	if err != nil || i < 0 {
		return Project{}, false, err
	}
	return all[i], true, nil
}

// NewFolder is the folder that a new project gets inside parent, named after
// it. It changes nothing, and refuses what CreateProject could not use.
func (s *Store) NewFolder(parent, name string) (string, error) {
	id := Slug(name)
	if id == "" {
		return "", errors.New("enter a name with letters or numbers")
	}
	if p, ok, err := s.projectNamed(name); err != nil {
		return "", err
	} else if ok {
		return "", fmt.Errorf("project %q already exists; use another name", p.ID)
	}
	if parent = strings.TrimSpace(parent); parent == "" {
		return "", errors.New("enter the folder to create the project in")
	}
	if IsRemote(parent) {
		return "", errors.New("enter a folder of this machine")
	}
	parent, err := absolute(parent)
	if err != nil {
		return "", err
	}
	// A missing parent is more likely a typo than a wish for more folders.
	if info, err := os.Stat(parent); errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s does not exist", parent)
	} else if err != nil {
		return "", err
	} else if !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", parent)
	}
	if parent, err = filepath.EvalSymlinks(parent); err != nil {
		return "", err
	}
	path := filepath.Join(parent, id)
	if _, err := os.Lstat(path); err == nil {
		if path, err = filepath.EvalSymlinks(path); err != nil {
			return "", err
		}
		if info, err := os.Stat(path); err != nil {
			return "", err
		} else if !info.IsDir() {
			return "", fmt.Errorf("%s already exists and is not a folder", path)
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return "", err
		}
		if len(entries) > 0 {
			return "", fmt.Errorf("%s already exists and is not empty; choose another folder or name", path)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return path, s.apartFromData(path)
}

// CreateProject approves a proposed project: it creates its folder inside
// parent, empty and without git, registers it and adds it to the workspace.
// When a step fails, what was done before is undone and the proposal stays.
func (s *Store) CreateProject(id, name, parent string) (Project, error) {
	n, err := s.Notice(id)
	if err != nil {
		return Project{}, err
	}
	if !n.ProposesNew() {
		return Project{}, errors.New("this notice does not propose a new project")
	}
	if _, err := s.Workspace(n.Workspace); err != nil {
		return Project{}, err
	}
	name = cmp.Or(strings.TrimSpace(name), n.Name)
	path, err := s.NewFolder(parent, name)
	if err != nil {
		return Project{}, err
	}
	made := os.Mkdir(path, 0o755)
	if made != nil && !errors.Is(made, fs.ErrExist) {
		return Project{}, made
	}
	undoFolder := func() {
		if made == nil {
			os.Remove(path) // only works while it is empty
		}
	}
	p, err := s.AddFolder(path, name)
	if err != nil {
		undoFolder()
		return p, errors.Join(err, s.updateLocal(func(l *local) {
			if l.Projects[Slug(name)] == path {
				delete(l.Projects, Slug(name))
			}
		}))
	}
	if err := s.Attach(n.Workspace, p.ID); err != nil {
		undoFolder()
		return p, errors.Join(err, s.RemoveProject(p.ID))
	}
	return p, s.Dismiss(id)
}
