package store

// Color is one color of the interface for light and dark terminals, as a
// 256-color code or #rrggbb. Empty keeps the theme's.
type Color struct {
	Light string `yaml:"light,omitempty"`
	Dark  string `yaml:"dark,omitempty"`
}

// Theme is the interface's theme on this machine and the colors changed in it.
func (s *Store) Theme() (name string, colors map[string]Color, err error) {
	l, err := s.local()
	return l.Theme, l.Colors, err
}

// SetTheme chooses a theme and forgets the colors changed in the last one.
func (s *Store) SetTheme(name string) error {
	return s.updateLocal(func(l *local) { l.Theme, l.Colors = name, nil })
}

// SetColor changes one color of the theme.
func (s *Store) SetColor(name string, c Color) error {
	return s.updateLocal(func(l *local) {
		if l.Colors == nil {
			l.Colors = map[string]Color{}
		}
		old := l.Colors[name]
		if c.Light == "" {
			c.Light = old.Light
		}
		if c.Dark == "" {
			c.Dark = old.Dark
		}
		l.Colors[name] = c
	})
}
