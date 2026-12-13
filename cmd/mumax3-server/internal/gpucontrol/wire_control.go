package gpucontrol

import (
	"math"
	"strconv"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/coordwire"
)

// The authenticated HTTP boundary authorizes actor/action/scope before calling
// this private method. The enrolled
// authority and complete mapping are independently checked here.
func (m *DurableManager) wirePermission(raw []byte) ([]byte, error) {
	o, err := coordwire.ParseOperation(raw)
	if err != nil {
		return nil, err
	}
	canonical, err := coordwire.OperationBytes(o)
	if err != nil {
		return nil, err
	}
	digest := coordwire.Digest(canonical)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkContinuityLocked(); err != nil {
		return nil, err
	}
	if err := m.checkConfigLocked(); err != nil {
		return nil, err
	}
	if m.quiescing || m.recovery || m.store.version < 4 || m.store.enrollment == nil {
		return nil, ErrBlocked
	}
	e := m.store.enrollment
	if !e.identityMatches(o, m.store.storeID) {
		return nil, ErrIdentity
	}
	if err = m.store.checkEnrollment(m.store.db); err != nil {
		m.fault = persistenceError(err)
		return nil, m.fault
	}
	oid, err := coordwire.UUIDHex(o["operation_id"].(string))
	if err != nil {
		return nil, err
	}
	prior, exists, err := m.store.receipt(oid)
	if err != nil || (exists && (prior.RecipientID != m.store.storeID || prior.After > m.controlRevision)) {
		if err == nil {
			err = ErrState
		}
		m.fault = persistenceError(err)
		return nil, m.fault
	}
	if exists {
		if prior.Digest != digest {
			return nil, errOperationConflict
		}
		return []byte(prior.Wire), nil
	}
	rev, _ := strconv.ParseInt(o["expected_control_revision"].(string), 10, 64)
	if rev != m.controlRevision {
		return nil, ErrRevision
	}
	if rev == math.MaxInt64 {
		return nil, ErrPersistence
	}
	profile, ok := e.profiles[o["profile_id"].(string)]
	if !ok || !profile.Matches(o) {
		return nil, ErrIdentity
	}
	allowed := o["action"] == "grant"
	candidate := m.cloneCore()
	// Conservative first implementation: a new grant requires every affected
	// GPU idle and certain. A veto retains work already admitted.
	for _, key := range o["gpu_keys"].([]any) {
		gpu := key.([]any)[1].(string)
		s, ok := candidate.devices[gpu]
		if !ok || !s.managed {
			return nil, ErrIdentity
		}
		if allowed && (s.Activity != Idle || s.Uncertain || s.Token != (Token{})) {
			return nil, ErrBlocked
		}
		if err = candidate.setExternalPermission(gpu, allowed); err != nil {
			return nil, err
		}
	}
	// An active permission cannot be reassigned to another reservation without
	// a durable veto. The latest committed receipt is authoritative for this.
	last, found, err := m.store.latestWire(o["profile_id"].(string))
	if err != nil {
		m.fault = persistenceError(err)
		return nil, m.fault
	}
	if allowed && found && last["action"] == "grant" && last["reservation_id"] != o["reservation_id"] {
		return nil, ErrBlocked
	}
	body, err := coordwire.BuildReceipt(o, "permission:"+oid, time.Now())
	if err != nil {
		return nil, err
	}
	receipt := externalReceipt{RecipientID: m.store.storeID, OperationID: oid, Digest: digest, Before: rev, After: rev + 1, Wire: string(body)}
	if err = m.commitWithReceipt(candidate, &receipt); err != nil {
		return nil, err
	}
	return body, nil
}
