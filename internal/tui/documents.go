package tui

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// addToWorkspace is the l key: a new document, a link, one file, or several
// things from a folder at once.
func addToWorkspace(s *store.Store, workspace string) Effect {
	return Open(func(*store.Store) (Screen, error) {
		w, err := s.Workspace(workspace)
		if err != nil {
			return Screen{Title: "Add"}, err
		}
		folder, created := "", ""
		return Screen{Title: "Add", Subtitle: "documents, links and projects of " + w.Name, Sections: []Section{{Title: "What to add", Items: []Item{
			{Label: "A new document", Detail: "written in your editor, kept in the workspace", Enter: Ask(Form{
				Title:  "New document",
				Fields: []string{"Title"},
				Submit: func(v []string, _ io.Reader, _ io.Writer) (err error) {
					created, err = s.AddDocument(workspace, v[0])
					return err
				},
				// The document already exists here, so it stays whatever the editor does.
				Done: func(m *Model) tea.Cmd {
					m.back()
					return Terminal(func(in io.Reader, out io.Writer) error { return editNew(in, out, created) })(m)
				},
			})},
			{Label: "A link", Detail: "an http(s) address, such as a card or a doc", Enter: Ask(Form{
				Title:  "Add a link",
				Fields: []string{"Address", "Title (optional)"},
				Submit: func(v []string, _ io.Reader, _ io.Writer) error {
					if u, err := url.Parse(strings.TrimSpace(v[0])); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
						return fmt.Errorf("enter an http(s) address; files are added with One file")
					}
					return s.AddLink(workspace, v[1], v[0])
				},
				Done: Back,
			})},
			{Label: "One file", Detail: "copied into the workspace's documents", Enter: Ask(Form{
				Title:    "Add a file",
				Fields:   []string{"File", "Title (optional)"},
				Complete: completeFiles(0),
				Submit:   func(v []string, _ io.Reader, _ io.Writer) error { return s.AddLink(workspace, v[1], v[0]) },
				Done:     Back,
			})},
			{Label: "Several at once", Detail: "choose files and repositories in a folder", Enter: Ask(Form{
				Title:    "Folder to choose from",
				Fields:   []string{"Folder"},
				Complete: completeFolder,
				Submit: func(v []string, _ io.Reader, _ io.Writer) error {
					dir, err := expand(v[0])
					if err != nil {
						return err
					}
					if info, err := os.Stat(dir); err != nil || !info.IsDir() {
						return fmt.Errorf("%s is not a folder", dir)
					}
					folder = dir
					return nil
				},
				Done: func(m *Model) tea.Cmd {
					m.back() // the picker takes the menu's place
					return Open(pickFromFolder(workspace, folder))(m)
				},
			})},
		}}}}, nil
	})
}

// editNew opens a document just created. An error tells that it was kept.
func editNew(in io.Reader, out io.Writer, path string) error {
	if err := edit(in, out, path); err != nil {
		return fmt.Errorf("%s was created, but the editor did not work: %w", filepath.Base(path), err)
	}
	return nil
}

func expand(path string) (string, error) {
	path = strings.TrimSpace(path)
	if rest, ok := strings.CutPrefix(path, "~"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = home + rest
	}
	return filepath.Abs(path)
}

// picker remembers the folder shown and what was chosen, in any folder.
type picker struct {
	dir      string
	selected map[string]bool
	byLabel  map[string]string // the items that can be chosen, by label
}

// pickFromFolder lists a folder's documents, repositories and subfolders, to
// choose several and add them at once: documents to the workspace, and
// repositories as its projects.
func pickFromFolder(workspace, dir string) View {
	p := &picker{dir: dir, selected: map[string]bool{}}
	return func(s *store.Store) (Screen, error) {
		screen := Screen{Title: "Add several"}
		w, err := s.Workspace(workspace)
		if err != nil {
			return screen, err
		}
		registered := map[string]store.Project{}
		projects, err := s.Projects()
		if err != nil {
			return screen, err
		}
		for _, pr := range projects {
			registered[pr.Path] = pr
		}
		entries, err := os.ReadDir(p.dir)
		if err != nil {
			return screen, err
		}
		var folders, repos, files []Item
		p.byLabel = map[string]string{}
		choose := func(path, name, detail string, list *[]Item) {
			mark := "[ ] "
			if p.selected[path] {
				mark = "[x] "
			}
			toggle := p.toggle(path)
			p.byLabel[mark+name] = path
			*list = append(*list, Item{Label: mark + name, Detail: detail, Enter: toggle, Toggle: toggle})
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			path := filepath.Join(p.dir, e.Name())
			info, err := os.Stat(path) // follows links
			if err != nil {
				continue
			}
			switch {
			case info.IsDir() && isRepo(path):
				pr, known := registered[path]
				switch {
				case known && slices.Contains(w.Projects, pr.ID):
					repos = append(repos, Item{Label: "    " + e.Name(), Detail: "repository · already in the workspace"})
				case known:
					choose(path, e.Name(), "repository · registered, joins the workspace", &repos)
				default:
					choose(path, e.Name(), "repository · becomes a project", &repos)
				}
			case info.IsDir():
				folders = append(folders, Item{Label: "    " + e.Name() + "/", Detail: "folder", Enter: p.into(path)})
			case info.Mode().IsRegular():
				choose(path, e.Name(), "document · "+size(info.Size()), &files)
			}
		}
		items := []Item{{Label: "    ..", Detail: "up", Enter: p.into(filepath.Dir(p.dir))}}
		items = append(append(append(items, folders...), repos...), files...)
		screen.Subtitle = home(p.dir)
		if n := len(p.selected); n > 0 {
			screen.Subtitle += fmt.Sprintf("  ·  %d selected", n)
		}
		screen.Sections = []Section{{Title: filepath.Base(p.dir), Items: items}}
		screen.Actions = []Action{{"a", "select all shown", p.selectAll}}
		if n := len(p.selected); n > 0 {
			screen.Actions = append(screen.Actions, Action{"s", fmt.Sprintf("add %d selected", n), p.add(s, workspace, w.Name)})
		}
		return screen, nil
	}
}

func (p *picker) toggle(path string) Effect {
	return func(m *Model) tea.Cmd {
		if p.selected[path] {
			delete(p.selected, path)
		} else {
			p.selected[path] = true
		}
		m.refresh()
		return nil
	}
}

func (p *picker) into(dir string) Effect {
	return func(m *Model) tea.Cmd {
		p.dir = dir
		top := &m.stack[len(m.stack)-1]
		top.cursor, top.filter, m.searching = 0, "", false
		m.refresh()
		return nil
	}
}

// selectAll chooses what the list shows, so / then a chooses the matches.
func (p *picker) selectAll(m *Model) tea.Cmd {
	for _, item := range m.items() {
		if path, ok := p.byLabel[item.Label]; ok {
			p.selected[path] = true
		}
	}
	m.refresh()
	return nil
}

// add adds everything chosen and tells what happened to each. One that fails
// does not stop the others.
func (p *picker) add(s *store.Store, workspace, name string) Effect {
	return func(m *Model) tea.Cmd {
		chosen := make([]string, 0, len(p.selected))
		for path := range p.selected {
			chosen = append(chosen, path)
		}
		slices.Sort(chosen)
		return Ask(Form{
			Title:    fmt.Sprintf("Add %s to %s?", count(len(chosen), "item"), name),
			Terminal: always,
			Submit: func(_ []string, in io.Reader, out io.Writer) error {
				addChosen(s, workspace, chosen, in, out)
				clear(p.selected)
				pause(in, out, nil)
				return nil
			},
			Done: Back,
		})(m)
	}
}

// addChosen adds documents to the workspace and repositories as its projects,
// telling what happened to each. One that fails does not stop the others.
func addChosen(s *store.Store, workspace string, chosen []string, in io.Reader, out io.Writer) {
	docs, projects, skipped := 0, 0, 0
	for _, path := range chosen {
		var err error
		if isRepo(path) {
			if err = addRepo(s, workspace, path, in, out); err == nil {
				projects++
			}
		} else if err = s.AddLink(workspace, "", path); err == nil {
			docs++
		}
		if err != nil {
			skipped++
			fmt.Fprintf(out, "skipped %s: %v\n", filepath.Base(path), err)
		} else {
			fmt.Fprintf(out, "added %s\n", filepath.Base(path))
		}
	}
	fmt.Fprintf(out, "\nAdded %s and %s", count(docs, "document"), count(projects, "project"))
	if skipped > 0 {
		fmt.Fprintf(out, "; skipped %d", skipped)
	}
	fmt.Fprintln(out, ".")
}

// addRepo registers a repository when it is new, and puts it in the workspace.
func addRepo(s *store.Store, workspace, path string, in io.Reader, out io.Writer) error {
	projects, err := s.Projects()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(projects, func(p store.Project) bool { return p.Path == path })
	id := ""
	if i >= 0 {
		id = projects[i].ID
	} else {
		added, err := s.AddProjects(path, "", in, out)
		if err != nil {
			return err
		}
		id = added[0].ID
	}
	return s.Attach(workspace, id)
}

func isRepo(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

func size(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

func home(path string) string {
	if h, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(path, h); ok {
			return "~" + rest
		}
	}
	return path
}
