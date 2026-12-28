package tui

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rock-candy-labs/rock-candy/internal/launch"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

func Home(s *store.Store) (Screen, error) {
	screen := Screen{Title: "Home", Subtitle: "everything at a glance"}
	workspaces, err := s.Workspaces()
	if err != nil {
		return screen, err
	}
	projects, err := s.Projects()
	if err != nil {
		return screen, err
	}
	globalTools, err := toolItems(s, "")
	if err != nil {
		return screen, err
	}
	inbox, err := inboxItems(s)
	if err != nil {
		return screen, err
	}
	tasks, err := taskItems(s, "")
	if err != nil {
		return screen, err
	}
	var wItems []Item
	for _, w := range workspaces {
		wItems = append(wItems, Item{Label: w.Name, Detail: count(len(w.Projects), "project"), Enter: Open(Workspace(w.ID)),
			Remove: confirm("Delete "+w.Name+" with its tasks, documents, tools and knowledge? Repositories stay.", func() error { return s.RemoveWorkspace(w.ID) })})
	}
	// Until the person answers, offer to stop the agents' folder questions.
	if _, answered, _ := s.Trust(); !answered && slices.ContainsFunc(launch.Installed(s), func(a launch.Agent) bool { return a.ID == "claude" || a.ID == "codex" }) {
		screen.Sections = append(screen.Sections, Section{Title: "Setup", Items: []Item{{
			Label: "Stop agents asking to trust each folder", Detail: "enter to choose",
			Enter:  trustForm(s),
			Remove: confirm("Keep the agents asking? g on this screen changes it later.", func() error { return s.SetTrust(false) }),
		}}})
	}
	// These appear only when there is something in them.
	if open := runningItems(s); len(open) > 0 {
		screen.Sections = append(screen.Sections, Section{Title: "Running agents", Items: open,
			Reorder: func(ids []string) error { runningOrder = ids; return nil }})
	}
	if len(inbox) > 0 {
		screen.Sections = append(screen.Sections, Section{Title: "Needs you", Items: inbox})
	}
	if talks := conversationItems(s, ""); len(talks) > 0 {
		screen.Sections = append(screen.Sections, orderedSection(s, "conversations:", Section{Title: "Conversations", Max: 5, Items: talks}))
	}
	if len(tasks) > 0 {
		screen.Sections = append(screen.Sections, orderedSection(s, "tasks:", Section{Title: "Open tasks", Items: tasks}))
	}
	if len(tasks) == 0 && len(inbox) == 0 {
		screen.Sections = append(screen.Sections, Section{Title: "Open tasks", Empty: "None open. Press c to start one."})
	}
	screen.Sections = append(screen.Sections,
		Section{Title: "Workspaces", Side: true, Empty: "None yet. Press n to create one.", Items: wItems},
		orderedSection(s, "projects:", Section{Title: "Projects", Side: true, Max: 6, Empty: "None yet. Press p to register one.", Items: projectItems(s, projects, workspaces)}),
		Section{Title: "Global tools", Side: true, Max: 4, Empty: "None yet. Press t to add one.", Items: globalTools},
		Section{Title: "Skills", Side: true, Max: 4, Empty: "None in ~/.claude/skills or ~/.agents/skills.", Items: skillItems(s, "")},
	)
	screen.Actions = []Action{
		{"c", "new task", pickWorkspace(workspaces, func(id string) Effect { return newTask(s, id) })},
		{"a", "new conversation", newConversation(s, "")},
		{"n", "new workspace", Ask(Form{
			Title:  "New workspace",
			Fields: []string{"Name", "Description (optional)"},
			Submit: func(v []string, _ io.Reader, _ io.Writer) error {
				_, err := s.AddWorkspace(v[0], v[1])
				return err
			},
		})},
	}
	screen.More = []Group{
		{"Agent", []Action{
			{"v", "preview agent context", workspacePreview(s, "")},
			{"e", "edit global instructions", editInstructions(s, "")},
			{"b", "agents: see them, or add yours", Open(AgentList)},
			trustAction(s),
		}},
		{"Register", []Action{
			{"p", "register project", registerProject(s)},
			{"t", "add global tool", Open(NewTool(""))},
			{"o", "documentation folders", docsForm(s, "")},
		}},
		{"Share", []Action{
			{"i", "import a workspace", importWorkspace(s)},
			{"s", "sync with git", syncEffect(s)},
		}},
	}
	return screen, nil
}

// Projects lists every registered project.
func Projects(s *store.Store) (Screen, error) {
	screen := Screen{Title: "Projects", Subtitle: "global"}
	projects, err := s.Projects()
	if err != nil {
		return screen, err
	}
	workspaces, err := s.Workspaces()
	screen.Sections = []Section{orderedSection(s, "projects:", Section{Title: "Registered", Empty: "None yet. Press p to register one.", Items: projectItems(s, projects, workspaces)})}
	screen.Actions = []Action{{"p", "register project", registerProject(s)}}
	return screen, err
}

// projectItems shows each project with the workspaces that use it.
func projectItems(s *store.Store, projects []store.Project, workspaces []store.Workspace) []Item {
	used := map[string][]string{}
	for _, w := range workspaces {
		for _, id := range w.Projects {
			used[id] = append(used[id], w.Name)
		}
	}
	var items []Item
	for _, p := range projects {
		used := cmp.Or(strings.Join(used[p.ID], ", "), "in no workspace")
		if p.Unversioned() {
			used = store.NotVersioned + " · " + used
		}
		items = append(items, Item{ID: p.ID, Label: p.Name, Detail: used, Enter: Open(Project(p.ID)),
			Remove: confirm("Unregister "+p.Name+" and delete its knowledge? Its folder stays.", func() error { return s.RemoveProject(p.ID) })})
	}
	return items
}

// GlobalTools lists the tools available in every workspace.
func GlobalTools(s *store.Store) (Screen, error) {
	screen := Screen{Title: "Global tools", Subtitle: "available in every workspace"}
	tools, err := toolItems(s, "")
	screen.Sections = []Section{{Title: "Tools", Empty: "None yet. Press t to add one.", Items: tools}}
	screen.Actions = []Action{{"t", "add tool", Open(NewTool(""))}}
	return screen, err
}

// trustForm explains what trusting the folders does before turning it on.
func trustForm(s *store.Store) Effect {
	return Ask(Form{
		Title: "Trust ~/.rock-candy and your projects in Claude Code (settings.json and ~/.claude.json) and in Codex (config.toml), " +
			"as each folder an agent opens? Their settings and hooks then run without asking. Turning it off undoes only what was added.",
		Submit: func([]string, io.Reader, io.Writer) error { return launch.EnableTrust(s) },
	})
}

func trustAction(s *store.Store) Action {
	if allowed, _, _ := s.Trust(); allowed {
		return Action{"g", "stop allowing agents in Rock Candy folders", confirm(
			"Stop allowing? What Rock Candy added to the agents' settings is removed, and they ask again.",
			func() error { return launch.DisableTrust(s) })}
	}
	return Action{"g", "allow agents in Rock Candy folders", trustForm(s)}
}

func registerProject(s *store.Store) Effect { return registerInto(s, "") }

// registerInto registers projects and, given a workspace, adds them to it.
func registerInto(s *store.Store, workspace string) Effect {
	var next Effect // a choice left to the person, after the form
	return Ask(Form{
		Title:  "Register project",
		Fields: []string{"Folder, folder of repositories, or git address", "Name (optional, for one)"},
		Complete: func(field int, v string) []string {
			if field == 0 {
				return completeFolder(field, v)
			}
			return nil
		},
		Terminal: func(v []string) bool { return store.IsRemote(v[0]) },
		Submit: func(v []string, in io.Reader, out io.Writer) error {
			next = nil
			if around := store.RepositoryAround(v[0]); around != "" {
				next = Open(insideRepository(workspace, v[0], v[1], around))
				return nil
			}
			added, err := s.AddProjects(v[0], v[1], in, out)
			if err != nil {
				return err
			}
			if len(added) > 1 {
				fmt.Fprintf(out, "Registered %d projects.\n", len(added))
			}
			if workspace != "" {
				for _, p := range added {
					if err := s.Attach(workspace, p.ID); err != nil {
						return err
					}
				}
			}
			if len(added) == 1 && added[0].Unversioned() {
				next = Open(withoutGit(added[0].ID))
			}
			return nil
		},
		Done: func(m *Model) tea.Cmd {
			if next == nil {
				return nil
			}
			return next(m)
		},
	})
}

func importWorkspace(s *store.Store) Effect {
	return Ask(Form{
		Title:    "Import a shared workspace",
		Fields:   []string{".zip file", "New name (optional)"},
		Complete: completeFiles(0),
		Terminal: always,
		Submit: func(v []string, in io.Reader, out io.Writer) error {
			w, err := s.Import(v[0], v[1])
			if err != nil {
				return err
			}
			fmt.Fprintln(out, w.Name+" imported. Review its instructions, scripts and prompts before using them.")
			pause(in, out, s.CloneMissing(w.Projects, in, out))
			return nil
		},
	})
}

func Workspace(id string) View {
	return func(s *store.Store) (Screen, error) {
		w, err := s.Workspace(id)
		if err != nil {
			return Screen{Title: id}, err
		}
		screen := Screen{Title: w.Name, Subtitle: w.Description}
		tasks, err := taskItems(s, id)
		if err != nil {
			return screen, err
		}
		tools, err := toolItems(s, id)
		if err != nil {
			return screen, err
		}
		all, err := s.Links(w)
		if err != nil {
			return screen, err
		}
		var projects, links []Item
		for _, pid := range w.Projects {
			item := Item{Label: pid, Detail: "registration not found"}
			if p, err := s.Project(pid); err == nil {
				item = Item{Label: p.Name, Detail: listed(p), Enter: Open(Project(pid))}
			}
			item.ID = pid
			item.Remove = confirm("Take "+item.Label+" out of this workspace?", func() error { return s.Detach(id, pid) })
			projects = append(projects, item)
		}
		for _, l := range all {
			var read Effect
			if strings.HasPrefix(l.Target, "docs/") {
				read = readOrBrowse(filepath.Join(s.ScopeDir(id), filepath.FromSlash(l.Target)))
			} else if strings.HasPrefix(l.Target, "http://") || strings.HasPrefix(l.Target, "https://") {
				read = openInBrowser(l.Target)
			}
			links = append(links, Item{
				Label: l.Title, Detail: l.Target, Enter: read,
				Remove: confirm("Remove "+l.Title+" from this workspace?", func() error { return s.RemoveLink(id, l.Target) }),
			})
		}
		knowledge := knowledgeItems(s, store.WorkspaceScope(id), "How the projects relate")
		// The workspace's base is made from these, so show the ones to handle first.
		for _, pid := range w.Projects {
			c := store.ProjectScope(pid)
			status := s.KnowledgeStatus(c)
			if status == "current" {
				continue
			}
			item := knowledgeItems(s, c, pid)[0]
			// A project with its own documentation does not need a base.
			if p, err := s.Project(pid); err == nil && hasDocs(s, p, id) {
				switch status {
				case "not built":
					item.Detail = "uses the repository's docs; a base is optional"
				case store.NeedsGit:
					item.Detail = "uses the folder's docs; a base needs git"
				}
			}
			knowledge = append(knowledge, item)
		}
		screen.Sections = []Section{
			orderedSection(s, "conversations:"+id, Section{Title: "Conversations", Max: 5, Empty: "None yet. Press a to start one.", Items: conversationItems(s, id)}),
			orderedSection(s, "tasks:"+id, Section{Title: "Tasks", Empty: "None open. Press n to create one.", Items: tasks}),
			orderedSection(s, "projects:"+id, Section{Title: "Projects", Side: true, Empty: "None yet. Press p to add one.", Items: projects}),
			{Title: "Knowledge", Side: true, Items: knowledge},
			{Title: "Documents and links", Side: true, Empty: "None yet. Press l to add one.", Items: links},
			{Title: "Tools", Side: true, Empty: "None yet. Press t to add one.", Items: tools},
			{Title: "Skills", Side: true, Max: 4, Empty: "None in ~/.claude/skills or ~/.agents/skills.", Items: skillItems(s, id)},
		}
		screen.Actions = []Action{
			{"n", "new task", newTask(s, id)},
			{"a", "new conversation", newConversation(s, id)},
		}
		screen.More = []Group{{"Agent", []Action{
			{"v", "preview agent context", workspacePreview(s, id)},
			{"e", "edit instructions", editInstructions(s, id)},
		}}, {"Add", []Action{
			{"p", "add project", Open(PickProject(id))},
			{"l", "write a document, or add links, files or several", addToWorkspace(s, id)},
			{"t", "add tool", Open(NewTool(id))},
			{"o", "documentation folders", docsForm(s, id)},
		}}, folderGroup(s, func() (string, error) { return s.DocsFolder(id) }), {"Workspace", []Action{
			{"h", "archived tasks", Open(ArchivedTasks(id))},
			{"f", "fetch projects", fetchEffect(s, w.Projects)},
			{"c", "rename", Ask(Form{
				Title:  "Rename workspace (its id stays " + id + ")",
				Fields: []string{"Name", "Description"},
				Values: []string{w.Name, w.Description},
				Submit: func(v []string, _ io.Reader, _ io.Writer) error { return s.RenameWorkspace(id, v[0], v[1]) },
			})},
			{"x", "export to share", Ask(Form{
				Title:    "Export to share (with documents, links, tools, tasks and knowledge)",
				Fields:   []string{"Save to (empty: ~/" + w.ID + ".zip)"},
				Terminal: always,
				Submit: func(v []string, in io.Reader, out io.Writer) error {
					file, unclonable, err := s.Export(id, cmp.Or(strings.TrimSpace(v[0]), "~/"+w.ID+".zip"))
					if err != nil {
						return err
					}
					fmt.Fprintln(out, "Saved to "+file)
					if len(unclonable) > 0 {
						fmt.Fprintln(out, "No git address, so the other person cannot clone: "+strings.Join(unclonable, ", "))
					}
					pause(in, out, nil)
					return nil
				},
			})},
		}}}
		return screen, nil
	}
}

// PickProject lists the projects that are not in the workspace yet.
func PickProject(workspaceID string) View {
	return func(s *store.Store) (Screen, error) {
		screen := Screen{Title: "Add project"}
		w, err := s.Workspace(workspaceID)
		if err != nil {
			return screen, err
		}
		all, err := s.Projects()
		if err != nil {
			return screen, err
		}
		var items []Item
		for _, p := range all {
			if !slices.Contains(w.Projects, p.ID) {
				items = append(items, Item{Label: p.Name, Detail: listed(p), Enter: Do(func() error { return s.Attach(w.ID, p.ID) })})
			}
		}
		screen.Subtitle = w.Name
		empty := "All registered projects are in this workspace. Press r to register another."
		if len(all) == 0 {
			empty = "No projects registered yet. Press r to register one."
		}
		screen.Sections = []Section{{Title: "Press enter on each one to add, then esc", Empty: empty, Items: items}}
		screen.Actions = []Action{{"r", "register a new one", registerInto(s, w.ID)}}
		return screen, nil
	}
}

func Project(id string) View {
	return func(s *store.Store) (Screen, error) {
		p, err := s.Project(id)
		if err != nil {
			return Screen{Title: id}, err
		}
		using, err := s.WorkspacesUsing(id)
		if err != nil {
			return Screen{Title: id}, err
		}
		var items []Item
		for _, w := range using {
			items = append(items, Item{Label: w.Name, Detail: w.Description, Enter: Open(Workspace(w.ID))})
		}
		remote, docs := cmp.Or(p.Remote, "no remote"), "Documentation in the repository"
		var git []Section
		if p.Unversioned() {
			remote, docs = store.NotVersioned, "Documentation in the folder"
			git = []Section{{Title: "Git", Items: []Item{{
				Label: "Start git", Detail: "new tasks get worktrees after your first commit", Enter: startGit(s, p),
			}}}}
		}
		return Screen{
			Title:    p.Name,
			Subtitle: place(p) + "  " + remote,
			Sections: append(git, []Section{
				{Title: "Knowledge", Items: knowledgeItems(s, store.ProjectScope(id), "Knowledge base")},
				{Title: docs, Empty: "None found. Press o on the home or workspace screen to add folder names.", Items: docItems(s, p)},
				{Title: "Used in", Side: true, Empty: "No workspace.", Items: items},
				{Title: "Worktree setup", Side: true, Items: []Item{{
					Label: cmp.Or(p.Setup, "None"), Detail: "runs in each new worktree",
					Enter: Ask(Form{
						Title:  `Setup command, such as: cp "$ROCK_CANDY_SOURCE/.env" . (empty removes it)`,
						Fields: []string{"Command"},
						Values: []string{p.Setup},
						Submit: func(v []string, _ io.Reader, _ io.Writer) error { return s.SetSetup(id, v[0]) },
					}),
				}}},
			}...),
			Actions: []Action{
				{"f", "fetch", fetchEffect(s, []string{id})},
				{"c", "rename", Ask(Form{
					Title:  "Rename project (its id stays " + id + ")",
					Fields: []string{"Name"},
					Values: []string{p.Name},
					Submit: func(v []string, _ io.Reader, _ io.Writer) error { return s.RenameProject(id, v[0]) },
				})},
			},
			More: []Group{folderGroup(s, func() (string, error) {
				if p.Path == "" {
					return "", fmt.Errorf("%s is not on this machine", p.Name)
				}
				return existing(p.Path, "is not on this machine")
			})},
		}, nil
	}
}

// fetchEffect updates what is known about the remotes, which is what tells
// whether a knowledge base is outdated.
func fetchEffect(s *store.Store, projects []string) Effect {
	return Terminal(func(in io.Reader, out io.Writer) error { return s.Fetch(projects, in, out) })
}

// syncEffect asks for the git address the first time.
func syncEffect(s *store.Store) Effect {
	if s.Versioned() {
		return Terminal(func(in io.Reader, out io.Writer) error {
			pause(in, out, s.Sync(in, out))
			return nil
		})
	}
	return Ask(Form{
		Title:    "Sync: use a private git repository",
		Fields:   []string{"Git address"},
		Terminal: always,
		Submit: func(v []string, in io.Reader, out io.Writer) error {
			err := s.SyncInit(v[0], in, out)
			if err != nil && !s.Versioned() {
				return err
			}
			pause(in, out, err)
			return nil
		},
	})
}

// docsForm edits the documentation paths that a scope adds to the defaults.
func docsForm(s *store.Store, workspace string) Effect {
	return func(m *Model) tea.Cmd {
		current, err := s.DocsList(workspace)
		if err != nil {
			m.err = err
			return nil
		}
		scope := "every workspace"
		if workspace != "" {
			scope = "this workspace"
		}
		return Ask(Form{
			Title:    "Documentation folders for " + scope + ", besides " + strings.Join(store.DefaultDocs, ", ") + ". Use * as in */knowledge",
			Fields:   []string{"Paths, separated by commas"},
			Values:   []string{strings.Join(current, ", ")},
			Complete: completeDocs(s, workspace),
			Submit: func(v []string, _ io.Reader, _ io.Writer) error {
				return s.SetDocs(workspace, strings.Split(v[0], ","))
			},
		})(m)
	}
}

func hasDocs(s *store.Store, p store.Project, workspace string) bool {
	if p.Path == "" {
		return false
	}
	patterns, err := s.DocPatterns(p.ID, workspace)
	return err == nil && len(store.FindDocs(p.Path, patterns)) > 0
}

func docItems(s *store.Store, p store.Project) []Item {
	if p.Path == "" {
		return nil
	}
	patterns, err := s.DocPatterns(p.ID, "")
	if err != nil {
		return nil
	}
	var items []Item
	for _, f := range store.FindDocs(p.Path, patterns) {
		path := filepath.Join(p.Path, f)
		detail := "file"
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			detail, f = "folder", f+"/"
		}
		items = append(items, Item{Label: f, Detail: detail, Enter: readOrBrowse(path)})
	}
	return items
}

func editInstructions(s *store.Store, workspace string) Effect {
	return Terminal(func(in io.Reader, out io.Writer) error {
		path, err := s.Instructions(workspace)
		if err != nil {
			return err
		}
		return edit(in, out, path)
	})
}

func always([]string) bool { return true }

func place(p store.Project) string {
	return cmp.Or(p.Path, "not on this machine")
}

// listed is where a project is, for a list, which may cut the end.
func listed(p store.Project) string {
	if p.Unversioned() {
		return store.NotVersioned + " · " + place(p)
	}
	return place(p)
}

func confirm(question string, do func() error) Effect {
	return Ask(Form{Title: question, Submit: func([]string, io.Reader, io.Writer) error { return do() }})
}

func count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}
