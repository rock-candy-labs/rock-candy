package store

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain gives the tests a folder with no links in its path, unlike macOS's
// own, since git answers with the real one, and an author for their commits.
func TestMain(m *testing.M) {
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		panic(err)
	}
	os.Setenv("TMPDIR", tmp)
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		os.Setenv("GIT_"+who+"_NAME", "Test")
		os.Setenv("GIT_"+who+"_EMAIL", "test@example.com")
	}
	os.Exit(m.Run())
}
