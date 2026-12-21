package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestStatesHaveMarkAndWord(t *testing.T) {
	for text, want := range map[string]string{
		"agent working":                "» agent working",
		"agent waiting":                "? agent waiting",
		"not built":                    "○ not built",
		"outdated: 2 commit(s) behind": "◐ outdated: 2 commit(s) behind",
		"current":                      "● current",
		"commits not pushed":           "! commits not pushed",
		"pushed":                       "✓ pushed",
		"in progress":                  "in progress",
	} {
		if _, mark := state(text); mark+text != want {
			t.Errorf("%q shows as %q, want %q", text, mark+text, want)
		}
	}
}

func TestColorsOfEachTerminal(t *testing.T) {
	before := lipgloss.ColorProfile()
	dark := lipgloss.HasDarkBackground()
	defer func() {
		lipgloss.SetColorProfile(before)
		lipgloss.SetHasDarkBackground(dark)
		apply(base)
	}()
	lipgloss.SetHasDarkBackground(true)
	paint := func(st lipgloss.Style, text string) string { return st.Render(text) }
	for profile, want := range map[termenv.Profile][3]string{
		termenv.TrueColor: {"48;2;18", "38;2;134;189;242", "48;2;48;48;48"},
		termenv.ANSI256:   {"48;5;125", "38;5;110", "48;5;236"},
		termenv.ANSI:      {"\x1b[1;7m", "\x1b[96m", "\x1b[7m"},
		termenv.Ascii:     {"( rock candy )", "? agent waiting", "▌ "},
	} {
		lipgloss.SetColorProfile(profile)
		// A theme changes what is around the logo, never the logo.
		apply(Themes["ocean"])
		if got := brandStyle.Render("( rock candy )"); !strings.Contains(got, want[0]) {
			t.Errorf("profile %v: badge = %q", profile, got)
		}
		apply(base)
		if got := detail("agent waiting", 40, paint); !strings.Contains(got, want[1]) {
			t.Errorf("profile %v: waiting = %q", profile, got)
		}
		if got := row(Item{Label: "x"}, 20, 4, true); !strings.Contains(got, want[2]) {
			t.Errorf("profile %v: selected row = %q", profile, got)
		}
	}
}
