package store

import (
	"slices"
	"testing"
)

func TestOrder(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	if ids, err := s.Order("tasks:one"); err != nil || ids != nil {
		t.Fatalf("never moved: %v %v", ids, err)
	}
	must(t, s.SetOrder("tasks:one", []string{"b", "a"}))
	must(t, s.SetOrder("projects:", []string{"x"}))
	if ids, _ := s.Order("tasks:one"); !slices.Equal(ids, []string{"b", "a"}) {
		t.Errorf("order = %v", ids)
	}
}
