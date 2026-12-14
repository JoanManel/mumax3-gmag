// Package gpucontrol is an in-memory admission state machine, not a scheduler.
package gpucontrol

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
)

var (
	ErrIdentity = errors.New("invalid or unknown GPU identity")
	ErrBlocked  = errors.New("GPU admission blocked")
	ErrToken    = errors.New("invalid or stale operation token")
	ErrState    = errors.New("invalid state transition")
)

type Activity string

const (
	Idle      Activity = "idle"
	Claiming  Activity = "claiming"
	Running   Activity = "running"
	Finishing Activity = "finishing"
)

type Outcome uint8

const (
	NoGrant Outcome = iota + 1 // successful empty reply or proven pre-send failure
	Granted
	Ambiguous
)

// Identity must come from a verified inventory. Slot is the configured server slot, not the child CUDA ordinal.
type Identity struct {
	UUID    string
	Slot int
}

// Token includes a fresh random operation identity, independent of stored sequence.
type Token struct {
	UUID        string
	Sequence    uint64
	OperationID string
}
type Status struct {
	Identity   Identity
	Enabled    bool
	Activity   Activity
	Uncertain  bool
	Token      Token
	Peer       string
	JobID      string
	Diagnostic string
	managed bool
	externalAllowed bool
}

func (s Status) Eligible() bool {
	return s.Enabled && (!s.managed || s.externalAllowed) && s.Activity == Idle && !s.Uncertain && s.Token == (Token{})
}
func (s Status) Drained() bool {
	return !s.Enabled && s.Activity == Idle && !s.Uncertain && s.Token == (Token{})
}

// Manager performs no external I/O. Do not integrate it with production claims
// until durability, identity discovery and transport handoff have been validated.
type Manager struct {
	mu       sync.Mutex
	devices  map[string]Status
	sequence uint64
}

func New(inventory []Identity) (*Manager, error) {
	m := &Manager{devices: make(map[string]Status, len(inventory))}
	slots := make(map[int]bool, len(inventory))
	for _, id := range inventory {
		if strings.TrimSpace(id.UUID) == "" || strings.TrimSpace(id.UUID) != id.UUID || id.Slot < 0 || slots[id.Slot] {
			return nil, ErrIdentity
		}
		if _, ok := m.devices[id.UUID]; ok {
			return nil, ErrIdentity
		}
		slots[id.Slot] = true
		m.devices[id.UUID] = Status{Identity: id, Activity: Idle}
	}
	return m, nil
}
func (m *Manager) Snapshot() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]Status, 0, len(m.devices))
	for _, s := range m.devices {
		result = append(result, s)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Identity.UUID < result[j].Identity.UUID })
	return result
}
func (m *Manager) SetEnabled(uuid string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.devices[uuid]
	if !ok {
		return ErrIdentity
	}
	s.Enabled = enabled
	m.devices[uuid] = s
	return nil
}
func (m *Manager) DrainAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for uuid, s := range m.devices {
		s.Enabled = false
		m.devices[uuid] = s
	}
}

// BeginClaim authorizes one attempt against one peer. No transport is invoked.
func (m *Manager) BeginClaim(uuid, peer string) (Token, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.devices[uuid]
	if !ok {
		return Token{}, ErrIdentity
	}
	if strings.TrimSpace(peer) == "" {
		return Token{}, ErrState
	}
	if !s.Eligible() || m.sequence == math.MaxUint64 {
		return Token{}, ErrBlocked
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return Token{}, err
	}
	m.sequence++
	s.Token = Token{UUID: uuid, Sequence: m.sequence, OperationID: hex.EncodeToString(random[:])}
	s.Activity = Claiming
	s.Peer = peer
	m.devices[uuid] = s
	return s.Token, nil
}

// Callbacks are private state transformations, never external I/O.
func (m *Manager) transition(token Token, change func(*Status) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.devices[token.UUID]
	if !ok || token.Sequence == 0 || s.Token != token {
		return ErrToken
	}
	if s.Uncertain {
		return ErrBlocked
	}
	if err := change(&s); err != nil {
		return err
	}
	m.devices[token.UUID] = s
	return nil
}
func clear(s *Status) {
	*s = Status{Identity: s.Identity, Enabled: s.Enabled, Activity: Idle, managed: s.managed, externalAllowed: s.externalAllowed}
}

// ResolveClaim retains an accepted ID even if admission was disabled in flight.
func (m *Manager) ResolveClaim(token Token, outcome Outcome, jobID string) error {
	return m.transition(token, func(s *Status) error {
		if s.Activity != Claiming || s.JobID != "" {
			return ErrState
		}
		switch outcome {
		case NoGrant:
			if jobID != "" {
				return ErrState
			}
			clear(s)
		case Granted:
			if strings.TrimSpace(jobID) == "" {
				return ErrState
			}
			s.JobID = jobID
		case Ambiguous:
			if jobID != "" {
				return ErrState
			}
			s.Uncertain = true
			s.Diagnostic = "claim outcome uncertain"
		default:
			return ErrState
		}
		return nil
	})
}

// Start records that an accepted job started; it does not spawn it.
func (m *Manager) Start(token Token) error {
	return m.transition(token, func(s *Status) error {
		if s.Activity != Claiming || s.JobID == "" {
			return ErrState
		}
		s.Activity = Running
		return nil
	})
}

// Finish records verified process exit; publication may still be pending.
func (m *Manager) Finish(token Token) error {
	return m.transition(token, func(s *Status) error {
		if s.Activity != Running {
			return ErrState
		}
		s.Activity = Finishing
		return nil
	})
}

// Complete requires externally verified finalization. It does not check it.
func (m *Manager) Complete(token Token) error {
	return m.transition(token, func(s *Status) error {
		if s.Activity != Finishing {
			return ErrState
		}
		clear(s)
		return nil
	})
}

// MarkUncertain retains ownership. Recovery is deliberately not exposed yet.
func (m *Manager) MarkUncertain(token Token, diagnostic string) error {
	return m.transition(token, func(s *Status) error {
		if strings.TrimSpace(diagnostic) == "" {
			return ErrState
		}
		s.Uncertain = true
		s.Diagnostic = diagnostic
		return nil
	})
}
