package launch

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/GuilhermeCaruso/rock-candy/internal/store"
)

// session opens an agent in dir, with access to the workspace's projects and
// knowledge. The prompt is optional.
func session(s *store.Store, a Agent, workspace, dir, prompt string, extra ...string) (*exec.Cmd, error) {
	dirs := slices.Concat([]string{s.KnowledgeDir(store.Global)}, extra)
	var projects []string
	if workspace == "" {
		all, err := s.Projects()
		if err != nil {
			return nil, err
		}
		for _, p := range all {
			projects = append(projects, p.ID)
		}
	} else {
		w, err := s.Workspace(workspace)
		if err != nil {
			return nil, err
		}
		projects = w.Projects
		dirs = append(dirs, s.ScopeDir(w.ID))
	}
	for _, id := range projects {
		p, err := s.Project(id)
		if err != nil {
			return nil, err
		}
		dirs = append(dirs, p.Path, s.KnowledgeDir(store.ProjectScope(id)))
	}
	return agentCommand(s, a, dir, prompt, dirs)
}

func agentCommand(s *store.Store, a Agent, dir, prompt string, dirs []string) (*exec.Cmd, error) {
	if err := Allow(s, a, dir, dirs); err != nil {
		return nil, err
	}
	var args []string
	if prompt != "" {
		args = append(args, prompt)
	}
	for _, d := range dirs {
		if info, err := os.Stat(d); err == nil && info.IsDir() && d != dir {
			args = append(args, "--add-dir", d)
		}
	}
	cmd := exec.Command(a.ID, args...)
	cmd.Dir = dir
	return cmd, nil
}

// Workspace opens an agent on a workspace, or on everything when empty.
func Workspace(s *store.Store, workspace string, a Agent) (*exec.Cmd, error) {
	return withContext(s, a, workspace, "")
}

func withContext(s *store.Store, a Agent, workspace, prompt string, extra ...string) (*exec.Cmd, error) {
	content, err := Context(s, workspace, nil)
	if err != nil {
		return nil, err
	}
	dir := s.ScopeDir(workspace)
	if err := writeContext(s, workspace, dir, content); err != nil {
		return nil, err
	}
	return session(s, a, workspace, dir, prompt, extra...)
}

// Mode is what the person expects from the agent this time. It asks, it does not
// enforce: the agent's own permissions still apply.
type Mode struct{ ID, Name, Detail, prompt string }

// Modes are the ways to start a task. The plan is saved in the task's folder, so
// planning and executing can happen in different sessions, or agents.
var Modes = []Mode{
	{"plan", "Plan", "writes plan.md and changes no code",
		"Plan this task and do not change any code. Save the plan in plan.md, in this folder, updating it if it exists. Include the steps by project, the risks and how to validate. Then show me a summary and wait."},
	{"both", "Plan and execute", "writes plan.md, then works on it",
		"Plan this task, save the plan in plan.md, in this folder, and show me a summary. Then execute it, without waiting for approval unless your instructions ask for it. If something makes the plan wrong, update plan.md and tell me."},
	{"execute", "Execute", "goes straight to work, following plan.md if it exists",
		"Execute this task. If plan.md exists in this folder, follow it. Otherwise go straight to work: I chose to skip planning this time, even if your instructions ask for a plan."},
}

func FindMode(id string) (Mode, error) {
	for _, m := range Modes {
		if m.ID == id {
			return m, nil
		}
	}
	return Mode{}, fmt.Errorf("invalid mode %q; use plan, both or execute", id)
}

// TaskPreview shows what Task would run: the command, the request and the
// context, without writing anything.
func TaskPreview(s *store.Store, t store.Task, a Agent, mode Mode) (string, error) {
	content, err := Context(s, t.Workspace, &t)
	if err != nil {
		return "", err
	}
	cmd, err := session(s, a, t.Workspace, s.TaskDir(t), taskPrompt(mode))
	if err != nil {
		return "", err
	}
	return preview(cmd, taskPrompt(mode), content), nil
}

// WorkspacePreview does the same for Workspace.
func WorkspacePreview(s *store.Store, workspace string, a Agent) (string, error) {
	content, err := Context(s, workspace, nil)
	if err != nil {
		return "", err
	}
	cmd, err := session(s, a, workspace, s.ScopeDir(workspace), "")
	if err != nil {
		return "", err
	}
	return preview(cmd, "", content), nil
}

func preview(cmd *exec.Cmd, prompt, content string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "COMMAND\ncd %s\n%s", cmd.Dir, cmd.Args[0])
	for _, arg := range cmd.Args[1:] {
		if arg == prompt {
			arg = "<request>"
		}
		fmt.Fprintf(&b, " %s", arg)
	}
	request := "(none: the agent waits for you)"
	if prompt != "" {
		request = prompt
	}
	fmt.Fprintf(&b, "\n\nREQUEST\n%s\n\nCONTEXT (AGENTS.md, about %d tokens)\n%s", request, len(content)/4, content)
	return b.String()
}

func taskPrompt(mode Mode) string {
	if mode.prompt == "" {
		return ""
	}
	return mode.prompt + " Follow the other instructions you were given."
}

// Task opens an agent in the task's folder. With an empty mode, it waits for the
// person. Call PrepareTask before.
func Task(s *store.Store, t store.Task, a Agent, mode Mode) (*exec.Cmd, error) {
	content, err := Context(s, t.Workspace, &t)
	if err != nil {
		return nil, err
	}
	if err := writeContext(s, t.Workspace, s.TaskDir(t), content); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(s.TaskDir(t), lastAgent), []byte(a.ID+"\n"), 0o600); err != nil {
		return nil, err
	}
	return session(s, a, t.Workspace, s.TaskDir(t), taskPrompt(mode))
}

// lastAgent, in the task's folder, names the agent opened last.
const lastAgent = ".agent"

// LastAgent is the agent the task was opened with last, if it is installed.
func LastAgent(s *store.Store, t store.Task) (Agent, bool) {
	id, err := os.ReadFile(filepath.Join(s.TaskDir(t), lastAgent))
	if err != nil {
		return Agent{}, false
	}
	if name := strings.TrimSpace(string(id)); name != "" {
		a, err := FindAgent(name)
		return a, err == nil
	}
	return Agent{}, false
}

// Resume continues the last conversation of the task's folder, with its
// context brought up to date. The agent keeps the conversation, not us.
func Resume(s *store.Store, t store.Task, a Agent) (*exec.Cmd, error) {
	content, err := Context(s, t.Workspace, &t)
	if err != nil {
		return nil, err
	}
	if err := writeContext(s, t.Workspace, s.TaskDir(t), content); err != nil {
		return nil, err
	}
	cmd, err := session(s, a, t.Workspace, s.TaskDir(t), "")
	if err != nil {
		return nil, err
	}
	resume := []string{"--continue"} // claude: the latest conversation in this folder
	if a.ID == "codex" {
		resume = []string{"resume", "--last"}
	}
	cmd.Args = slices.Concat(cmd.Args[:1], resume, cmd.Args[1:])
	return cmd, nil
}

// BuildKnowledge opens an agent that writes or updates a base. Call done when
// the agent closes.
func BuildKnowledge(s *store.Store, c store.Scope, a Agent) (cmd *exec.Cmd, done func(), err error) {
	dir := s.KnowledgeDir(c)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	if c.Kind == "workspace" {
		prompt, dirs, err := workspacePrompt(s, c)
		if err != nil {
			return nil, nil, err
		}
		cmd, err := agentCommand(s, a, dir, prompt, dirs)
		return cmd, func() {}, err
	}
	if c.Kind != "project" {
		return nil, nil, errors.New("only projects and workspaces have a base to build")
	}
	p, err := s.Project(c.ID)
	if err != nil {
		return nil, nil, err
	}
	src, commit, done, err := s.Checkout(p)
	if err != nil {
		return nil, nil, err
	}
	var b strings.Builder
	if from := s.BuiltFrom(p); from != "" {
		fmt.Fprintf(&b, "Update the knowledge base of the project %s, in %s.\n", p.Name, dir)
		fmt.Fprintf(&b, "Start with `git -C %s diff --stat %s %s` and rewrite only what those changes affect.\n", src, from, commit)
	} else {
		fmt.Fprintf(&b, "Build the knowledge base of the project %s, in %s.\n", p.Name, dir)
	}
	fmt.Fprintf(&b, "The code is in %s. It is a temporary copy: read it, but do not change it or mention its path.\n", src)
	patterns, err := s.DocPatterns(p.ID, "")
	if err != nil {
		done()
		return nil, nil, err
	}
	if docs := store.FindDocs(src, patterns); len(docs) > 0 {
		fmt.Fprintf(&b, "The repository already has documentation for agents: %s. Read it first. Agents also receive it in every task, so the base must not repeat it: point to it, check it against the code and add only what it lacks.\n", strings.Join(docs, ", "))
	}
	b.WriteString(format)
	b.WriteString(`- index.md: what the project does in up to three sentences, how to run and test it, then the list of files.
- Useful subjects, when they exist: contracts it offers, contracts it consumes, main flows, data, configuration, conventions.
- Check in the code what the repository's documentation says. Note a divergence as "Outdated doc: ...".
`)
	fmt.Fprintf(&b, "When done, run: %s knowledge finish %s --commit %s\nIf it reports problems, fix them and run it again.\n", self(), c, commit)
	cmd, err = agentCommand(s, a, dir, b.String(), []string{src})
	if err != nil {
		done()
		return nil, nil, err
	}
	return cmd, done, nil
}

// format holds the rules shared by every base.
var format = fmt.Sprintf(`Agents will read this base in every task, so each token counts.
- index.md: up to %d bytes. One line per file, saying when to open it.
- One .md file per subject, up to %d bytes, in the same folder. Create only those that save a search.
- Point to `+"`path:Symbol`"+` instead of copying code. Leave out what names and folders already show.
- Write in the language of the project's documentation. Never include credentials.
- Do not touch learnings.md or state.yaml.
`, store.MaxIndexBytes, store.MaxTopicBytes)

func workspacePrompt(s *store.Store, c store.Scope) (string, []string, error) {
	w, err := s.Workspace(c.ID)
	if err != nil {
		return "", nil, err
	}
	var b strings.Builder
	var dirs []string
	fmt.Fprintf(&b, "Build or update the knowledge base of the workspace %s (%s), in %s. It describes how its projects relate.\nProjects:\n",
		w.Name, w.Description, s.KnowledgeDir(c))
	for _, id := range w.Projects {
		p, err := s.Project(id)
		if err != nil {
			return "", nil, err
		}
		// A project is described by its base, by its own documentation, or both.
		var sources []string
		if index := s.Index(store.ProjectScope(id)); index != "" {
			sources = append(sources, "index "+index)
			dirs = append(dirs, filepath.Dir(index))
		}
		if p.Path != "" {
			patterns, err := s.DocPatterns(id, w.ID)
			if err != nil {
				return "", nil, err
			}
			for _, d := range store.FindDocs(p.Path, patterns) {
				sources = append(sources, "docs "+filepath.Join(p.Path, d))
			}
		}
		if len(sources) == 0 {
			return "", nil, fmt.Errorf("%s has no documentation for agents; build its base first", p.Name)
		}
		fmt.Fprintf(&b, "- %s: %s; code %s\n", p.Name, strings.Join(sources, "; "), p.Path)
		dirs = append(dirs, p.Path)
	}
	if docs := filepath.Join(s.ScopeDir(w.ID), "docs"); len(w.Projects) > 0 {
		fmt.Fprintf(&b, "Documents, if any: %s\n", docs)
		dirs = append(dirs, docs)
	}
	b.WriteString("Read the projects' indexes and docs first, and open code only to confirm a contract between two projects.\n")
	b.WriteString(format)
	b.WriteString(`- index.md: who calls whom and through what (endpoint, event, table), then the list of files.
- Useful subjects, when they exist: end-to-end flows, shared contracts, what to check when changing each project.
- Do not repeat what the projects' bases say. Mark as "Unconfirmed" any relation you did not see in code or documents.
`)
	fmt.Fprintf(&b, "When done, run: %s knowledge finish %s\nIf it reports problems, fix them and run it again.\n", self(), c)
	return b.String(), dirs, nil
}

// AnalyzeImpact runs an agent without interaction and without permission to
// change anything, and saves its report. It may take a few minutes.
func AnalyzeImpact(s *store.Store, t store.Task, i store.Impact, a Agent) error {
	report := s.ImpactReport(t, i)
	if err := os.MkdirAll(filepath.Dir(report), 0o700); err != nil {
		return err
	}
	running := report + ".running"
	if err := os.WriteFile(running, nil, 0o600); err != nil {
		return err
	}
	defer os.Remove(running)
	text, err := analyze(s, t, i, a, strings.TrimSuffix(report, ".md")+".diff")
	if err != nil {
		text = "The analysis failed: " + err.Error() + "\n"
	}
	return errors.Join(err, os.WriteFile(report, []byte(text), 0o600))
}

func analyze(s *store.Store, t store.Task, i store.Impact, a Agent, diffFile string) (string, error) {
	diff, err := s.Diff(t, i.Project.ID)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(diffFile, []byte(diff), 0o600); err != nil {
		return "", err
	}
	context, err := Context(s, i.Workspace.ID, nil)
	if err != nil {
		return "", err
	}
	prompt := fmt.Sprintf(`The task %q changes the project %s, which the workspace %s also uses. Find out whether the change can break that workspace.
The change is in %s. Do not change any file.
Answer with: a verdict (impact, no impact or uncertain); where, as project and path:Symbol; why; and what to do. Up to 300 words, without assuming what you did not verify.

About the workspace:

%s`, t.Title, i.Project.Name, i.Workspace.Name, diffFile, context)
	cmd, err := session(s, a, i.Workspace.ID, s.TaskDir(t), prompt)
	if err != nil {
		return "", err
	}
	if a.ID == "claude" {
		cmd.Args = append(slices.Insert(cmd.Args, 1, "-p"), "--allowedTools", "Read", "Grep", "Glob")
	} else {
		cmd.Args = slices.Insert(cmd.Args, 1, "exec", "--sandbox", "read-only", "--skip-git-repo-check")
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()+" "+string(out)))
	}
	return string(out), nil
}

// StartImpact runs AnalyzeImpact in another process, so work can go on.
func StartImpact(t store.Task, i store.Impact, a Agent) error {
	path, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(path, "task", "impact", t.Workspace, t.ID, i.Project.ID, i.Workspace.ID, "--agent", a.ID)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
