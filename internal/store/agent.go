package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Agent is an agent the person registered: any program that runs in a
// terminal. The list is per machine, since it holds commands to run and depends
// on what is installed.
type Agent struct {
	ID      string `yaml:"id"`
	Name    string `yaml:"name"`
	Command string `yaml:"command"`           // {prompt} is where the request goes
	Resume  string `yaml:"resume,omitempty"`  // continues the last conversation of the folder
	Folders string `yaml:"folders,omitempty"` // gives access to {dir}, once per folder
}

func (s *Store) Agents() ([]Agent, error) {
	l, err := s.local()
	return l.Agents, err
}

// SaveAgent adds an agent or, when its id exists, changes it. Without an id, it
// comes from the name.
func (s *Store) SaveAgent(a Agent) (Agent, error) {
	a.Name, a.Command = strings.TrimSpace(a.Name), strings.TrimSpace(a.Command)
	a.Resume, a.Folders = strings.TrimSpace(a.Resume), strings.TrimSpace(a.Folders)
	added := a.ID == ""
	if added {
		a.ID = Slug(a.Name)
	}
	if a.Name == "" || a.ID == "" {
		return a, errors.New("enter a name")
	}
	if a.Command == "" {
		return a, errors.New("enter the command that opens the agent")
	}
	if a.Folders != "" && !strings.Contains(a.Folders, "{dir}") {
		return a, errors.New("the folder access needs {dir}, as in --add-dir {dir}")
	}
	l, err := s.local()
	if err != nil {
		return a, err
	}
	i := slices.IndexFunc(l.Agents, func(o Agent) bool { return o.ID == a.ID })
	if added && i >= 0 {
		return a, fmt.Errorf("%s already exists", a.ID)
	}
	return a, s.updateLocal(func(l *local) {
		if i := slices.IndexFunc(l.Agents, func(o Agent) bool { return o.ID == a.ID }); i >= 0 {
			l.Agents[i] = a
		} else {
			l.Agents = append(l.Agents, a)
		}
	})
}

// RemoveAgent takes a registered agent off the list. The program stays.
func (s *Store) RemoveAgent(id string) error {
	list, err := s.Agents()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(list, func(a Agent) bool { return a.ID == id }) {
		return fmt.Errorf("agent %q is not registered", id)
	}
	return s.updateLocal(func(l *local) {
		l.Agents = slices.DeleteFunc(l.Agents, func(a Agent) bool { return a.ID == id })
	})
}
