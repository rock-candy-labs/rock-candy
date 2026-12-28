package launch

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// self is the command an agent uses to call Rock Candy back.
func self() string {
	path, err := os.Executable()
	if err != nil {
		return "rock-candy"
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// writeContext saves what agents read on start. Claude Code, and the agents
// with a file of their own, import the one that the others read, so the content exists once.
func writeContext(s *store.Store, sp spec, workspace, dir, content string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := writeSkills(s, workspace, dir); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(content), 0o600); err != nil {
		return err
	}
	if sp.reads != "" {
		if err := os.WriteFile(filepath.Join(dir, sp.reads), []byte("@AGENTS.md\n"), 0o600); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("@AGENTS.md\n"), 0o600)
}

// Context describes a task, a workspace (nil task) or everything (empty
// workspace). Every session pays for it, so it carries rules and short indexes,
// and only points to the rest.
func Context(s *store.Store, workspace string, task *store.Task) (string, error) {
	if workspace == "" {
		return globalContext(s)
	}
	w, err := s.Workspace(workspace)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if task != nil {
		fmt.Fprintf(&b, "# Task: %s\n", task.Title)
		if task.Description != "" {
			fmt.Fprintf(&b, "%s\n", task.Description)
		}
		if task.Source != "" {
			fmt.Fprintf(&b, "Source: %s\n", task.Source)
		}
		fmt.Fprintf(&b, "Workspace: %s. %s\n", w.Name, w.Description)
	} else {
		fmt.Fprintf(&b, "# Workspace: %s\n%s\n", w.Name, w.Description)
	}

	scopes := []store.Scope{store.Global, store.WorkspaceScope(w.ID)}
	b.WriteString("\n## Projects\n")
	for _, id := range w.Projects {
		p, err := s.Project(id)
		if err != nil {
			return "", err
		}
		place := p.Path
		if task != nil && slices.Contains(task.Projects, id) {
			if s.InPlace(*task, id) {
				if place, err = inPlace(s, p, *task); err != nil {
					return "", err
				}
			} else {
				place = "./" + id + " (worktree on branch " + task.Branch() + ", change it here)"
			}
			scopes = append(scopes, store.ProjectScope(id))
		} else if task != nil && place != "" {
			place += " (not part of the task, read only)"
		} else if place == "" {
			place = "not on this machine"
		} else if p.Unversioned() {
			place += " (not versioned)"
		}
		fmt.Fprintf(&b, "- %s: %s", p.Name, place)
		if root := projectRoot(s, p, task); root != "" {
			if err := writeDocs(&b, s, p, w.ID, root, root != p.Path); err != nil {
				return "", err
			}
		}
		if index := s.Index(store.ProjectScope(id)); index != "" {
			fmt.Fprintf(&b, "; index (%s): %s", s.KnowledgeStatus(store.ProjectScope(id)), index)
		}
		// The task's own projects have their learnings included below.
		if task == nil || !slices.Contains(task.Projects, id) {
			if err := pointToLearnings(&b, s, id); err != nil {
				return "", err
			}
		}
		using, err := s.WorkspacesUsing(id)
		if err != nil {
			return "", err
		}
		var others []string
		for _, o := range using {
			if o.ID != w.ID {
				others = append(others, o.Name)
			}
		}
		if len(others) > 0 {
			fmt.Fprintf(&b, "; also used by: %s", strings.Join(others, ", "))
		}
		b.WriteString("\n")
	}

	if index := s.Index(store.WorkspaceScope(w.ID)); index != "" {
		data, err := os.ReadFile(index)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "\n## How the projects relate\nFiles below are in %s\n\n%s\n", filepath.Dir(index), strings.TrimSpace(string(data)))
	}

	links, err := s.Links(w)
	if err != nil {
		return "", err
	}
	if len(links) > 0 {
		b.WriteString("\n## Documents and links\n")
		for _, l := range links {
			target := l.Target
			if !strings.Contains(target, "://") {
				target = filepath.Join(s.ScopeDir(w.ID), target)
			}
			fmt.Fprintf(&b, "- %s: %s\n", l.Title, target)
		}
	}
	if err := writeTools(&b, s, w.ID); err != nil {
		return "", err
	}
	if err := writeRules(&b, s, w.ID, scopes); err != nil {
		return "", err
	}
	from := w.ID
	if task != nil {
		from += "/" + task.ID
	}
	fmt.Fprintf(&b, `
## Working here
- Start from the indexes and the projects' docs, and open only the files they point to for the subject at hand.
- A base marked current matches the main branch. Answer from it without checking the code again. Read code to change it, or when the base is outdated or does not have the answer.
- Save documents about the workspace in %s. Documents about one project go in its repository.
- When I teach or correct something that will matter in other tasks, suggest it in one short sentence:
  %s learn "<sentence>" --scope workspace:%s --from %s
  Other scopes: global, or project:<id>%s. I approve it later.
- If the code depends on a repository that is not listed above, such as a service it calls, suggest it once,
  with where you saw it. Do not clone or register it yourself:
  %s project suggest <git address> --workspace %s --why "<path:Symbol and what it uses>" --from %s
- If our conversation leads to a project that does not exist yet, propose it once, with only a name and the reason.
  Do not create its folder or repository, nor register it: I review it, choose the folder, and it is created when I approve:
  %s project suggest --new "<name>" --workspace %s --why "<what it is for>" --from %s
`, filepath.Join(s.ScopeDir(w.ID), "docs"), self(), w.ID, from, ids(w.Projects), self(), w.ID, from, self(), w.ID, from)
	return b.String(), nil
}

func ids(projects []string) string {
	if len(projects) == 0 {
		return ""
	}
	return " (" + strings.Join(projects, ", ") + ")"
}

func globalContext(s *store.Store) (string, error) {
	workspaces, err := s.Workspaces()
	if err != nil {
		return "", err
	}
	projects, err := s.Projects()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("# Rock Candy: all workspaces\n\n## Workspaces\n")
	for _, w := range workspaces {
		fmt.Fprintf(&b, "- %s: %s Projects: %s", w.Name, w.Description, strings.Join(w.Projects, ", "))
		if index := s.Index(store.WorkspaceScope(w.ID)); index != "" {
			fmt.Fprintf(&b, "; index (%s): %s", s.KnowledgeStatus(store.WorkspaceScope(w.ID)), index)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n## Projects\n")
	for _, p := range projects {
		place := p.Path
		if place == "" {
			place = "not on this machine"
		} else if p.Unversioned() {
			place += " (not versioned)"
		}
		fmt.Fprintf(&b, "- %s: %s", p.ID, place)
		if p.Path != "" {
			if err := writeDocs(&b, s, p, "", p.Path, false); err != nil {
				return "", err
			}
		}
		if index := s.Index(store.ProjectScope(p.ID)); index != "" {
			fmt.Fprintf(&b, "; index (%s): %s", s.KnowledgeStatus(store.ProjectScope(p.ID)), index)
		}
		if err := pointToLearnings(&b, s, p.ID); err != nil {
			return "", err
		}
		b.WriteString("\n")
	}
	if err := writeTools(&b, s, ""); err != nil {
		return "", err
	}
	if err := writeRules(&b, s, "", []store.Scope{store.Global}); err != nil {
		return "", err
	}
	fmt.Fprintf(&b, `
## Working here
- Start from the indexes and the projects' docs, and open only the files they point to for the subject at hand.
- A base marked current matches the main branch. Answer from it without checking the code again. Read code to change it, or when the base is outdated or does not have the answer.
- When planning a product, say which existing projects could be part of it and why.
- When I teach or correct something that will matter later, suggest it in one short sentence:
  %s learn "<sentence>" --scope global
  Other scopes: workspace:<id> or project:<id>. I approve it later.
- If a workspace depends on a repository it does not list, suggest it once, with where you saw it:
  %s project suggest <git address> --workspace <id> --why "<path:Symbol and what it uses>"
- If our conversation leads to a project that does not exist yet, propose it once, with only a name and the reason.
  Do not create its folder or repository, nor register it: I review it, choose the folder, and it is created when I approve:
  %s project suggest --new "<name>" --workspace <id> --why "<what it is for>"
`, self(), self(), self())
	return b.String(), nil
}

// inPlace tells the agent that it changes the project's own folder, where
// nothing keeps its work apart from the other tasks' and the person's.
func inPlace(s *store.Store, p store.Project, task store.Task) (string, error) {
	if p.Path == "" {
		return "not on this machine", nil
	}
	why, undo := "", ""
	if p.Unversioned() {
		why = "not versioned: "
		undo = " Nothing here can be undone with git, so ask before you delete or replace what you did not create. Do not start git yourself."
	}
	text := p.Path + " (" + why + "change it directly in this folder, which has no worktree or branch for this task." + undo
	others, err := s.SameFolder(task, p.ID)
	if err != nil {
		return "", err
	}
	if len(others) > 0 {
		var titles []string
		for _, o := range others {
			titles = append(titles, fmt.Sprintf("%q", o.Title))
		}
		text += " Other open tasks change the same files: " + strings.Join(titles, ", ") + ". Read a file again before you change it."
	}
	return text + ")", nil
}

// projectRoot is where the agent sees the project: its worktree in a task that
// has one, otherwise its own folder.
func projectRoot(s *store.Store, p store.Project, task *store.Task) string {
	if task != nil && slices.Contains(task.Projects, p.ID) && !s.InPlace(*task, p.ID) {
		return s.Worktree(*task, p.ID)
	}
	return p.Path
}

// writeDocs points to the documentation found in the repository, which the
// agent should read before exploring code.
func writeDocs(b *strings.Builder, s *store.Store, p store.Project, workspace, root string, inTask bool) error {
	patterns, err := s.DocPatterns(p.ID, workspace)
	if err != nil {
		return err
	}
	found := store.FindDocs(root, patterns)
	if len(found) == 0 {
		return nil
	}
	for i, f := range found {
		if inTask {
			found[i] = "./" + p.ID + "/" + f
		} else {
			found[i] = filepath.Join(root, f)
		}
	}
	fmt.Fprintf(b, "; docs: %s", strings.Join(found, ", "))
	return nil
}

// pointToLearnings links a project's learnings instead of including them, since
// a session may never touch that project.
func pointToLearnings(b *strings.Builder, s *store.Store, project string) error {
	c := store.ProjectScope(project)
	text, err := s.Learnings(c)
	if err == nil && text != "" {
		fmt.Fprintf(b, "; rules to read before working on it: %s", s.LearningsFile(c))
	}
	return err
}

func writeTools(b *strings.Builder, s *store.Store, workspace string) error {
	tools, err := s.AvailableTools(workspace)
	if err != nil || len(tools) == 0 {
		return err
	}
	b.WriteString("\n## Tools\nUse one when I ask for it.\n")
	for _, t := range tools {
		use := "follow " + t.PromptPath()
		if t.Prompt == "" {
			use = "run " + strings.Join(interpreter(t.ScriptPath()), " ")
			for _, p := range t.Params {
				use += " <" + p + ">"
			}
		}
		if t.ChangesData {
			use += " (changes data: confirm with me first)"
		}
		fmt.Fprintf(b, "- %s: %s", t.Name, use)
		if t.When != "" {
			fmt.Fprintf(b, ". When: %s", t.When)
		}
		b.WriteString("\n")
	}
	return nil
}

// writeRules adds instructions and learnings, from the widest scope to the narrowest.
func writeRules(b *strings.Builder, s *store.Store, workspace string, scopes []store.Scope) error {
	var rules strings.Builder
	places := []string{""}
	if workspace != "" {
		places = append(places, workspace)
	}
	for _, place := range places {
		text, err := s.ReadInstructions(place)
		if err != nil {
			return err
		}
		if text != "" {
			title := "global"
			if place != "" {
				title = "workspace"
			}
			fmt.Fprintf(&rules, "\n### Instructions (%s)\n%s\n", title, demote(text))
		}
	}
	for _, c := range scopes {
		text, err := s.Learnings(c)
		if err != nil {
			return err
		}
		if text != "" {
			fmt.Fprintf(&rules, "\n### Learnings (%s)\n%s\n", c, text)
		}
	}
	if rules.Len() > 0 {
		b.WriteString("\n## Rules\nAll of them apply. If two conflict, the narrower scope wins: project, then workspace, then global.\n")
		b.WriteString(rules.String())
	}
	return nil
}

// demote fits the headings of an instructions file under ours.
func demote(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "#") {
			lines[i] = "###" + line
		}
	}
	return strings.Join(lines, "\n")
}
