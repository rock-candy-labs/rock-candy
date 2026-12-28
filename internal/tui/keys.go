package tui

import (
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// keyInput reads the terminal and turns keys encoded by the kitty keyboard
// protocol back into the plain bytes the interface understands. An agent may
// leave the protocol on in terminals that ignore the request to turn it off,
// and then esc arrives as ESC [ 27 u.
type keyInput struct{ *os.File }

// unwrapped returns the file of a keyInput, and any other reader as it is.
// Programs need the file itself: given another reader, os/exec makes a pipe
// and a goroutine that takes keys from the program, and waits for one more key
// after it ends.
func unwrapped(r io.Reader) io.Reader {
	if k, ok := r.(keyInput); ok {
		return k.File
	}
	return r
}

// CSI code[:alternates] [; modifiers[:event]] [; text] u
var kittyKey = regexp.MustCompile(`\x1b\[([0-9]+)(?::[0-9:]*)?(?:;([0-9]+)(?::([0-9]+))?)?(?:;[0-9:]*)?u`)

func (k keyInput) Read(p []byte) (int, error) {
	n, err := k.File.Read(p)
	if n == 0 || !kittyKey.Match(p[:n]) {
		return n, err
	}
	plain := kittyKey.ReplaceAllFunc(p[:n], func(seq []byte) []byte { return legacy(seq) })
	return copy(p, plain), err // never longer than the input
}

// legacy turns one encoded key into plain bytes. Releases become nothing; what
// it does not know stays as it came.
func legacy(seq []byte) []byte {
	m := kittyKey.FindSubmatch(seq)
	code, _ := strconv.Atoi(string(m[1]))
	mods := 0
	if len(m[2]) > 0 {
		mods, _ = strconv.Atoi(string(m[2]))
		mods--
	}
	if string(m[3]) == "3" { // released
		return nil
	}
	shift, alt, ctrl := mods&1 != 0, mods&2 != 0, mods&4 != 0
	// Super, hyper and meta, and keys such as shift alone (codes in the
	// private use area), have no plain form.
	if mods&^7 != 0 || code >= 57344 && code <= 63743 {
		return seq
	}
	var out string
	switch {
	case code == 27:
		out = "\x1b"
	case code == 13:
		out = "\r"
	case code == 9 && shift:
		out = "\x1b[Z"
	case code == 9:
		out = "\t"
	case code == 127:
		out = "\x7f"
	case ctrl && code >= 'a' && code <= 'z':
		out = string(rune(code & 0x1f))
	case ctrl && code >= '[' && code <= '_':
		out = string(rune(code & 0x1f))
	case !ctrl && code >= ' ' && code < 0x110000 && code != 127:
		r := rune(code)
		if shift {
			r = unicode.ToUpper(r)
		}
		out = string(r)
	default:
		return seq
	}
	if alt {
		out = "\x1b" + out
	}
	if strings.HasPrefix(out, "\x1b") && len(out) > len(seq) {
		return seq
	}
	return []byte(out)
}
