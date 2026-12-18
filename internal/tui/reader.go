package tui

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/GuilhermeCaruso/rock-candy/internal/store"
	tea "github.com/charmbracelet/bubbletea"
)

const readLimit = 1 << 20 // a longer file shows its beginning

// Read shows a text file inside Rock Candy, formatted when it is markdown,
// and e opens it in the editor.
func Read(path string) View {
	return func(*store.Store) (Screen, error) {
		screen := Screen{Title: filepath.Base(path), Subtitle: home(path), Actions: []Action{{"e", "edit", editFile(path)}}}
		data, err := os.ReadFile(path)
		if err != nil {
			return screen, err
		}
		if !isText(data) {
			return screen, errors.New("this file is not text; open it outside Rock Candy")
		}
		if len(data) > readLimit {
			data = append(data[:readLimit], []byte("\n\n… the rest is in the file; press e to see it all")...)
		}
		screen.Text = string(data)
		if ext := strings.ToLower(filepath.Ext(path)); ext == ".md" || ext == ".markdown" {
			if found := diagrams(screen.Text); len(found) > 0 {
				screen.Actions = append(screen.Actions, Action{"o", "open diagrams", openDiagrams(path, found)})
			}
			screen.Text = markdown(screen.Text)
		}
		if strings.TrimSpace(screen.Text) == "" {
			screen.Text = dimStyle.Render("This file is empty. Press e to write it.")
		}
		return screen, nil
	}
}

// readOrBrowse opens a file in the reader and a folder as a list.
func readOrBrowse(path string) Effect {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return Open(Browse(path, browsing{}))
	}
	return Open(Read(path))
}

// browsing changes what a folder's list shows.
type browsing struct {
	first   map[string]string // names put first, with their description
	extra   []Item            // after the files, such as the learnings
	actions []Action
	title   string // instead of the folder's name
}

// Browse lists a folder's files and subfolders, to read them. It never goes
// above root, so a project's docs do not lead to the rest of the repository.
func Browse(root string, b browsing) View {
	dir := root
	var paths map[string]string // the files listed, by label, for e
	return func(*store.Store) (Screen, error) {
		title := filepath.Base(dir)
		if dir == root && b.title != "" {
			title = b.title
		}
		screen := Screen{Title: title, Subtitle: home(dir)}
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return screen, err
		}
		var top, folders, files []Item
		paths = map[string]string{}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			info, err := os.Stat(path)
			if err != nil {
				continue
			}
			if info.IsDir() {
				folders = append(folders, Item{Label: e.Name() + "/", Detail: "folder", Enter: browseInto(&dir, path)})
				continue
			}
			detail := size(info.Size()) + " · " + store.Ago(info.ModTime())
			if !textFile(path) {
				detail = "not text · " + size(info.Size())
			}
			item := Item{Label: e.Name(), Detail: detail, Enter: Open(Read(path))}
			paths[item.Label] = path
			if note, ok := b.first[e.Name()]; ok && dir == root {
				item.Detail = note + " · " + size(info.Size())
				top = append(top, item)
				continue
			}
			files = append(files, item)
		}
		var items []Item
		if dir != root {
			items = append(items, Item{Label: "..", Detail: "up", Enter: browseInto(&dir, filepath.Dir(dir))})
		}
		items = slices.Concat(items, top, folders, files)
		if dir == root {
			items = append(items, b.extra...)
		}
		screen.Sections = []Section{{Title: title, Empty: "Nothing here yet.", Items: items}}
		screen.Actions = append([]Action{{"e", "edit", func(m *Model) tea.Cmd {
			items := m.items()
			if len(items) == 0 {
				return nil
			}
			path, ok := paths[items[m.stack[len(m.stack)-1].cursor].Label]
			if !ok {
				m.err = errors.New("choose a file to edit")
				return nil
			}
			return editFile(path)(m)
		}}}, b.actions...)
		return screen, nil
	}
}

func browseInto(dir *string, to string) Effect {
	return func(m *Model) tea.Cmd {
		*dir = to
		top := &m.stack[len(m.stack)-1]
		top.cursor, top.filter, m.searching = 0, "", false
		m.refresh()
		return nil
	}
}

// isText reports whether the start of a file looks like text.
func isText(data []byte) bool {
	start := data[:min(len(data), 8<<10)]
	if bytes.IndexByte(start, 0) >= 0 {
		return false
	}
	for i := 0; i < 3 && len(start) > 0 && !utf8.Valid(start); i++ { // a character cut at the end
		start = start[:len(start)-1]
	}
	return utf8.Valid(start) && (len(start) > 0 || len(data) == 0)
}

func textFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 8<<10)
	n, _ := f.Read(buf)
	return isText(buf[:n])
}
