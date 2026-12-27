package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rock-candy-labs/rock-candy/internal/launch"
)

// TestMain keeps the tests away from the person's agents: their settings go to
// a temporary folder, and folders with an agent leave the PATH. A test that
// needs an agent puts a fake one on the PATH.
func TestMain(m *testing.M) {
	// A short folder with no links in its path, unlike macOS's own, since the
	// tests look for paths on the screen.
	tmp, err := filepath.EvalSymlinks("/tmp")
	if err != nil {
		panic(err)
	}
	dir, err := os.MkdirTemp(tmp, "r")
	if err != nil {
		panic(err)
	}
	os.Setenv("TMPDIR", dir)
	paths := slices.DeleteFunc(filepath.SplitList(os.Getenv("PATH")), func(p string) bool {
		for _, agent := range launch.Agents {
			if _, err := os.Stat(filepath.Join(p, agent.ID)); err == nil {
				return true
			}
		}
		return false
	})
	os.Setenv("PATH", strings.Join(paths, string(os.PathListSeparator)))
	os.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(dir, "claude"))
	os.Setenv("CODEX_HOME", filepath.Join(dir, "codex"))
	os.Setenv("GROK_HOME", filepath.Join(dir, "grok"))
	os.Setenv("ROCK_CANDY_BELL", "off")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
