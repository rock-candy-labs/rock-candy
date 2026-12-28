package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Scope is what a piece of knowledge is about: global, one workspace or one project.
type Scope struct{ Kind, ID string }

var Global = Scope{Kind: "global"}

func WorkspaceScope(id string) Scope { return Scope{"workspace", id} }
func ProjectScope(id string) Scope   { return Scope{"project", id} }

func (c Scope) String() string {
	if c.Kind == "global" {
		return c.Kind
	}
	return c.Kind + ":" + c.ID
}

// Scope reads "global", "workspace:<id>" or "project:<id>".
func (s *Store) Scope(text string) (Scope, error) {
	kind, ref, _ := strings.Cut(strings.TrimSpace(text), ":")
	switch kind {
	case "global":
		return Global, nil
	case "workspace":
		w, err := s.Workspace(ref)
		return WorkspaceScope(w.ID), err
	case "project":
		p, err := s.Project(ref)
		return ProjectScope(p.ID), err
	}
	return Scope{}, fmt.Errorf("invalid scope %q; use global, workspace:<id> or project:<id>", text)
}

func (s *Store) KnowledgeDir(c Scope) string {
	switch c.Kind {
	case "workspace":
		return filepath.Join(s.ScopeDir(c.ID), "knowledge")
	case "project":
		return filepath.Join(s.Root, "projects", c.ID, "knowledge")
	}
	return filepath.Join(s.Root, "global", "knowledge")
}

// Index is the entry point of a knowledge base: short, and the only part an
// agent always reads. It is empty when the base was not built.
func (s *Store) Index(c Scope) string {
	path := filepath.Join(s.KnowledgeDir(c), "index.md")
	if c.Kind == "global" || !exists(path) {
		return ""
	}
	return path
}

// Size limits keep a base cheap to navigate.
const (
	MaxIndexBytes = 4000
	MaxTopicBytes = 8000
	MaxLearning   = 300
)

// baseState records what a base was built from.
type baseState struct {
	Commit   string            `yaml:"commit,omitempty"`   // project
	Projects map[string]string `yaml:"projects,omitempty"` // workspace: project -> commit
}

func (s *Store) baseState(c Scope) baseState {
	var st baseState
	read(filepath.Join(s.KnowledgeDir(c), "state.yaml"), &st)
	return st
}

// BuiltFrom is the commit a project's base was built from, if still known.
func (s *Store) BuiltFrom(p Project) string {
	commit := s.baseState(ProjectScope(p.ID)).Commit
	if commit == "" || s.Index(ProjectScope(p.ID)) == "" {
		return ""
	}
	if _, err := git(p.Path, "cat-file", "-e", commit+"^{commit}"); err != nil {
		return ""
	}
	return commit
}

// NeedsGit is the state of a base that cannot be built: a base records the
// commit it was made from.
const NeedsGit = "needs git"

// KnowledgeStatus says whether a base exists and is current.
func (s *Store) KnowledgeStatus(c Scope) string {
	if s.Index(c) == "" {
		if c.Kind == "project" {
			if p, err := s.Project(c.ID); err == nil && p.Unversioned() {
				return NeedsGit
			}
		}
		return "not built"
	}
	if c.Kind == "project" {
		p, err := s.Project(c.ID)
		if err != nil || p.Path == "" || p.Unversioned() {
			return "built"
		}
		from := s.BuiltFrom(p)
		if from == "" {
			return "outdated: its commit is gone"
		}
		behind, err := git(p.Path, "rev-list", "--count", from+".."+base(p.Path))
		if err != nil {
			return "built"
		}
		if behind != "0" {
			return "outdated: " + behind + " commit(s) behind"
		}
		return "current"
	}
	w, err := s.Workspace(c.ID)
	if err != nil {
		return "built"
	}
	seen := s.baseState(c).Projects
	var changed []string
	for _, id := range w.Projects {
		if commit, ok := seen[id]; !ok || commit != s.baseState(ProjectScope(id)).Commit {
			changed = append(changed, id)
		}
	}
	for id := range seen {
		if !slices.Contains(w.Projects, id) {
			changed = append(changed, id)
		}
	}
	if len(changed) > 0 {
		slices.Sort(changed)
		return "outdated: " + strings.Join(changed, ", ")
	}
	return "current"
}

// FinishKnowledge checks a base against the limits and records its origin.
func (s *Store) FinishKnowledge(c Scope, commit string) error {
	if c.Kind == "global" {
		return errors.New("the global scope has no base to build, only learnings")
	}
	st := baseState{Commit: commit}
	if c.Kind == "project" && commit == "" {
		return errors.New("enter the commit the base was built from")
	}
	if c.Kind == "workspace" {
		w, err := s.Workspace(c.ID)
		if err != nil {
			return err
		}
		st = baseState{Projects: map[string]string{}}
		for _, id := range w.Projects {
			st.Projects[id] = s.baseState(ProjectScope(id)).Commit
		}
	}
	if err := checkKnowledge(s.KnowledgeDir(c)); err != nil {
		return err
	}
	return write(filepath.Join(s.KnowledgeDir(c), "state.yaml"), st)
}

func checkKnowledge(dir string) error {
	index, err := os.ReadFile(filepath.Join(dir, "index.md"))
	if err != nil {
		return err
	}
	var problems []error
	if len(index) > MaxIndexBytes {
		problems = append(problems, fmt.Errorf("index.md has %d bytes; the limit is %d", len(index), MaxIndexBytes))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if slices.Contains([]string{"index.md", "learnings.md", "state.yaml"}, name) {
			continue
		}
		if e.IsDir() || filepath.Ext(name) != ".md" {
			problems = append(problems, fmt.Errorf("%s should not be here; use only .md files, without folders", name))
			continue
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		if info.Size() > MaxTopicBytes {
			problems = append(problems, fmt.Errorf("%s has %d bytes; split or trim it to %d", name, info.Size(), MaxTopicBytes))
		}
		if !strings.Contains(string(index), name) {
			problems = append(problems, fmt.Errorf("index.md does not mention %s", name))
		}
	}
	return errors.Join(problems...)
}

// Learnings returns the approved learnings of a scope, one per line.
func (s *Store) Learnings(c Scope) (string, error) {
	data, err := os.ReadFile(s.LearningsFile(c))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(data)), err
}

func (s *Store) LearningsFile(c Scope) string {
	return filepath.Join(s.KnowledgeDir(c), "learnings.md")
}

// Notice waits in the inbox for the person to decide.
type Notice struct {
	ID        string `yaml:"-"`
	Kind      string `yaml:"kind"`              // learning, impact or project
	Address   string `yaml:"address,omitempty"` // project: git address or folder; empty for a new one
	Name      string `yaml:"name,omitempty"`    // project: the name of a new one
	Text      string `yaml:"text"`
	Scope     string `yaml:"scope,omitempty"`     // learning: suggested scope
	Workspace string `yaml:"workspace,omitempty"` // impact: the affected one; project: where to add it
	From      string `yaml:"from,omitempty"`      // where it came from
}

// Suggest puts a learning in the inbox.
func (s *Store) Suggest(text, scope, from string) (Notice, error) {
	text, err := learning(text)
	if err != nil {
		return Notice{}, err
	}
	c, err := s.Scope(scope)
	if err != nil {
		return Notice{}, err
	}
	return s.notify(Notice{Kind: "learning", Text: text, Scope: c.String(), From: from})
}

// Signal warns another workspace that a task may affect it.
func (s *Store) Signal(t Task, i Impact) (Notice, error) {
	return s.notify(Notice{
		Kind: "impact", Workspace: i.Workspace.ID, From: t.Workspace + "/" + t.ID,
		Text: fmt.Sprintf("Check the change to %s made by %q", i.Project.Name, t.Title),
	})
}

func learning(text string) (string, error) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "", errors.New("enter the learning")
	}
	if n := len([]rune(text)); n > MaxLearning {
		return "", fmt.Errorf("the learning has %d characters; summarize it in up to %d", n, MaxLearning)
	}
	return text, nil
}

func (s *Store) notify(n Notice) (Notice, error) {
	n.ID = time.Now().UTC().Format("20060102-150405.000000000")
	return n, write(filepath.Join(s.Root, "inbox", n.ID, "notice.yaml"), n)
}

func (s *Store) Inbox() ([]Notice, error) {
	return list(filepath.Join(s.Root, "inbox"), "notice.yaml", s.Notice)
}

func (s *Store) Notice(id string) (Notice, error) {
	n := Notice{ID: id}
	if !filepath.IsLocal(id) || filepath.Base(id) != id {
		return n, fmt.Errorf("notice %q not found", id)
	}
	return n, read(filepath.Join(s.Root, "inbox", id, "notice.yaml"), &n)
}

func (s *Store) Dismiss(id string) error {
	if _, err := s.Notice(id); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(s.Root, "inbox", id))
}

// Approve saves a learning in the chosen scope and takes it out of the inbox.
func (s *Store) Approve(id string, c Scope, text string) error {
	text, err := learning(text)
	if err != nil {
		return err
	}
	current, err := s.Learnings(c)
	if err != nil {
		return err
	}
	line := "- " + text
	if !slices.Contains(strings.Split(current, "\n"), line) {
		file := s.LearningsFile(c)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(strings.TrimSpace(current+"\n"+line)+"\n"), 0o600); err != nil {
			return err
		}
	}
	return s.Dismiss(id)
}

// Checkout writes the project's main branch to a temporary folder, so that a
// base never mixes in work in progress. Call done to remove it.
func (s *Store) Checkout(p Project) (dir, commit string, done func(), err error) {
	if p.Path == "" {
		return "", "", nil, fmt.Errorf("%s is not on this machine; sync or register its folder", p.Name)
	}
	if p.Unversioned() {
		return "", "", nil, fmt.Errorf("%s is not versioned; start git in it and commit to build its base", p.Name)
	}
	if commit, err = git(p.Path, "rev-parse", "--verify", "-q", base(p.Path)); err != nil {
		return "", "", nil, fmt.Errorf("%s has no commits yet", p.Name)
	}
	tmp := filepath.Join(os.TempDir(), "rock-candy")
	if err = os.MkdirAll(tmp, 0o700); err != nil {
		return "", "", nil, err
	}
	if dir, err = os.MkdirTemp(tmp, p.ID+"-"); err != nil {
		return "", "", nil, err
	}
	done = func() {
		git(p.Path, "worktree", "remove", "--force", dir)
		os.RemoveAll(dir)
	}
	if _, err = git(p.Path, "worktree", "add", "--detach", dir, commit); err != nil {
		done()
		return "", "", nil, fmt.Errorf("could not read %s at %s", p.Name, commit)
	}
	return dir, commit, done, nil
}
