package main

import (
	"strings"
	"testing"

	"github.com/rock-candy-labs/rock-candy/internal/store"
	"github.com/rock-candy-labs/rock-candy/internal/tui"
)

func TestTheme(t *testing.T) {
	s := &store.Store{Root: t.TempDir()}
	do := func(args ...string) (string, error) {
		var out strings.Builder
		err := run(s, append([]string{"theme"}, args...), strings.NewReader(""), &out)
		return out.String(), err
	}
	list, err := do()
	if err != nil || !strings.Contains(list, "* candy") || !strings.Contains(list, "ocean") || !strings.Contains(list, "borders of the other panels") {
		t.Fatalf("list:\n%s %v", list, err)
	}
	if _, err := do("ocean"); err != nil {
		t.Fatal(err)
	}
	if _, err := do("accent", "#7aa2f7", "dark"); err != nil {
		t.Fatal(err)
	}
	if _, err := do("accent", "33", "light"); err != nil {
		t.Fatal(err)
	}
	name, colors, _ := s.Theme()
	if name != "ocean" || colors["accent"] != (store.Color{Light: "33", Dark: "#7aa2f7"}) {
		t.Errorf("theme = %s %+v", name, colors)
	}
	if list, _ := do(); !strings.Contains(list, "* ocean") || !strings.Contains(list, "changed: light 33, dark #7aa2f7") {
		t.Errorf("list:\n%s", list)
	}
	for _, bad := range [][]string{{"pink"}, {"accent", "300"}, {"accent", "blue"}, {"border", "33"}, {"accent", "33", "dim"}} {
		if _, err := do(bad...); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	// A color saved with the name it had up to v0.1.0 still counts.
	if err := s.SetColor("yellow", store.Color{Light: "20", Dark: "21"}); err != nil {
		t.Fatal(err)
	}
	if _, err := do("waiting", "22", "dark"); err != nil {
		t.Fatal(err)
	}
	if _, err := do("orange", "30"); err != nil {
		t.Fatal(err)
	}
	if list, _ := do(); !strings.Contains(list, "changed: light 20, dark 22") || !strings.Contains(list, "changed: light 30, dark 30") {
		t.Errorf("old names:\n%s", list)
	}
	if _, err := do("candy"); err != nil {
		t.Fatal(err)
	}
	if _, colors, _ := s.Theme(); len(colors) != 0 {
		t.Errorf("a new theme kept the changed colors: %+v", colors)
	}
	if err := tui.UseTheme(s); err != nil {
		t.Fatal(err)
	}
}
