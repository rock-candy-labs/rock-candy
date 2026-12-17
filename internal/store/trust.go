package store

import "slices"

// Trust tells whether agents may open Rock Candy folders without asking, and
// whether the person has answered at all. It is set per machine.
func (s *Store) Trust() (allowed, answered bool, err error) {
	l, err := s.local()
	if err != nil || l.Trust == nil {
		return false, false, err
	}
	return *l.Trust, true, nil
}

func (s *Store) SetTrust(allowed bool) error {
	return s.updateLocal(func(l *local) { l.Trust = &allowed })
}

// Trusted lists the folders written to an agent's settings.
func (s *Store) Trusted(agent string) ([]string, error) {
	l, err := s.local()
	return l.Trusted[agent], err
}

// SetTrusted records the folders written to an agent's settings.
func (s *Store) SetTrusted(agent string, folders []string) error {
	return s.updateLocal(func(l *local) {
		if len(folders) == 0 {
			delete(l.Trusted, agent)
			return
		}
		if l.Trusted == nil {
			l.Trusted = map[string][]string{}
		}
		l.Trusted[agent] = slices.Compact(slices.Sorted(slices.Values(folders)))
	})
}
