package tui

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/rock-candy-labs/rock-candy/internal/session"
)

func TestKittyKeysBecomePlain(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[27u":      "\x1b",
		"\x1b[27;1:1u":  "\x1b",
		"\x1b[27;1:3u":  "", // release
		"\x1b[13u":      "\r",
		"\x1b[9;2u":     "\x1b[Z",
		"\x1b[113u":     "q",
		"\x1b[99;5u":    "\x03", // ctrl+c
		"\x1b[106;3u":   "\x1bj",
		"\x1b[97;2u":    "A",
		"a\x1b[27ub":    "a\x1bb",
		"\x1b[A":        "\x1b[A",        // arrows stay
		"\x1b[57441;2u": "\x1b[57441;2u", // left shift alone: unknown, kept
		"\x1b[100;9u":   "\x1b[100;9u",   // super: kept
	} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		w.WriteString(in)
		w.Close()
		buf := make([]byte, 64)
		n, _ := keyInput{r}.Read(buf)
		r.Close()
		if got := string(buf[:n]); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}

// An agent that ends badly may leave the mouse and keyboard modes on. They are
// undone before anything else is written or read.
func TestAgentModesAreReset(t *testing.T) {
	for _, exit := range []string{"0", "1"} {
		var out bytes.Buffer
		if err := runAgent(exec.Command("sh", "-c", "echo hello; exit "+exit), nil, strings.NewReader("\n"), &out); err != nil {
			t.Fatal(err)
		}
		_, after, reset := strings.Cut(out.String(), session.Reset)
		if !reset {
			t.Errorf("exit %s: the terminal was not reset: %q", exit, out.String())
		}
		if failed := strings.Contains(after, "Failed:"); failed != (exit == "1") {
			t.Errorf("exit %s: after the reset: %q", exit, after)
		}
	}
}
