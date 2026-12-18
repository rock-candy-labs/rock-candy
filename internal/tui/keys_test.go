package tui

import (
	"os"
	"testing"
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
