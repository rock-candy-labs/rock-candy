// Package store keeps Rock Candy's data as plain YAML files that a person can
// read and edit without the tool.
package store

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"gopkg.in/yaml.v3"
)

// Project is a repository, or a folder without git. It is registered once and
// shared by workspaces.
type Project struct {
	ID     string `yaml:"-"`
	Name   string `yaml:"name"`
	Path   string `yaml:"-"` // where it is on this machine; empty when absent
	Remote string `yaml:"remote,omitempty"`
	// Setup is a shell command that prepares a new worktree. It runs inside the
	// worktree, with the main clone in $ROCK_CANDY_SOURCE.
	Setup string `yaml:"setup,omitempty"`
}

// Link points to an external page, or to a document copied into the workspace
// (docs/<file>) so that it travels with it.
type Link struct {
	Title  string `yaml:"title"`
	Target string `yaml:"target"`
}

// Workspace is an end-to-end product made of projects and references.
type Workspace struct {
	ID          string   `yaml:"-"`
	Name        string   `yaml:"name"`
	Description string   `yaml:"description,omitempty"`
	Projects    []string `yaml:"projects,omitempty"`
	Links       []Link   `yaml:"links,omitempty"`
	// Docs are paths of documentation inside repositories, added to the defaults.
	Docs []string `yaml:"docs,omitempty"`
}

type Store struct{ Root string }

// Open uses ROCK_CANDY_HOME when set, otherwise ~/.rock-candy.
func Open() (*Store, error) {
	root := os.Getenv("ROCK_CANDY_HOME")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		root = filepath.Join(home, ".rock-candy")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	return &Store{Root: root}, checkFolder(root, root)
}

// Slug turns a name into an id that is safe as a folder name.
func Slug(name string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case unicode.Is(unicode.Mn, r): // accent split from its letter
		default:
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
				b.WriteByte('-')
			}
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

func (s *Store) projectFile(id string) string {
	return filepath.Join(s.Root, "projects", id, "project.yaml")
}

func (s *Store) workspaceFile(id string) string {
	return filepath.Join(s.Root, "workspaces", id, "workspace.yaml")
}

func (s *Store) Project(ref string) (Project, error) {
	p := Project{ID: Slug(ref)}
	err := read(s.projectFile(p.ID), &p)
	if errors.Is(err, fs.ErrNotExist) {
		err = fmt.Errorf("project %q not found", ref)
	}
	if err != nil {
		return p, err
	}
	l, err := s.local()
	for _, path := range []string{l.Projects[p.ID], s.cloneDir(p.ID)} {
		if p.Path == "" && path != "" && exists(path) {
			p.Path = path
		}
	}
	// The repository may have got a remote after it was registered.
	if p.Remote == "" && p.Path != "" && !p.Unversioned() {
		p.Remote = origin(p.Path)
	}
	return p, err
}

func (s *Store) Workspace(ref string) (Workspace, error) {
	w := Workspace{ID: Slug(ref)}
	err := read(s.workspaceFile(w.ID), &w)
	if errors.Is(err, fs.ErrNotExist) {
		err = fmt.Errorf("workspace %q not found", ref)
	}
	return w, err
}

// Links lists the registered links, then any other file found in the
// workspace's docs folder, such as documents written by an agent.
func (s *Store) Links(w Workspace) ([]Link, error) {
	links := slices.Clone(w.Links)
	dir := s.ScopeDir(w.ID)
	err := filepath.WalkDir(filepath.Join(dir, "docs"), func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if target := filepath.ToSlash(rel); !slices.ContainsFunc(links, func(l Link) bool { return l.Target == target }) {
			links = append(links, Link{Title: strings.TrimPrefix(target, "docs/"), Target: target})
		}
		return err
	})
	return links, err
}

func (s *Store) Projects() ([]Project, error) {
	return list(filepath.Join(s.Root, "projects"), "project.yaml", s.Project)
}

func (s *Store) Workspaces() ([]Workspace, error) {
	return list(filepath.Join(s.Root, "workspaces"), "workspace.yaml", s.Workspace)
}

// WorkspacesUsing lists the workspaces a project belongs to.
func (s *Store) WorkspacesUsing(projectID string) ([]Workspace, error) {
	all, err := s.Workspaces()
	return slices.DeleteFunc(all, func(w Workspace) bool {
		return !slices.Contains(w.Projects, projectID)
	}), err
}

// SetSetup changes the command that prepares the project's worktrees.
func (s *Store) SetSetup(project, command string) error {
	p, err := s.Project(project)
	if err != nil {
		return err
	}
	p.Setup = strings.TrimSpace(command)
	return write(s.projectFile(p.ID), p)
}

// Instructions is the file with the standards and routine of a workspace, or
// the global one when empty. It is created on first use.
func (s *Store) Instructions(workspace string) (string, error) {
	path := filepath.Join(s.ScopeDir(workspace), "instructions.md")
	if exists(path) {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, []byte(instructionsTemplate), 0o600)
}

const instructionsTemplate = "# Start\n\n# During\n\n# End\n"

// ReadInstructions returns an empty text while the file has only its headings.
func (s *Store) ReadInstructions(workspace string) (string, error) {
	data, err := os.ReadFile(filepath.Join(s.ScopeDir(workspace), "instructions.md"))
	if errors.Is(err, fs.ErrNotExist) || string(data) == instructionsTemplate {
		return "", nil
	}
	return strings.TrimSpace(string(data)), err
}

func (s *Store) AddWorkspace(name, description string) (Workspace, error) {
	w := Workspace{ID: Slug(name), Name: strings.TrimSpace(name), Description: strings.TrimSpace(description)}
	if w.ID == "" {
		return w, errors.New("enter a name with letters or numbers")
	}
	if exists(s.workspaceFile(w.ID)) {
		return w, fmt.Errorf("workspace %q already exists", w.ID)
	}
	return w, write(s.workspaceFile(w.ID), w)
}

func (s *Store) Attach(workspace, project string) error {
	p, err := s.Project(project)
	if err != nil {
		return err
	}
	return s.update(workspace, func(w *Workspace) error {
		if slices.Contains(w.Projects, p.ID) {
			return fmt.Errorf("%s is already in %s", p.Name, w.Name)
		}
		w.Projects = append(w.Projects, p.ID)
		return nil
	})
}

func (s *Store) Detach(workspace, project string) error {
	return s.update(workspace, func(w *Workspace) error {
		i := slices.Index(w.Projects, Slug(project))
		if i < 0 {
			return fmt.Errorf("%s is not in %s", project, w.Name)
		}
		w.Projects = slices.Delete(w.Projects, i, i+1)
		return nil
	})
}

// AddLink accepts an http(s) address or a local file. A file is copied into the
// workspace, and the copy is refreshed from the original on sync and export.
func (s *Store) AddLink(workspace, title, target string) error {
	target = strings.TrimSpace(target)
	w, err := s.Workspace(workspace)
	if err != nil {
		return err
	}
	original := ""
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		if original, err = absolute(target); err != nil {
			return err
		}
		if info, err := os.Stat(original); err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("%s is neither an http(s) address nor an existing file", original)
		}
		l, err := s.local()
		if err != nil {
			return err
		}
		for key, from := range l.Documents {
			if from == original && strings.HasPrefix(key, w.ID+"/") && slices.ContainsFunc(w.Links, func(k Link) bool { return w.ID+"/"+k.Target == key }) {
				return fmt.Errorf("%s is already in the workspace", filepath.Base(original))
			}
		}
		target = s.docName(w, original)
	}
	if title = strings.TrimSpace(title); title == "" {
		title = strings.TrimPrefix(target, "docs/")
	}
	if slices.ContainsFunc(w.Links, func(l Link) bool { return l.Target == target }) {
		return fmt.Errorf("%s is already in the workspace", target)
	}
	if original != "" {
		key := w.ID + "/" + target
		if err := copyFile(original, filepath.Join(s.Root, "workspaces", key)); err != nil {
			return err
		}
		if err := s.updateLocal(func(l *local) { l.Documents[key] = original }); err != nil {
			return err
		}
	}
	return s.update(workspace, func(w *Workspace) error {
		w.Links = append(w.Links, Link{Title: title, Target: target})
		return nil
	})
}

// docName names a document's copy after the file; when the name is taken, the
// folder it came from goes in front, then a number.
func (s *Store) docName(w Workspace, original string) string {
	taken := func(name string) bool { return s.docTaken(w, name) }
	name := filepath.Base(original)
	if !taken(name) {
		return "docs/" + name
	}
	name = filepath.Base(filepath.Dir(original)) + "-" + name
	for i, base := 2, name; taken(name); i++ {
		name = fmt.Sprintf("%d-%s", i, base)
	}
	return "docs/" + name
}

// docTaken reports whether a name in the docs folder belongs to a registered
// document or to any other file there, such as one written inside Rock Candy.
func (s *Store) docTaken(w Workspace, name string) bool {
	_, err := os.Lstat(filepath.Join(s.ScopeDir(w.ID), "docs", name))
	return err == nil || slices.ContainsFunc(w.Links, func(l Link) bool { return strings.EqualFold(l.Target, "docs/"+name) })
}

// AddDocument creates a markdown document in the workspace's docs folder, with
// the title as its heading, and returns its path. The file is named after the
// title, with a number when the name is taken. Links finds it by itself.
func (s *Store) AddDocument(workspace, title string) (string, error) {
	if title = strings.TrimSpace(title); title == "" {
		return "", errors.New("enter a title")
	}
	w, err := s.Workspace(workspace)
	if err != nil {
		return "", err
	}
	l, err := s.local()
	if err != nil {
		return "", err
	}
	dir, err := s.DocsFolder(w.ID)
	if err != nil {
		return "", err
	}
	base := cmp.Or(Slug(title), "document") // a title may have only symbols
	for i, name := 2, base+".md"; ; i, name = i+1, fmt.Sprintf("%s-%d.md", base, i) {
		// A name with an original would be replaced by it on the next sync.
		if _, copied := l.Documents[w.ID+"/docs/"+name]; copied || s.docTaken(w, name) {
			continue
		}
		path := filepath.Join(dir, name)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		} else if err != nil {
			return "", err
		}
		_, err = f.WriteString("# " + title + "\n\n")
		return path, errors.Join(err, f.Close())
	}
}

// RemoveLink also deletes the workspace's copy of a document, not the original.
func (s *Store) RemoveLink(workspace, target string) error {
	err := s.dropLink(workspace, target)
	if err != nil || !isDocument(target) {
		return err
	}
	key := Slug(workspace) + "/" + target
	if err := os.Remove(filepath.Join(s.Root, "workspaces", key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return s.updateLocal(func(l *local) { delete(l.Documents, key) })
}

func (s *Store) dropLink(workspace, target string) error {
	return s.update(workspace, func(w *Workspace) error {
		i := slices.IndexFunc(w.Links, func(l Link) bool { return l.Target == target })
		if i < 0 {
			if isDocument(target) {
				return nil // a file found in docs, without a record
			}
			return errors.New("link not found")
		}
		w.Links = slices.Delete(w.Links, i, i+1)
		return nil
	})
}

func (s *Store) update(ref string, change func(*Workspace) error) error {
	w, err := s.Workspace(ref)
	if err != nil {
		return err
	}
	if err := change(&w); err != nil {
		return err
	}
	return write(s.workspaceFile(w.ID), w)
}

func list[T any](dir, file string, load func(string) (T, error)) ([]T, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []T
	for _, e := range entries {
		if !exists(filepath.Join(dir, e.Name(), file)) {
			continue
		}
		item, err := load(e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func read(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := yaml.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// write replaces the file in one step, so a crash never leaves half a file.
func write(path string, v any) error {
	data, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func absolute(path string) (string, error) {
	if path == "" {
		return "", errors.New("enter a path")
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[1:])
	}
	return filepath.Abs(path)
}
