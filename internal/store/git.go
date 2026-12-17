package store

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// AddProjects registers a repository, or every repository directly inside a
// folder, such as one where several projects are cloned. Those already
// registered are skipped; a failure does not stop the others.
func (s *Store) AddProjects(source, name string, in io.Reader, out io.Writer) ([]Project, error) {
	if IsRemote(source) {
		p, err := s.AddProject(source, name, in, out)
		return []Project{p}, err
	}
	dir, err := absolute(strings.TrimSpace(source))
	if err != nil {
		return nil, err
	}
	if _, err := git(dir, "rev-parse", "--show-toplevel"); err == nil {
		p, err := s.AddProject(dir, name, in, out)
		return []Project{p}, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s does not exist", dir)
	} else if err != nil {
		return nil, err
	}
	var added []Project
	var failed []error
	for _, e := range entries {
		repo := filepath.Join(dir, e.Name())
		if !e.IsDir() || !exists(filepath.Join(repo, ".git")) {
			continue
		}
		if _, known := s.projectAt(repo); known {
			continue
		}
		p, err := s.AddProject(repo, "", in, out)
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		added = append(added, p)
	}
	if len(added) == 0 && len(failed) == 0 {
		return nil, fmt.Errorf("%s is not a git repository and has none inside it, or they are all registered", dir)
	}
	return added, errors.Join(failed...)
}

// DefaultName is the last part of a folder or git address, without .git.
func DefaultName(source string) string {
	source = strings.TrimSuffix(strings.TrimSpace(source), "/")
	return strings.TrimSuffix(source[strings.LastIndexAny(source, "/:")+1:], ".git")
}

// IsRemote tells a git address from a local path.
func IsRemote(source string) bool {
	source = strings.TrimSpace(source)
	return strings.Contains(source, "://") || strings.HasPrefix(source, "git@")
}

// AddProject registers a local repository, or clones a remote one first. The
// streams let git ask for a passphrase and show progress while cloning.
func (s *Store) AddProject(source, name string, in io.Reader, out io.Writer) (Project, error) {
	source, name = strings.TrimSpace(source), strings.TrimSpace(name)
	if source == "" {
		return Project{}, errors.New("enter a folder or a git address")
	}
	remote := IsRemote(source)
	if !remote {
		path, err := absolute(source)
		if err != nil {
			return Project{}, err
		}
		if source, err = git(path, "rev-parse", "--show-toplevel"); err != nil {
			return Project{}, fmt.Errorf("%s is not a git repository", path)
		}
	}
	if name == "" {
		name = DefaultName(source)
	}
	p := Project{ID: Slug(name), Name: name, Path: source}
	if p.ID == "" {
		return p, errors.New("enter a name with letters or numbers")
	}
	if exists(s.projectFile(p.ID)) {
		// A synced project that is not here yet: accept the folder where it is.
		known, err := s.Project(p.ID)
		if err != nil {
			return known, err
		}
		origin, _ := git(source, "remote", "get-url", "origin")
		if !remote && known.Path == "" && sameRemote(origin, known.Remote) {
			known.Path = source
			return known, s.updateLocal(func(l *local) { l.Projects[p.ID] = source })
		}
		return p, fmt.Errorf("project %q already exists; use another name", p.ID)
	}
	if remote {
		p.Path = s.cloneDir(p.ID)
		if err := clone(source, p.Path, in, out); err != nil {
			return p, err
		}
	}
	all, err := s.Projects()
	if err != nil {
		return p, err
	}
	for _, other := range all {
		if other.Path == p.Path {
			return p, fmt.Errorf("this folder is already registered as %q", other.ID)
		}
	}
	if origin, err := git(p.Path, "remote", "get-url", "origin"); err == nil {
		p.Remote = withoutCredentials(origin)
	}
	if !remote {
		if err := s.updateLocal(func(l *local) { l.Projects[p.ID] = p.Path }); err != nil {
			return p, err
		}
	}
	return p, write(s.projectFile(p.ID), p)
}

func (s *Store) cloneDir(id string) string { return filepath.Join(s.Root, "repos", id) }

func clone(source, dest string, in io.Reader, out io.Writer) error {
	if exists(dest) {
		// Left by a project that was removed from the registry.
		if origin, err := git(dest, "remote", "get-url", "origin"); err == nil && sameRemote(origin, source) {
			return nil
		}
		return fmt.Errorf("folder %s already exists", dest)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	return gitStream(in, out, "clone", "--", source, dest)
}

// gitStream shows git's output and lets it ask for a passphrase.
func gitStream(in io.Reader, out io.Writer, args ...string) error {
	var log bytes.Buffer
	cmd := exec.Command("git", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, io.MultiWriter(out, &log)
	if err := cmd.Run(); err != nil {
		lines := strings.Split(strings.TrimSpace(log.String()), "\n")
		return fmt.Errorf("git failed: %s", lines[len(lines)-1])
	}
	return nil
}

func git(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

// withoutCredentials keeps tokens embedded in an address out of our files.
func withoutCredentials(remote string) string {
	u, err := url.Parse(remote)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return remote
	}
	u.User = nil
	return u.String()
}

// sameRemote treats the ssh and https addresses of a repository as equal.
func sameRemote(a, b string) bool {
	key := func(remote string) string {
		if _, rest, ok := strings.Cut(remote, "://"); ok {
			remote = rest
		} else {
			remote = strings.Replace(remote, ":", "/", 1)
		}
		host, path, _ := strings.Cut(remote, "/")
		host = host[strings.LastIndex(host, "@")+1:]
		return strings.ToLower(host) + "/" + strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	}
	return a != "" && b != "" && key(a) == key(b)
}
