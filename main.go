// Rock Candy organizes repositories and knowledge into workspaces for coding agents.
package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/rock-candy-labs/rock-candy/internal/launch"
	"github.com/rock-candy-labs/rock-candy/internal/store"
	"github.com/rock-candy-labs/rock-candy/internal/tui"
)

const usage = `Usage: rock-candy opens the interface. Commands:

  project add <folder|git address> [--name N] [--folder]  a folder of repositories adds them all;
                                                         --folder adds only the folder, without git
  project init <project>                                 starts git in a project without it
  project list
  project setup <project> <command>                      prepares each new worktree
  project rename <project> <name>
  project remove <project>                               keeps the repository folder
  project fetch [<project>...]                           updates what the remotes have
  project suggest <git address> --workspace W --why TEXT [--from F]   used by agents
  project suggest --new <name> --workspace W --why TEXT [--from F]    proposes a project to create

  workspace add <name> [--description D]
  workspace list
  workspace show <workspace>
  workspace attach <workspace> <project>...
  workspace detach <workspace> <project>
  workspace rename <workspace> <name> [--description D]
  workspace remove <workspace>                           keeps the repositories
  workspace export <workspace> [file.zip]
  workspace import <file.zip> [--name N]
  link add <workspace> <address|file> [--title T]

  agent [--workspace W]                                  opens an agent with context
  agent list                                             the agents known and registered, and if installed
  agent add <name> --command C [--resume R] [--folders F]   any program that runs in a terminal
  agent remove <agent>
  trust [on|off]                                         lets agents open Rock Candy folders without asking
  theme [name | <color> <value> [light|dark]]            the interface's colors on this machine
  instructions [--workspace W]                           edits the instructions
  docs [--workspace W]                                   shows the documentation paths
  docs set [--workspace W] <path>...                     replaces them; none clears

  task add <workspace> <title> [--description D] [--source S] [--project P]...
  task list <workspace> [--archived]
  task edit <workspace> <task> [--title T] [--description D] [--source S]
  task start <workspace> <task> [--mode plan|both|execute]   default: both
  task open <workspace> <task>                           the agent waits for you
  task resume <workspace> <task>                         continues the last conversation
  task continue <workspace> <task> --agent A             takes the last conversation to another agent
  task recent [<workspace>]                              open tasks, most recently active first
  task impact <workspace> <task> [<project> <workspace>] lists, or analyzes one
  task archive <workspace> <task>
  task reopen <workspace> <task>
  task remove <workspace> <task>                         keeps branches not merged

  tool add <name> [--workspace W] [--script F] [--prompt F]
                  [--when TEXT] [--param P]... [--changes-data]
  tool list [--workspace W]
  tool run <tool> [--workspace W] [-- values...]

  knowledge build <scope>                                opens an agent to write it
  knowledge status <scope>
  knowledge finish <scope> [--commit C]                  used by the agent
  learn <sentence> --scope <scope> [--from F]            suggests a learning
  inbox list
  inbox approve <id> [--scope <scope>] [--name N] [--in <folder>]
                                                         --in is where a new project's folder is created
  inbox discard <id>

  sync init <git address>                                starts versioning your data
  sync                                                   sends, receives and clones
  sync clone <git address>                               restores on another machine
  sync status                                            what the next sync sends and ignores

  version                                                this version and its data format

A scope is global, workspace:<id> or project:<id>. Without --workspace, tool,
agent and instructions are global. Commands that open an agent take
--agent <id>, from agent list. Data lives in ~/.rock-candy, or in $ROCK_CANDY_HOME.
`

// version is set when a release is built.
var version string

// versionText says what is needed to report a problem. Installed with go
// install, the version comes from the module.
func versionText() string {
	v := version
	if info, ok := debug.ReadBuildInfo(); ok && v == "" {
		v = info.Main.Version
	}
	return fmt.Sprintf("rock-candy %s (%s/%s, data format %d)", cmp.Or(v, "(devel)"), runtime.GOOS, runtime.GOARCH, store.Format)
}

func main() {
	// These work even when the data cannot be opened.
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "version", "--version":
			fmt.Println(versionText())
			return
		case "help", "--help", "-h":
			fmt.Print(usage)
			return
		}
	}
	s, err := store.Open()
	if err == nil {
		if _, missing := exec.LookPath("git"); missing != nil {
			err = errors.New("git not found; install it to use Rock Candy")
		} else if len(os.Args) == 1 {
			err = tui.Run(s)
		} else {
			err = run(s, os.Args[1:], os.Stdin, os.Stdout)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(s *store.Store, args []string, in io.Reader, out io.Writer) error {
	flags := flag.NewFlagSet("rock-candy", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	name := flags.String("name", "", "")
	description := flags.String("description", "", "")
	title := flags.String("title", "", "")
	workspace := flags.String("workspace", "", "")
	agent := flags.String("agent", "", "")
	source := flags.String("source", "", "")
	scope := flags.String("scope", "", "")
	from := flags.String("from", "", "")
	commit := flags.String("commit", "", "")
	why := flags.String("why", "", "")
	program := store.Agent{}
	flags.StringVar(&program.Command, "command", "", "")
	flags.StringVar(&program.Resume, "resume", "", "")
	flags.StringVar(&program.Folders, "folders", "", "")
	folder := flags.Bool("folder", false, "")
	isNew := flags.Bool("new", false, "")
	parent := flags.String("in", "", "")
	archived := flags.Bool("archived", false, "")
	modeID := flags.String("mode", "both", "")
	var projects []string
	flags.Func("project", "", func(v string) error { projects = append(projects, v); return nil })
	tool := store.NewTool{}
	flags.StringVar(&tool.When, "when", "", "")
	flags.BoolVar(&tool.ChangesData, "changes-data", false, "")
	flags.Func("script", "", func(v string) error { tool.Script = &v; return nil })
	flags.Func("prompt", "", func(v string) error { tool.Prompt = &v; return nil })
	flags.Func("param", "", func(v string) error { tool.Params = append(tool.Params, v); return nil })

	// Everything after -- is a value for the tool, even if it looks like a flag.
	var values []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, values = args[:i], args[i+1:]
	}

	// Accept flags before or after the other arguments.
	var pos []string
	for len(args) > 0 {
		if err := flags.Parse(args); err == flag.ErrHelp {
			fmt.Fprint(out, usage)
			return nil
		} else if err != nil {
			return err
		}
		if args = flags.Args(); len(args) > 0 {
			pos, args = append(pos, args[0]), args[1:]
		}
	}
	if len(pos) == 0 {
		return errors.New("missing command; see rock-candy help")
	}

	// openAgent finishes the commands that open an agent.
	openAgent := func(build func(launch.Agent) (*exec.Cmd, error)) error {
		a, err := launch.FindAgent(s, *agent)
		if err != nil {
			return err
		}
		cmd, err := build(a)
		return attached(cmd, err, in, out)
	}

	// taskAgent also keeps a copy of the conversation when the agent closes.
	taskAgent := func(t store.Task, build func(launch.Agent) (*exec.Cmd, error)) error {
		return errors.Join(openAgent(build), launch.SaveTask(s, t))
	}

	// One-word commands come first; the others are "<noun> <verb>".
	switch {
	case pos[0] == "help" && len(pos) == 1:
		fmt.Fprint(out, usage)
		return nil
	case pos[0] == "sync" && len(pos) == 1:
		return s.Sync(in, out)
	case pos[0] == "agent" && len(pos) == 1:
		return openAgent(func(a launch.Agent) (*exec.Cmd, error) { return launch.Workspace(s, *workspace, a) })
	case pos[0] == "theme" && len(pos) <= 4:
		return theme(s, pos[1:], out)
	case pos[0] == "trust" && len(pos) <= 2:
		switch {
		case len(pos) == 1:
			allowed, answered, err := s.Trust()
			state := "off"
			if allowed {
				state = "on"
			} else if !answered {
				state = "off (not chosen yet)"
			}
			fmt.Fprintln(out, "trust: "+state)
			return err
		case pos[1] == "on":
			return launch.EnableTrust(s)
		case pos[1] == "off":
			return launch.DisableTrust(s)
		}
		return errors.New("use trust on or trust off")
	case pos[0] == "instructions" && len(pos) == 1:
		if *workspace != "" {
			if _, err := s.Workspace(*workspace); err != nil {
				return err
			}
		}
		path, err := s.Instructions(*workspace)
		if err != nil {
			return err
		}
		cmd, err := launch.Editor(path)
		return attached(cmd, err, in, out)
	case pos[0] == "docs" && len(pos) == 1:
		paths, err := s.DocsList(*workspace)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "defaults\t%s\nadded\t%s\n", strings.Join(store.DefaultDocs, ", "), strings.Join(paths, ", "))
		return nil
	case pos[0] == "docs" && pos[1] == "set":
		return s.SetDocs(*workspace, pos[2:])
	case pos[0] == "learn" && len(pos) == 2:
		n, err := s.Suggest(pos[1], *scope, *from)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, "Waiting for approval:", n.ID)
		return nil
	case len(pos) == 1:
		return fmt.Errorf("invalid command; see rock-candy help")
	}

	command := pos[0] + " " + pos[1]
	pos = pos[2:]
	switch {
	case command == "project add" && len(pos) == 1:
		if *folder {
			p, err := s.AddFolder(pos[0], *name)
			if err == nil {
				fmt.Fprintf(out, "%s\t%s\n", p.ID, place(p))
			}
			return err
		}
		around := store.RepositoryAround(pos[0])
		added, err := s.AddProjects(pos[0], *name, in, out)
		for _, p := range added {
			fmt.Fprintf(out, "%s\t%s\n", p.ID, place(p))
		}
		if err != nil {
			return err
		}
		if around != "" {
			fmt.Fprintf(out, "Registered the repository %s, which has that folder inside. To register only the folder, use --folder.\n", around)
		}
	case command == "project list" && len(pos) == 0:
		all, err := s.Projects()
		if err != nil {
			return err
		}
		for _, p := range all {
			fmt.Fprintf(out, "%s\t%s\n", p.ID, place(p))
		}
	case command == "project init" && len(pos) == 1:
		if err := s.StartGit(pos[0], in, out); err != nil {
			return err
		}
		fmt.Fprintln(out, "Git started. Nothing was committed: tasks get worktrees after your first commit.")
	case command == "project setup" && len(pos) == 2:
		return s.SetSetup(pos[0], pos[1])

	case command == "project rename" && len(pos) == 2:
		return s.RenameProject(pos[0], pos[1])
	case command == "project remove" && len(pos) == 1:
		if err := confirm("This unregisters "+pos[0]+" and deletes its knowledge.", in, out); err != nil {
			return err
		}
		return s.RemoveProject(pos[0])
	case command == "project suggest" && len(pos) == 1:
		suggest := s.SuggestProject
		if *isNew {
			suggest = s.ProposeProject
		}
		n, err := suggest(*workspace, pos[0], *why, *from)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, "Waiting for approval:", n.ID)
		return nil
	case command == "project fetch":
		return s.Fetch(pos, in, out)

	case command == "workspace add" && len(pos) == 1:
		w, err := s.AddWorkspace(pos[0], *description)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, w.ID)
	case command == "workspace list" && len(pos) == 0:
		workspaces, err := s.Workspaces()
		if err != nil {
			return err
		}
		for _, w := range workspaces {
			fmt.Fprintf(out, "%s\t%s\n", w.ID, w.Name)
		}
	case command == "workspace show" && len(pos) == 1:
		return showWorkspace(s, pos[0], out)
	case command == "workspace attach" && len(pos) >= 2:
		for _, p := range pos[1:] {
			if err := s.Attach(pos[0], p); err != nil {
				return err
			}
		}
	case command == "workspace detach" && len(pos) == 2:
		return s.Detach(pos[0], pos[1])
	case command == "workspace rename" && len(pos) == 2:
		w, err := s.Workspace(pos[0])
		if err != nil {
			return err
		}
		return s.RenameWorkspace(w.ID, pos[1], cmp.Or(*description, w.Description))
	case command == "workspace remove" && len(pos) == 1:
		if err := confirm("This deletes the tasks, documents, tools and knowledge of "+pos[0]+".", in, out); err != nil {
			return err
		}
		return s.RemoveWorkspace(pos[0])
	case command == "workspace export" && (len(pos) == 1 || len(pos) == 2):
		file, unclonable, err := s.Export(pos[0], strings.Join(pos[1:], ""))
		if err != nil {
			return err
		}
		fmt.Fprintln(out, file)
		if len(unclonable) > 0 {
			fmt.Fprintf(out, "No git address, so the other person cannot clone: %s\n", strings.Join(unclonable, ", "))
		}
	case command == "workspace import" && len(pos) == 1:
		w, err := s.Import(pos[0], *name)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%s imported. Review its instructions, scripts and prompts before using them.\n", w.Name)
		return s.CloneMissing(w.Projects, in, out)
	case command == "link add" && len(pos) == 2:
		return s.AddLink(pos[0], *title, pos[1])

	case command == "agent list" && len(pos) == 0:
		list, err := launch.ListAgents(s)
		if err != nil {
			return err
		}
		for _, a := range list {
			state := "not installed"
			if a.Installed {
				state = "installed"
			}
			fmt.Fprintf(out, "%s\t%s\t%s\n", a.ID, a.Name, state)
		}
	case command == "agent add" && len(pos) == 1:
		program.Name = pos[0]
		a, err := launch.SaveAgent(s, program)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, a.ID)
	case command == "agent remove" && len(pos) == 1:
		return s.RemoveAgent(pos[0])

	case command == "task add" && len(pos) == 2:
		t, err := s.AddTask(pos[0], pos[1], *description, *source)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%s\t%s\n", t.ID, s.TaskDir(t))
		for _, p := range projects {
			if err := s.AddTaskProject(t, p, in, out); err != nil {
				return err
			}
			if t, err = s.Task(t.Workspace, t.ID); err != nil {
				return err
			}
		}
	case command == "task list" && len(pos) == 1:
		list := s.Tasks
		if *archived {
			list = s.ArchivedTasks
		}
		tasks, err := list(pos[0])
		if err != nil {
			return err
		}
		for _, t := range tasks {
			fmt.Fprintf(out, "%s\t%s\t%s\n", t.ID, t.Title, strings.Join(t.Projects, ", "))
		}
	case command == "task recent" && len(pos) <= 1:
		tasks, err := s.RecentTasks(strings.Join(pos, ""))
		if err != nil {
			return err
		}
		for _, t := range tasks {
			fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\n", t.Workspace, t.ID, t.Status.State, store.Ago(t.Status.Activity), t.Title)
		}
	case command == "task resume" && len(pos) == 2:
		t, err := s.Task(pos[0], pos[1])
		if err != nil {
			return err
		}
		a, ok := launch.LastAgent(s, t)
		if !ok {
			return errors.New("no conversation to resume; start the task first")
		}
		cmd, err := launch.Resume(s, t, a)
		if err != nil {
			return err
		}
		return errors.Join(attached(cmd, nil, in, out), launch.SaveTask(s, t))
	case command == "task continue" && len(pos) == 2:
		t, err := s.Task(pos[0], pos[1])
		if err != nil {
			return err
		}
		if *agent == "" {
			return errors.New("choose the agent that takes over, with --agent")
		}
		if err := s.PrepareTask(t, in, out); err != nil {
			return err
		}
		return taskAgent(t, func(a launch.Agent) (*exec.Cmd, error) { return launch.ContinueTask(s, t, a) })
	case command == "task edit" && len(pos) == 2:
		t, err := s.Task(pos[0], pos[1])
		if err != nil {
			return err
		}
		return s.EditTask(t.Workspace, t.ID, cmp.Or(*title, t.Title), cmp.Or(*description, t.Description), cmp.Or(*source, t.Source))
	case command == "task reopen" && len(pos) == 2:
		return s.ReopenTask(pos[0], pos[1])
	case command == "task remove" && len(pos) == 2:
		if err := confirm("This deletes the task "+pos[1]+" and its folder.", in, out); err != nil {
			return err
		}
		return s.RemoveTask(pos[0], pos[1])
	case (command == "task start" || command == "task open") && len(pos) == 2:
		t, err := s.Task(pos[0], pos[1])
		if err != nil {
			return err
		}
		var mode launch.Mode
		if command == "task start" {
			if mode, err = launch.FindMode(*modeID); err != nil {
				return err
			}
		}
		if err := s.PrepareTask(t, in, out); err != nil {
			return err
		}
		return taskAgent(t, func(a launch.Agent) (*exec.Cmd, error) { return launch.Task(s, t, a, mode) })
	case command == "task impact" && (len(pos) == 2 || len(pos) == 4):
		return impact(s, pos, *agent, out)
	case command == "task archive" && len(pos) == 2:
		t, err := s.Task(pos[0], pos[1])
		if err != nil {
			return err
		}
		kept, err := s.ArchiveTask(t)
		for _, dir := range kept {
			fmt.Fprintln(out, "kept, with unsaved changes:", dir)
		}
		return err

	case command == "tool add" && len(pos) == 1:
		tool.Workspace, tool.Name = *workspace, pos[0]
		t, err := s.AddTool(tool)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%s\t%s\n", t.ID, t.Dir)
	case command == "tool list" && len(pos) == 0:
		if *workspace != "" {
			if _, err := s.Workspace(*workspace); err != nil {
				return err
			}
		}
		tools, err := s.AvailableTools(*workspace)
		if err != nil {
			return err
		}
		for _, t := range tools {
			fmt.Fprintf(out, "%s\t%s\t%s\n", t.ID, t.Kind(), t.When)
		}
	case command == "tool run" && len(pos) == 1:
		t, err := s.Tool(*workspace, pos[0])
		if err != nil {
			return err
		}
		if t.Prompt != "" {
			return openAgent(func(a launch.Agent) (*exec.Cmd, error) { return launch.WithAgent(s, *workspace, t, a, values) })
		}
		cmd, err := launch.Script(t, values)
		if err != nil {
			return err
		}
		if t.ChangesData {
			if err := confirm(t.Name+" changes data.", in, out); err != nil {
				return err
			}
		}
		return attached(cmd, nil, in, out)

	case strings.HasPrefix(command, "knowledge ") && len(pos) == 1:
		c, err := s.Scope(pos[0])
		if err != nil {
			return err
		}
		switch command {
		case "knowledge build":
			done := func() {}
			defer func() { done() }()
			return openAgent(func(a launch.Agent) (cmd *exec.Cmd, err error) {
				cmd, finish, err := launch.BuildKnowledge(s, c, a)
				if err == nil {
					done = finish
				}
				return cmd, err
			})
		case "knowledge status":
			fmt.Fprintln(out, s.KnowledgeStatus(c))
		case "knowledge finish":
			if err := s.FinishKnowledge(c, *commit); err != nil {
				return err
			}
			fmt.Fprintln(out, "saved")
		default:
			return errors.New("invalid command; see rock-candy help")
		}

	case command == "inbox list" && len(pos) == 0:
		notices, err := s.Inbox()
		if err != nil {
			return err
		}
		for _, n := range notices {
			text := n.Text
			if n.ProposesNew() {
				text = "new project " + n.Name + ": " + text
			}
			fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", n.ID, n.Kind, cmp.Or(n.Scope, n.Workspace), text)
		}
	case command == "inbox approve" && len(pos) == 1:
		n, err := s.Notice(pos[0])
		if err != nil {
			return err
		}
		if n.ProposesNew() {
			if *parent == "" {
				return fmt.Errorf("%s is a new project; choose the folder to create it in with --in <folder>", n.Name)
			}
			p, err := s.CreateProject(n.ID, *name, *parent)
			if err == nil {
				fmt.Fprintf(out, "%s created in %s and added to %s\nTo start git in it: rock-candy project init %s\n", p.Name, p.Path, n.Workspace, p.ID)
			}
			return err
		}
		if *parent != "" {
			return errors.New("--in is only for new projects")
		}
		if n.Kind == "project" {
			p, err := s.AcceptProject(n.ID, *name, in, out)
			if err == nil {
				fmt.Fprintf(out, "%s added to %s\n", p.Name, n.Workspace)
			}
			return err
		}
		if n.Kind != "learning" {
			return errors.New("only learnings and projects can be approved; discard this one after handling it")
		}
		c, err := s.Scope(cmp.Or(*scope, n.Scope))
		if err != nil {
			return err
		}
		return s.Approve(n.ID, c, n.Text)
	case command == "inbox discard" && len(pos) == 1:
		return s.Dismiss(pos[0])

	case command == "sync init" && len(pos) == 1:
		return s.SyncInit(pos[0], in, out)
	case command == "sync clone" && len(pos) == 1:
		return s.SyncClone(pos[0], in, out)
	case command == "sync status" && len(pos) == 0:
		return s.SyncStatus(out)
	default:
		return errors.New("invalid command; see rock-candy help")
	}
	return nil
}

func confirm(warning string, in io.Reader, out io.Writer) error {
	fmt.Fprint(out, warning+" Continue? [y/N] ")
	if !strings.EqualFold(strings.TrimSpace(launch.ReadLine(in)), "y") {
		return errors.New("canceled")
	}
	return nil
}

// attached runs a command on the current terminal.
func attached(cmd *exec.Cmd, err error, in io.Reader, out io.Writer) error {
	if err != nil {
		return err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, os.Stderr
	return cmd.Run()
}

func place(p store.Project) string {
	if p.Unversioned() {
		return p.Path + "\t" + store.NotVersioned
	}
	return cmp.Or(p.Path, "(not on this machine)")
}

func showWorkspace(s *store.Store, ref string, out io.Writer) error {
	w, err := s.Workspace(ref)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s\t%s\n", w.Name, w.Description)
	for _, id := range w.Projects {
		p, err := s.Project(id)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "project\t%s\t%s\n", p.ID, place(p))
	}
	links, err := s.Links(w)
	if err != nil {
		return err
	}
	for _, l := range links {
		fmt.Fprintf(out, "link\t%s\t%s\n", l.Title, l.Target)
	}
	return nil
}

// impact lists the possible impacts of a task, or analyzes the chosen one.
func impact(s *store.Store, pos []string, agentID string, out io.Writer) error {
	t, err := s.Task(pos[0], pos[1])
	if err != nil {
		return err
	}
	impacts, err := s.Impacts(t)
	if err != nil {
		return err
	}
	if len(pos) == 2 {
		for _, i := range impacts {
			fmt.Fprintf(out, "%s\t%s\n", i.Project.ID, i.Workspace.ID)
		}
		return nil
	}
	for _, i := range impacts {
		if i.Project.ID == pos[2] && i.Workspace.ID == pos[3] {
			a, err := launch.FindAgent(s, agentID)
			if err != nil {
				return err
			}
			if err := launch.AnalyzeImpact(s, t, i, a); err != nil {
				return err
			}
			fmt.Fprintln(out, s.ImpactReport(t, i))
			return nil
		}
	}
	return fmt.Errorf("the task has no change in %s that could affect %s", pos[2], pos[3])
}

// theme lists the themes, chooses one, or changes one color of it.
func theme(s *store.Store, args []string, out io.Writer) error {
	current, colors, err := s.Theme()
	if err != nil {
		return err
	}
	if err := tui.UseTheme(s); err != nil {
		return err
	}
	colors = tui.Changed(colors)
	switch {
	case len(args) == 0:
		fmt.Fprintln(out, "Themes:")
		for _, name := range tui.ThemeNames() {
			mark := "  "
			if name == cmp.Or(current, "candy") {
				mark = "* "
			}
			fmt.Fprintf(out, "%s%-8s %s\n", mark, name, tui.Sample(name))
		}
		fmt.Fprintln(out, "\nColors you can change:")
		for _, name := range tui.ColorNames {
			changed := ""
			if c, ok := colors[name]; ok {
				changed = fmt.Sprintf("  (changed: light %s, dark %s)", cmp.Or(c.Light, "-"), cmp.Or(c.Dark, "-"))
			}
			fmt.Fprintf(out, "  %-10s %s%s\n", name, tui.ColorUse(name), changed)
		}
		fmt.Fprintln(out, "\nrock-candy theme <name> chooses one; rock-candy theme accent \"#7aa2f7\" [light|dark] changes a color.")
		return nil
	case len(args) == 1:
		if _, ok := tui.Themes[args[0]]; !ok {
			return fmt.Errorf("no theme %q; choose one of %s", args[0], strings.Join(tui.ThemeNames(), ", "))
		}
		return s.SetTheme(args[0])
	}
	name, value := tui.ColorName(args[0]), args[1]
	if !slices.Contains(tui.ColorNames, name) {
		return fmt.Errorf("no color %q; change one of %s", name, strings.Join(tui.ColorNames, ", "))
	}
	if err := tui.CheckColor(value); err != nil {
		return err
	}
	c := store.Color{Light: value, Dark: value}
	if len(args) == 3 {
		switch args[2] {
		case "light":
			c.Dark = ""
		case "dark":
			c.Light = ""
		default:
			return errors.New("the last word is light or dark, for one kind of terminal")
		}
	}
	return s.SetColor(name, c)
}
