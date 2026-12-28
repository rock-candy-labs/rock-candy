package store

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// SuggestProject records that a workspace seems to depend on a repository it
// does not have. The person decides in the inbox; nothing is cloned before.
func (s *Store) SuggestProject(workspace, address, why, from string) (Notice, error) {
	w, err := s.Workspace(workspace)
	if err != nil {
		return Notice{}, err
	}
	if address = strings.TrimSpace(address); address == "" {
		return Notice{}, errors.New("enter the git address of the repository")
	}
	if !IsRemote(address) {
		if address, err = absolute(address); err != nil {
			return Notice{}, err
		}
		if !exists(address) {
			return Notice{}, fmt.Errorf("%s does not exist; to propose a new project, use --new with only its name", address)
		}
	}
	if why, err = learning(why); err != nil {
		return Notice{}, fmt.Errorf("explain where the dependency shows up: %w", err)
	}
	if p, ok := s.projectAt(address); ok && slices.Contains(w.Projects, p.ID) {
		return Notice{}, fmt.Errorf("%s is already in %s", p.Name, w.Name)
	}
	notices, err := s.Inbox()
	if err != nil {
		return Notice{}, err
	}
	for _, n := range notices {
		if n.Kind == "project" && n.Workspace == w.ID && (n.Address == address || sameRemote(n.Address, address)) {
			return n, nil // already suggested
		}
	}
	return s.notify(Notice{Kind: "project", Workspace: w.ID, Address: address, Text: why, From: from})
}

// projectAt finds a registered project by its git address or folder.
func (s *Store) projectAt(address string) (Project, bool) {
	all, err := s.Projects()
	if err != nil {
		return Project{}, false
	}
	for _, p := range all {
		if sameRemote(p.Remote, address) || (p.Path != "" && p.Path == address) {
			return p, true
		}
	}
	return Project{}, false
}

// AcceptProject registers the suggested repository, cloning it when needed,
// adds it to the workspace and takes the suggestion out of the inbox.
func (s *Store) AcceptProject(id, name string, in io.Reader, out io.Writer) (Project, error) {
	n, err := s.Notice(id)
	if err != nil {
		return Project{}, err
	}
	if n.Kind != "project" {
		return Project{}, errors.New("this notice does not suggest a project")
	}
	if n.ProposesNew() {
		return Project{}, fmt.Errorf("%s is a new project; choose the folder to create it in", n.Name)
	}
	p, ok := s.projectAt(n.Address)
	if !ok {
		if p, err = s.AddProject(n.Address, name, in, out); err != nil {
			return p, err
		}
	}
	w, err := s.Workspace(n.Workspace)
	if err != nil {
		return p, err
	}
	if !slices.Contains(w.Projects, p.ID) {
		if err := s.Attach(w.ID, p.ID); err != nil {
			return p, err
		}
	}
	return p, s.Dismiss(id)
}
