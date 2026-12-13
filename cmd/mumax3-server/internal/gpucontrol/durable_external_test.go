package gpucontrol

import (
	"path/filepath"
	"sync"
	"testing"
)

func durableManagedFixture(t *testing.T) (string, []Identity, *DurableManager) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.sqlite3")
	ids := []Identity{{"GPU-a", 0}, {"GPU-b", 1}}
	m, err := initializeWithMode(path, ids, []string{"GPU-a"})
	require(t, err)
	t.Cleanup(func() { _ = m.Close() })
	return path, ids, m
}

func TestDurableExternalReopen(t *testing.T) {
	path, ids, m := durableManagedFixture(t)
	require(t, m.SetEnabled("GPU-a", true))
	require(t, m.SetEnabled("GPU-b", true))
	_, err := m.BeginClaim("GPU-a", "peer")
	expect(t, err, ErrBlocked)
	if !m.Snapshot()[0].externalDrained() || !m.Snapshot()[1].Eligible() {
		t.Fatal(m.Snapshot())
	}
	require(t, m.setExternalPermission("GPU-a", true))
	require(t, m.Close())
	m, err = openWithMode(path, ids, []string{"GPU-a"})
	require(t, err)
	defer func() { _ = m.Close() }()
	if !m.Snapshot()[0].Eligible() || !m.Snapshot()[0].externalAllowed {
		t.Fatal(m.Snapshot())
	}
	require(t, m.DrainAll())
	if !m.Snapshot()[0].externalAllowed || !m.Snapshot()[0].Drained() {
		t.Fatal(m.Snapshot())
	}
	require(t, m.SetEnabled("GPU-a", true))
	require(t, m.setExternalPermission("GPU-a", false))
	require(t, m.Close())
	m, err = openWithMode(path, ids, []string{"GPU-a"})
	require(t, err)
	if s := m.Snapshot()[0]; !s.Enabled || s.Eligible() || !s.externalDrained() {
		t.Fatal(s)
	}
}

func TestDurableExternalModeMismatch(t *testing.T) {
	path, ids, m := durableManagedFixture(t)
	require(t, m.Close())
	_, err := Open(path, ids)
	expect(t, err, ErrPersistence)
	_, err = openWithMode(path, ids, []string{"GPU-b"})
	expect(t, err, ErrIdentity)
	_, err = openWithMode(path, ids, []string{"GPU-a", "GPU-b"})
	expect(t, err, ErrIdentity)
	m, err = openWithMode(path, ids, []string{"GPU-a"})
	require(t, err)
	require(t, m.Close())
	legacy := filepath.Join(t.TempDir(), "legacy.sqlite3")
	m, err = Initialize(legacy, ids)
	require(t, err)
	require(t, m.Close())
	_, err = openWithMode(legacy, ids, []string{"GPU-a"})
	expect(t, err, ErrPersistence)
	m, err = Open(legacy, ids)
	require(t, err)
	require(t, m.Close())
}

func TestDurableExternalVetoRetainsClaim(t *testing.T) {
	_, _, m := durableManagedFixture(t)
	require(t, m.SetEnabled("GPU-a", true))
	require(t, m.setExternalPermission("GPU-a", true))
	token, err := m.BeginClaim("GPU-a", "peer")
	require(t, err)
	require(t, m.setExternalPermission("GPU-a", false))
	if s := m.Snapshot()[0]; s.externalDrained() || s.Token != token {
		t.Fatal(s)
	}
	require(t, m.ResolveClaim(token, Granted, "job"))
	require(t, m.Start(token))
	require(t, m.Finish(token))
	require(t, m.Complete(token))
	if s := m.Snapshot()[0]; !s.externalDrained() || !s.Enabled || s.Eligible() {
		t.Fatal(s)
	}
}

func TestDurableExternalUnfinishedReopen(t *testing.T) {
	path, ids, m := durableManagedFixture(t)
	require(t, m.SetEnabled("GPU-a", true))
	require(t, m.setExternalPermission("GPU-a", true))
	token, err := m.BeginClaim("GPU-a", "peer")
	require(t, err)
	require(t, m.setExternalPermission("GPU-a", false))
	require(t, m.Close())
	m, err = openWithMode(path, ids, []string{"GPU-a"})
	require(t, err)
	defer func() { _ = m.Close() }()
	if s := m.Snapshot()[0]; !s.Uncertain || s.externalAllowed || s.externalDrained() || s.Eligible() || s.Token != token {
		t.Fatal(s)
	}
}

func TestDurableExternalRollback(t *testing.T) {
	path, ids, m := durableManagedFixture(t)
	require(t, m.SetEnabled("GPU-a", true))
	require(t, m.setExternalPermission("GPU-a", true))
	rev, _ := m.View()
	_, err := m.store.db.Exec("CREATE TRIGGER reject_veto BEFORE UPDATE OF external_allowed ON gpus WHEN OLD.external_allowed=1 AND NEW.external_allowed=0 BEGIN SELECT RAISE(ABORT,'injected error'); END")
	require(t, err)
	expect(t, m.setExternalPermission("GPU-a", false), ErrPersistence)
	var allowed int
	var persistedRev int64
	require(t, m.store.db.QueryRow("SELECT external_allowed FROM gpus WHERE uuid='GPU-a'").Scan(&allowed))
	require(t, m.store.db.QueryRow("SELECT revision FROM metadata").Scan(&persistedRev))
	if s := m.Snapshot()[0]; allowed != 1 || persistedRev != rev || s.Healthy || s.Eligible() || s.externalDrained() {
		t.Fatal(allowed, persistedRev, s)
	}
	expect(t, m.Close(), ErrPersistence)
	m, err = openWithMode(path, ids, []string{"GPU-a"})
	require(t, err)
	defer func() { _ = m.Close() }()
	if s := m.Snapshot()[0]; !s.RecoveryRequired || !s.externalAllowed || s.Eligible() || s.externalDrained() {
		t.Fatal(s)
	}
}

func TestDurableExternalClaimRace(t *testing.T) {
	_, _, m := durableManagedFixture(t)
	require(t, m.SetEnabled("GPU-a", true))
	for i := 0; i < 8; i++ {
		require(t, m.setExternalPermission("GPU-a", true))
		var wg sync.WaitGroup
		var token Token
		var claimErr, vetoErr error
		start := make(chan struct{})
		wg.Add(2)
		go func() { defer wg.Done(); <-start; token, claimErr = m.BeginClaim("GPU-a", "peer") }()
		go func() { defer wg.Done(); <-start; vetoErr = m.setExternalPermission("GPU-a", false) }()
		close(start)
		wg.Wait()
		require(t, vetoErr)
		if claimErr == nil {
			if m.Snapshot()[0].Token != token || m.Snapshot()[0].externalDrained() {
				t.Fatal(m.Snapshot())
			}
			require(t, m.ResolveClaim(token, NoGrant, ""))
		} else {
			expect(t, claimErr, ErrBlocked)
		}
		_, err := m.BeginClaim("GPU-a", "peer")
		expect(t, err, ErrBlocked)
		if !m.Snapshot()[0].externalDrained() {
			t.Fatal(m.Snapshot())
		}
	}
}
