package store

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// local holds what only makes sense on this machine. It is never versioned.
type local struct {
	Projects  map[string]string `yaml:"projects,omitempty"`  // id -> folder
	Documents map[string]string `yaml:"documents,omitempty"` // workspace/docs/file -> original
	// InPlace has the projects that each task changes in their own folder,
	// without a worktree, by workspace/task.
	InPlace map[string][]string `yaml:"in_place,omitempty"`
	// Trust says whether agents may open Rock Candy folders without asking
	// to trust each one; empty until the person answers.
	Trust *bool `yaml:"trust_agents,omitempty"`
	// Trusted lists the folders written to each agent's settings, so that
	// turning trust off removes them and nothing else.
	Trusted map[string][]string `yaml:"trusted,omitempty"`
	// Agents are the ones the person registered, besides the known ones.
	Agents []Agent `yaml:"agents,omitempty"`
	// FolderEditor is the id of the editor chosen to open folders, and
	// FolderEditors are the ones the person added.
	FolderEditor  string         `yaml:"folder_editor,omitempty"`
	FolderEditors []FolderEditor `yaml:"folder_editors,omitempty"`
	// Conversations are the named agent conversations, by workspace.
	Conversations map[string][]Conversation `yaml:"conversations,omitempty"`
	// Theme and Colors are the interface's colors on this machine.
	Theme  string           `yaml:"theme,omitempty"`
	Colors map[string]Color `yaml:"colors,omitempty"`
}

// The agent files are generated with this machine's paths on each launch.
const ignored = `/local.yaml
/repos/
/tasks/
/conversations/
/.import-*/
/global/AGENTS.md
/global/CLAUDE.md
/global/GEMINI.md
/*/*/AGENTS.md
/*/*/CLAUDE.md
/*/*/GEMINI.md
/global/.claude/
/global/.agents/
/*/*/.claude/
/*/*/.agents/
*.tmp
`

func (s *Store) local() (local, error) {
	var l local
	err := read(filepath.Join(s.Root, "local.yaml"), &l)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if l.Projects == nil {
		l.Projects = map[string]string{}
	}
	if l.Documents == nil {
		l.Documents = map[string]string{}
	}
	if l.InPlace == nil {
		l.InPlace = map[string][]string{}
	}
	return l, err
}

func (s *Store) updateLocal(change func(*local)) error {
	l, err := s.local()
	if err != nil {
		return err
	}
	change(&l)
	return write(filepath.Join(s.Root, "local.yaml"), l)
}

// isDocument rejects paths such as docs/../file, which leave the docs folder.
func isDocument(target string) bool {
	return strings.HasPrefix(target, "docs/") && path.Clean(target) == target
}

// refreshDocuments copies originals that still exist over the stored copies.
func (s *Store) refreshDocuments() error {
	l, err := s.local()
	if err != nil {
		return err
	}
	for key, original := range l.Documents {
		dest := filepath.Join(s.Root, "workspaces", key)
		if exists(original) && exists(dest) {
			if err := copyFile(original, dest); err != nil {
				return err
			}
		}
	}
	return nil
}

// Versioned reports whether sync was already set up.
func (s *Store) Versioned() bool { return exists(filepath.Join(s.Root, ".git")) }

// SyncInit starts versioning the data folder against a git address.
func (s *Store) SyncInit(remote string, in io.Reader, out io.Writer) error {
	if s.Versioned() {
		return errors.New("sync is already set up")
	}
	if remote = strings.TrimSpace(remote); !IsRemote(remote) {
		return errors.New("enter the git address of a private repository")
	}
	// Check the address first, so a typo does not leave sync half configured.
	if err := gitStream(in, out, "ls-remote", "--", remote); err != nil {
		return err
	}
	if err := os.MkdirAll(s.Root, 0o700); err != nil {
		return err
	}
	if _, err := git(s.Root, "init", "-q", "-b", "main"); err != nil {
		return err
	}
	if _, err := git(s.Root, "remote", "add", "origin", remote); err != nil {
		return err
	}
	return s.Sync(in, out)
}

// SyncClone restores the data folder, and then its projects, on a new machine.
func (s *Store) SyncClone(remote string, in io.Reader, out io.Writer) error {
	if entries, _ := os.ReadDir(s.Root); len(entries) > 0 {
		return fmt.Errorf("%s already has data; use sync init to join it with the repository", s.Root)
	}
	if err := gitStream(in, out, "clone", "--", strings.TrimSpace(remote), s.Root); err != nil {
		return err
	}
	if err := os.Chmod(s.Root, 0o700); err != nil {
		return err
	}
	if err := checkFolder(s.Root, "the data"); err != nil {
		return err
	}
	return s.CloneMissing(nil, in, out)
}

// IgnoreFile holds the person's own rules, in the .gitignore format, for what
// sync does not send. It is sent itself, so every machine ignores the same.
func (s *Store) IgnoreFile() string { return filepath.Join(s.Root, "ignore") }

const ignoreTemplate = `# What Rock Candy does not sync, in the .gitignore format, besides what it
# never syncs. Paths start at this folder, for example:
#   workspaces/*/docs/*.pdf
#   workspaces/drafts/
`

// writeIgnore makes .gitignore from the fixed rules and the person's.
func (s *Store) writeIgnore() error {
	own, err := os.ReadFile(s.IgnoreFile())
	if errors.Is(err, fs.ErrNotExist) {
		own = []byte(ignoreTemplate)
		err = os.WriteFile(s.IgnoreFile(), own, 0o600)
	}
	if err != nil {
		return err
	}
	text := ignored + "\n# From the ignore file\n" + string(own) + "\n# Always sent\n!/ignore\n!/.gitignore\n"
	return os.WriteFile(filepath.Join(s.Root, ".gitignore"), []byte(text), 0o600)
}

// leaving lists what the repository has and is now ignored.
func (s *Store) leaving() ([]string, error) {
	return gitPaths(s.Root, "ls-files", "-z", "-ci", "--exclude-standard")
}

// gitPaths runs a git command that lists paths separated by NUL, so names
// keep their spaces and accents.
func gitPaths(dir string, args ...string) ([]string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	var paths []string
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, err
}

// SyncStatus tells what the next sync sends, what it ignores and what leaves
// the repository, without sending anything.
func (s *Store) SyncStatus(out io.Writer) error {
	if !s.Versioned() {
		return errors.New("set it up first with: rock-candy sync init <git address>")
	}
	if err := s.writeIgnore(); err != nil {
		return err
	}
	leaving, err := s.leaving()
	if err != nil {
		return err
	}
	changes, err := gitPaths(s.Root, "status", "-z", "--untracked-files=all")
	if err != nil {
		return err
	}
	ignoredNow, err := gitPaths(s.Root, "status", "-z", "--ignored", "--untracked-files=normal")
	if err != nil {
		return err
	}
	var send, skip []string
	for i := 0; i < len(changes); i++ {
		l := changes[i]
		if len(l) > 3 && !slices.Contains(leaving, l[3:]) {
			send = append(send, l[3:])
		}
		if l[0] == 'R' || l[0] == 'C' {
			i++ // a rename is followed by the old name
		}
	}
	for _, l := range ignoredNow {
		if strings.HasPrefix(l, "!! ") {
			skip = append(skip, l[3:])
		}
	}
	section := func(title, none string, paths []string) {
		fmt.Fprintln(out, title)
		if len(paths) == 0 {
			fmt.Fprintln(out, "  "+none)
		}
		for _, p := range paths {
			fmt.Fprintln(out, "  "+p)
		}
	}
	section("Sent on the next sync:", "nothing changed", send)
	if len(leaving) > 0 {
		section("Leaves the repository, kept on this machine:", "", leaving)
	}
	section("Ignored:", "nothing", skip)
	fmt.Fprintf(out, "\nAdd your own rules to %s.\n", s.IgnoreFile())
	return nil
}

// Sync records local changes, joins them with the remote's and clones projects
// that are not on this machine. It stops, changing nothing, on a conflict.
func (s *Store) Sync(in io.Reader, out io.Writer) error {
	if !s.Versioned() {
		return errors.New("set it up first with: rock-candy sync init <git address>")
	}
	if err := s.refreshDocuments(); err != nil {
		return err
	}
	if err := s.saveRemotes(); err != nil {
		return err
	}
	if err := s.writeIgnore(); err != nil {
		return err
	}
	run := func(args ...string) error {
		return gitStream(in, out, append([]string{"-C", s.Root}, args...)...)
	}
	// What was sent and is now ignored leaves the repository, not this machine.
	if leaving, err := s.leaving(); err != nil {
		return err
	} else if len(leaving) > 0 {
		if _, err := git(s.Root, append([]string{"rm", "-r", "-q", "--cached", "--"}, leaving...)...); err != nil {
			return err
		}
	}
	if err := run("add", "-A"); err != nil {
		return err
	}
	if changes, err := git(s.Root, "status", "--porcelain"); err != nil {
		return err
	} else if changes != "" {
		if err := run("commit", "-q", "-m", "rock-candy sync"); err != nil {
			return err
		}
	}
	branch, err := git(s.Root, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		return fmt.Errorf("%s is not on a branch; is a rebase pending?", s.Root)
	}
	if err := run("fetch", "-q", "origin"); err != nil {
		return err
	}
	if _, err := git(s.Root, "rev-parse", "--verify", "-q", "origin/"+branch); err == nil {
		if format, err := git(s.Root, "show", "origin/"+branch+":"+formatFile); err == nil {
			if err := checkFormat(format, "the synced data"); err != nil {
				return err
			}
		}
		if err := run("rebase", "-q", "origin/"+branch); err != nil {
			files, _ := git(s.Root, "diff", "--name-only", "--diff-filter=U")
			git(s.Root, "rebase", "--abort")
			if files == "" {
				return err
			}
			return fmt.Errorf("both machines changed: %s. Nothing was lost or sent; resolve it in %s with git pull --rebase",
				strings.ReplaceAll(files, "\n", ", "), s.Root)
		}
	}
	if err := run("push", "-q", "-u", "origin", branch); err != nil {
		return err
	}
	if err := s.warnUnclonable(out); err != nil {
		return err
	}
	return s.CloneMissing(nil, in, out)
}

// warnUnclonable names the projects whose code exists only on this machine.
func (s *Store) warnUnclonable(out io.Writer) error {
	all, err := s.Projects()
	var names []string
	for _, p := range all {
		if p.Path != "" && p.Remote == "" {
			names = append(names, p.ID)
		}
	}
	if len(names) > 0 {
		fmt.Fprintln(out, "No git address, so another machine cannot clone: "+strings.Join(names, ", "))
	}
	return err
}

// CloneMissing clones the given projects, or all, when absent from this
// machine. One failure does not stop the others. A project without an address
// is not a failure, or every sync on the other machines would fail.
func (s *Store) CloneMissing(ids []string, in io.Reader, out io.Writer) error {
	if ids == nil {
		all, err := s.Projects()
		if err != nil {
			return err
		}
		for _, p := range all {
			ids = append(ids, p.ID)
		}
	}
	var failed []error
	for _, id := range ids {
		p, err := s.Project(id)
		switch {
		case err != nil:
		case p.Path != "":
			continue
		case p.Remote == "":
			fmt.Fprintf(out, "%s has no git address to clone from. To use it here, copy its folder and register it with the name %s.\n", p.Name, id)
		default:
			err = clone(p.Remote, s.cloneDir(id), in, out)
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", id, err))
		}
	}
	return errors.Join(failed...)
}

func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	return os.WriteFile(to, data, 0o600)
}
