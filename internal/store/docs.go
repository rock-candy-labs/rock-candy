package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// DefaultDocs are documentation paths looked for in every repository. The global
// scope and each workspace add their own, such as a company's conventions.
var DefaultDocs = []string{"AGENTS.md", "CLAUDE.md", "docs", "knowledge"}

type settings struct {
	Docs []string `yaml:"docs,omitempty"`
}

func (s *Store) settingsFile() string { return filepath.Join(s.ScopeDir(""), "settings.yaml") }

// DocsList returns the paths added by the global scope, or by a workspace.
func (s *Store) DocsList(workspace string) ([]string, error) {
	if workspace != "" {
		w, err := s.Workspace(workspace)
		return w.Docs, err
	}
	var st settings
	err := read(s.settingsFile(), &st)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return st.Docs, err
}

// SetDocs replaces the paths added by the global scope, or by a workspace. They
// are relative to a repository's root and may use * as in */knowledge.
func (s *Store) SetDocs(workspace string, paths []string) error {
	var clean []string
	for _, p := range paths {
		p = strings.Trim(strings.TrimSpace(p), "/")
		if p == "" || slices.Contains(clean, p) {
			continue
		}
		if !filepath.IsLocal(p) {
			return fmt.Errorf("%q must be a path inside the repository", p)
		}
		if _, err := filepath.Match(p, ""); err != nil {
			return fmt.Errorf("%q is not a valid pattern", p)
		}
		clean = append(clean, p)
	}
	if workspace != "" {
		return s.update(workspace, func(w *Workspace) error { w.Docs = clean; return nil })
	}
	return write(s.settingsFile(), settings{Docs: clean})
}

// DocPatterns sums the defaults, the global paths and those of the workspace.
// Without a workspace, it uses those of every workspace that has the project.
func (s *Store) DocPatterns(project, workspace string) ([]string, error) {
	patterns := slices.Clone(DefaultDocs)
	global, err := s.DocsList("")
	if err != nil {
		return nil, err
	}
	patterns = append(patterns, global...)
	var workspaces []Workspace
	if workspace != "" {
		w, err := s.Workspace(workspace)
		if err != nil {
			return nil, err
		}
		workspaces = []Workspace{w}
	} else if workspaces, err = s.WorkspacesUsing(project); err != nil {
		return nil, err
	}
	for _, w := range workspaces {
		patterns = append(patterns, w.Docs...)
	}
	slices.Sort(patterns)
	return slices.Compact(patterns), nil
}

// FindDocs lists the documentation that exists in a copy of the repository,
// relative to its root.
func FindDocs(root string, patterns []string) []string {
	var found []string
	for _, p := range patterns {
		matches, _ := filepath.Glob(filepath.Join(root, p))
		for _, m := range matches {
			if rel, err := filepath.Rel(root, m); err == nil && !slices.Contains(found, rel) {
				found = append(found, rel)
			}
		}
	}
	slices.Sort(found)
	return found
}
