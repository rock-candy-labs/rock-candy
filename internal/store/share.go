package store

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// A shared file is a zip with workspace/... and projects/<id>/..., laid out as
// in the data folder, and the data's format when it is not the first. Repositories are not included, only their addresses.

// Export writes a workspace to a new file. It returns the projects that the
// other person will not be able to clone, for lack of a git address.
func (s *Store) Export(workspace, dest string) (file string, unclonable []string, err error) {
	return s.export(workspace, dest, Format)
}

func (s *Store) export(workspace, dest string, format int) (file string, unclonable []string, err error) {
	w, err := s.Workspace(workspace)
	if err != nil {
		return "", nil, err
	}
	if dest = strings.TrimSpace(dest); dest == "" {
		dest = w.ID + ".zip"
	}
	if file, err = absolute(dest); err != nil {
		return "", nil, err
	}
	if err := s.refreshDocuments(); err != nil {
		return "", nil, err
	}
	if err := s.saveRemotes(); err != nil {
		return "", nil, err
	}
	folders := map[string]string{"workspace": s.ScopeDir(w.ID)}
	for _, id := range w.Projects {
		p, err := s.Project(id)
		if err != nil {
			return "", nil, err
		}
		if p.Remote == "" {
			unclonable = append(unclonable, id)
		}
		folders["projects/"+id] = filepath.Dir(s.projectFile(id))
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return "", nil, fmt.Errorf("%s already exists", file)
	} else if err != nil {
		return "", nil, err
	}
	z := zip.NewWriter(f)
	if format > 1 {
		var out io.Writer
		if out, err = z.Create(formatFile); err == nil {
			_, err = fmt.Fprintln(out, format)
		}
	}
	for prefix, dir := range folders {
		if err == nil {
			err = addFolder(z, prefix, dir)
		}
	}
	if err = errors.Join(err, z.Close(), f.Close()); err != nil {
		os.Remove(file)
	}
	return file, unclonable, err
}

func addFolder(z *zip.Writer, prefix, dir string) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || strings.HasSuffix(path, ".tmp") {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if rel == "AGENTS.md" || rel == "CLAUDE.md" || rel == "GEMINI.md" || hidden(rel) {
			return nil
		}
		header := &zip.FileHeader{Name: prefix + "/" + filepath.ToSlash(rel), Method: zip.Deflate}
		header.SetMode(info.Mode().Perm())
		out, err := z.CreateHeader(header)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if rel == "project.yaml" {
			if data, err = withoutSetup(data); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
		_, err = out.Write(data)
		return err
	})
}

// withoutSetup leaves out a project's setup command: it is about the sender's
// machine, may hold a secret, and the receiver sets their own.
func withoutSetup(data []byte) ([]byte, error) {
	var p Project
	if err := yaml.Unmarshal(data, &p); err != nil {
		return nil, err
	}
	p.Setup = ""
	return yaml.Marshal(p)
}

// Import adds a shared workspace, optionally under another name. Projects that
// already exist here are reused. Call CloneMissing afterwards.
func (s *Store) Import(file, name string) (Workspace, error) {
	var w Workspace
	file, err := absolute(strings.TrimSpace(file))
	if err != nil {
		return w, err
	}
	if err := os.MkdirAll(s.Root, 0o700); err != nil {
		return w, err
	}
	// Unpack aside and check everything before touching the real data.
	tmp, err := os.MkdirTemp(s.Root, ".import-")
	if err != nil {
		return w, err
	}
	defer os.RemoveAll(tmp)
	if err := unpack(file, tmp); err != nil {
		return w, err
	}
	if err := checkFolder(tmp, filepath.Base(file)); err != nil {
		return w, err
	}
	shared := filepath.Join(tmp, "workspace")
	if err := read(filepath.Join(shared, "workspace.yaml"), &w); err != nil {
		return w, fmt.Errorf("invalid workspace file: %w", err)
	}
	if name = strings.TrimSpace(name); name != "" {
		w.Name = name
	}
	if w.ID = Slug(w.Name); w.ID == "" {
		return w, errors.New("enter a name with letters or numbers")
	}
	if exists(s.ScopeDir(w.ID)) {
		return w, fmt.Errorf("workspace %q already exists; import it under another name", w.ID)
	}
	var missing []string
	for _, id := range w.Projects {
		var p Project
		if id == "" || id != Slug(id) {
			return w, fmt.Errorf("invalid project in the file: %q", id)
		}
		if err := read(filepath.Join(tmp, "projects", id, "project.yaml"), &p); err != nil {
			return w, fmt.Errorf("invalid workspace file: %w", err)
		}
		// Older files may have a setup command, which would run by itself.
		if p.Setup != "" {
			p.Setup = ""
			if err := write(filepath.Join(tmp, "projects", id, "project.yaml"), p); err != nil {
				return w, err
			}
		}
		mine, err := s.Project(id)
		switch {
		case !exists(s.projectFile(id)):
			missing = append(missing, id)
		case err != nil:
			return w, err
		case !sameRemote(mine.Remote, p.Remote):
			return w, fmt.Errorf("you already have another project named %q, with a different address", id)
		}
	}
	if err := write(filepath.Join(shared, "workspace.yaml"), w); err != nil {
		return w, err
	}
	for _, id := range missing {
		if err := move(filepath.Join(tmp, "projects", id), filepath.Dir(s.projectFile(id))); err != nil {
			return w, err
		}
	}
	return w, move(shared, s.ScopeDir(w.ID))
}

// hidden finds files such as .claude/settings.json, which may hold secrets and
// could change how an agent behaves on the other machine.
func hidden(path string) bool {
	return strings.HasPrefix(path, ".") || strings.Contains(filepath.ToSlash(path), "/.")
}

func move(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	return os.Rename(from, to)
}

func unpack(file, dest string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	defer z.Close()
	for _, f := range z.File {
		top, _, _ := strings.Cut(f.Name, "/")
		if !filepath.IsLocal(f.Name) || hidden(f.Name) || !f.Mode().IsRegular() || !slices.Contains([]string{"workspace", "projects", formatFile}, top) {
			return fmt.Errorf("invalid workspace file: %q", f.Name)
		}
		path := filepath.Join(dest, f.Name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		mode := os.FileMode(0o600)
		if f.Mode()&0o100 != 0 {
			mode = 0o700
		}
		out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err == nil {
			_, err = io.Copy(out, in)
			err = errors.Join(err, out.Close())
		}
		in.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
