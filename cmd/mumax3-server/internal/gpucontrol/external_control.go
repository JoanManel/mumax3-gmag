package gpucontrol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"unicode/utf8"
)

var errOperationConflict = errors.New("conflicting external operation identity")

// Internal command only. Binding is a digest of additional validated authority,
// reservation and mapping semantics supplied by a future boundary. It is not
// authentication, an external wire contract, or permission to expose an API.
type externalCommand struct {
	RecipientID      string
	OperationID      string
	Binding          string
	ExpectedRevision int64
	UUIDs            []string
	Allowed          bool
}

type externalReceipt struct {
	RecipientID string
	OperationID string
	Digest      string
	Before      int64
	After       int64
	Wire        string
}

func validDigest(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == sha256.Size && hex.EncodeToString(b) == s
}

func normalizeExternal(c externalCommand) (externalCommand, string, error) {
	if !validID(c.RecipientID) || !validID(c.OperationID) || !validDigest(c.Binding) || c.ExpectedRevision < 0 || len(c.UUIDs) == 0 {
		return externalCommand{}, "", ErrState
	}
	c.UUIDs = append([]string(nil), c.UUIDs...)
	sort.Strings(c.UUIDs)
	for i, uuid := range c.UUIDs {
		if !utf8.ValidString(uuid) || strings.TrimSpace(uuid) == "" || strings.TrimSpace(uuid) != uuid || (i > 0 && c.UUIDs[i-1] == uuid) {
			return externalCommand{}, "", ErrIdentity
		}
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return externalCommand{}, "", err
	}
	digest := sha256.Sum256(append([]byte("mumax-internal-external-command-v1\x00"), payload...))
	return c, hex.EncodeToString(digest[:]), nil
}

// permissionChanged intentionally ignores execution progress and tokens.
// The managed mapping cannot change through either admission entry point.
func permissionChanged(before, after *Manager) bool {
	for uuid, b := range before.devices {
		a, ok := after.devices[uuid]
		if !ok || b.Enabled != a.Enabled || b.managed != a.managed || b.externalAllowed != a.externalAllowed {
			return true
		}
	}
	return len(before.devices) != len(after.devices)
}

// externalPermissionCommand commits an entire local GPU set and its receipt
// under the same authority lock and SQLite transaction as BeginClaim. A replay
// is not evidence that the permission remains current or physically drained.
// Recovery remains closed; this primitive is not a restore reconciliation path.
func (m *DurableManager) externalPermissionCommand(command externalCommand) (externalReceipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.fault != nil {
		return externalReceipt{}, ErrPersistence
	}
	if m.recovery || m.store.version != 3 {
		return externalReceipt{}, ErrBlocked
	}
	c, digest, err := normalizeExternal(command)
	if err != nil {
		return externalReceipt{}, err
	}
	if c.RecipientID != m.store.storeID {
		return externalReceipt{}, ErrIdentity
	}
	prior, exists, err := m.store.receipt(c.OperationID)
	if err != nil || (exists && (prior.RecipientID != m.store.storeID || prior.After > m.controlRevision)) {
		if err == nil {
			err = ErrState
		}
		m.fault = persistenceError(err)
		return externalReceipt{}, m.fault
	}
	if exists {
		if prior.Digest != digest {
			return externalReceipt{}, errOperationConflict
		}
		if prior.Before != c.ExpectedRevision {
			m.fault = persistenceError(ErrState)
			return externalReceipt{}, m.fault
		}
		return prior, nil
	}
	if c.ExpectedRevision != m.controlRevision {
		return externalReceipt{}, ErrRevision
	}
	if m.controlRevision == math.MaxInt64 {
		return externalReceipt{}, ErrPersistence
	}
	candidate := m.cloneCore()
	for _, uuid := range c.UUIDs {
		if err := candidate.setExternalPermission(uuid, c.Allowed); err != nil {
			return externalReceipt{}, err
		}
	}
	result := externalReceipt{RecipientID: c.RecipientID, OperationID: c.OperationID, Digest: digest, Before: m.controlRevision, After: m.controlRevision + 1}
	if err := m.commitWithReceipt(candidate, &result); err != nil {
		return externalReceipt{}, err
	}
	return result, nil
}
