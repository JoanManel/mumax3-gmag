package gpucontrol

import (
	"fmt"
	"math"
	"path/filepath"
	"sync"
)

// DurableStatus deliberately blocks eligibility and drain acknowledgements when
// persistence is unavailable. The embedded Status is the last committed state,
// not evidence of physical availability.
type DurableStatus struct {
	Status
	Healthy bool
}

func (s DurableStatus) Eligible() bool { return s.Healthy && s.Status.Eligible() }
func (s DurableStatus) Drained() bool  { return s.Healthy && s.Status.Drained() }

// DurableManager serializes local transactions, including journal synchronization.
// Network I/O and simulator execution remain outside the manager. Not wired to
// the server; inventory and external observations are supplied by the caller.
type DurableManager struct {
	mu       sync.Mutex
	core     *Manager
	journal  *journal
	revision uint64
	fault    error
	closed   bool
}

func persistenceError(err error) error { return fmt.Errorf("%w: %v", ErrPersistence, err) }

// Initialize creates a new journal explicitly. It never replaces existing state.
func Initialize(path string, inventory []Identity) (*DurableManager, error) {
	core, err := New(inventory)
	if err != nil {
		return nil, err
	}
	j, err := acquireJournal(path, true)
	if err != nil {
		return nil, persistenceError(err)
	}
	m := &DurableManager{core: core, journal: j}
	if err = m.commit(core); err == nil {
		err = syncDirectory(filepath.Dir(path))
	}
	if err != nil {
		_ = j.close(false)
		return nil, persistenceError(err)
	}
	return m, nil
}

// Open restores a cleanly closed journal. An abandoned lock requires explicit
// investigation. Any unfinished operation becomes uncertain, never resumed.
// Inventory changes are rejected pending an explicit migration contract.
func Open(path string, inventory []Identity) (*DurableManager, error) {
	core, err := New(inventory)
	if err != nil {
		return nil, err
	}
	j, err := acquireJournal(path, false)
	if err != nil {
		return nil, persistenceError(err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = j.close(false)
		}
	}()
	s, err := j.read()
	if err != nil {
		return nil, persistenceError(err)
	}
	if len(s.Devices) != len(core.devices) {
		return nil, ErrIdentity
	}
	for _, d := range s.Devices {
		id, exists := core.devices[d.Identity.UUID]
		if !exists || id.Identity != d.Identity {
			return nil, ErrIdentity
		}
		if d.Activity != Idle {
			d.Uncertain = true
			if d.Diagnostic == "" {
				d.Diagnostic = "unfinished operation at restart"
			}
		}
		core.devices[d.Identity.UUID] = d
	}
	core.sequence = s.Sequence
	m := &DurableManager{core: core, journal: j, revision: s.Revision}
	if err := m.commit(core); err != nil {
		return nil, err
	}
	ok = true
	return m, nil
}

func (m *DurableManager) commit(candidate *Manager) error {
	if m.revision == math.MaxUint64 {
		m.fault = ErrPersistence
		return m.fault
	}
	s := journalState{Version: 1, Revision: m.revision + 1, Sequence: candidate.sequence, Devices: candidate.Snapshot()}
	if err := m.journal.append(s); err != nil {
		m.fault = persistenceError(err)
		return m.fault
	}
	m.revision = s.Revision
	m.core = candidate
	return nil
}

func (m *DurableManager) apply(change func(*Manager) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.fault != nil {
		return ErrPersistence
	}
	// Clone the existing pure state machine, then publish only after fsync.
	candidate := &Manager{sequence: m.core.sequence, devices: make(map[string]Status, len(m.core.devices))}
	for k, v := range m.core.devices {
		candidate.devices[k] = v
	}
	if err := change(candidate); err != nil {
		return err
	}
	return m.commit(candidate)
}

func (m *DurableManager) Snapshot() []DurableStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	states := m.core.Snapshot()
	result := make([]DurableStatus, 0, len(states))
	for _, s := range states {
		result = append(result, DurableStatus{Status: s, Healthy: !m.closed && m.fault == nil})
	}
	return result
}

func (m *DurableManager) SetEnabled(uuid string, enabled bool) error {
	return m.apply(func(c *Manager) error { return c.SetEnabled(uuid, enabled) })
}
func (m *DurableManager) DrainAll() error {
	return m.apply(func(c *Manager) error { c.DrainAll(); return nil })
}
func (m *DurableManager) BeginClaim(uuid, peer string) (Token, error) {
	var token Token
	err := m.apply(func(c *Manager) error {
		var err error
		token, err = c.BeginClaim(uuid, peer)
		return err
	})
	if err != nil {
		return Token{}, err
	}
	return token, nil
}
func (m *DurableManager) ResolveClaim(t Token, outcome Outcome, id string) error {
	return m.apply(func(c *Manager) error { return c.ResolveClaim(t, outcome, id) })
}
func (m *DurableManager) Start(t Token) error {
	return m.apply(func(c *Manager) error { return c.Start(t) })
}
func (m *DurableManager) Finish(t Token) error {
	return m.apply(func(c *Manager) error { return c.Finish(t) })
}
func (m *DurableManager) Complete(t Token) error {
	return m.apply(func(c *Manager) error { return c.Complete(t) })
}
func (m *DurableManager) MarkUncertain(t Token, diagnostic string) error {
	return m.apply(func(c *Manager) error { return c.MarkUncertain(t, diagnostic) })
}

func (m *DurableManager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrPersistence
	}
	m.closed = true
	if err := m.journal.close(m.fault == nil); err != nil {
		return persistenceError(err)
	}
	return m.fault
}
