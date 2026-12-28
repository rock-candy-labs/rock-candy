package tui

import (
	"fmt"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rock-candy-labs/rock-candy/internal/launch"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// press sends keys and applies the result of submitted forms.
func press(m *Model, keys ...string) {
	special := map[string]tea.KeyType{"enter": tea.KeyEnter, "esc": tea.KeyEsc, "down": tea.KeyDown, "up": tea.KeyUp, "tab": tea.KeyTab, "ctrl+s": tea.KeyCtrlS, "ctrl+u": tea.KeyCtrlU, "ctrl+\\": tea.KeyCtrlBackslash}
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if t, ok := special[k]; ok {
			msg = tea.KeyMsg{Type: t}
		}
		submitting := m.form != nil && (k == "enter" && m.focused >= len(m.inputs)-1 || k == "ctrl+s")
		_, cmd := m.Update(msg)
		if submitting && cmd != nil {
			m.Update(cmd())
		}
	}
}

func see(t *testing.T, m *Model, want string) {
	t.Helper()
	if !strings.Contains(m.View(), want) {
		t.Fatalf("missing %q in:\n%s", want, m.View())
	}
}

func TestBuildWorkspaceFromTheInterface(t *testing.T) {
	dir := t.TempDir() + "/auth"
	if err := exec.Command("git", "init", "-q", dir).Run(); err != nil {
		t.Fatal(err)
	}
	s := &store.Store{Root: t.TempDir()}
	m := New(s, Home)
	see(t, m, "None yet")

	press(m, "p", dir, "enter", "enter") // register project
	press(m, "n", "Team q", "enter", "enter")
	see(t, m, "Team q")

	m.Update(tea.WindowSizeMsg{Width: 200}) // room for the whole path
	press(m, "enter", "p", "enter", "esc")  // open workspace, pick the project, leave the picker
	see(t, m, "Team q")
	see(t, m, dir[:30]) // a long path is cut to fit

	press(m, "enter") // open project
	see(t, m, "Used in")
	press(m, "esc", "d", "esc") // cancel removal
	if w, _ := s.Workspace("team-q"); len(w.Projects) != 1 {
		t.Fatal("cancel removed the project")
	}
	press(m, "d", "enter")
	if w, _ := s.Workspace("team-q"); len(w.Projects) != 0 {
		t.Fatal("project was not removed")
	}
}

func TestFormKeepsValuesOnError(t *testing.T) {
	m := New(&store.Store{Root: t.TempDir()}, Home)
	press(m, "p", "/nope", "enter", "enter")
	see(t, m, "/nope")
	see(t, m, "/nope does not exist")
}

func TestSelectedLineStaysVisible(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	for _, r := range "abcdefghijklmnopqrst" {
		if _, err := s.AddWorkspace("ws "+string(r), ""); err != nil {
			t.Fatal(err)
		}
	}
	m := New(s, Home)
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	for range 19 {
		press(m, "down")
	}
	see(t, m, "▌ ws t")
	see(t, m, "q quit")
	if n := strings.Count(m.View(), "\n") + 1; n > 10 {
		t.Errorf("view has %d lines", n)
	}
}

func TestTaskAndInbox(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	m := New(s, Home)
	press(m, "enter", "n", "Limit loans", "enter", "Up to 3 per user", "tab", "enter") // creating opens the task
	see(t, m, "Limit loans")
	see(t, m, "Up to 3 per user")
	press(m, "esc")
	see(t, m, "Limit loans")
	press(m, "esc")
	see(t, m, "Open tasks")

	if _, err := s.Suggest("Use tabs", "workspace:one", "one/limit-loans"); err != nil {
		t.Fatal(err)
	}
	press(m, "enter", "esc") // leave and return to read again
	see(t, m, "Needs you")
	press(m, "k", "k", "enter")
	see(t, m, "suggested")
	press(m, "enter")
	if text, _ := s.Learnings(store.WorkspaceScope("one")); text != "- Use tabs" {
		t.Errorf("learnings = %q", text)
	}
}

func TestRenameArchiveReopenAndDelete(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTask("one", "Limit loans", "", ""); err != nil {
		t.Fatal(err)
	}
	m := New(s, Home)
	press(m, "down", "d", "enter") // refused: there is an open task
	see(t, m, "archive them first")
	press(m, "esc", "enter", "c", " two", "ctrl+s") // the form starts filled
	see(t, m, "One two")
	see(t, m, "first")

	task, _ := s.Task("one", "limit-loans")
	if _, err := s.ArchiveTask(task); err != nil {
		t.Fatal(err)
	}
	press(m, "h")
	see(t, m, "Limit loans")
	press(m, "enter", "enter")
	see(t, m, "Limit loans")
	if open, _ := s.Tasks("one"); len(open) != 1 {
		t.Fatal("task was not reopened")
	}

	if _, err := s.ArchiveTask(task); err != nil {
		t.Fatal(err)
	}
	press(m, "esc", "up", "d", "enter") // the task left the list: the workspace is first
	see(t, m, "None yet. Press n")
}

func TestNewTaskFromHomeRunsTheAgent(t *testing.T) {
	// A fake agent records what it was asked.
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho \"$1|$PWD\" > "+log+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	s := &store.Store{Root: t.TempDir()}
	for _, name := range []string{"One", "Two"} {
		if _, err := s.AddWorkspace(name, ""); err != nil {
			t.Fatal(err)
		}
	}
	m := New(s, Home)
	press(m, "c", "down", "enter", "Only text", "ctrl+s")
	see(t, m, "Only text")
	see(t, m, "▌ Plan ")
	see(t, m, "Plan and execute")

	task, err := s.Task("two", "only-text")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PrepareTask(task, strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
	cmd, err := launch.Task(s, task, launch.Agents[0], launch.Modes[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(log); !strings.HasPrefix(string(got), "Plan this task and do not change any code") || !strings.Contains(string(got), "tasks/two/only-text") {
		t.Errorf("agent got %q", got)
	}
}

func TestPreviewShowsWhatRunsAndScrolls(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTask("one", "Limit loans", strings.Repeat("Long description. ", 80), ""); err != nil {
		t.Fatal(err)
	}
	m := New(s, Task("one", "limit-loans"))
	m.Update(tea.WindowSizeMsg{Width: 400, Height: 12})
	press(m, "v")
	see(t, m, "Plan with Claude Code")
	see(t, m, "cd "+s.Root)
	see(t, m, "Plan this task and do not change any code")
	press(m, " ", " ", " ")
	see(t, m, "Do not clone")
	press(m, "pgup", "pgup", "pgup")
	see(t, m, "COMMAND")
	if _, err := os.Stat(filepath.Join(s.Root, "tasks", "one", "limit-loans", "AGENTS.md")); err == nil {
		t.Error("preview wrote files")
	}
	press(m, "esc")
	see(t, m, "▌ Plan ")
	see(t, m, "v preview")
}

func TestFoldersAreSuggestedAndCompleted(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"projects/rock", "projects/rope", "projects/.hidden", "pictures"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "projects", "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := completePath(dir+"/p", true); strings.Join(got, ",") != dir+"/pictures/,"+dir+"/projects/" {
		t.Errorf("got %v", got)
	}
	if got := completePath(dir+"/projects/", false); len(got) != 3 {
		t.Errorf("hidden or files wrong: %v", got)
	}

	s := &store.Store{Root: t.TempDir()}
	m := New(s, Home)
	press(m, "p", dir+"/pr", "tab") // completes the only match
	see(t, m, dir+"/projects/")
	see(t, m, "tab complete")
	press(m, "r", "o")
	see(t, m, "rock/")
	see(t, m, "rope/")
	press(m, "down", "tab") // chooses the second one
	if got := m.inputs[0].Value(); got != dir+"/projects/rope/" {
		t.Errorf("value = %q", got)
	}
	press(m, "tab") // no suggestions left: tab moves to the next field
	if m.focused != 1 {
		t.Errorf("focused = %d", m.focused)
	}
}

func TestDocsNamesAreSuggestedFromProjects(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "auth")
	for _, sub := range []string{"handbook", "service/knowledge", "src"} {
		if err := os.MkdirAll(filepath.Join(repo, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := exec.Command("git", "init", "-q", repo).Run(); err != nil {
		t.Fatal(err)
	}
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddProject(repo, "", strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
	complete := completeDocs(s, "")
	if got := complete(0, "docs, s"); strings.Join(got, ",") != "docs, service,docs, service/knowledge,docs, src" {
		t.Errorf("got %q", got)
	}
	if got := complete(0, "ha"); strings.Join(got, ",") != "handbook" {
		t.Errorf("got %q", got)
	}
}

func TestAcceptSuggestedProject(t *testing.T) {
	source := filepath.Join(t.TempDir(), "payments")
	if err := exec.Command("git", "init", "-q", source).Run(); err != nil {
		t.Fatal(err)
	}
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SuggestProject("one", source, "loans calls /payments", "one/t"); err != nil {
		t.Fatal(err)
	}
	m := New(s, Home)
	see(t, m, "Add payments to one?")
	press(m, "enter")
	see(t, m, "loans calls /payments")
	press(m, "enter")
	see(t, m, "Name: payments")
}

func TestPickSeveralProjects(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	folder := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		if err := exec.Command("git", "init", "-q", filepath.Join(folder, name)).Run(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddProjects(folder, "", strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	m := New(s, Workspace("one"))
	press(m, "p", "enter", "enter", "enter")
	see(t, m, "All registered projects are in this workspace")
	if w, _ := s.Workspace("one"); len(w.Projects) != 3 {
		t.Errorf("projects = %v", w.Projects)
	}
}

func TestRegisterAProjectFromTheWorkspace(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "ledger")
	if err := exec.Command("git", "init", "-q", repo).Run(); err != nil {
		t.Fatal(err)
	}
	m := New(s, Workspace("one"))
	press(m, "p")
	see(t, m, "No projects registered yet. Press r to register one.")
	press(m, "r", repo, "enter", "enter")
	if w, _ := s.Workspace("one"); !slices.Equal(w.Projects, []string{"ledger"}) {
		t.Errorf("projects = %v", w.Projects)
	}
	if all, _ := s.Projects(); len(all) != 1 {
		t.Errorf("registered = %v", all) // for every workspace, as from home
	}
}

func TestSearchFiltersAnyList(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	folder := t.TempDir()
	for _, name := range []string{"payments", "pay-gateway", "auth", "catalog", "loans", "events"} {
		if err := exec.Command("git", "init", "-q", filepath.Join(folder, name)).Run(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddProjects(folder, "", strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	m := New(s, Workspace("one"))
	press(m, "p", "/", "p", "a", "y")
	if strings.Contains(m.View(), "auth") || !strings.Contains(m.View(), "pay-gateway") {
		t.Fatalf("not filtered:\n%s", m.View())
	}
	press(m, "down", "enter") // runs the second match and leaves typing
	if w, _ := s.Workspace("one"); len(w.Projects) != 1 || w.Projects[0] != "payments" {
		t.Errorf("projects = %v", w.Projects)
	}
	see(t, m, "/ pay")
	press(m, "/", "x", "y", "z")
	see(t, m, "No matches")
	press(m, "esc")
	see(t, m, "auth")
	press(m, "esc") // without a filter, esc goes back
	see(t, m, "One")
}

func TestHomeListsRecentTasksAndProjects(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	repo := filepath.Join(t.TempDir(), "auth")
	if err := exec.Command("git", "init", "-q", repo).Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddProjects(repo, "", strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTask("one", "Limit loans", "", ""); err != nil {
		t.Fatal(err)
	}
	m := New(s, Home)
	see(t, m, "one · new · just now")
	see(t, m, "auth  in no workspace") // projects by name, with their workspaces
	if strings.Contains(m.View(), repo) {
		t.Error("the home screen shows the project's folder")
	}
	press(m, "down", "down", "enter") // task, workspace, then the project
	see(t, m, "Used in")
}

func TestDescriptionTakesSeveralLines(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	m := New(s, Home)
	press(m, "enter", "n", "Loans", "enter", "First line", "enter", "enter", "- a criterion", "ctrl+s")
	task, err := s.Task("one", "loans")
	if err != nil {
		t.Fatal(err)
	}
	if want := "First line\n\n- a criterion"; task.Description != want {
		t.Errorf("description = %q, want %q", task.Description, want)
	}
	see(t, m, "- a criterion") // the task screen keeps the lines

	press(m, "c") // editing starts with the same text
	if got := m.areas[1].Value(); got != task.Description {
		t.Errorf("edit form has %q", got)
	}
	see(t, m, "ctrl+s save")
}

func TestOfferToTrustFoldersUntilAnswered(t *testing.T) {
	bin, conf := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CLAUDE_CONFIG_DIR", conf)
	s := &store.Store{Root: t.TempDir()}
	m := New(s, Home)
	see(t, m, "Stop agents asking to trust each folder")

	press(m, "enter", "enter") // explain, then turn on
	if allowed, _, _ := s.Trust(); !allowed {
		t.Fatal("trust is still off")
	}
	if data, _ := os.ReadFile(filepath.Join(conf, "settings.json")); !strings.Contains(string(data), s.Root) {
		t.Errorf("settings.json:\n%s", data)
	}
	if strings.Contains(m.View(), "Stop agents asking") {
		t.Error("the offer stays after the answer")
	}
	press(m, "?")
	see(t, m, "stop allowing agents")
	press(m, "esc", "g", "enter")
	if allowed, answered, _ := s.Trust(); allowed || !answered {
		t.Error("g did not turn trust off")
	}
}

func TestOpenAgentsAreListedAndQuittingAsks(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	task, err := s.AddTask("one", "Limit loans", "", "")
	if err != nil {
		t.Fatal(err)
	}
	m := New(s, Home)
	press(m, "q") // nothing open: no question
	if m.form != nil {
		t.Fatal("asked to quit with no agent open")
	}

	if _, err := agents.Start(taskKey(task), task.Title, exec.Command("sleep", "30"), 80, 24); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(agents.CloseAll)
	m.refresh()
	see(t, m, "Running agents")
	see(t, m, "agent waiting")
	see(t, m, "ctrl+] comes back")

	press(m, "q")
	see(t, m, "1 agent open. Quit and close them?")
	press(m, "esc")
	if agents.Get(taskKey(task)) == nil {
		t.Fatal("cancelling closed the agent")
	}

	Open(Task("one", task.ID))(m) // one agent per task: the task offers to return
	see(t, m, "Return to the agent")
	see(t, m, "Close the agent")
}

func TestAddSeveralFromAFolder(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, f := range []string{"README.md", "plan.md", "notes.txt", "sub/README.md"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o700)
		os.WriteFile(filepath.Join(dir, f), []byte(f), 0o600)
	}
	if err := exec.Command("git", "init", "-q", filepath.Join(dir, "api")).Run(); err != nil {
		t.Fatal(err)
	}
	m := New(s, Workspace("one"))
	press(m, "l")
	see(t, m, "A new document")
	see(t, m, "A link")
	see(t, m, "One file")
	press(m, "down", "down", "down", "enter", dir, "enter")
	see(t, m, "[ ] plan.md")
	see(t, m, "repository · becomes a project")
	see(t, m, "sub/")

	press(m, "/", "md", "enter", "a", "esc") // choose every match, then show all
	see(t, m, "[x] README.md")
	see(t, m, "[x] plan.md")
	see(t, m, "[ ] notes.txt")
	press(m, "/", "api", "enter", " ", "esc") // space marks the repository
	see(t, m, "[x] api")
	see(t, m, "3 selected")
	see(t, m, "s add 3 selected")

	press(m, "/", "sub", "enter") // only a folder matches: enter goes into it
	see(t, m, "[ ] README.md")
	press(m, "down", " ") // past ..
	see(t, m, "4 selected")

	var out strings.Builder
	addChosen(s, "one", []string{filepath.Join(dir, "README.md"), filepath.Join(dir, "plan.md"), filepath.Join(dir, "api"),
		filepath.Join(dir, "sub", "README.md"), filepath.Join(dir, "plan.md")}, strings.NewReader(""), &out)
	if !strings.Contains(out.String(), "Added 3 documents and 1 project; skipped 1.") {
		t.Errorf("summary:\n%s", out.String())
	}
	w, _ := s.Workspace("one")
	var targets []string
	for _, l := range w.Links {
		targets = append(targets, l.Target)
	}
	if !slices.Equal(targets, []string{"docs/README.md", "docs/plan.md", "docs/sub-README.md"}) {
		t.Errorf("documents = %v", targets)
	}
	if len(w.Projects) != 1 {
		t.Errorf("projects = %v", w.Projects)
	}
}

func TestWriteANewDocument(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	m := New(s, Workspace("one"))
	press(m, "l", "enter", "enter")
	see(t, m, "enter a title") // the form stays open
	press(m, "Ideação de preços", "enter")
	see(t, m, "Documents and links") // back in the workspace, already listed
	see(t, m, "ideacao-de-precos.md")

	press(m, "/", "ideacao", "enter") // enter reads it
	see(t, m, "Ideação de preços")
	see(t, m, "e edit")

	w, _ := s.Workspace("one")
	text, err := launch.Context(s, w.ID, nil)
	if err != nil || !strings.Contains(text, filepath.Join(s.ScopeDir("one"), "docs", "ideacao-de-precos.md")) {
		t.Errorf("not in the context of a conversation: %v\n%s", err, text)
	}
}

func TestNewDocumentStaysWithoutAnEditor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plan.md")
	if err := os.WriteFile(path, []byte("# Plan\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	t.Setenv("ROCK_CANDY_EDITOR", "true") // returns at once, as "code" does
	if err := editNew(strings.NewReader(""), io.Discard, path); err != nil {
		t.Error(err)
	}
	t.Setenv("ROCK_CANDY_EDITOR", "false")
	if err := editNew(strings.NewReader(""), io.Discard, path); err == nil || !strings.Contains(err.Error(), "plan.md was created") {
		t.Errorf("failing editor: %v", err)
	}
	t.Setenv("ROCK_CANDY_EDITOR", "")
	t.Setenv("PATH", t.TempDir()) // none to fall back on
	if err := editNew(strings.NewReader(""), io.Discard, path); err == nil || !strings.Contains(err.Error(), "plan.md was created") || !strings.Contains(err.Error(), "set ROCK_CANDY_EDITOR") {
		t.Errorf("no editor: %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "# Plan\n" {
		t.Errorf("document = %q", data)
	}
}

func TestConversationsAreKeptUntilRemoved(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	m := New(s, Workspace("one"))
	see(t, m, "None yet. Press a to start one.")
	press(m, "a")
	see(t, m, "Name: Conversation ")
	press(m, "ctrl+u", "Sync questions", "enter") // the agent opens in a session
	list, err := s.Conversations("one")
	if err != nil || len(list) != 1 || list[0].Name != "Sync questions" || list[0].Session == "" {
		t.Fatalf("conversations = %+v, %v", list, err)
	}
	see(t, m, "Sync questions")
	see(t, m, "Claude Code · just now")

	m = New(s, Workspace("one")) // still there after leaving
	see(t, m, "Sync questions")
	press(m, "d", "enter") // no tasks: the cursor starts on the conversation
	if list, _ := s.Conversations("one"); len(list) != 0 {
		t.Errorf("not removed: %+v", list)
	}
}

func TestReadTheKnowledgeAndDocsInside(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	base := s.KnowledgeDir(store.WorkspaceScope("one"))
	files := map[string]string{
		"index.md":           "# Payments\n\nSee [the flow](flow.md).\n",
		"flow.md":            "# Payments flow\n\n- The checkout calls **payments-api**\n- Settlement runs nightly\n\n```\nPOST /v1/charges\n```\n" + strings.Repeat("filler\n", 80) + "ledger again\n",
		"adr/0001-ledger.md": "Ledger decision",
		"diagram.png":        "\x89PNG\x00\x01",
	}
	for name, text := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(base, name)), 0o700)
		os.WriteFile(filepath.Join(base, name), []byte(text), 0o600)
	}
	m := New(s, Workspace("one"))
	press(m, "/", "How the projects", "enter") // the base opens as a list, the index first
	see(t, m, "index.md")
	see(t, m, "the map")
	see(t, m, "adr/")
	see(t, m, "not text")
	see(t, m, "u update the base")
	if v := m.View(); strings.Index(v, "index.md") > strings.Index(v, "flow.md") {
		t.Errorf("the index is not first:\n%s", v)
	}

	m = New(s, Read(filepath.Join(base, "flow.md")))
	see(t, m, "• The checkout calls payments-api")
	see(t, m, "POST /v1/charges")
	if strings.Contains(m.View(), "```") || strings.Contains(m.View(), "**") {
		t.Errorf("markdown marks left:\n%s", m.View())
	}
	see(t, m, "e edit")
	see(t, m, "/ search")
	press(m, "/", "ledger", "enter")
	see(t, m, "next of 1")
	see(t, m, "ledger again")

	m = New(s, Browse(base, browsing{}))
	press(m, "/", "adr", "enter") // the folder, then up again
	see(t, m, "0001-ledger.md")
	see(t, m, "..")
	press(m, "down", "enter")
	see(t, m, "Ledger decision")
	press(m, "esc", "up", "enter")
	see(t, m, "flow.md")
	if strings.Contains(m.View(), "..") {
		t.Errorf("went above the base:\n%s", m.View())
	}

	m = New(s, Read(filepath.Join(base, "diagram.png")))
	see(t, m, "not text")
}

func TestTextStopsScrollingAtTheEnd(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	path := filepath.Join(t.TempDir(), "long.md")
	var lines []string
	for i := 1; i <= 50; i++ {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600)
	m := New(s, Read(path))
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m.View()
	for range 100 {
		press(m, "down")
	}
	v := m.View()
	if !strings.Contains(v, "line 50") || !strings.Contains(v, "of 50") || !strings.Contains(v, "–50 of 50") {
		t.Fatalf("not at the end:\n%s", v)
	}
	before := v
	press(m, "down")
	if m.View() != before {
		t.Errorf("moved past the end")
	}
	press(m, "up")
	if strings.Contains(m.View(), "–50 of 50") {
		t.Errorf("up did not move back at once:\n%s", m.View())
	}
	press(m, "/", "line 49", "enter") // near the end, the match shows
	see(t, m, "line 49")
	press(m, "esc", "/", "line 2", "enter", "n", "n") // line 2, then 20..29, then wraps
	see(t, m, "next of 11")
}

func TestMouseSelectsThenOpens(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	for _, name := range []string{"Alpha", "Beta", "Gamma"} {
		if _, err := s.AddWorkspace(name, ""); err != nil {
			t.Fatal(err)
		}
	}
	m := New(s, Home)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	at := func(text string) (int, int) {
		for y, l := range strings.Split(ansi.Strip(m.View()), "\n") {
			if x := strings.Index(l, text); x >= 0 {
				return lipgloss.Width(l[:x]), y
			}
		}
		t.Fatalf("no %q in:\n%s", text, m.View())
		return 0, 0
	}
	click := func(text string) {
		x, y := at(text)
		m.Update(tea.MouseMsg{X: x + 1, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	}
	click("Gamma")
	if !strings.Contains(ansi.Strip(m.View()), "▌ Gamma") {
		t.Fatalf("Gamma not selected:\n%s", m.View())
	}
	click("Gamma") // the selected one opens
	see(t, m, "Home › Gamma")

	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 0, Y: 0}) // the header: nothing
	see(t, m, "Home › Gamma")
}

func TestWheelScrollsTexts(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	path := filepath.Join(t.TempDir(), "long.md")
	var lines []string
	for i := 1; i <= 60; i++ {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600)
	m := New(s, Read(path))
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m.View()
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	see(t, m, "lines 4–")
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
	see(t, m, "lines 1–")
}

func TestMouseComesBackAfterAProgram(t *testing.T) {
	m := New(&store.Store{Root: t.TempDir()}, Home)
	m.mouse = true
	if _, cmd := m.Update(submitted{}); cmd == nil {
		t.Error("the mouse was not turned on again")
	}
}

func TestMoveTasksInTheList(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"First", "Second", "Third"} {
		if _, err := s.AddTask("one", title, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	order := func(m *Model) string {
		v := ansi.Strip(m.View())
		var seen []string
		for _, title := range []string{"First", "Second", "Third", "Fourth"} {
			if i := strings.Index(v, title); i >= 0 {
				seen = append(seen, fmt.Sprintf("%05d%s", i, title))
			}
		}
		slices.Sort(seen)
		for i := range seen {
			seen[i] = seen[i][5:]
		}
		return strings.Join(seen, " ")
	}
	m := New(s, Workspace("one"))
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	before := order(m)
	first := strings.Fields(before)[0]

	press(m, "m")
	see(t, m, "⇅ "+first)
	see(t, m, "esc put it back")
	press(m, "down", "down", "enter")
	moved := order(m)
	if strings.Fields(moved)[2] != first {
		t.Fatalf("%s did not go to the end: %s", first, moved)
	}
	m = New(s, Workspace("one")) // the order stays
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if order(m) != moved {
		t.Errorf("order after leaving = %s, want %s", order(m), moved)
	}

	if _, err := s.AddTask("one", "Fourth", "", ""); err != nil {
		t.Fatal(err)
	}
	m = New(s, Workspace("one"))
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if got := order(m); !strings.HasPrefix(got, "Fourth ") || !strings.HasSuffix(got, moved) {
		t.Errorf("a new task does not come first: %s", got)
	}

	press(m, "down", "m", "down", "esc") // esc puts it back
	if got := order(m); !strings.HasSuffix(got, moved) {
		t.Errorf("esc did not put it back: %s", got)
	}
}

func TestLinksOpenInTheBrowser(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AddLink("one", "Card", "https://example.com/card/1"); err != nil {
		t.Fatal(err)
	}
	got := filepath.Join(t.TempDir(), "opened")
	fake := filepath.Join(t.TempDir(), "browser")
	os.WriteFile(fake, []byte("#!/bin/sh\necho \"$1\" > "+got+"\n"), 0o700)
	defer func(old string) { browser = old }(browser)
	browser = fake

	m := New(s, Workspace("one"))
	press(m, "/", "Card", "enter")
	for range 50 {
		if data, err := os.ReadFile(got); err == nil {
			if strings.TrimSpace(string(data)) != "https://example.com/card/1" {
				t.Errorf("opened %q", data)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the browser was not opened")
}

func TestMermaidOpensInTheBrowser(t *testing.T) {
	doc := filepath.Join(t.TempDir(), "flow.md")
	os.WriteFile(doc, []byte("# Flow\n\n## Checkout\n\n```mermaid\ngraph LR\n  a --> b<script>\n```\n\nAfter.\n"), 0o600)
	got := filepath.Join(t.TempDir(), "opened")
	fake := filepath.Join(t.TempDir(), "browser")
	os.WriteFile(fake, []byte("#!/bin/sh\necho \"$1\" > "+got+"\n"), 0o700)
	defer func(old string) { browser = old }(browser)
	browser = fake

	m := New(&store.Store{Root: t.TempDir()}, Read(doc))
	see(t, m, "mermaid diagram · press o to see it in the browser")
	see(t, m, "graph LR")
	see(t, m, "o open diagrams")
	press(m, "o")
	var page string
	for range 50 {
		if data, err := os.ReadFile(got); err == nil {
			page = strings.TrimSpace(string(data))
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	html, err := os.ReadFile(page)
	if err != nil {
		t.Fatalf("page %q: %v", page, err)
	}
	for _, want := range []string{"<h2>Checkout</h2>", `<pre class="mermaid">graph LR`, "b&lt;script&gt;", "mermaid.initialize"} {
		if !strings.Contains(string(html), want) {
			t.Errorf("page lacks %q:\n%s", want, html)
		}
	}
	removeDiagrams() // as when Rock Candy closes
	if _, err := os.Stat(page); err == nil {
		t.Error("the page stayed")
	}

	plain := filepath.Join(t.TempDir(), "plain.md")
	os.WriteFile(plain, []byte("# No diagrams\n"), 0o600)
	if strings.Contains(New(&store.Store{Root: t.TempDir()}, Read(plain)).View(), "open diagrams") {
		t.Error("offered diagrams in a document without them")
	}
}

func TestKeepASkillAsAConversation(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	if _, err := s.AddWorkspace("One", ""); err != nil {
		t.Fatal(err)
	}
	key := "skill:one/claude/discovery"
	if _, err := agents.Start(key, "/discovery", exec.Command("sleep", "30"), 80, 24); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(agents.CloseAll)
	started := time.Now().Add(-time.Minute)
	skillRuns[key] = skillRun{workspace: "one", agent: "claude", session: "abc", started: started}
	m := New(s, Home)
	see(t, m, "/discovery")
	see(t, m, "r rename")
	see(t, m, "w keep as conversation")

	press(m, "r", "ctrl+u", "Payments discovery", "enter")
	see(t, m, "Payments discovery")
	if len(skillRuns) == 0 {
		t.Fatal("renaming forgot the skill")
	}

	press(m, "w")
	see(t, m, "the conversations of One")
	press(m, "enter")
	list, err := s.Conversations("one")
	if err != nil || len(list) != 1 {
		t.Fatalf("conversations: %v %v", list, err)
	}
	c := list[0]
	if c.Name != "Payments discovery" || c.Session != "abc" || c.Agent != "claude" || !c.Created.Equal(started) {
		t.Errorf("kept %+v", c)
	}
	if agents.Get(key) != nil || agents.Get(conversationKey("one", c.ID)) == nil {
		t.Error("the open agent did not become the conversation")
	}
	m.refresh()
	if strings.Contains(m.View(), "w keep as conversation") {
		t.Error("a conversation offers to be kept again")
	}

	press(m, "r", "ctrl+u", "Payments", "enter") // a conversation keeps its new name
	if c, _ := s.Conversation("one", c.ID); c.Name != "Payments" {
		t.Errorf("conversation name %q", c.Name)
	}
}

func TestSwitchBetweenAgents(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	for _, k := range []string{"a", "b", "c"} {
		if _, err := agents.Start("skill:/"+k, "Agent "+k, exec.Command("sleep", "30"), 80, 24); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(agents.CloseAll)
	shown = nil
	showing("skill:/a")
	showing("skill:/c") // a, then c: leaving c offers a

	m := New(s, Home)
	see(t, m, "ctrl+\\ switches")
	switchAgents("skill:/c")(m)
	see(t, m, "Switch agent")
	see(t, m, "▌ 1  Agent a")
	see(t, m, "where you were")
	press(m, "esc") // back to Rock Candy
	if strings.Contains(m.View(), "Switch agent") {
		t.Fatal("esc kept the list")
	}

	press(m, "ctrl+\\") // anywhere in Rock Candy
	see(t, m, "Switch agent")
	see(t, m, "▌ 3  Agent c") // the last one shown
	see(t, m, "1  Agent a")
	press(m, "ctrl+\\") // not twice
	if len(m.stack) != 2 {
		t.Errorf("stack = %d", len(m.stack))
	}
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")}); cmd == nil || len(m.stack) != 1 {
		t.Error("2 did not leave the list for the agent")
	}
}
