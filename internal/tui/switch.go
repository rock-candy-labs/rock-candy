package tui

import (
	"fmt"
	"slices"

	"github.com/GuilhermeCaruso/rock-candy/internal/session"
	"github.com/GuilhermeCaruso/rock-candy/internal/store"
	tea "github.com/charmbracelet/bubbletea"
)

// shown holds the keys of the agents shown, most recent first, so the switch
// list offers the one before.
var shown []string

func showing(key string) {
	shown = slices.Insert(slices.DeleteFunc(shown, func(k string) bool { return k == key }), 0, key)
}

// Switch lists the open agents to go to one, with a number or enter. It opens
// with the switch key, inside an agent or anywhere in Rock Candy. from is the
// agent the person left, if any.
func Switch(from string) View {
	return func(s *store.Store) (Screen, error) {
		screen := Screen{
			Title:    "Switch agent",
			Subtitle: "Enter or a number opens it. Esc goes to Rock Candy.",
		}
		var items []Item
		var jump []Action
		for i, it := range runningItems(s) {
			n := fmt.Sprint(i + 1)
			key := it.Session
			open := func(m *Model) tea.Cmd {
				m.back() // returning from the agent goes where Rock Candy was
				return openSession(key, "", nil)(m)
			}
			item := Item{ID: key, Label: n + "  " + it.Label, Session: key, Enter: open, Remove: it.Remove}
			if key == from {
				item.Detail = "where you were"
			}
			items = append(items, item)
			if i < 9 {
				jump = append(jump, Action{n, "open " + it.Label, open})
			}
		}
		screen.Sections = []Section{{Title: "Running agents", Empty: "No agent open.", Items: items}}
		screen.More = []Group{{"Go to", jump}}
		return screen, nil
	}
}

// switchAgents opens the switch list with the agent used before the one left
// selected, so enter goes back and forth between two.
func switchAgents(from string) Effect {
	return func(m *Model) tea.Cmd {
		Open(Switch(from))(m)
		items := m.items()
		for _, key := range shown {
			if key == from {
				continue
			}
			if i := slices.IndexFunc(items, func(it Item) bool { return it.Session == key }); i >= 0 {
				m.stack[len(m.stack)-1].cursor = i
				return nil
			}
		}
		if len(items) > 1 && items[0].Session == from {
			m.stack[len(m.stack)-1].cursor = 1
		}
		return nil
	}
}

// switchKey is the switch key as Bubble Tea names it.
const switchKey = session.SwitchKey
