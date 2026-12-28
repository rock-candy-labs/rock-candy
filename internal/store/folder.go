package store

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// A project may be a plain folder, to try something out before versioning it.
// A task then works in the folder itself, since there is no repository to make
// a worktree from. The same goes for a repository without commits.

// Unversioned reports whether the project is a folder without git. It is false
// when the project is not on this machine, where nobody can tell. Git itself is
// not asked, because it would answer for a repository around the folder.
func (p Project) Unversioned() bool {
	return p.Path != "" && !exists(filepath.Join(p.Path, ".git"))
}

// HasCommits reports whether tasks can have a worktree of the project.
func (p Project) HasCommits() bool { return p.Path != "" && !p.Unversioned() && hasCommits(p.Path) }

// RepositoryAround is the repository that a folder is inside of, when it is not
// its top. AddProject would register that one, and AddFolder only the folder.
func RepositoryAround(source string) string {
	if IsRemote(source) {
		return ""
	}
	path, err := absolute(strings.TrimSpace(source))
	if err != nil {
		return ""
	}
	if path, err = filepath.EvalSymlinks(path); err != nil {
		return ""
	}
	if top, err := git(path, "rev-parse", "--show-toplevel"); err == nil && top != path {
		return top
	}
	return ""
}

// RepositoryOver is the repository that has the parent of a folder, which may
// not exist yet, or empty.
func RepositoryOver(path string) string {
	top, err := git(filepath.Dir(path), "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	return top
}

// AddFolder registers the folder itself, even when it is inside a repository or
// has some inside.
func (s *Store) AddFolder(path, name string) (Project, error) {
	if IsRemote(path) {
		return Project{}, errors.New("enter a folder of this machine")
	}
	return s.addProject(path, name, true, nil, io.Discard)
}

// projectFolder is where a local project starts: the top of its repository, or
// the folder itself when it is in none or was asked for alone.
func (s *Store) projectFolder(path string, alone bool) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("%s does not exist", path)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", path)
	}
	cmd := exec.Command("git", "-C", path, "rev-parse", "--show-toplevel")
	cmd.Env = append(os.Environ(), "LC_ALL=C") // the message is read below
	var problem strings.Builder
	cmd.Stderr = &problem
	out, err := cmd.Output()
	if err == nil && (!alone || exists(filepath.Join(path, ".git"))) {
		return strings.TrimSpace(string(out)), nil
	}
	// A repository that git refuses to open is not a plain folder.
	if err != nil && (exists(filepath.Join(path, ".git")) || !strings.Contains(problem.String(), "not a git repository")) {
		return "", fmt.Errorf("git cannot use %s: %s", path, strings.TrimSpace(problem.String()))
	}
	// Git answers with the real path, so a folder that gets git later matches.
	if path, err = filepath.EvalSymlinks(path); err != nil {
		return "", err
	}
	return path, s.apartFromData(path)
}

// apartFromData refuses a real path that has Rock Candy's data or is inside it.
// Removing a task or a workspace would delete a project kept inside it, and a
// folder around the data, such as the home folder, is a slip.
func (s *Store) apartFromData(path string) error {
	root := s.Root
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	if inside(root, path) || inside(path, root) {
		return fmt.Errorf("%s has Rock Candy's own data, or is inside it; choose another folder", path)
	}
	return nil
}

// inside reports whether path is dir or something below it.
func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}

// StartGit creates a repository in a project's folder. It commits nothing: what
// goes in the first commit is the person's choice.
func (s *Store) StartGit(project string, in io.Reader, out io.Writer) error {
	p, err := s.Project(project)
	if err != nil {
		return err
	}
	if p.Path == "" {
		return fmt.Errorf("%s is not on this machine; register its folder", p.Name)
	}
	if !p.Unversioned() {
		return fmt.Errorf("%s already uses git", p.Name)
	}
	return gitStream(in, out, "init", "-q", "--", p.Path)
}

// hasCommits reports whether there is something to make a worktree from.
func hasCommits(repo string) bool {
	_, err := git(repo, "rev-parse", "--verify", "-q", base(repo)+"^{commit}")
	return err == nil
}

// origin is the address of a repository's remote, or empty.
func origin(repo string) string {
	address, err := git(repo, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return withoutCredentials(address)
}

// saveRemotes writes the addresses that the repositories got after they were
// registered. Project already reads them, but only the file is synced.
func (s *Store) saveRemotes() error {
	all, err := s.Projects()
	if err != nil {
		return err
	}
	for _, p := range all {
		var saved Project
		if err := read(s.projectFile(p.ID), &saved); err != nil {
			return err
		}
		if saved.Remote != p.Remote {
			if err := write(s.projectFile(p.ID), p); err != nil {
				return err
			}
		}
	}
	return nil
}

func taskRef(t Task) string { return t.Workspace + "/" + t.ID }

// InPlace reports whether the task works in the project's own folder, not in a
// worktree. It is decided once, when the task gets the project, so starting git
// does not move a task away from the files it is changing.
func (s *Store) InPlace(t Task, project string) bool {
	dir := s.Worktree(t, project)
	if exists(filepath.Join(dir, ".git")) {
		return false
	}
	if l, err := s.local(); err == nil && slices.Contains(l.InPlace[taskRef(t)], project) {
		return true
	}
	p, err := s.Project(project)
	if err != nil || p.Path == "" {
		return false
	}
	return p.Unversioned() || (!exists(dir) && p.Remote == "" && !hasCommits(p.Path))
}

func (s *Store) setInPlace(t Task, project string) error {
	return s.updateLocal(func(l *local) {
		if ref := taskRef(t); !slices.Contains(l.InPlace[ref], project) {
			l.InPlace[ref] = append(l.InPlace[ref], project)
		}
	})
}

// leavePlace forgets where the task worked. The project's folder is not touched.
func (s *Store) leavePlace(t Task) error {
	l, err := s.local()
	if _, ok := l.InPlace[taskRef(t)]; err != nil || !ok {
		return err
	}
	return s.updateLocal(func(l *local) { delete(l.InPlace, taskRef(t)) })
}

// SameFolder lists the other open tasks that work in the project's own folder,
// in any workspace. They change the same files.
func (s *Store) SameFolder(t Task, project string) ([]Task, error) {
	l, err := s.local()
	if err != nil {
		return nil, err
	}
	var found []Task
	for ref, projects := range l.InPlace {
		workspace, id, _ := strings.Cut(ref, "/")
		if ref == taskRef(t) || !slices.Contains(projects, project) {
			continue
		}
		// Another machine may have archived or removed it.
		if other, err := s.Task(workspace, id); err == nil && !other.Archived {
			found = append(found, other)
		}
	}
	slices.SortFunc(found, func(a, b Task) int { return strings.Compare(taskRef(a), taskRef(b)) })
	return found, nil
}

// holdsProject refuses to delete a folder with a project inside.
func (s *Store) holdsProject(dir string) error {
	all, err := s.Projects()
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	for _, p := range all {
		if p.Path != "" && inside(dir, p.Path) {
			return fmt.Errorf("the project %s is inside %s, which would be deleted; move it first", p.Name, dir)
		}
	}
	return nil
}

var errInPlace = errors.New("the task works in the project's own folder, so there is no diff")
