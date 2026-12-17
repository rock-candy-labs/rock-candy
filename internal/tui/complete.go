package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/GuilhermeCaruso/rock-candy/internal/store"
)

// completePath suggests the entries of the folder being typed. Hidden ones
// appear only after a dot is typed.
func completePath(value string, foldersOnly bool) []string {
	if store.IsRemote(value) {
		return nil
	}
	dir, base := "", value
	if i := strings.LastIndex(value, "/"); i >= 0 {
		dir, base = value[:i+1], value[i+1:]
	}
	read := dir
	switch {
	case read == "":
		read = "."
	case read == "~/" || strings.HasPrefix(read, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		read = filepath.Join(home, read[2:])
	}
	entries, err := os.ReadDir(read)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".") {
			continue
		}
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(filepath.Join(read, name)); err == nil {
				isDir = info.IsDir()
			}
		}
		if isDir {
			name += "/"
		} else if foldersOnly {
			continue
		}
		if strings.HasPrefix(strings.ToLower(name), strings.ToLower(base)) {
			out = append(out, dir+name)
		}
	}
	return out
}

func completeFolder(_ int, value string) []string { return completePath(value, true) }

// completeFiles suggests paths in the given fields only.
func completeFiles(fields ...int) func(int, string) []string {
	return func(field int, value string) []string {
		if !slices.Contains(fields, field) {
			return nil
		}
		return completePath(value, false)
	}
}

// completeDocs suggests the folders and Markdown files found at the top of the
// projects in scope, for the last name in a comma-separated list.
func completeDocs(s *store.Store, workspace string) func(int, string) []string {
	return func(_ int, value string) []string {
		var projects []string
		if workspace != "" {
			w, err := s.Workspace(workspace)
			if err != nil {
				return nil
			}
			projects = w.Projects
		} else {
			all, _ := s.Projects()
			for _, p := range all {
				projects = append(projects, p.ID)
			}
		}
		var names []string
		for _, id := range projects {
			p, err := s.Project(id)
			if err != nil || p.Path == "" {
				continue
			}
			entries, _ := os.ReadDir(p.Path)
			for _, e := range entries {
				name := e.Name()
				if strings.HasPrefix(name, ".") || (!e.IsDir() && filepath.Ext(name) != ".md") {
					continue
				}
				names = append(names, name)
				if e.IsDir() { // also one level down, as in service/knowledge
					inner, _ := os.ReadDir(filepath.Join(p.Path, name))
					for _, in := range inner {
						if in.IsDir() && !strings.HasPrefix(in.Name(), ".") {
							names = append(names, name+"/"+in.Name())
						}
					}
				}
			}
		}
		slices.Sort(names)
		names = slices.Compact(names)
		prefix, last := "", strings.TrimLeft(value, " ")
		if i := strings.LastIndex(value, ","); i >= 0 {
			prefix, last = value[:i+1]+" ", strings.TrimLeft(value[i+1:], " ")
		}
		var out []string
		for _, n := range names {
			if strings.HasPrefix(strings.ToLower(n), strings.ToLower(last)) {
				out = append(out, prefix+n)
			}
		}
		return out
	}
}
