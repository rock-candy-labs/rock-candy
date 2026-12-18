package tui

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

var (
	mdTitle  = lipgloss.NewStyle().Bold(true).Foreground(accent)
	mdHead   = lipgloss.NewStyle().Bold(true)
	mdCode   = lipgloss.NewStyle().Foreground(yellow)
	mdQuote  = lipgloss.NewStyle().Foreground(soft).Italic(true)
	mdBold   = regexp.MustCompile(`\*\*([^*]+)\*\*|__([^_]+)__`)
	mdInline = regexp.MustCompile("`([^`]+)`")
	mdLink   = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
	mdBullet = regexp.MustCompile(`^(\s*)[-*+] `)
)

// markdown formats a document for the terminal: titles, lists, quotes and code
// stand out, and the rest stays as written. Lines are broken later, to the
// window's width.
func markdown(text string) string {
	var out []string
	code := false
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~"):
			code = !code
			continue
		case code:
			out = append(out, "    "+mdCode.Render(line))
			continue
		}
		switch {
		case strings.HasPrefix(trimmed, "# "):
			title := inline(strings.TrimPrefix(trimmed, "# "))
			out = append(out, mdTitle.Render(title), mdTitle.Render(strings.Repeat("─", lipgloss.Width(title))))
		case strings.HasPrefix(trimmed, "#"):
			level := len(trimmed) - len(strings.TrimLeft(trimmed, "#"))
			title := strings.TrimSpace(trimmed[level:])
			if level == 2 {
				out = append(out, mdTitle.Render(inline(title)))
			} else {
				out = append(out, mdHead.Render(inline(title)))
			}
		case strings.HasPrefix(trimmed, ">"):
			out = append(out, mdQuote.Render("│ "+strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))))
		case trimmed == "---" || trimmed == "***" || trimmed == "___":
			out = append(out, dimStyle.Render(strings.Repeat("─", 40)))
		case mdBullet.MatchString(line):
			indent := mdBullet.FindStringSubmatch(line)[1]
			out = append(out, indent+"• "+inline(line[len(mdBullet.FindString(line)):]))
		default:
			out = append(out, inline(line))
		}
	}
	return strings.Join(out, "\n")
}

// inline formats bold, code and links inside a line.
func inline(line string) string {
	line = mdInline.ReplaceAllStringFunc(line, func(m string) string {
		return mdCode.Render(strings.Trim(m, "`"))
	})
	line = mdBold.ReplaceAllStringFunc(line, func(m string) string {
		return mdHead.Render(strings.Trim(m, "*_"))
	})
	return mdLink.ReplaceAllString(line, "$1 "+dimStyle.Render("($2)"))
}
