// Package tui renders declarative screens. To add or change a screen, edit
// screens.go: a screen only describes sections, items and actions. This file
// handles drawing, navigation and forms for all of them.
package tui

import (
	"fmt"
	"io"
	"strings"

	"github.com/GuilhermeCaruso/rock-candy/internal/store"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// View describes a screen from the stored data. It runs again after each change.
type View func(*store.Store) (Screen, error)

type Screen struct {
	Title    string
	Subtitle string
	Sections []Section
	Actions  []Action
	// Text, when set, is shown instead of sections and scrolls with the arrows.
	// Enter runs Run.
	Text string
	Run  Effect
}

type Section struct {
	Title string
	Empty string
	Items []Item
}

type Item struct {
	Label   string
	Detail  string
	Enter   Effect
	Remove  Effect
	Preview Effect // shows what Enter will do
}

type Action struct {
	Key   string
	Label string
	Do    Effect
}

// Form asks for values. Without fields it is a yes/no confirmation.
type Form struct {
	Title  string
	Fields []string
	Values []string // initial values, in the order of Fields
	Submit func(values []string, in io.Reader, out io.Writer) error
	// Terminal reports whether Submit needs the real terminal, as git clone does.
	Terminal func(values []string) bool
	// Complete suggests values for a field while it is typed, if set.
	Complete func(field int, value string) []string
	// Done runs after Submit works, for example to leave the screen.
	Done Effect
}

// Effect is what a key does.
type Effect func(*Model) tea.Cmd

func Open(v View) Effect {
	return func(m *Model) tea.Cmd {
		m.stack = append(m.stack, frame{view: v})
		m.refresh()
		return nil
	}
}

func Ask(f Form) Effect {
	return func(m *Model) tea.Cmd {
		m.form = &f
		m.inputs = nil
		for i, label := range f.Fields {
			in := textinput.New()
			in.Prompt = label + ": "
			in.ShowSuggestions = f.Complete != nil
			if i < len(f.Values) {
				in.SetValue(f.Values[i])
			}
			m.inputs = append(m.inputs, in)
		}
		return m.focus(0)
	}
}

// Do runs a change and stays on the screen, which is read again.
func Do(change func() error) Effect {
	return func(m *Model) tea.Cmd {
		m.err = change()
		m.refresh()
		return nil
	}
}

// Back leaves the current screen.
func Back(m *Model) tea.Cmd {
	m.back()
	return nil
}

// Refresh reads the data again.
func Refresh(m *Model) tea.Cmd {
	m.refresh()
	return nil
}

// Save runs a change, then goes back one screen when it works.
func Save(change func() error) Effect {
	return func(m *Model) tea.Cmd {
		if m.err = change(); m.err == nil {
			m.back()
		}
		return nil
	}
}

// Terminal hands the screen to a function that needs it, such as an editor.
func Terminal(run func(in io.Reader, out io.Writer) error) Effect {
	return func(*Model) tea.Cmd { return execute(run) }
}

func execute(run func(io.Reader, io.Writer) error) tea.Cmd {
	return tea.Exec(&terminalJob{run: run}, func(err error) tea.Msg { return submitted{err} })
}

type frame struct {
	view   View
	cursor int
	filter string // shows only the items that contain it
}

type Model struct {
	searching     bool // typing a filter
	search        textinput.Model
	store         *store.Store
	stack         []frame
	screen        Screen
	form          *Form
	inputs        []textinput.Model
	focused       int
	err           error
	width, height int
}

func New(s *store.Store, first View) *Model {
	m := &Model{store: s, stack: []frame{{view: first}}}
	m.refresh()
	return m
}

func Run(s *store.Store) error {
	_, err := tea.NewProgram(New(s, Home), tea.WithAltScreen()).Run()
	return err
}

type submitted struct{ err error }

func (m *Model) Init() tea.Cmd { return nil }

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case submitted:
		if m.err = msg.err; m.err == nil {
			form := m.form
			m.form = nil
			m.refresh()
			if form != nil && form.Done != nil {
				return m, form.Done(m)
			}
		}
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		m.err = nil
		if m.form != nil {
			return m, m.formKey(msg)
		}
		if m.searching {
			return m, m.searchKey(msg)
		}
		return m, m.screenKey(msg.String())
	default:
		if m.form != nil && len(m.inputs) > 0 {
			var cmd tea.Cmd
			m.inputs[m.focused], cmd = m.inputs[m.focused].Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

// searchKey edits the filter. Arrows still move, and enter runs the selected
// item, so "/pay" and enter is enough to pick payments.
func (m *Model) searchKey(msg tea.KeyMsg) tea.Cmd {
	top := &m.stack[len(m.stack)-1]
	switch msg.String() {
	case "esc":
		m.searching, top.filter = false, ""
		m.refresh()
		return nil
	case "up", "down":
		return m.screenKey(msg.String())
	case "enter":
		m.searching = false
		return m.screenKey("enter")
	}
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(msg)
	top.filter, top.cursor = m.search.Value(), 0
	return cmd
}

func (m *Model) screenKey(key string) tea.Cmd {
	top := &m.stack[len(m.stack)-1]
	items := m.items()
	var effect Effect
	if key == "esc" && top.filter != "" { // the first esc clears the filter
		top.filter = ""
		m.refresh()
		return nil
	}
	switch key {
	case "/":
		if m.screen.Text == "" {
			m.searching = true
			m.search = textinput.New()
			m.search.Prompt = "/ "
			m.search.SetValue(top.filter)
			return m.search.Focus()
		}
	case "q":
		return tea.Quit
	case "esc":
		m.back()
	case "up", "k":
		top.cursor = max(top.cursor-1, 0)
	case "down", "j":
		last := len(items) - 1
		if m.screen.Text != "" {
			last = len(m.textLines()) - 1
		}
		top.cursor = max(min(top.cursor+1, last), 0)
	case "pgdown", " ":
		if m.screen.Text != "" {
			top.cursor = max(min(top.cursor+m.height/2, len(m.textLines())-1), 0)
		}
	case "pgup":
		top.cursor = max(top.cursor-m.height/2, 0)
	case "enter":
		if m.screen.Text != "" {
			effect = m.screen.Run
		} else if len(items) > 0 {
			effect = items[top.cursor].Enter
		}
	case "v":
		if len(items) > 0 {
			effect = items[top.cursor].Preview
		}
	case "d":
		if len(items) > 0 {
			effect = items[top.cursor].Remove
		}
	default:
		for _, a := range m.screen.Actions {
			if a.Key == key {
				effect = a.Do
			}
		}
	}
	if effect == nil {
		return nil
	}
	return effect(m)
}

func (m *Model) formKey(msg tea.KeyMsg) tea.Cmd {
	// While there are suggestions, tab completes and the arrows choose.
	if m.suggesting() {
		switch msg.String() {
		case "tab", "up", "down":
			var cmd tea.Cmd
			m.inputs[m.focused], cmd = m.inputs[m.focused].Update(msg)
			m.suggest()
			return cmd
		}
	}
	defer m.suggest()
	switch msg.String() {
	case "esc":
		m.form = nil
		return nil
	case "tab", "down":
		return m.focus(m.focused + 1)
	case "shift+tab", "up":
		return m.focus(m.focused - 1)
	case "enter":
		if m.focused < len(m.inputs)-1 {
			return m.focus(m.focused + 1)
		}
		return m.submit()
	}
	if len(m.inputs) == 0 {
		return nil
	}
	var cmd tea.Cmd
	m.inputs[m.focused], cmd = m.inputs[m.focused].Update(msg)
	return cmd
}

// suggest asks the form for the focused field's suggestions.
func (m *Model) suggest() {
	if m.form == nil || m.form.Complete == nil || len(m.inputs) == 0 {
		return
	}
	in := &m.inputs[m.focused]
	in.SetSuggestions(m.form.Complete(m.focused, in.Value()))
}

// suggesting reports whether a suggestion adds something to the typed value.
func (m *Model) suggesting() bool {
	if m.form == nil || m.form.Complete == nil || len(m.inputs) == 0 {
		return false
	}
	in := m.inputs[m.focused]
	for _, s := range in.MatchedSuggestions() {
		if s != in.Value() {
			return true
		}
	}
	return false
}

func (m *Model) submit() tea.Cmd {
	form := *m.form
	values := make([]string, len(m.inputs))
	for i, in := range m.inputs {
		values[i] = in.Value()
	}
	if form.Terminal != nil && form.Terminal(values) {
		return execute(func(in io.Reader, out io.Writer) error { return form.Submit(values, in, out) })
	}
	err := form.Submit(values, strings.NewReader(""), io.Discard)
	return func() tea.Msg { return submitted{err} }
}

func (m *Model) focus(i int) tea.Cmd {
	m.focused = 0
	if len(m.inputs) == 0 {
		return nil
	}
	m.focused = (i + len(m.inputs)) % len(m.inputs)
	for j := range m.inputs {
		m.inputs[j].Blur()
	}
	return m.inputs[m.focused].Focus()
}

func (m *Model) back() {
	if len(m.stack) > 1 {
		m.stack = m.stack[:len(m.stack)-1]
	}
	m.refresh()
}

func (m *Model) refresh() {
	top := &m.stack[len(m.stack)-1]
	screen, err := top.view(m.store)
	if err != nil {
		m.err = err
	}
	m.screen = screen
	limit := len(m.items())
	if screen.Text != "" {
		limit = len(m.textLines())
	}
	top.cursor = max(min(top.cursor, limit-1), 0)
}

// textLines breaks the text to the window's width.
func (m *Model) textLines() []string {
	text := m.screen.Text
	if m.width > 0 {
		text = lipgloss.NewStyle().Width(m.width).Render(text)
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return lines
}

// Preview shows a text, such as what an agent will receive, and runs the
// effect when the person presses enter.
func Preview(title string, build func() (string, error), run Effect) Effect {
	return func(m *Model) tea.Cmd {
		text, err := build()
		if err != nil {
			m.err = err
			return nil
		}
		return Open(func(*store.Store) (Screen, error) {
			return Screen{Title: title, Text: text, Run: func(m *Model) tea.Cmd {
				m.back()
				return run(m)
			}}, nil
		})(m)
	}
}

// sections applies the filter. Sections without items, used as text, stay.
func (m *Model) sections() []Section {
	filter := strings.ToLower(m.stack[len(m.stack)-1].filter)
	if filter == "" {
		return m.screen.Sections
	}
	var out []Section
	for _, s := range m.screen.Sections {
		if len(s.Items) == 0 && s.Empty == "" {
			out = append(out, s)
			continue
		}
		var items []Item
		for _, item := range s.Items {
			if strings.Contains(strings.ToLower(item.Label+" "+item.Detail), filter) {
				items = append(items, item)
			}
		}
		if len(items) > 0 {
			out = append(out, Section{Title: s.Title, Items: items})
		}
	}
	if len(out) == 0 {
		out = []Section{{Title: "No matches", Empty: "esc clears the search"}}
	}
	return out
}

func (m *Model) items() []Item {
	var all []Item
	for _, s := range m.sections() {
		all = append(all, s.Items...)
	}
	return all
}

var (
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "162", Dark: "212"})
	headStyle  = lipgloss.NewStyle().Bold(true)
	dimStyle   = lipgloss.NewStyle().Faint(true)
	errStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
)

func (m *Model) View() string {
	title := m.screen.Title
	if m.screen.Subtitle != "" {
		title += dimStyle.Render("  " + m.screen.Subtitle)
	}
	body, selected := m.list()
	help := m.help()
	text := m.screen.Text != "" && m.form == nil
	if text {
		body, selected = m.textLines(), m.stack[len(m.stack)-1].cursor
		help = "enter run  ↑↓ space pgup scroll  esc back  q quit"
	}
	if m.form != nil {
		title, body, selected = m.form.Title, nil, 0
		for i, in := range m.inputs {
			body = append(body, in.View())
			if i == m.focused && m.suggesting() {
				body = append(body, suggestionLines(in)...)
			}
		}
		help = "enter confirm  esc cancel"
		if m.suggesting() {
			help = "tab complete  ↑↓ choose  enter confirm  esc cancel"
		}
	}
	header := []string{titleStyle.Render(title), ""}
	if top := m.stack[len(m.stack)-1]; m.form == nil && (m.searching || top.filter != "") {
		line := dimStyle.Render("/ " + top.filter)
		if m.searching {
			line = m.search.View()
		}
		header = []string{titleStyle.Render(title), line, ""}
	}
	footer := []string{""}
	for _, line := range wrap(help, m.width) {
		footer = append(footer, dimStyle.Render(line))
	}
	if m.err != nil {
		footer = append([]string{"", errStyle.Render(m.err.Error())}, footer...)
	}
	// Keep the selected line visible when the list is taller than the window.
	if room := m.height - len(header) - len(footer); m.height > 0 && len(body) > max(room, 1) {
		room = max(room, 1)
		start := min(max(selected-room/2, 0), len(body)-room)
		if text { // a text scrolls from its top line
			start = min(selected, len(body)-room)
		}
		body = body[start : start+room]
	}
	lines := append(append(header, body...), footer...)
	if m.width > 0 {
		for i, line := range lines {
			lines[i] = lipgloss.NewStyle().MaxWidth(m.width).Render(line)
		}
	}
	return strings.Join(lines, "\n")
}

// suggestionLines shows up to eight matches around the chosen one.
func suggestionLines(in textinput.Model) []string {
	all, current := in.MatchedSuggestions(), in.CurrentSuggestionIndex()
	start := min(max(current-4, 0), max(len(all)-8, 0))
	var lines []string
	for i := start; i < min(start+8, len(all)); i++ {
		if i == current {
			lines = append(lines, "    > "+headStyle.Render(all[i]))
		} else {
			lines = append(lines, dimStyle.Render("      "+all[i]))
		}
	}
	if len(all) > 8 {
		lines = append(lines, dimStyle.Render(fmt.Sprintf("      %d of %d", current+1, len(all))))
	}
	return lines
}

// wrap breaks the shortcuts between keys, never inside one.
func wrap(help string, width int) []string {
	lines := []string{""}
	for _, key := range strings.Split(help, "  ") {
		last := &lines[len(lines)-1]
		switch {
		case *last == "":
			*last = key
		case width > 0 && lipgloss.Width(*last+"  "+key) > width:
			lines = append(lines, key)
		default:
			*last += "  " + key
		}
	}
	return lines
}

// list returns the body lines and the index of the selected one.
func (m *Model) list() (lines []string, selected int) {
	cursor := m.stack[len(m.stack)-1].cursor
	n := 0
	for i, s := range m.sections() {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, headStyle.Render(s.Title))
		labels := 0
		for _, item := range s.Items {
			labels = max(labels, lipgloss.Width(item.Label))
		}
		if len(s.Items) == 0 && s.Empty != "" {
			lines = append(lines, dimStyle.Render("  "+s.Empty))
		}
		for _, item := range s.Items {
			mark, label := "  ", item.Label+strings.Repeat(" ", labels-lipgloss.Width(item.Label))
			if n == cursor {
				mark, label, selected = "> ", headStyle.Render(label), len(lines)
			}
			lines = append(lines, mark+label+"  "+dimStyle.Render(item.Detail))
			n++
		}
	}
	return lines, selected
}

func (m *Model) help() string {
	var keys []string
	if items := m.items(); len(items) > 0 {
		item := items[m.stack[len(m.stack)-1].cursor]
		if item.Enter != nil {
			keys = append(keys, "enter open")
		}
		if item.Remove != nil {
			keys = append(keys, "d remove")
		}
		if item.Preview != nil {
			keys = append(keys, "v preview")
		}
	}
	if m.searching {
		return "type to filter  ↑↓ move  enter open  esc clear"
	}
	for _, a := range m.screen.Actions {
		keys = append(keys, a.Key+" "+a.Label)
	}
	if len(m.items()) > 5 || m.stack[len(m.stack)-1].filter != "" {
		keys = append(keys, "/ search")
	}
	if len(m.stack) > 1 {
		keys = append(keys, "esc back")
	}
	return strings.Join(append(keys, "q quit"), "  ")
}

// terminalJob lends the real terminal to a function.
type terminalJob struct {
	run func(io.Reader, io.Writer) error
	in  io.Reader
	out io.Writer
}

func (j *terminalJob) Run() error            { return j.run(j.in, j.out) }
func (j *terminalJob) SetStdin(r io.Reader)  { j.in = r }
func (j *terminalJob) SetStdout(w io.Writer) { j.out = w }
func (j *terminalJob) SetStderr(io.Writer)   {}
