// Package tui renders declarative screens. To add or change a screen, edit
// screens.go: a screen only describes sections, items and actions. This file
// handles drawing, navigation and forms for all of them.
package tui

import (
	"cmp"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// View describes a screen from the stored data. It runs again after each change.
type View func(*store.Store) (Screen, error)

type Screen struct {
	Title    string
	Subtitle string
	Sections []Section
	// Actions are the main ones, shown at the bottom. More are listed by ?.
	Actions []Action
	More    []Group
	// Text, when set, is shown instead of sections and scrolls with the arrows.
	// Enter runs Run.
	Text string
	Run  Effect
}

type Section struct {
	// Reorder records the ids of the items in the order the person chose,
	// with m. Lists without it keep their own order.
	Reorder func(ids []string) error

	Title string
	Empty string
	Items []Item
	// Side puts the section in the left column when the window is wide.
	Side bool
	// Max, when set, is how many items show at once; the rest scroll.
	Max int
}

// Group gathers related actions in the list of all keys.
type Group struct {
	Title   string
	Actions []Action
}

type Item struct {
	Label   string
	Detail  string
	Enter   Effect
	Remove  Effect
	Preview Effect   // shows what Enter will do
	Session string   // the key of the agent session it opens, to show its state
	Toggle  Effect   // space: marks or unmarks it, in lists to choose several
	ID      string   // what keeps its place in a list the person orders
	Keys    []Action // keys of its own, which come before the screen's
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
	// Long lists the fields typed over several lines, such as a description.
	// In them, enter starts a new line and ctrl+s saves.
	Long []int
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
		m.inputs, m.areas = nil, map[int]*textarea.Model{}
		for i, label := range f.Fields {
			if slices.Contains(f.Long, i) {
				m.areas[i] = newArea(f.Values, i, m.width)
			}
			in := textinput.New()
			in.Prompt = label + ": "
			in.PromptStyle = headStyle
			in.Cursor.Style = keyStyle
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
	return tea.Exec(&terminalJob{run: run}, func(err error) tea.Msg { return submitted{err: err} })
}

type frame struct {
	view   View
	title  string // shown in the path at the top
	cursor int
	match  int    // in a text, the line found by the search
	filter string // shows only the items that contain it
}

type Model struct {
	searching     bool // typing a filter
	keys          bool // showing every key of the screen
	quitting      bool // asking to close the open agents
	search        textinput.Model
	store         *store.Store
	stack         []frame
	screen        Screen
	form          *Form
	inputs        []textinput.Model
	areas         map[int]*textarea.Model // the long fields, by index
	textRoom      int                     // the lines a text had on screen when last drawn
	clicks        clicks                  // where each item was drawn
	moving        []string                // while moving an item, its list's order before
	mouse         bool                    // the terminal sends clicks and the wheel
	focused       int
	err           error
	width, height int
}

func New(s *store.Store, first View) *Model {
	m := &Model{store: s, stack: []frame{{view: first}}}
	agents.OnEnd(func(key string) { saveConversation(s, key) })
	m.refresh()
	return m
}

func Run(s *store.Store) error {
	defer agents.CloseAll()
	defer removeDiagrams()
	if err := UseTheme(s); err != nil {
		return err
	}
	m := New(s, Home)
	options := []tea.ProgramOption{tea.WithAltScreen(), tea.WithInput(keyInput{os.Stdin})}
	if os.Getenv("ROCK_CANDY_MOUSE") != "off" {
		m.mouse = true
		options = append(options, tea.WithMouseCellMotion())
	}
	_, err := tea.NewProgram(m, options...).Run()
	return err
}

// click selects the item clicked, or opens it when it is already selected,
// and the wheel moves through lists and texts.
func (m *Model) click(e tea.MouseEvent) tea.Cmd {
	if m.form != nil || m.keys || m.quitting || m.moving != nil {
		return nil
	}
	if e.Action != tea.MouseActionPress {
		return nil
	}
	top := &m.stack[len(m.stack)-1]
	switch e.Button {
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
		step := 1
		if e.Button == tea.MouseButtonWheelUp {
			step = -1
		}
		if m.screen.Text != "" {
			top.cursor = max(min(top.cursor+3*step, m.lastTop()), 0)
			return nil
		}
		return m.screenKey(map[int]string{-1: "up", 1: "down"}[step])
	case tea.MouseButtonLeft:
		line := e.Y - m.clicks.top
		if m.screen.Text != "" || line < 0 || line >= len(m.clicks.lines) {
			return nil
		}
		at := m.clicks.lines[line].left
		if e.X >= m.clicks.split {
			at = m.clicks.lines[line].right
		}
		if at < 0 || at >= len(m.items()) {
			return nil
		}
		m.searching = false
		if at == top.cursor {
			return m.screenKey("enter")
		}
		top.cursor = at
	}
	return nil
}

type submitted struct {
	err  error
	next Effect // what comes after, as the switch list after an agent
}

// launchFailed reports an error of something that ran on its own, leaving the
// screen and any open form as they are.
type launchFailed struct{ err error }

// edited brings back a long field written in the editor.
type edited struct {
	field int
	text  string
	err   error
}

func (m *Model) Init() tea.Cmd { return tea.Batch(tick(), listen()) }

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	model, cmd := m.update(msg)
	switch msg.(type) {
	case submitted, edited:
		// Programs run in the terminal, such as agents and the editor, turn
		// the mouse off; it comes back with Rock Candy.
		if m.mouse {
			cmd = tea.Batch(cmd, tea.EnableMouseCellMotion)
		}
	}
	return model, cmd
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.MouseMsg:
		return m, m.click(tea.MouseEvent(msg))
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		for _, a := range m.areas {
			a.SetWidth(areaWidth(m.width))
		}
	case edited:
		if m.err = msg.err; m.err == nil && m.areas[msg.field] != nil {
			m.areas[msg.field].SetValue(strings.TrimRight(msg.text, "\n"))
		}
	case submitted:
		if m.err = msg.err; m.err == nil {
			form := m.form
			m.form = nil
			m.refresh()
			if msg.next != nil {
				return m, msg.next(m)
			}
			if form != nil && form.Done != nil {
				return m, form.Done(m)
			}
		}
	case launchFailed:
		m.err = msg.err
	case tickMsg: // drawing again shows the agents' states
		return m, tick()
	case sessionsChanged:
		m.refresh()
		return m, listen()
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			if m.quitting { // a second ctrl+c does not ask
				agents.CloseAll()
				return m, tea.Quit
			}
			m.form = nil
			return m, m.quit()
		}
		m.err = nil
		if m.form != nil {
			return m, m.formKey(msg)
		}
		if msg.String() == switchKey && !m.quitting && m.moving == nil {
			if m.screen.Title != "Switch agent" {
				return m, switchAgents("")(m)
			}
		}
		if m.searching {
			return m, m.searchKey(msg)
		}
		if m.moving != nil {
			return m, m.moveKey(msg.String())
		}
		if m.keys { // any key closes the list of keys
			m.keys = false
			if k := msg.String(); k == "?" || k == "esc" || k == "q" {
				return m, nil
			}
		}
		return m, m.screenKey(msg.String())
	default:
		if m.form != nil && len(m.inputs) > 0 {
			if a := m.areas[m.focused]; a != nil {
				var cmd tea.Cmd
				*a, cmd = a.Update(msg)
				return m, cmd
			}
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
		if m.screen.Text != "" {
			return nil // a text keeps what was searched, and n goes to the next
		}
		if slices.ContainsFunc(m.items(), func(i Item) bool { return i.Toggle != nil }) {
			return nil // in lists to choose from, enter keeps the filter to choose with
		}
		return m.screenKey("enter")
	}
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(msg)
	top.filter, top.cursor = m.search.Value(), 0
	if m.screen.Text != "" {
		m.findNext(0)
	}
	return cmd
}

// findNext moves a text to the first line, from the given one on, that has
// what was searched, coming back to the top after the last.
func (m *Model) findNext(from int) {
	top := &m.stack[len(m.stack)-1]
	lines := m.textLines()
	for i := range lines {
		at := (from + i) % len(lines)
		if top.filter != "" && strings.Contains(strings.ToLower(ansi.Strip(lines[at])), strings.ToLower(top.filter)) {
			top.match, top.cursor = at, min(at, m.lastTop())
			return
		}
	}
}

// lastTop is the furthest a text scrolls: its last line at the bottom.
func (m *Model) lastTop() int {
	return max(len(m.textLines())-max(m.textRoom, 1), 0)
}

// matches counts the lines of a text that have what was searched.
func (m *Model) matches() int {
	filter := strings.ToLower(m.stack[len(m.stack)-1].filter)
	n := 0
	for _, l := range m.textLines() {
		if filter != "" && strings.Contains(strings.ToLower(ansi.Strip(l)), filter) {
			n++
		}
	}
	return n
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
	case "n":
		if m.screen.Text != "" && top.filter != "" {
			m.findNext(top.match + 1)
			return nil
		}
	case "/":
		{
			m.searching = true
			m.search = textinput.New()
			m.search.Prompt = "/ "
			m.search.SetValue(top.filter)
			return m.search.Focus()
		}
	case "?":
		m.keys = true
	case "tab":
		m.jump(1)
	case "shift+tab":
		m.jump(-1)
	case "left":
		m.column(true)
	case "right":
		m.column(false)
	case "q":
		return m.quit()
	case "esc":
		m.back()
	case "up", "k":
		top.cursor = max(top.cursor-1, 0)
	case "down", "j":
		last := len(items) - 1
		if m.screen.Text != "" {
			last = m.lastTop()
		}
		top.cursor = max(min(top.cursor+1, last), 0)
	case "pgdown", " ":
		if m.screen.Text != "" {
			top.cursor = min(top.cursor+m.height/2, m.lastTop())
		} else if key == " " && len(items) > 0 {
			effect = items[top.cursor].Toggle
		}
	case "pgup":
		top.cursor = max(top.cursor-m.height/2, 0)
	case "enter":
		if m.screen.Text != "" {
			effect = m.screen.Run
		} else if len(items) > 0 {
			effect = items[top.cursor].Enter
		}
	case "m":
		if len(items) > 0 && m.screen.Text == "" {
			if sec, _ := m.sectionAt(top.cursor); sec.Reorder != nil && top.filter == "" {
				m.moving = ids(sec.Items)
				return nil
			}
		}
	case "v":
		if len(items) > 0 {
			effect = items[top.cursor].Preview
		}
	case "d":
		if len(items) > 0 {
			effect = items[top.cursor].Remove
		}
	}
	// A key the selected item does not use goes to the screen's actions.
	if effect == nil && len(items) > 0 && m.screen.Text == "" {
		for _, a := range items[top.cursor].Keys {
			if a.Key == key {
				effect = a.Do
			}
		}
	}
	if effect == nil {
		if a, ok := m.action(key); ok {
			effect = a.Do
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
	if a := m.areas[m.focused]; a != nil {
		switch msg.String() {
		case "esc", "tab", "shift+tab", "ctrl+s":
		case "ctrl+e":
			return m.editArea(m.focused)
		default: // enter and the arrows work inside the text
			var cmd tea.Cmd
			*a, cmd = a.Update(msg)
			return cmd
		}
	}
	switch msg.String() {
	case "esc":
		m.form, m.quitting = nil, false
		return nil
	case "ctrl+s":
		return m.submit()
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
		if a := m.areas[i]; a != nil {
			values[i] = strings.TrimSpace(a.Value())
		}
	}
	if form.Terminal != nil && form.Terminal(values) {
		return execute(func(in io.Reader, out io.Writer) error { return form.Submit(values, in, out) })
	}
	err := form.Submit(values, strings.NewReader(""), io.Discard)
	return func() tea.Msg { return submitted{err: err} }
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
	for _, a := range m.areas {
		a.Blur()
	}
	if a := m.areas[m.focused]; a != nil {
		return a.Focus()
	}
	return m.inputs[m.focused].Focus()
}

// newArea makes a long field, filled with its initial value.
func newArea(values []string, i, width int) *textarea.Model {
	a := textarea.New()
	a.ShowLineNumbers = false
	a.Prompt = ""
	a.CharLimit = 0
	a.MaxHeight = 0
	a.SetWidth(areaWidth(width))
	a.SetHeight(6)
	a.FocusedStyle.CursorLine = lipgloss.NewStyle()
	a.Cursor.Style = keyStyle
	if i < len(values) {
		a.SetValue(values[i])
	}
	return &a
}

func areaWidth(width int) int {
	if width <= 0 {
		width = 120
	}
	return min(width, 100) - 4
}

// editArea writes the field to a file, opens it in the editor and brings the
// text back when the editor closes.
func (m *Model) editArea(i int) tea.Cmd {
	file, err := os.CreateTemp("", "rock-candy-*.md")
	if err != nil {
		m.err = err
		return nil
	}
	path := file.Name()
	_, err = file.WriteString(m.areas[i].Value())
	if cerr := file.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		m.err = err
		return nil
	}
	job := &terminalJob{run: func(in io.Reader, out io.Writer) error { return edit(in, out, path) }}
	return tea.Exec(job, func(err error) tea.Msg {
		defer os.Remove(path)
		if err != nil {
			return edited{field: i, err: err}
		}
		data, err := os.ReadFile(path)
		return edited{field: i, text: string(data), err: err}
	})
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
	top.title = screen.Title
	limit := len(m.items())
	if screen.Text != "" {
		limit = m.lastTop() + 1
	}
	top.cursor = max(min(top.cursor, limit-1), 0)
}

// textLines breaks the text to the window's width.
func (m *Model) textLines() []string {
	text := m.screen.Text
	if m.width > 0 {
		text = lipgloss.NewStyle().Width(max(m.width-2, 20)).Render(text)
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight("  "+line, " ")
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
// Side sections come last, so the cursor starts on the main ones.
func (m *Model) sections() []Section {
	all := slices.Clone(m.screen.Sections)
	slices.SortStableFunc(all, func(a, b Section) int {
		return cmp.Compare(boolInt(a.Side), boolInt(b.Side))
	})
	filter := strings.ToLower(m.stack[len(m.stack)-1].filter)
	if filter == "" {
		return all
	}
	var out []Section
	for _, s := range all {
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
			out = append(out, Section{Title: s.Title, Items: items, Side: s.Side, Max: s.Max})
		}
	}
	if len(out) == 0 {
		out = []Section{{Title: "No matches", Empty: "esc clears the search"}}
	}
	return out
}

// action finds a screen action by its key, main or not.
func (m *Model) action(key string) (Action, bool) {
	all := m.screen.Actions
	for _, g := range m.screen.More {
		all = append(all, g.Actions...)
	}
	for _, a := range all {
		if a.Key == key {
			return a, true
		}
	}
	return Action{}, false
}

// column moves the cursor to the first item of the side (left) or main
// (right) column.
func (m *Model) column(side bool) {
	n := 0
	for _, s := range m.sections() {
		if s.Side == side && len(s.Items) > 0 {
			m.stack[len(m.stack)-1].cursor = n
			return
		}
		n += len(s.Items)
	}
}

// jump moves the cursor to the first item of the next or previous section.
func (m *Model) jump(step int) {
	var starts []int
	n := 0
	for _, s := range m.sections() {
		if len(s.Items) > 0 {
			starts = append(starts, n)
		}
		n += len(s.Items)
	}
	if len(starts) < 2 || m.screen.Text != "" {
		return
	}
	top := &m.stack[len(m.stack)-1]
	current := 0
	for i, start := range starts {
		if top.cursor >= start {
			current = i
		}
	}
	top.cursor = starts[(current+step+len(starts))%len(starts)]
}

func (m *Model) items() []Item {
	var all []Item
	for _, s := range m.sections() {
		all = append(all, s.Items...)
	}
	return all
}

// terminalJob lends the real terminal to a function.
type terminalJob struct {
	run func(io.Reader, io.Writer) error
	in  io.Reader
	out io.Writer
}

func (j *terminalJob) Run() error            { return j.run(j.in, j.out) }
func (j *terminalJob) SetStdin(r io.Reader)  { j.in = unwrapped(r) }
func (j *terminalJob) SetStdout(w io.Writer) { j.out = w }
func (j *terminalJob) SetStderr(io.Writer)   {}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// sectionAt finds the section of an item, and where its items start.
func (m *Model) sectionAt(index int) (Section, int) {
	n := 0
	for _, sec := range m.sections() {
		if index < n+len(sec.Items) {
			return sec, n
		}
		n += len(sec.Items)
	}
	return Section{}, n
}

func ids(items []Item) []string {
	var list []string
	for _, i := range items {
		list = append(list, i.ID)
	}
	return list
}

// moveKey moves the selected item in its list, recording each step; esc
// puts the list back as it was.
func (m *Model) moveKey(key string) tea.Cmd {
	top := &m.stack[len(m.stack)-1]
	sec, start := m.sectionAt(top.cursor)
	at := top.cursor - start
	order := ids(sec.Items)
	switch key {
	case "up", "k", "down", "j":
		to := at - 1
		if key == "down" || key == "j" {
			to = at + 1
		}
		if to < 0 || to >= len(order) || sec.Reorder == nil {
			return nil
		}
		order[at], order[to] = order[to], order[at]
		if m.err = sec.Reorder(order); m.err == nil {
			top.cursor += to - at
			m.refresh()
		}
	case "esc":
		if sec.Reorder != nil {
			moved := order[at]
			m.err = sec.Reorder(m.moving)
			top.cursor = start + slices.Index(m.moving, moved)
			m.refresh()
		}
		m.moving = nil
	case "enter", "m", "q":
		m.moving = nil
	}
	return nil
}
