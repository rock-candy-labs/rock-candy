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

// Task is a unit of work in a workspace. Its record is synced; its folder, with
// one git worktree per versioned project, exists only on this machine.
type Task struct {
	ID        string `yaml:"-"`
	Workspace string `yaml:"-"`
	Title     string `yaml:"title"`
	Source    string `yaml:"source,omitempty"` // card or document, if any
	// Description is free text, for tasks that have no card or document.
	Description string   `yaml:"description,omitempty"`
	Projects    []string `yaml:"projects,omitempty"`
	Archived    bool     `yaml:"archived,omitempty"`
}

func (t Task) Branch() string { return "task/" + t.ID }

func (s *Store) taskFile(workspace, id string) string {
	return filepath.Join(s.ScopeDir(workspace), "tasks", id, "task.yaml")
}

func (s *Store) TaskDir(t Task) string {
	return filepath.Join(s.Root, "tasks", t.Workspace, t.ID)
}

func (s *Store) Worktree(t Task, project string) string {
	return filepath.Join(s.TaskDir(t), project)
}

func (s *Store) AddTask(workspace, title, description, source string) (Task, error) {
	w, err := s.Workspace(workspace)
	if err != nil {
		return Task{}, err
	}
	id := Slug(title)
	if len(id) > 50 {
		id = strings.Trim(id[:50], "-")
	}
	t := Task{ID: id, Workspace: w.ID, Title: strings.TrimSpace(title), Description: strings.TrimSpace(description), Source: strings.TrimSpace(source)}
	if t.ID == "" {
		return t, errors.New("enter a title with letters or numbers")
	}
	if exists(s.taskFile(w.ID, t.ID)) {
		return t, fmt.Errorf("task %q already exists", t.ID)
	}
	return t, write(s.taskFile(w.ID, t.ID), t)
}

// Tasks lists the open tasks of a workspace.
func (s *Store) Tasks(workspace string) ([]Task, error) { return s.tasks(workspace, false) }

// ArchivedTasks lists the others.
func (s *Store) ArchivedTasks(workspace string) ([]Task, error) { return s.tasks(workspace, true) }

func (s *Store) tasks(workspace string, archived bool) ([]Task, error) {
	workspace = Slug(workspace)
	all, err := list(filepath.Join(s.ScopeDir(workspace), "tasks"), "task.yaml", func(id string) (Task, error) {
		return s.Task(workspace, id)
	})
	return slices.DeleteFunc(all, func(t Task) bool { return t.Archived != archived }), err
}

func (s *Store) Task(workspace, ref string) (Task, error) {
	t := Task{ID: Slug(ref), Workspace: Slug(workspace)}
	if t.ID == "" || t.Workspace == "" || !exists(s.taskFile(t.Workspace, t.ID)) {
		return t, fmt.Errorf("task %q not found in %q", ref, workspace)
	}
	return t, read(s.taskFile(t.Workspace, t.ID), &t)
}

// AddTaskProject includes a project in the task and creates its worktree, when
// the project has git.
func (s *Store) AddTaskProject(t Task, project string, in io.Reader, out io.Writer) error {
	w, err := s.Workspace(t.Workspace)
	if err != nil {
		return err
	}
	id := Slug(project)
	if !slices.Contains(w.Projects, id) {
		return fmt.Errorf("%s is not in %s", project, w.Name)
	}
	if err := s.prepare(t, id, in, out); err != nil {
		return err
	}
	if !slices.Contains(t.Projects, id) {
		t.Projects = append(t.Projects, id)
	}
	return write(s.taskFile(t.Workspace, t.ID), t)
}

// EditTask changes the texts of a task. The id and the branch stay the same.
func (s *Store) EditTask(workspace, id, title, description, source string) error {
	t, err := s.Task(workspace, id)
	if err != nil {
		return err
	}
	if t.Title = strings.TrimSpace(title); t.Title == "" {
		return errors.New("enter a title")
	}
	t.Description, t.Source = strings.TrimSpace(description), strings.TrimSpace(source)
	return write(s.taskFile(t.Workspace, t.ID), t)
}

// ReopenTask brings an archived task back, without projects removed since then.
// Opening the agent recreates its worktrees from the branches.
func (s *Store) ReopenTask(workspace, id string) error {
	t, err := s.Task(workspace, id)
	if err != nil {
		return err
	}
	t.Archived = false
	t.Projects = slices.DeleteFunc(t.Projects, func(p string) bool { return !exists(s.projectFile(p)) })
	return write(s.taskFile(t.Workspace, t.ID), t)
}

// PrepareTask creates the worktrees that are missing on this machine.
func (s *Store) PrepareTask(t Task, in io.Reader, out io.Writer) error {
	for _, id := range t.Projects {
		if err := s.prepare(t, id, in, out); err != nil {
			return err
		}
	}
	return os.MkdirAll(s.TaskDir(t), 0o700)
}

func (s *Store) prepare(t Task, project string, in io.Reader, out io.Writer) error {
	dest := s.Worktree(t, project)
	if exists(dest) {
		return nil
	}
	p, err := s.Project(project)
	if err != nil {
		return err
	}
	if p.Path == "" {
		return fmt.Errorf("%s is not on this machine; sync or register its folder", p.Name)
	}
	if s.InPlace(t, project) {
		return s.workInPlace(t, p, out)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	if p.Remote != "" {
		if err := gitStream(in, out, "-C", p.Path, "fetch", "-q", "origin"); err != nil {
			fmt.Fprintf(out, "Using the last known state of %s: %v\n", p.Name, err)
		}
	}
	has := func(ref string) bool {
		_, err := git(p.Path, "rev-parse", "--verify", "-q", ref)
		return err == nil
	}
	if !hasCommits(p.Path) { // nor in the remote, fetched above
		return s.workInPlace(t, p, out)
	}
	// Forget worktrees whose folder was deleted by hand.
	git(p.Path, "worktree", "prune")
	args := []string{"-C", p.Path, "worktree", "add"}
	switch branch := t.Branch(); {
	case has("refs/heads/" + branch):
		args = append(args, dest, branch)
	case has("refs/remotes/origin/" + branch):
		args = append(args, "--track", "-b", branch, dest, "origin/"+branch)
	default:
		args = append(args, "--no-track", "-b", branch, dest, base(p.Path))
	}
	if err := gitStream(in, out, args...); err != nil {
		return err
	}
	if p.Setup == "" {
		return nil
	}
	fmt.Fprintf(out, "%s: %s\n", p.Name, p.Setup)
	cmd := exec.Command("sh", "-c", p.Setup)
	cmd.Dir, cmd.Env = dest, append(os.Environ(), "ROCK_CANDY_SOURCE="+p.Path)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("the worktree was created, but the setup command of %s failed: %w", p.Name, err)
	}
	return nil
}

// workInPlace makes the task use the project's own folder from now on.
func (s *Store) workInPlace(t Task, p Project, out io.Writer) error {
	why := "is not versioned"
	if !p.Unversioned() {
		why = "has no commits to make a worktree from"
		if hasCommits(p.Path) {
			why = "was not versioned when the task started"
		}
	}
	fmt.Fprintf(out, "%s %s: the task works directly in %s\n", p.Name, why, p.Path)
	return s.setInPlace(t, p.ID)
}

// ArchiveTask hides the task and removes its clean worktrees. Branches stay in
// the repositories, and a project used in its own folder is not touched. It returns the worktrees kept for having unsaved changes.
func (s *Store) ArchiveTask(t Task) (kept []string, err error) {
	for _, id := range t.Projects {
		dir := s.Worktree(t, id)
		if !exists(dir) || s.InPlace(t, id) {
			continue
		}
		p, err := s.Project(id)
		if err == nil {
			// Git refuses when there are modified or new files.
			_, err = git(p.Path, "worktree", "remove", dir)
		}
		if err != nil {
			kept = append(kept, dir)
		}
	}
	t.Archived = true
	if err := write(s.taskFile(t.Workspace, t.ID), t); err != nil {
		return kept, err
	}
	return kept, s.leavePlace(t)
}

// RemoveTask deletes the task's record and folder. It refuses while a worktree
// has unsaved changes. A branch is deleted only if it was already merged.
func (s *Store) RemoveTask(workspace, id string) error {
	t, err := s.Task(workspace, id)
	if err != nil {
		return err
	}
	// Look at the folder too: a project may have left the registry or the task.
	worktrees, err := filepath.Glob(filepath.Join(s.TaskDir(t), "*", ".git"))
	if err != nil {
		return err
	}
	if err := s.holdsProject(s.TaskDir(t)); err != nil {
		return err
	}
	for _, file := range worktrees {
		dir := filepath.Dir(file)
		if files, err := git(dir, "status", "--porcelain"); err != nil || files != "" {
			return fmt.Errorf("%s has unsaved changes; commit or discard them first", dir)
		}
	}
	for _, file := range worktrees {
		dir := filepath.Dir(file)
		repo, err := git(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return err
		}
		if _, err := git(repo, "worktree", "remove", dir); err != nil {
			return fmt.Errorf("could not remove the worktree %s", dir)
		}
		git(repo, "branch", "-d", t.Branch())
	}
	if err := os.RemoveAll(s.TaskDir(t)); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Dir(s.taskFile(t.Workspace, t.ID))); err != nil {
		return err
	}
	return s.leavePlace(t)
}

// base is the main branch as last fetched, or HEAD without a remote.
func base(repo string) string {
	if ref, err := git(repo, "symbolic-ref", "--short", "-q", "refs/remotes/origin/HEAD"); err == nil {
		return ref
	}
	for _, ref := range []string{"origin/main", "origin/master"} {
		if _, err := git(repo, "rev-parse", "--verify", "-q", ref); err == nil {
			return ref
		}
	}
	return "HEAD"
}

// taskBase is the commit where the task's branch left the main one.
func (s *Store) taskBase(t Task, project string) (string, error) {
	p, err := s.Project(project)
	if err != nil {
		return "", err
	}
	main, err := git(p.Path, "rev-parse", base(p.Path))
	if err != nil {
		return "", err
	}
	return git(s.Worktree(t, project), "merge-base", "HEAD", main)
}

// Changed reports whether the task altered the project, committed or not.
// In the project's own folder, nobody can tell what the task did.
func (s *Store) Changed(t Task, project string) bool {
	dir := s.Worktree(t, project)
	if !exists(dir) || s.InPlace(t, project) {
		return false
	}
	if files, err := git(dir, "status", "--porcelain"); err == nil && files != "" {
		return true
	}
	from, err := s.taskBase(t, project)
	if err != nil {
		return false
	}
	_, err = git(dir, "diff", "--quiet", from)
	return err != nil
}

// Diff shows what the task altered in the project, committed or not.
func (s *Store) Diff(t Task, project string) (string, error) {
	if s.InPlace(t, project) {
		return "", errInPlace
	}
	from, err := s.taskBase(t, project)
	if err != nil {
		return "", err
	}
	dir := s.Worktree(t, project)
	diff, err := git(dir, "diff", from)
	if err != nil {
		return "", err
	}
	if added, _ := git(dir, "ls-files", "--others", "--exclude-standard"); added != "" {
		diff += "\n\nNew files, not committed:\n" + added
	}
	return diff, nil
}

// Impact is a project altered by a task that another workspace also uses.
type Impact struct {
	Project   Project
	Workspace Workspace
}

func (s *Store) Impacts(t Task) ([]Impact, error) {
	var found []Impact
	for _, id := range t.Projects {
		if !s.Changed(t, id) {
			continue
		}
		p, err := s.Project(id)
		if err != nil {
			return nil, err
		}
		using, err := s.WorkspacesUsing(id)
		if err != nil {
			return nil, err
		}
		for _, w := range using {
			if w.ID != t.Workspace {
				found = append(found, Impact{p, w})
			}
		}
	}
	return found, nil
}

// ImpactReport is where the analysis of an impact is saved.
func (s *Store) ImpactReport(t Task, i Impact) string {
	return filepath.Join(s.TaskDir(t), "impact", i.Project.ID+"--"+i.Workspace.ID+".md")
}
