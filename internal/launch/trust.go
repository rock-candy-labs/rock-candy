package launch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// Agents ask to trust each folder they open. With trust on, Rock Candy writes
// its folders to each agent's own settings before opening it:
//   - Claude Code: permissions.additionalDirectories in ~/.claude/settings.json,
//     with the data folder and each project's folder, which gives access; and
//     hasTrustDialogAccepted in ~/.claude.json for each folder it opens or
//     adds, which stops the question. Claude writes that file too, so only
//     the missing marks are added, right before it opens.
//   - Codex: a trusted project in ~/.codex/config.toml for each folder it
//     opens in, such as a task's.
// Only what Rock Candy added is recorded, and only that is removed later.

func claudeSettings() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "settings.json")
}

// claudeState is where Claude Code keeps, among much else, the trusted folders.
func claudeState() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, ".claude.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude.json")
}

// claudeTrust is how the folders marked in ~/.claude.json are recorded.
const claudeTrust = "claude-trust"

func codexConfig() string {
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		return filepath.Join(dir, "config.toml")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex", "config.toml")
}

// EnableTrust turns trust on and allows the folders known now. Later ones,
// such as new projects and tasks, are allowed when an agent opens on them.
func EnableTrust(s *store.Store) error {
	if err := s.SetTrust(true); err != nil {
		return err
	}
	folders := []string{s.Root}
	projects, err := s.Projects()
	if err != nil {
		return err
	}
	for _, p := range projects {
		if p.Path != "" {
			folders = append(folders, p.Path)
		}
	}
	for _, a := range Installed(s) {
		if err := allow(s, a, s.Root, folders); err != nil {
			return err
		}
	}
	return nil
}

// DisableTrust turns trust off and removes what Rock Candy added.
func DisableTrust(s *store.Store) error {
	if err := s.SetTrust(false); err != nil {
		return err
	}
	if marked, err := s.Trusted(claudeTrust); err != nil {
		return err
	} else if len(marked) > 0 {
		err := editClaudeTrust(func(projects map[string]any) bool {
			for _, f := range marked {
				if p, ok := projects[f].(map[string]any); ok {
					p["hasTrustDialogAccepted"] = false
				}
			}
			return true
		})
		if err != nil {
			return err
		}
		if err := s.SetTrusted(claudeTrust, nil); err != nil {
			return err
		}
	}
	for _, a := range Agents {
		added, err := s.Trusted(a.ID)
		if err != nil || len(added) == 0 {
			if err != nil {
				return err
			}
			continue
		}
		switch a.ID {
		case "claude":
			err = editClaude(func(dirs []string) []string {
				return slices.DeleteFunc(dirs, func(d string) bool { return slices.Contains(added, d) })
			})
		case "codex":
			err = editCodex(func(text string) string {
				for _, f := range added {
					text = strings.Replace(text, "\n"+codexBlock(f), "", 1)
				}
				return text
			})
		}
		if err != nil {
			return err
		}
		if err := s.SetTrusted(a.ID, nil); err != nil {
			return err
		}
	}
	return nil
}

// Allow writes the folders an agent is about to open to its settings, when
// trust is on. dir is where it opens; dirs are the others it can read.
func Allow(s *store.Store, a Agent, dir string, dirs []string) error {
	allowed, _, err := s.Trust()
	if err != nil || !allowed {
		return err
	}
	if err := allow(s, a, dir, append([]string{s.Root}, dirs...)); err != nil {
		return fmt.Errorf("allowing Rock Candy folders for %s: %w (rock-candy trust off stops it)", a.Name, err)
	}
	return nil
}

func allow(s *store.Store, a Agent, dir string, dirs []string) error {
	added, err := s.Trusted(a.ID)
	if err != nil {
		return err
	}
	var wrote []string
	switch a.ID {
	case "claude":
		// The data folder covers everything inside it.
		want := []string{}
		for _, d := range dirs {
			if d == s.Root || !inside(d, s.Root) {
				want = append(want, d)
			}
		}
		err = editClaude(func(have []string) []string {
			for _, d := range want {
				if !slices.Contains(have, d) {
					have, wrote = append(have, d), append(wrote, d)
				}
			}
			return have
		})
		if err == nil {
			err = markClaude(s, append([]string{dir}, dirs...))
		}
	case "codex":
		// Codex trusts the folder it opens in.
		err = editCodex(func(text string) string {
			if strings.Contains(text, codexHeader(dir)) {
				return text
			}
			wrote = append(wrote, dir)
			if text != "" && !strings.HasSuffix(text, "\n") {
				text += "\n"
			}
			return text + "\n" + codexBlock(dir)
		})
	}
	if err != nil || len(wrote) == 0 {
		return err
	}
	return s.SetTrusted(a.ID, append(added, wrote...))
}

// markClaude marks folders as trusted in ~/.claude.json, as accepting
// Claude's question would, and records the ones it changed.
func markClaude(s *store.Store, folders []string) error {
	var marked []string
	err := editClaudeTrust(func(projects map[string]any) bool {
		for _, f := range folders {
			if info, err := os.Stat(f); err != nil || !info.IsDir() {
				continue
			}
			p, _ := projects[f].(map[string]any)
			if p == nil {
				p = map[string]any{}
				projects[f] = p
			}
			if p["hasTrustDialogAccepted"] != true && !slices.Contains(marked, f) {
				p["hasTrustDialogAccepted"] = true
				marked = append(marked, f)
			}
		}
		return len(marked) > 0
	})
	if err != nil || len(marked) == 0 {
		return err
	}
	before, err := s.Trusted(claudeTrust)
	if err != nil {
		return err
	}
	return s.SetTrusted(claudeTrust, append(before, marked...))
}

// editClaudeTrust changes the projects of ~/.claude.json and keeps the rest,
// numbers included, as they are. change reports whether it changed anything.
func editClaudeTrust(change func(projects map[string]any) bool) error {
	path := claudeState()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	state := map[string]any{}
	if len(bytes.TrimSpace(data)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if err := dec.Decode(&state); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	projects, _ := state["projects"].(map[string]any)
	if projects == nil {
		projects = map[string]any{}
	}
	if !change(projects) {
		return nil
	}
	state["projects"] = projects
	out, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return replace(path, append(out, '\n'))
}

func inside(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// editClaude changes the list of additional directories and keeps the rest of
// the settings as they are.
func editClaude(change func([]string) []string) error {
	path := claudeSettings()
	settings := map[string]any{}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, &settings); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	permissions, _ := settings["permissions"].(map[string]any)
	if permissions == nil {
		permissions = map[string]any{}
	}
	var dirs []string
	list, _ := permissions["additionalDirectories"].([]any)
	for _, d := range list {
		if d, ok := d.(string); ok {
			dirs = append(dirs, d)
		}
	}
	before := len(dirs)
	changed := change(slices.Clone(dirs))
	if len(changed) == before && slices.Equal(changed, dirs) {
		return nil
	}
	if len(changed) == 0 {
		delete(permissions, "additionalDirectories")
	} else {
		permissions["additionalDirectories"] = changed
	}
	if len(permissions) == 0 {
		delete(settings, "permissions")
	} else {
		settings["permissions"] = permissions
	}
	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return replace(path, append(out, '\n'))
}

func editCodex(change func(string) string) error {
	path := codexConfig()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	text := change(string(data))
	if text == string(data) {
		return nil
	}
	return replace(path, []byte(text))
}

func codexHeader(dir string) string { return "[projects." + strconv.Quote(dir) + "]" }

func codexBlock(dir string) string {
	return codexHeader(dir) + "\ntrust_level = \"trusted\"\n"
}

// replace writes a whole file at once, keeping its permissions.
func replace(path string, data []byte) error {
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".rock-candy.tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
