package gpucontrol

// RecoverySnapshot is an internal, last-committed observation. It intentionally
// does not check the database, continuity witness, configuration or processes.
// Raw device records must not be serialized as a public recovery response.
type RecoverySnapshot struct {
	Revision, ControlRevision int64
	StoreID, RunningCheckpointID string
	Managed, RecoveryRequired, FaultObserved, Closed, Quiescing, ConfigurationMismatch bool
	Devices []Status
}

// ObserveRecovery copies memory under the existing authority lock. Unlike
// View, it cannot latch a new persistence fault or perform external I/O.
func (m *DurableManager) ObserveRecovery() RecoverySnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.observeRecoveryLocked()
}

func(m *DurableManager) observeRecoveryLocked() RecoverySnapshot {
	return RecoverySnapshot{
		Revision: m.revision, ControlRevision: m.controlRevision,
		StoreID:m.store.storeID, RunningCheckpointID:m.store.running.CheckpointID,
		Managed: m.manualReadOnly, RecoveryRequired: m.recovery,
		FaultObserved: m.fault != nil, Closed: m.closed, Quiescing: m.quiescing,
		ConfigurationMismatch: m.configMismatch, Devices: m.core.Snapshot(),
	}
}
