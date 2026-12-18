package store

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
)

// The order the person chose for lists, such as a workspace's tasks, by list.
// It is synced, so every machine shows the same.
func (s *Store) orderFile() string { return filepath.Join(s.Root, "order.yaml") }

// Order is the ids of a list, in the order chosen. Empty when never moved.
func (s *Store) Order(list string) ([]string, error) {
	var all map[string][]string
	err := read(s.orderFile(), &all)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return all[list], err
}

// SetOrder records a list's order.
func (s *Store) SetOrder(list string, ids []string) error {
	var all map[string][]string
	if err := read(s.orderFile(), &all); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if all == nil {
		all = map[string][]string{}
	}
	all[list] = slices.Clone(ids)
	return write(s.orderFile(), all)
}
