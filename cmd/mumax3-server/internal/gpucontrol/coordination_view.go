package gpucontrol

import (
	"sort"
	"strconv"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/coordwire"
)

// All projections use the same authority lock as permission and admission.
// These helpers are reachable only through the private authenticated handler.
func (m *DurableManager) coordinationGateLocked() error {
	if err := m.checkContinuityLocked(); err != nil {
		return err
	}
	if err := m.checkConfigLocked(); err != nil {
		return err
	}
	if m.quiescing || m.recovery || m.store.version != 5 || m.store.enrollment == nil || m.store.enrollment.control == nil {
		return ErrBlocked
	}
	if err := m.store.checkEnrollment(m.store.db); err != nil {
		m.fault = persistenceError(err)
		return m.fault
	}
	return nil
}
func (m *DurableManager) coordinationReceipt(id string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.coordinationGateLocked(); err != nil {
		return nil, err
	}
	r, found, err := m.store.receipt(id)
	if err != nil || (found && r.After > m.controlRevision) {
		if err == nil {
			err = ErrState
		}
		m.fault = persistenceError(err)
		return nil, m.fault
	}
	if !found {
		return nil, nil
	}
	o, err := coordwire.ParseReceipt([]byte(r.Wire))
	if err != nil {
		m.fault = persistenceError(err)
		return nil, m.fault
	}
	// Absence and a receipt outside the current ACL have identical responses.
	if !m.store.enrollment.scopeAuthorized(o) {
		return nil, nil
	}
	return []byte(r.Wire), nil
}
func (m *DurableManager) coordinationStatus() (map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.coordinationGateLocked(); err != nil {
		return nil, err
	}
	e := m.store.enrollment
	lineage, err := coordwire.HexUUID(m.store.storeID)
	if err != nil {
		return nil, err
	}
	rev := strconv.FormatInt(m.controlRevision, 10)
	ids := []string{}
	for id := range e.control.access {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	profiles := []any{}
	for _, id := range ids {
		p := e.profiles[id]
		v := p.Values()
		last, found, err := m.store.latestWire(id)
		if err != nil {
			m.fault = persistenceError(err)
			return nil, m.fault
		}
		var reservation, operation any
		kind := "initial_deny"
		if found {
			n, err := strconv.ParseInt(last["new_control_revision"].(string), 10, 64)
			if err != nil || n > m.controlRevision {
				m.fault = persistenceError(ErrState)
				return nil, m.fault
			}
			reservation, operation = last["reservation_id"], last["operation_id"]
			kind = last["action"].(string)
		}
		scopes := []any{}
		permissions := []any{}
		blockers := []string{}
		blocked := map[string]bool{}
		for _, b := range v[5].([]any) {
			binding := b.([]any)
			scope := binding[0]
			gpu := binding[1].([]any)[0].([]any)[1].(string)
			s, ok := m.core.devices[gpu]
			if !ok || !s.managed || s.externalAllowed != (kind == "grant") {
				m.fault = persistenceError(ErrState)
				return nil, m.fault
			}
			scopes = append(scopes, scope)
			active := s.Activity != Idle || s.Token != (Token{})
			if s.externalAllowed {
				blocked["external_allowed"] = true
			}
			if active {
				blocked["active_operation"] = true
			}
			if s.Uncertain {
				blocked["uncertain_operation"] = true
			}
			// Native MuMax preparation, execution and publication are covered by
			// the accepted token until Complete. No separate maintenance path here.
			permissions = append(permissions, map[string]any{"scope_id": scope, "manual_enabled": s.Enabled, "external_allowed": s.externalAllowed, "effective_allowed": s.Eligible(), "sessions_active": active, "intents_active": active, "preparation_pending": active, "maintenance_pending": false, "uncertain": s.Uncertain})
		}
		for _, b := range []string{"external_allowed", "active_operation", "uncertain_operation"} {
			if blocked[b] {
				blockers = append(blockers, b)
			}
		}
		profiles = append(profiles, map[string]any{"profile_id": id, "profile_revision": v[3], "mapping_digest": p.Digest(), "gpu_keys": v[4], "scope": scopes, "mode": "managed", "permissions": permissions, "reservation_id": reservation, "last_operation_id": operation, "logical_drained": len(blockers) == 0, "blockers": blockers, "barrier": map[string]any{"kind": kind, "control_revision": rev, "reservation_id": reservation, "operation_id": operation}})
	}
	return map[string]any{"protocol": coordinationProtocol, "authority_id": e.authorityID, "authority_lineage": e.authorityLineage, "recipient_id": e.recipientID, "recipient_lineage": lineage, "control_revision": rev, "authority_state": "healthy", "observed_at": time.Now().UTC().Format(time.RFC3339Nano), "profiles": profiles}, nil
}
