package tui

import (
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
var ColorNames = []string{"accent", "soft", "line", "selection", "green", "yellow", "orange", "red"}

var colorUse = map[string]string{
	"accent":    "brand, titles, keys, an agent working",
	"soft":      "secondary text",
	"line":      "panel borders",
	"selection": "background of the selected row",
	"green":     "current, pushed",
	"yellow":    "an agent waiting, code",
	"orange":    "outdated, behind",
	"red":       "errors",
}

type palette map[string]lipgloss.AdaptiveColor

func pair(light, dark string) lipgloss.AdaptiveColor {
	return lipgloss.AdaptiveColor{Light: light, Dark: dark}
}

var base = palette{
	"accent": pair("162", "212"), "soft": pair("245", "243"), "line": pair("250", "238"), "selection": pair("254", "236"),
	"green": pair("28", "78"), "yellow": pair("136", "221"), "orange": pair("166", "209"), "red": pair("160", "203"),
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
	"forest": with(palette{"accent": pair("28", "114"), "line": pair("151", "22"), "selection": pair("194", "235"), "green": pair("30", "80")}),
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
	for k, c := range colors {
		if old, ok := p[k]; ok {
			if CheckColor(c.Light) == nil {
				old.Light = c.Light
			}
			if CheckColor(c.Dark) == nil {
				old.Dark = c.Dark
			}
			p[k] = old
		}
	}
	apply(p)
	return nil
}

func apply(p palette) {
	accent, soft, line, selection = p["accent"], p["soft"], p["line"], p["selection"]
	green, yellow, orange, red = p["green"], p["yellow"], p["orange"], p["red"]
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
