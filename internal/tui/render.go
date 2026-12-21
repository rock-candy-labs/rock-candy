package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/GuilhermeCaruso/rock-candy/internal/session"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Colors adapt to light and dark terminals.
var (
	accent    = lipgloss.AdaptiveColor{Light: "162", Dark: "212"}
	soft      = lipgloss.AdaptiveColor{Light: "245", Dark: "243"}
	line      = lipgloss.AdaptiveColor{Light: "250", Dark: "238"}
	selection = lipgloss.AdaptiveColor{Light: "254", Dark: "236"}
	green     = lipgloss.AdaptiveColor{Light: "28", Dark: "78"}
	yellow    = lipgloss.AdaptiveColor{Light: "136", Dark: "221"}
	orange    = lipgloss.AdaptiveColor{Light: "166", Dark: "209"}
	red       = lipgloss.AdaptiveColor{Light: "160", Dark: "203"}

	brandStyle, titleStyle, headStyle, dimStyle, keyStyle, errStyle lipgloss.Style
)

func init() { styles() }

// styles makes the styles from the colors, again when a theme changes them.
func styles() {
	brandStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "15", Dark: "0"}).Background(accent).Padding(0, 1)
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(accent)
	headStyle = lipgloss.NewStyle().Bold(true)
	dimStyle = lipgloss.NewStyle().Foreground(soft)
	keyStyle = lipgloss.NewStyle().Bold(true).Foreground(accent)
	errStyle = lipgloss.NewStyle().Foreground(red)
	mdTitle = lipgloss.NewStyle().Bold(true).Foreground(accent)
	mdHead = lipgloss.NewStyle().Bold(true)
	mdCode = lipgloss.NewStyle().Foreground(yellow)
	mdQuote = lipgloss.NewStyle().Foreground(soft).Italic(true)
}

// state gives a detail its color and symbol, so the eye finds what needs work.
func state(text string) (lipgloss.TerminalColor, string) {
	switch {
	case text == "agent working":
		return accent, "◉ "
	case text == "agent waiting":
		return yellow, "◆ "
	case text == "new":
		return accent, "● "
	case text == "current", text == "pushed", text == "analysis ready":
		return green, "✓ "
	case text == "in progress", text == "uncommitted changes", text == "started",
		text == "planned", text == "analyzing", text == "committed":
		return yellow, "● "
	case strings.Contains(text, "outdated"), strings.Contains(text, "not pushed"),
		strings.Contains(text, "behind"):
		return orange, "▲ "
	case text == "not built", text == "not analyzed", text == "no changes":
		return soft, "○ "
	}
	return nil, ""
}

const wideLayout = 100 // from this width, side sections get their own column, on the left

func (m *Model) View() string {
	width := m.width
	if width <= 0 {
		width = 120
	}
	moving = m.moving != nil
	header := m.header(width)
	footer := m.footer(width)
	m.clicks.top, m.clicks.lines = len(header), m.clicks.lines[:0]
	room := 0
	if m.height > 0 {
		room = max(m.height-len(header)-len(footer), 1)
	}
	if text := m.screen.Text != "" && m.form == nil && !m.keys; text && room != m.textRoom {
		// The footer tells which lines show, which it learns only now.
		m.textRoom = room
		footer = m.footer(width)
		if m.height > 0 {
			room = max(m.height-len(header)-len(footer), 1)
		}
		top := &m.stack[len(m.stack)-1]
		top.cursor = min(top.cursor, m.lastTop())
	}
	var body []string
	switch {
	case m.form != nil:
		body = m.formView(width)
	case m.keys:
		body = m.keysView(width)
	case m.screen.Text != "":
		body = m.textLines()
		m.textRoom = room
		if filter := m.stack[len(m.stack)-1].filter; filter != "" {
			body = highlight(body, filter)
		}
		if room > 0 && len(body) > room {
			start := min(m.stack[len(m.stack)-1].cursor, len(body)-room)
			body = body[start : start+room]
		}
	default:
		body = m.panels(width, room)
	}
	if room > 0 && len(body) > room {
		body = body[:room]
	}
	if room > 0 { // the keys stay at the bottom of the window
		for len(body) < room {
			body = append(body, "")
		}
	}
	lines := append(append(header, body...), footer...)
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, width, "")
	}
	return strings.Join(lines, "\n")
}

// header shows where the person is: every screen opened, from the first.
func (m *Model) header(width int) []string {
	var crumbs []string
	for i, f := range m.stack {
		if i == len(m.stack)-1 {
			crumbs = append(crumbs, titleStyle.Render(f.title))
		} else {
			crumbs = append(crumbs, dimStyle.Render(f.title))
		}
	}
	path := strings.Join(crumbs, dimStyle.Render(" › "))
	lines := []string{brandStyle.Render("◆ rock candy") + "  " + path}
	sub := m.screen.Subtitle
	if m.form != nil {
		sub = ""
	}
	if sub != "" {
		lines = append(lines, dimStyle.Render(ansi.Truncate(sub, width, "…")))
	}
	top := m.stack[len(m.stack)-1]
	if m.form == nil && (m.searching || top.filter != "") {
		search := dimStyle.Render("/ " + top.filter)
		if m.searching {
			search = m.search.View()
		}
		lines = append(lines, search)
	}
	return append(lines, "")
}

func (m *Model) footer(width int) []string {
	var lines []string
	if m.err != nil {
		for _, l := range strings.Split(lipgloss.NewStyle().Width(width).Render(m.err.Error()), "\n") {
			lines = append(lines, errStyle.Render(strings.TrimRight(l, " ")))
		}
	}
	return append(append(lines, ""), keyBar(m.shortcuts(), width)...)
}

// shortcuts are the few keys worth seeing all the time. ? lists the rest.
func (m *Model) shortcuts() [][2]string {
	switch {
	case m.form != nil && len(m.inputs) == 0:
		return [][2]string{{"enter", "yes"}, {"esc", "no"}}
	case m.form != nil && m.areas[m.focused] != nil:
		return [][2]string{{"enter", "new line"}, {"tab", "next field"}, {"ctrl+s", "save"}, {"ctrl+e", "open in editor"}, {"esc", "cancel"}}
	case m.form != nil && m.suggesting():
		return [][2]string{{"tab", "complete"}, {"↑↓", "choose"}, {"enter", "confirm"}, {"esc", "cancel"}}
	case m.form != nil && len(m.areas) > 0:
		return [][2]string{{"enter", "next field"}, {"ctrl+s", "save"}, {"esc", "cancel"}}
	case m.form != nil:
		return [][2]string{{"enter", "confirm"}, {"tab", "next field"}, {"esc", "cancel"}}
	case m.keys:
		return [][2]string{{"any key", "close"}}
	case m.moving != nil:
		return [][2]string{{"↑↓", "move"}, {"enter", "done"}, {"esc", "put it back"}}
	case m.searching:
		return [][2]string{{"type", "to filter"}, {"↑↓", "move"}, {"enter", "open"}, {"esc", "clear"}}
	case m.screen.Text != "":
		top := m.stack[len(m.stack)-1]
		var keys [][2]string
		if m.screen.Run != nil {
			keys = append(keys, [2]string{"enter", "run"})
		}
		total := len(m.textLines())
		last := total
		if m.textRoom > 0 {
			last = min(top.cursor+m.textRoom, total)
		}
		keys = append(keys, [2]string{"↑↓ space", fmt.Sprintf("scroll · lines %d–%d of %d", top.cursor+1, last, total)})
		if top.filter != "" {
			keys = append(keys, [2]string{"n", fmt.Sprintf("next of %d", m.matches())})
		} else {
			keys = append(keys, [2]string{"/", "search"})
		}
		for _, a := range m.screen.Actions {
			keys = append(keys, [2]string{a.Key, a.Label})
		}
		return append(keys, [2]string{"esc", "back"})
	}
	var keys [][2]string
	if items := m.items(); len(items) > 0 {
		item := items[m.stack[len(m.stack)-1].cursor]
		switch {
		case item.Session != "" && agents.Get(item.Session) != nil:
			keys = append(keys, [2]string{"enter", "open (" + session.DetachKey + " comes back, " + session.SwitchKey + " switches)"})
		case item.Enter != nil:
			keys = append(keys, [2]string{"enter", "open"})
		}
		if item.Preview != nil {
			keys = append(keys, [2]string{"v", "preview"})
		}
		if item.Toggle != nil {
			keys = append([][2]string{{"space", "select"}}, keys...)
		}
		for _, a := range item.Keys {
			keys = append(keys, [2]string{a.Key, a.Label})
		}
	}
	for _, a := range m.screen.Actions {
		keys = append(keys, [2]string{a.Key, a.Label})
	}
	keys = append(keys, [2]string{"?", "all keys"})
	if len(m.stack) > 1 {
		return append(keys, [2]string{"esc", "back"})
	}
	return append(keys, [2]string{"q", "quit"})
}

// keyBar lays the keys out on as few lines as fit, never breaking one.
func keyBar(keys [][2]string, width int) []string {
	lines := []string{""}
	for _, k := range keys {
		cell := keyStyle.Render(k[0]) + " " + dimStyle.Render(k[1])
		last := &lines[len(lines)-1]
		switch {
		case *last == "":
			*last = cell
		case lipgloss.Width(*last)+3+lipgloss.Width(cell) > width:
			lines = append(lines, cell)
		default:
			*last += "   " + cell
		}
	}
	return lines
}

// panels draws the sections as boxes, in one or two columns, and scrolls
// each column so that the selected line stays visible. When wide, the side
// sections go to the left and the main ones, such as tasks, to the right.
func (m *Model) panels(width, room int) []string {
	sections := m.sections()
	side, main := false, false
	for _, s := range sections {
		side, main = side || s.Side, main || !s.Side
	}
	wide := width >= wideLayout && side && main
	mainWidth := width
	if wide {
		mainWidth = width * 3 / 5
	}
	sideWidth := width - mainWidth - 1
	cursor := m.stack[len(m.stack)-1].cursor
	var mainLines, sideLines []string
	var mainShows, sideShows []int
	mainSel, sideSel := -1, -1
	n := 0
	for _, s := range sections {
		column, shown, sel, w := &mainLines, &mainShows, &mainSel, mainWidth
		if wide && s.Side {
			column, shown, sel, w = &sideLines, &sideShows, &sideSel, sideWidth
		}
		lines, selected, shows := section(s, w, cursor-n)
		if selected >= 0 {
			*sel = len(*column) + selected
		}
		*column = append(*column, lines...)
		for _, i := range shows {
			if i >= 0 {
				i += n
			}
			*shown = append(*shown, i)
		}
		n += len(s.Items)
	}
	start := fit(mainLines, mainSel, room)
	mainLines, mainShows = window(mainLines, start, room), window(mainShows, start, room)
	m.clicks.split = width + 1
	m.clicks.lines = m.clicks.lines[:0]
	if !wide {
		for _, i := range mainShows {
			m.clicks.lines = append(m.clicks.lines, struct{ left, right int }{i, -1})
		}
		return mainLines
	}
	start = fit(sideLines, sideSel, room)
	sideLines, sideShows = window(sideLines, start, room), window(sideShows, start, room)
	m.clicks.split = sideWidth + 1
	for i := range max(len(mainShows), len(sideShows)) {
		at := struct{ left, right int }{-1, -1}
		if i < len(sideShows) {
			at.left = sideShows[i]
		}
		if i < len(mainShows) {
			at.right = mainShows[i]
		}
		m.clicks.lines = append(m.clicks.lines, at)
	}
	var out []string
	for i := range max(len(mainLines), len(sideLines)) {
		l, r := "", ""
		if i < len(sideLines) {
			l = sideLines[i]
		}
		if i < len(mainLines) {
			r = mainLines[i]
		}
		out = append(out, l+strings.Repeat(" ", max(sideWidth-lipgloss.Width(l), 0))+" "+r)
	}
	return out
}

// fit cuts a column to the room, around the selected line.
// fit is where a column starts showing, so the selected line is in view.
func fit(lines []string, selected, room int) int {
	if room <= 0 || len(lines) <= room {
		return 0
	}
	if selected >= 0 {
		return min(max(selected-room/2, 0), len(lines)-room)
	}
	return 0
}

// clicks tells which item each line of the body shows, in each column.
type clicks struct {
	top   int // the body's first line on screen
	split int // in two columns, where the right one starts
	lines []struct{ left, right int }
}

func window[T any](list []T, start, room int) []T {
	if room <= 0 || len(list) <= room {
		return list
	}
	return list[start : start+room]
}

// section draws one section. cursor is the selected item's index in it, if
// it is there. A section without items or empty text is plain text.
// section draws a box of items. shows tells, for each line, the index of the
// item it shows, or -1, so a click finds the item.
func section(s Section, width, cursor int) (lines []string, selected int, shows []int) {
	selected = -1
	if len(s.Items) == 0 && s.Empty == "" {
		for _, l := range strings.Split(lipgloss.NewStyle().Width(width).Render(s.Title), "\n") {
			lines = append(lines, strings.TrimRight(l, " "))
		}
		lines = append(lines, "")
		return lines, -1, slices.Repeat([]int{-1}, len(lines))
	}
	inner := width - 4
	var rows []string
	if len(s.Items) == 0 {
		rows = append(rows, "  "+dimStyle.Italic(true).Render(ansi.Truncate(s.Empty, inner-2, "…")))
	}
	// Labels take what the details leave, and at least about half the row.
	labels, details := 0, 0
	for _, item := range s.Items {
		labels = max(labels, lipgloss.Width(item.Label))
		details = max(details, lipgloss.Width(item.Detail)+2) // a symbol may come first
	}
	if details > 2 {
		labels = min(labels, max(inner-4-details, (inner-2)*11/20))
	}
	// A section with a height shows a window of its items, around the cursor.
	start, end := 0, len(s.Items)
	if s.Max > 0 && len(s.Items) > s.Max {
		if cursor >= 0 && cursor < len(s.Items) {
			start = min(max(cursor-s.Max/2, 0), len(s.Items)-s.Max)
		}
		end = start + s.Max
	}
	shows = []int{-1} // the top border
	if len(s.Items) == 0 {
		shows = append(shows, -1)
	}
	for i := start; i < end; i++ {
		if i == cursor {
			selected = len(rows) + 1 // after the top border
		}
		rows = append(rows, row(s.Items[i], inner, labels, i == cursor))
		shows = append(shows, i)
	}
	lines = box(s.Title, len(s.Items), rows, width, selected >= 0)
	for len(shows) < len(lines) {
		shows = append(shows, -1)
	}
	if hidden := []string{}; start > 0 || end < len(s.Items) {
		if start > 0 {
			hidden = append(hidden, fmt.Sprintf("↑ %d", start))
		}
		if end < len(s.Items) {
			hidden = append(hidden, fmt.Sprintf("↓ %d more", len(s.Items)-end))
		}
		lines[len(lines)-1] = bottom(strings.Join(hidden, " · "), width, selected >= 0)
	}
	return lines, selected, shows
}

// bottom is a box's lower border with a note on the right, such as how many
// items are out of view.
func bottom(note string, width int, active bool) string {
	border := lipgloss.NewStyle().Foreground(line)
	if active {
		border = border.Foreground(accent)
	}
	note = " " + note + " "
	return border.Render("╰"+strings.Repeat("─", max(width-lipgloss.Width(note)-4, 0))) + dimStyle.Render(note) + border.Render("─╯")
}

// moving draws the selected row as the one being moved.
var moving bool

func row(item Item, inner, labels int, selected bool) string {
	paint := func(st lipgloss.Style, text string) string {
		if selected {
			st = st.Background(selection)
		}
		return st.Render(text)
	}
	mark := paint(lipgloss.NewStyle(), "  ")
	label := lipgloss.NewStyle()
	if selected {
		mark = paint(lipgloss.NewStyle().Foreground(accent), "▌ ")
		if moving {
			mark = paint(lipgloss.NewStyle().Foreground(accent), "⇅ ")
		}
		label = label.Bold(true)
	}
	// An open agent shows what it is doing, before the rest.
	if item.Session != "" {
		if s := agents.Get(item.Session); s != nil {
			item.Detail = strings.TrimSuffix("agent "+s.State().String()+" · "+item.Detail, " · ")
		}
	}
	text := ansi.Truncate(item.Label, labels, "…")
	out := mark + paint(label, text+strings.Repeat(" ", labels-lipgloss.Width(text)))
	if room := inner - 2 - labels - 2; item.Detail != "" && room > 0 {
		out += paint(lipgloss.NewStyle(), "  ") + detail(item.Detail, room, paint)
	}
	return out + paint(lipgloss.NewStyle(), strings.Repeat(" ", max(inner-lipgloss.Width(out), 0)))
}

// detail colors the states in a detail such as "auth · in progress · 2h ago".
func detail(text string, room int, paint func(lipgloss.Style, string) string) string {
	var parts []string
	used := 0
	for _, part := range strings.Split(text, " · ") {
		color, symbol := state(part)
		st := dimStyle
		if color != nil {
			st = lipgloss.NewStyle().Foreground(color)
		}
		part = symbol + part
		gap := 0
		if len(parts) > 0 {
			gap = 3
		}
		if used+gap >= room {
			break
		}
		part = ansi.Truncate(part, room-used-gap, "…")
		if gap > 0 {
			parts = append(parts, paint(dimStyle, " · "))
		}
		parts = append(parts, paint(st, part))
		used += gap + lipgloss.Width(part)
	}
	return strings.Join(parts, "")
}

// box draws rows inside a rounded border with the title on the top edge.
func box(title string, count int, rows []string, width int, active bool) []string {
	border := lipgloss.NewStyle().Foreground(line)
	name := headStyle
	if active {
		border, name = border.Foreground(accent), titleStyle
	}
	inner := width - 4
	top := border.Render("╭" + strings.Repeat("─", width-2) + "╮")
	if title != "" {
		label := name.Render(ansi.Truncate(title, max(inner-8, 1), "…"))
		if count > 0 {
			label += dimStyle.Render(fmt.Sprintf(" · %d", count))
		}
		top = border.Render("╭─ ") + label + " " + border.Render(strings.Repeat("─", max(width-lipgloss.Width(label)-5, 0))+"╮")
	}
	lines := []string{top}
	for _, r := range rows {
		r = ansi.Truncate(r, inner, "…")
		lines = append(lines, border.Render("│ ")+r+strings.Repeat(" ", max(inner-lipgloss.Width(r), 0))+border.Render(" │"))
	}
	return append(lines, border.Render("╰"+strings.Repeat("─", width-2)+"╯"))
}

func (m *Model) formView(width int) []string {
	var lines []string
	for _, l := range strings.Split(lipgloss.NewStyle().Width(width).Render(m.form.Title), "\n") {
		lines = append(lines, headStyle.Render(strings.TrimRight(l, " ")))
	}
	if len(m.inputs) == 0 {
		return lines
	}
	// Short fields are lines; a long field gets its own box, titled by its label.
	var rows []string
	flush := func() {
		if len(rows) > 0 {
			lines = append(append(lines, ""), box("", 0, rows, min(width, 100), true)...)
			rows = nil
		}
	}
	for i, in := range m.inputs {
		if a := m.areas[i]; a != nil {
			flush()
			label := m.form.Fields[i]
			lines = append(append(lines, ""), box(label, 0, strings.Split(a.View(), "\n"), min(width, 100), i == m.focused)...)
			continue
		}
		if len(rows) > 0 {
			rows = append(rows, "")
		}
		rows = append(rows, in.View())
		if i == m.focused && m.suggesting() {
			rows = append(rows, suggestionLines(in)...)
		}
	}
	flush()
	return lines
}

// keysView lists every key of the screen, by group.
func (m *Model) keysView(width int) []string {
	type group struct {
		title string
		keys  [][2]string
	}
	var groups []group
	var item [][2]string
	if items := m.items(); len(items) > 0 {
		selected := items[m.stack[len(m.stack)-1].cursor]
		if selected.Enter != nil {
			item = append(item, [2]string{"enter", "open"})
		}
		if selected.Preview != nil {
			item = append(item, [2]string{"v", "preview"})
		}
		for _, a := range selected.Keys {
			item = append(item, [2]string{a.Key, a.Label})
		}
		if selected.Remove != nil {
			item = append(item, [2]string{"d", "remove"})
		}
		if sec, _ := m.sectionAt(m.stack[len(m.stack)-1].cursor); sec.Reorder != nil {
			item = append(item, [2]string{"m", "move in the list"})
		}
		if selected.Toggle != nil {
			item = append(item, [2]string{"space", "select"})
		}
	}
	if len(item) > 0 {
		groups = append(groups, group{"Selected item", item})
	}
	var main [][2]string
	for _, a := range m.screen.Actions {
		main = append(main, [2]string{a.Key, a.Label})
	}
	if len(main) > 0 {
		groups = append(groups, group{"Main", main})
	}
	for _, g := range m.screen.More {
		var keys [][2]string
		for _, a := range g.Actions {
			keys = append(keys, [2]string{a.Key, a.Label})
		}
		groups = append(groups, group{g.Title, keys})
	}
	groups = append(groups, group{"Move", [][2]string{
		{session.DetachKey, "inside an agent: back here"}, {session.SwitchKey, "inside an agent or here: switch agent"}, {"↑↓ j k", "move"}, {"tab", "next panel"}, {"←→", "left or right column"}, {"/", "search"}, {"esc", "back"}, {"q", "quit"},
	}})
	// Each group is a block; the blocks fill two columns when there is room.
	var blocks [][]string
	for _, g := range groups {
		block := []string{headStyle.Render(g.title)}
		for _, k := range g.keys {
			block = append(block, keyStyle.Render(fmt.Sprintf("%-7s", k[0]))+" "+k[1])
		}
		blocks = append(blocks, append(block, ""))
	}
	columns := 1
	if width >= 80 {
		columns = 2
	}
	w := min(width, 40*columns+4)
	cols := make([][]string, columns)
	for _, b := range blocks {
		shortest := 0
		for i := range cols {
			if len(cols[i]) < len(cols[shortest]) {
				shortest = i
			}
		}
		cols[shortest] = append(cols[shortest], b...)
	}
	var rows []string
	for i := range max(len(cols[0]), len(cols[columns-1])) - 1 {
		r := ""
		for _, c := range cols {
			cell := ""
			if i < len(c) {
				cell = c[i]
			}
			r += cell + strings.Repeat(" ", max(40-lipgloss.Width(cell), 0))
		}
		rows = append(rows, strings.TrimRight(r, " "))
	}
	pad := strings.Repeat(" ", (width-w)/2)
	lines := box("All keys", 0, rows, w, true)
	for i := range lines {
		lines[i] = pad + lines[i]
	}
	return lines
}

// suggestionLines shows up to eight matches around the chosen one.
func suggestionLines(in textinput.Model) []string {
	all, current := in.MatchedSuggestions(), in.CurrentSuggestionIndex()
	start := min(max(current-4, 0), max(len(all)-8, 0))
	var lines []string
	for i := start; i < min(start+8, len(all)); i++ {
		if i == current {
			lines = append(lines, "  "+keyStyle.Render("▌ ")+headStyle.Render(all[i]))
		} else {
			lines = append(lines, dimStyle.Render("    "+all[i]))
		}
	}
	if len(all) > 8 {
		lines = append(lines, dimStyle.Render(fmt.Sprintf("    %d of %d", current+1, len(all))))
	}
	return lines
}

// highlight marks what was searched in a text. A line with a match loses its
// other colors, which is enough to find it.
func highlight(lines []string, filter string) []string {
	out := slices.Clone(lines)
	mark := lipgloss.NewStyle().Reverse(true)
	for i, l := range out {
		plain := ansi.Strip(l)
		if len(strings.ToLower(plain)) != len(plain) {
			continue // positions would not match
		}
		at := strings.Index(strings.ToLower(plain), strings.ToLower(filter))
		if at < 0 {
			continue
		}
		var b strings.Builder
		for at >= 0 {
			b.WriteString(plain[:at] + mark.Render(plain[at:at+len(filter)]))
			plain = plain[at+len(filter):]
			at = strings.Index(strings.ToLower(plain), strings.ToLower(filter))
		}
		out[i] = b.String() + plain
	}
	return out
}
