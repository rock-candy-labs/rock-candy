package tui

import (
	"cmp"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// ColorNames are the colors a theme sets, in the order they are listed.
var ColorNames = []string{"accent", "muted", "line", "selection", "waiting", "warning", "error", "done"}

var colorUse = map[string]string{
	"accent":    "bar of the selected row, border of its panel",
	"muted":     "secondary text",
	"line":      "borders of the other panels",
	"selection": "background of the selected row",
	"waiting":   "an agent waiting for you",
	"warning":   "outdated, not pushed",
	"error":     "errors",
	"done":      "pushed, finished",
}

// Colors had these names up to v0.1.0, and may be saved with them.
var oldNames = map[string]string{"soft": "muted", "yellow": "waiting", "orange": "warning", "red": "error", "green": "done"}

// ColorName gives today's name of a color.
func ColorName(name string) string {
	if current, ok := oldNames[name]; ok {
		return current
	}
	return name
}

// Changed gives the colors changed on this machine by today's names. One
// saved with today's name wins over the same one saved with the old name.
func Changed(saved map[string]store.Color) map[string]store.Color {
	colors := map[string]store.Color{}
	for name, c := range saved {
		if ColorName(name) != name {
			colors[ColorName(name)] = c
		}
	}
	for name, c := range saved {
		if ColorName(name) == name {
			old := colors[name]
			colors[name] = store.Color{Light: cmp.Or(c.Light, old.Light), Dark: cmp.Or(c.Dark, old.Dark)}
		}
	}
	return colors
}

type palette map[string]lipgloss.CompleteAdaptiveColor

// tone is a color for every kind of terminal, from a 256-color code or #rrggbb.
func tone(value string) lipgloss.CompleteColor {
	return lipgloss.CompleteColor{TrueColor: value, ANSI256: value, ANSI: value}
}

func pair(light, dark string) lipgloss.CompleteAdaptiveColor {
	return lipgloss.CompleteAdaptiveColor{Light: tone(light), Dark: tone(dark)}
}

// full sets a color for terminals with true color, 256 colors and 16 colors.
// An empty one is the terminal's own text color.
func full(light, light256, light16, dark, dark256, dark16 string) lipgloss.CompleteAdaptiveColor {
	return lipgloss.CompleteAdaptiveColor{
		Light: lipgloss.CompleteColor{TrueColor: light, ANSI256: light256, ANSI: light16},
		Dark:  lipgloss.CompleteColor{TrueColor: dark, ANSI256: dark256, ANSI: dark16},
	}
}

// Every text color has a contrast of 4.5 or more on white or black and on the
// selected row.
var base = palette{
	"accent":    full("#B80F3C", "125", "5", "#F7A1B9", "218", "13"),
	"muted":     full("#6B5A60", "59", "", "#BBA9AF", "145", ""),
	"line":      full("#C9BBBF", "250", "8", "#5A484F", "240", "8"),
	"selection": full("#E4E4E4", "254", "", "#303030", "236", ""),
	"waiting":   full("#1C5C9C", "25", "4", "#86BDF2", "110", "14"),
	"warning":   full("#80560A", "94", "3", "#F2C552", "221", "11"),
	"error":     full("#C2261A", "124", "1", "#FF8577", "210", "9"),
	"done":      full("#1B6B52", "23", "2", "#7FD1AB", "115", "10"),
}

func with(changes palette) palette {
	p := palette{}
	for k, v := range base {
		p[k] = v
	}
	for k, v := range changes {
		p[k] = v
	}
	return p
}

// Themes are the ready ones; candy is the default.
var Themes = map[string]palette{
	"candy":  base,
	"ocean":  with(palette{"accent": pair("25", "75"), "line": pair("153", "24"), "selection": pair("195", "17")}),
	"forest": with(palette{"accent": pair("28", "114"), "line": pair("151", "22"), "selection": pair("194", "235"), "done": pair("30", "80")}),
	"mono":   with(palette{"accent": pair("236", "252"), "line": pair("250", "240")}),
}

// ThemeNames lists the ready themes, the default first.
func ThemeNames() []string {
	names := []string{"candy"}
	for name := range Themes {
		if name != "candy" {
			names = append(names, name)
		}
	}
	slices.Sort(names[1:])
	return names
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// CheckColor accepts a 256-color code or #rrggbb.
func CheckColor(value string) error {
	if n, err := strconv.Atoi(value); (err == nil && n >= 0 && n <= 255) || hexColor.MatchString(value) {
		return nil
	}
	return fmt.Errorf("%q is not a color: use a code from 0 to 255 or #rrggbb", value)
}

// UseTheme sets the colors from this machine's choice. NO_COLOR turns them off.
func UseTheme(s *store.Store) error {
	if os.Getenv("NO_COLOR") != "" {
		lipgloss.SetColorProfile(termenv.Ascii)
	}
	name, colors, err := s.Theme()
	if err != nil {
		return err
	}
	p, ok := Themes[name]
	if !ok {
		p = base
	}
	p = with(p)
	for k, c := range Changed(colors) {
		if old, ok := p[k]; ok {
			if CheckColor(c.Light) == nil {
				old.Light = tone(c.Light)
			}
			if CheckColor(c.Dark) == nil {
				old.Dark = tone(c.Dark)
			}
			p[k] = old
		}
	}
	apply(p)
	return nil
}

func apply(p palette) {
	accent, muted, line, selection = p["accent"], p["muted"], p["line"], p["selection"]
	waiting, warning, failed, done = p["waiting"], p["warning"], p["error"], p["done"]
	styles()
}

// Sample shows a theme's colors, for choosing one in the terminal.
func Sample(name string) string {
	p, ok := Themes[name]
	if !ok {
		return ""
	}
	var b strings.Builder
	for _, k := range ColorNames {
		b.WriteString(lipgloss.NewStyle().Foreground(p[k]).Render("■") + " ")
	}
	return b.String()
}

// ColorUse tells where a color shows.
func ColorUse(name string) string { return colorUse[name] }
