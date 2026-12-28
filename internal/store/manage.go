package store

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Renaming changes only the displayed name. Ids are folder names that other
// files, branches and machines refer to, so they stay.

func (s *Store) RenameWorkspace(ref, name, description string) error {
	if name = strings.TrimSpace(name); Slug(name) == "" {
		return errors.New("enter a name with letters or numbers")
	}
	return s.update(ref, func(w *Workspace) error {
		w.Name, w.Description = name, strings.TrimSpace(description)
		return nil
	})
}

func (s *Store) RenameProject(ref, name string) error {
	p, err := s.Project(ref)
	if err != nil {
		return err
	}
	if p.Name = strings.TrimSpace(name); Slug(p.Name) == "" {
		return errors.New("enter a name with letters or numbers")
	}
	return write(s.projectFile(p.ID), p)
}

// RemoveWorkspace deletes the workspace's data. It refuses while tasks are open
// or a worktree still exists, since that could hide work in progress.
func (s *Store) RemoveWorkspace(ref string) error {
	w, err := s.Workspace(ref)
	if err != nil {
		return err
	}
	open, err := s.Tasks(w.ID)
	if err != nil {
		return err
	}
	if len(open) > 0 {
		return fmt.Errorf("%s has %d open task(s); archive them first", w.Name, len(open))
	}
	worktrees, err := filepath.Glob(filepath.Join(s.Root, "tasks", w.ID, "*", "*", ".git"))
	if err != nil {
		return err
	}
	if len(worktrees) > 0 {
		return fmt.Errorf("%s still has a worktree with unsaved changes: %s", w.Name, filepath.Dir(worktrees[0]))
	}
	if err := os.RemoveAll(s.ScopeDir(w.ID)); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(s.Root, "conversations", w.ID)); err != nil {
		return err
	}
	return s.updateLocal(func(l *local) {
		for key := range l.Documents {
			if strings.HasPrefix(key, w.ID+"/") {
				delete(l.Documents, key)
			}
		}
	})
}

// RemoveProject unregisters a project that nothing uses. Its folder stays,
// even when Rock Candy cloned it.
func (s *Store) RemoveProject(ref string) error {
	p, err := s.Project(ref)
	if err != nil {
		return err
	}
	workspaces, err := s.Workspaces()
	if err != nil {
		return err
	}
	for _, w := range workspaces {
		if slices.Contains(w.Projects, p.ID) {
			return fmt.Errorf("%s is used in %s; take it out first", p.Name, w.Name)
		}
		tasks, err := s.Tasks(w.ID)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			if slices.Contains(t.Projects, p.ID) {
				return fmt.Errorf("%s is used in the task %q; archive it first", p.Name, t.Title)
			}
		}
	}
	if err := os.RemoveAll(filepath.Dir(s.projectFile(p.ID))); err != nil {
		return err
	}
	return s.updateLocal(func(l *local) {
		delete(l.Projects, p.ID)
		// Only archived tasks may still name it.
		for ref, projects := range l.InPlace {
			l.InPlace[ref] = slices.DeleteFunc(projects, func(id string) bool { return id == p.ID })
		}
	})
}

// Fetch updates what is known about the remotes of the given projects, or of
// all. It does not touch branches or files. One failure does not stop the others.
func (s *Store) Fetch(refs []string, in io.Reader, out io.Writer) error {
	if len(refs) == 0 {
		all, err := s.Projects()
		if err != nil {
			return err
		}
		for _, p := range all {
			refs = append(refs, p.ID)
		}
	}
	var failed []error
	for _, ref := range refs {
		p, err := s.Project(ref)
		if err == nil && p.Path != "" && p.Remote != "" {
			fmt.Fprintln(out, "Fetching", p.Name)
			err = gitStream(in, out, "-C", p.Path, "fetch", "-q", "origin")
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", ref, err))
		}
	}
	return errors.Join(failed...)
}
