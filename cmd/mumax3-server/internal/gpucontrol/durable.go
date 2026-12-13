package gpucontrol

import (
	"errors"
	"fmt"
	"math"
	"sync"

	"github.com/mumax/3/cmd/mumax3-server/internal/continuity"
)

// DurableStatus deliberately blocks eligibility and drain acknowledgements when
// persistence is unavailable. The embedded Status is the last committed state,
// not evidence of physical availability.
type DurableStatus struct {
	Status
	Healthy          bool
	RecoveryRequired bool
	quiescing        bool
}

func (s DurableStatus) Eligible() bool        { return s.Healthy && !s.quiescing && s.Status.Eligible() }
func (s DurableStatus) Drained() bool         { return s.Healthy && s.Status.Drained() }
func (s DurableStatus) externalDrained() bool { return s.Healthy && s.Status.externalDrained() }

// DurableManager serializes local transactions, including SQLite commits.
// Network I/O and simulator execution remain outside the manager. Not wired to
// the server; inventory and external observations are supplied by the caller.
type DurableManager struct {
	mu              sync.Mutex
	core            *Manager
	store           *sqliteStore
	revision        int64
	controlRevision int64
	recovery        bool
	fault           error
	closed          bool
	quiescing       bool
	// Immutable after runtime construction. Private historical test constructors
	// do not expose an operator control plane.
	manualReadOnly  bool
	configGuard     func() error
	configMismatch  bool
}

func persistenceError(err error) error { return fmt.Errorf("%w: %v", ErrPersistence, err) }

// Initialize explicitly creates a new database; existing state is never replaced.
func Initialize(path string, inventory []Identity) (*DurableManager, error) {
	return initializeWithMode(path, inventory, nil)
}

// initializeWithMode is private: no runtime configuration or external API may
// select managed devices until the receipt and recovery protocol is ready.
func initializeWithMode(path string, inventory []Identity, managed []string) (*DurableManager, error) {
	return initializeMode(path, inventory, managed, nil, "")
}

func initializeEnrolled(path string, inventory []Identity, spec enrollmentSpec) (*DurableManager, error) {
	e, err := validateEnrollment(spec, inventory)
	if err != nil {
		return nil, err
	}
	return initializeMode(path, inventory, e.devices, e, "")
}
func initializeProtected(path, marker string, inventory []Identity, spec enrollmentSpec) (*DurableManager, error) {
	if marker == "" {
		return nil, ErrIdentity
	}
	e, err := validateEnrollment(spec, inventory)
	if err != nil {
		return nil, err
	}
	return initializeMode(path, inventory, e.devices, e, marker)
}
func initializeMode(path string, inventory []Identity, managed []string, e *effectiveEnrollment, marker string) (*DurableManager, error) {
	core, err := newWithManaged(inventory, managed)
	if err != nil {
		return nil, err
	}
	if e != nil && e.nativeEnabled != nil {
		for _, uuid := range e.nativeEnabled {
			if err := core.SetEnabled(uuid, true); err != nil {
				return nil, err
			}
		}
	}
	version := schemaVersion(managed)
	if e != nil {
		version = 4
	}
	if marker != "" {
		version = 5
	}
	store, err := acquireStore(path, true, version)
	if err != nil {
		return nil, persistenceError(err)
	}
	store.enrollment = e
	if version == 5 {
		store.witness, err = continuity.Bind(path, marker)
		if err != nil {
			_ = store.close()
			return nil, persistenceError(err)
		}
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
	return openWithMode(path, inventory, nil)
}

// openWithMode requires the same managed subset as durable initialization.
// Public Open intentionally accepts only legacy, unmanaged schema v1.
func openWithMode(path string, inventory []Identity, managed []string) (*DurableManager, error) {
	return openMode(path, inventory, managed, nil, "")
}
func openEnrolled(path string, inventory []Identity, spec enrollmentSpec) (*DurableManager, error) {
	e, err := validateEnrollment(spec, inventory)
	if err != nil {
		return nil, err
	}
	return openMode(path, inventory, e.devices, e, "")
}
func openProtected(path, marker string, inventory []Identity, spec enrollmentSpec) (*DurableManager, error) {
	if marker == "" {
		return nil, ErrIdentity
	}
	e, err := validateEnrollment(spec, inventory)
	if err != nil {
		return nil, err
	}
	return openMode(path, inventory, e.devices, e, marker)
}
func openMode(path string, inventory []Identity, managed []string, e *effectiveEnrollment, marker string) (*DurableManager, error) {
	core, err := newWithManaged(inventory, managed)
	if err != nil {
		return nil, err
	}
	version := schemaVersion(managed)
	if e != nil {
		version = 4
	}
	if marker != "" {
		version = 5
	}
	store, err := acquireStore(path, false, version)
	if err != nil {
		return nil, persistenceError(err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = store.close()
		}
	}()
	store.enrollment = e
	if version == 5 {
		store.witness, err = continuity.Bind(path, marker)
		if err != nil {
			return nil, persistenceError(err)
		}
	}
	s, err := store.read()
	if err != nil {
		return nil, persistenceError(err)
	}
	if len(s.devices) != len(core.devices) {
		return nil, ErrIdentity
	}
	seen := map[string]bool{}
	native := map[string]bool{}
	if e != nil {
		for _, uuid := range e.nativeEnabled {
			native[uuid] = true
		}
	}
	for _, d := range s.devices {
		if e != nil && e.nativeEnabled != nil && d.Enabled != native[d.Identity.UUID] {
			return nil, ErrIdentity
		}
		id, exists := core.devices[d.Identity.UUID]
		if !exists || seen[d.Identity.UUID] || id.Identity != d.Identity || id.managed != d.managed {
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
	if version == 5 {
		if err = store.startEpoch(s); err != nil {
			return nil, persistenceError(err)
		}
	}
	m := &DurableManager{core: core, store: store, revision: s.revision, controlRevision: s.controlRevision, recovery: s.dirty || s.recovery}
	if err = m.commit(core); err != nil {
		return nil, err
	}
	ok = true
	return m, nil
}

func (m *DurableManager) commit(candidate *Manager) error {
	return m.commitWithReceipt(candidate, nil)
}

func (m *DurableManager) commitWithReceipt(candidate *Manager, receipt *externalReceipt) error {
	nextControl := m.controlRevision
	if m.store.version >= 3 && (receipt != nil || permissionChanged(m.core, candidate)) {
		if nextControl == math.MaxInt64 {
			m.fault = ErrPersistence
			return m.fault
		}
		nextControl++
	}
	if receipt != nil && (m.store.version < 3 || receipt.Before != m.controlRevision || receipt.After != nextControl) {
		return ErrState
	}
	recovery := m.recovery || (m.store.version >= 4 && nextControl == math.MaxInt64)
	if err := m.store.save(candidate, m.revision, true, recovery, m.controlRevision, nextControl, receipt); err != nil {
		m.fault = persistenceError(err)
		return m.fault
	}
	m.revision++
	m.controlRevision = nextControl
	m.recovery = recovery
	m.core = candidate
	return nil
}

func (m *DurableManager) apply(change func(*Manager) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applyLocked(change)
}

func (m *DurableManager) checkContinuityLocked() error {
	if m.closed || m.fault != nil {
		return ErrPersistence
	}
	if err := m.store.verifyRunning(); err != nil {
		m.fault = persistenceError(err)
		return m.fault
	}
	return nil
}
// checkConfigLocked fences new effects without invalidating accepted tokens.
// A mismatch cannot produce a clean checkpoint; accepted work may still finish.
func (m *DurableManager) checkConfigLocked() error {
	if m.configMismatch {
		return ErrBlocked
	}
	if m.configGuard != nil && m.configGuard() != nil {
		m.configMismatch = true
		m.quiescing = true
		return ErrBlocked
	}
	return nil
}

// ManualReadOnly reports the immutable runtime allocation policy.
func (m *DurableManager) ManualReadOnly() bool { return m.manualReadOnly }

func (m *DurableManager) applyLocked(change func(*Manager) error) error {
	if err := m.checkContinuityLocked(); err != nil {
		return err
	}
	if m.recovery {
		return ErrBlocked
	}
	// Clone the existing state machine, then publish only after commit.
	candidate := m.cloneCore()
	if err := change(candidate); err != nil {
		return err
	}
	return m.commit(candidate)
}

// Caller holds the durable manager lock.
func (m *DurableManager) cloneCore() *Manager {
	candidate := &Manager{sequence: m.core.sequence, devices: make(map[string]Status, len(m.core.devices))}
	for k, v := range m.core.devices {
		candidate.devices[k] = v
	}
	return candidate
}

func (m *DurableManager) Snapshot() []DurableStatus {
	_, states := m.View()
	return states
}

// View returns revision and states from the same locked snapshot.
func (m *DurableManager) View() (int64, []DurableStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revision, m.snapshotLocked()
}

// controlView is a coherent internal observation, not an external API.
func (m *DurableManager) controlView() (string, int64, []DurableStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.store.storeID, m.controlRevision, m.snapshotLocked()
}

func (m *DurableManager) snapshotLocked() []DurableStatus {
	if !m.closed && m.fault == nil {
		_ = m.checkContinuityLocked()
	}
	states := m.core.Snapshot()
	result := make([]DurableStatus, 0, len(states))
	for _, s := range states {
		result = append(result, DurableStatus{Status: s, Healthy: !m.closed && m.fault == nil && !m.recovery, RecoveryRequired: m.recovery, quiescing: m.quiescing})
	}
	return result
}

func (m *DurableManager) SetEnabled(uuid string, enabled bool) error {
	return m.apply(func(c *Manager) error {
		if m.manualReadOnly || m.quiescing {
			return ErrBlocked
		}
		return c.SetEnabled(uuid, enabled)
	})
}

func (m *DurableManager) DrainAll() error {
	return m.apply(func(c *Manager) error {
		if m.manualReadOnly || m.quiescing {
			return ErrBlocked
		}
		c.DrainAll()
		return nil
	})
}
func (m *DurableManager) BeginClaim(uuid, peer string) (Token, error) {
	var token Token
	err := m.apply(func(c *Manager) error {
		if m.quiescing {
			return ErrBlocked
		}
		if err := m.checkConfigLocked(); err != nil {
			return err
		}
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

// Quiesce closes new admissions and control mutations for the protected
// runtime epoch. This is not a manual or external permission change. Accepted
// tokens retain the existing completion path; no claim can pass the returned
// barrier. The durable running witness covers a crash before clean close.
// The caller must stop listeners and join the worker loop before Close.
func (m *DurableManager) Quiesce() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.store.version != 5 {
		return ErrBlocked
	}
	m.quiescing = true
	return m.checkContinuityLocked()
}

func (m *DurableManager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrPersistence
	}
	m.closed = true
	if m.store.version == 5 && m.fault == nil {
		if m.recovery || m.configMismatch {
			m.fault = ErrBlocked
		}
		for _, d := range m.core.Snapshot() {
			if d.Activity != Idle || d.Uncertain || d.Token != (Token{}) {
				m.fault = ErrBlocked
				break
			}
		}
	}
	if m.fault == nil {
		if err := m.store.save(m.core, m.revision, false, m.recovery, m.controlRevision, m.controlRevision, nil); err != nil {
			m.fault = persistenceError(err)
		}
	}
	if err := m.store.close(); err != nil {
		return persistenceError(err)
	}
	return m.fault
}

var ErrRevision = errors.New("stale GPU state revision")

// PermissionAt compares and commits under one authority lock.
func (m *DurableManager) PermissionAt(revision int64, uuid string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.manualReadOnly || m.quiescing {
		return ErrBlocked
	}
	if m.revision != revision {
		return ErrRevision
	}
	return m.applyLocked(func(c *Manager) error { return c.SetEnabled(uuid, enabled) })
}
func (m *DurableManager) DrainAt(revision int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.manualReadOnly || m.quiescing {
		return ErrBlocked
	}
	if m.revision != revision {
		return ErrRevision
	}
	return m.applyLocked(func(c *Manager) error { c.DrainAll(); return nil })
}
