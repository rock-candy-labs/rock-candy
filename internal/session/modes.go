package session

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// modes follows the terminal modes that an agent turns on and off, such as the
// alternate screen, mouse reporting and the kitty keyboard protocol, so that
// they can be set again when the output that set them is gone.
type modes struct {
	private map[string]bool // ?1049, ?2004... -> on
	kitty   []string        // pushed keyboard flags
}

var (
	privateMode = regexp.MustCompile(`\x1b\[\?([0-9;]+)([hl])`)
	kittyPush   = regexp.MustCompile(`\x1b\[>([0-9]*)u`)
	kittyPop    = regexp.MustCompile(`\x1b\[<([0-9]*)u`)
	anyKitty    = regexp.MustCompile(`\x1b\[[<>][0-9]*u`)
)

func (m *modes) apply(data []byte) {
	for _, match := range privateMode.FindAllSubmatch(data, -1) {
		if m.private == nil {
			m.private = map[string]bool{}
		}
		for _, n := range strings.Split(string(match[1]), ";") {
			m.private[n] = string(match[2]) == "h"
		}
	}
	// Pushes and pops apply in order.
	for _, seq := range anyKitty.FindAll(data, -1) {
		if p := kittyPush.FindSubmatch(seq); p != nil {
			m.kitty = append(m.kitty, string(p[1]))
			continue
		}
		n := 1
		if p := kittyPop.FindSubmatch(seq); p != nil && len(p[1]) > 0 {
			fmt.Sscan(string(p[1]), &n)
		}
		m.kitty = m.kitty[:max(len(m.kitty)-n, 0)]
	}
}

// sequence sets the modes again, in a stable order.
func (m *modes) sequence() string {
	var b strings.Builder
	keys := make([]string, 0, len(m.private))
	for k := range m.private {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		state := "l"
		if m.private[k] {
			state = "h"
		}
		b.WriteString("\x1b[?" + k + state)
	}
	for _, flags := range m.kitty {
		b.WriteString("\x1b[>" + flags + "u")
	}
	return b.String()
}
