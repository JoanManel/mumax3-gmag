package gpucontrol

import (
	"errors"
	"fmt"
	"sync"
)

// DurableStatus deliberately blocks eligibility and drain acknowledgements when
// persistence is unavailable. The embedded Status is the last committed state,
// not evidence of physical availability.
type DurableStatus struct {
	Status
	Healthy          bool
	RecoveryRequired bool
	AdmissionPaused bool
}

func (s DurableStatus) Eligible() bool { return s.Healthy && !s.AdmissionPaused && s.Status.Eligible() }
func (s DurableStatus) Drained() bool  { return s.Healthy && s.Status.Drained() }

// DurableManager serializes local transactions, including SQLite commits.
// Network I/O and simulator execution remain outside the manager. Not wired to
// the server; inventory and external observations are supplied by the caller.
type DurableManager struct {
	mu       sync.Mutex
	core     *Manager
	store    *sqliteStore
	revision int64
	recovery bool
	fault    error
	closed   bool
	paused   bool
}

func persistenceError(err error) error { return fmt.Errorf("%w: %v", ErrPersistence, err) }

// Initialize explicitly creates a new database; existing state is never replaced.
func Initialize(path string, inventory []Identity) (*DurableManager, error) {
	core, err := New(inventory)
	if err != nil {
		return nil, err
	}
	store, err := acquireStore(path, true)
	if err != nil {
		return nil, persistenceError(err)
	}
	if err = store.initialize(core); err != nil {
		_ = store.close()
		return nil, persistenceError(err)
	}
	return &DurableManager{core: core, store: store}, nil
}

// Open restores the exact inventory. Outstanding operations become uncertain.
// After unclean shutdown, all effective admission and drain acknowledgements
// remain blocked until a separately designed, evidence-based recovery.
func Open(path string, inventory []Identity) (*DurableManager, error) {
	core, err := New(inventory)
	if err != nil {
		return nil, err
	}
	store, err := acquireStore(path, false)
	if err != nil {
		return nil, persistenceError(err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = store.close()
		}
	}()
	s, err := store.read()
	if err != nil {
		return nil, persistenceError(err)
	}
	if len(s.devices) != len(core.devices) {
		return nil, ErrIdentity
	}
	seen := map[string]bool{}
	for _, d := range s.devices {
		id, exists := core.devices[d.Identity.UUID]
		if !exists || seen[d.Identity.UUID] || id.Identity != d.Identity {
			return nil, ErrIdentity
		}
		seen[d.Identity.UUID] = true
		if d.Activity != Idle {
			d.Uncertain = true
			if d.Diagnostic == "" {
				d.Diagnostic = "unfinished operation at restart"
			}
		}
		core.devices[d.Identity.UUID] = d
	}
	core.sequence = s.sequence
	m := &DurableManager{core: core, store: store, revision: s.revision, recovery: s.dirty || s.recovery}
	if err = m.commit(core); err != nil {
		return nil, err
	}
	ok = true
	return m, nil
}

func (m *DurableManager) commit(candidate *Manager) error {
	if err := m.store.save(candidate, m.revision, true, m.recovery); err != nil {
		m.fault = persistenceError(err)
		return m.fault
	}
	m.revision++
	m.core = candidate
	return nil
}

func (m *DurableManager) apply(change func(*Manager) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applyLocked(change)
}

func(m *DurableManager) applyLocked(change func(*Manager)error)error{
	if m.closed || m.fault != nil {
		return ErrPersistence
	}
	if m.recovery {
		return ErrBlocked
	}
	// Clone the existing state machine, then publish only after commit.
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
	return m.snapshotLocked()
}

func(m *DurableManager) snapshotLocked()[]DurableStatus{
	states := m.core.Snapshot()
	result := make([]DurableStatus, 0, len(states))
	for _, s := range states {
		result = append(result, DurableStatus{Status: s, Healthy: !m.closed && m.fault == nil && !m.recovery, RecoveryRequired: m.recovery,AdmissionPaused:m.paused})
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
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.paused{return Token{},ErrBlocked}
	err := m.applyLocked(func(c *Manager) error {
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
	if m.fault == nil {
		if err := m.store.save(m.core, m.revision, false, m.recovery); err != nil {
			m.fault = persistenceError(err)
		}
	}
	if err := m.store.close(); err != nil {
		return persistenceError(err)
	}
	return m.fault
}

var ErrStaleRevision=errors.New("stale control revision")

type View struct{
 Revision int64
 AdmissionPaused bool
 Healthy bool
 RecoveryRequired bool
 Devices []DurableStatus
}

func(m *DurableManager) View()View{
 m.mu.Lock();defer m.mu.Unlock()
 return View{Revision:m.revision,AdmissionPaused:m.paused,Healthy:!m.closed&&m.fault==nil&&!m.recovery,RecoveryRequired:m.recovery,Devices:m.snapshotLocked()}
}

// PauseAdmission is a volatile shutdown fence. It does not change desired
// permission, interrupt active work, or assert physical GPU availability.
func(m *DurableManager) PauseAdmission(){
 m.mu.Lock();defer m.mu.Unlock()
 m.paused=true
}

func(m *DurableManager) SetEnabledAt(revision int64,uuid string,enabled bool)error{
 m.mu.Lock();defer m.mu.Unlock()
 if revision!=m.revision{return ErrStaleRevision}
 return m.applyLocked(func(c *Manager)error{return c.SetEnabled(uuid,enabled)})
}
func(m *DurableManager) DrainAllAt(revision int64)error{
 m.mu.Lock();defer m.mu.Unlock()
 if revision!=m.revision{return ErrStaleRevision}
 return m.applyLocked(func(c *Manager)error{c.DrainAll();return nil})
}
