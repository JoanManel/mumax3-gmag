package gpucontrol

// newWithManaged selects a fixed subset of the inventory. Managed devices
// begin with an external veto, independently of manual permission. This
// constructor is intentionally internal until durable initialization is wired.
func newWithManaged(inventory []Identity, managed []string) (*Manager, error) {
	m, err := New(inventory)
	if err != nil {
		return nil, err
	}
	for _, uuid := range managed {
		s, ok := m.devices[uuid]
		if !ok || s.managed {
			return nil, ErrIdentity
		}
		s.managed = true
		m.devices[uuid] = s
	}
	return m, nil
}

// setExternalPermission is an internal state transformation, not an API or a
// durable receipt. It must eventually be called through the durable manager.
// A previously admitted operation retains its token and can finish normally.
func (m *Manager) setExternalPermission(uuid string, allowed bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.devices[uuid]
	if !ok {
		return ErrIdentity
	}
	if !s.managed {
		return ErrBlocked
	}
	s.externalAllowed = allowed
	m.devices[uuid] = s
	return nil
}

// externalDrained is only logical quiescence. It is not a physical release
// certificate, and a durable caller must also check authority health.
func (s Status) externalDrained() bool {
	return s.managed && !s.externalAllowed && s.Activity == Idle && !s.Uncertain && s.Token == (Token{})
}
