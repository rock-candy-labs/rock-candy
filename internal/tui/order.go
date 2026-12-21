package tui

import (
	"slices"

	"github.com/rock-candy-labs/rock-candy/internal/store"
)

// ordered puts a list in the order the person chose. What was never moved,
// such as a new task, comes first, in the list's own order.
func ordered(items []Item, order []string) []Item {
	var fresh, placed []Item
	for _, item := range items {
		if slices.Contains(order, item.ID) {
			placed = append(placed, item)
		} else {
			fresh = append(fresh, item)
		}
	}
	slices.SortStableFunc(placed, func(a, b Item) int { return slices.Index(order, a.ID) - slices.Index(order, b.ID) })
	return append(fresh, placed...)
}

// orderedSection gives a section the order saved for its list, and lets m
// change it.
func orderedSection(s *store.Store, list string, sec Section) Section {
	order, err := s.Order(list)
	if err == nil {
		sec.Items = ordered(sec.Items, order)
	}
	sec.Reorder = func(ids []string) error { return s.SetOrder(list, ids) }
	return sec
}

// runningOrder is the order of the open agents, which close with Rock Candy.
var runningOrder []string
