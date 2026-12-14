package gpucontrol

import (
	"errors"
	"sync"
	"testing"
)

func managedFixture(t *testing.T) *Manager {
	t.Helper()
	m, err := newWithManaged([]Identity{{"GPU-a", 0}, {"GPU-b", 1}}, []string{"GPU-a"})
	require(t, err)
	return m
}

func TestExternalPermissionsIndependent(t *testing.T) {
	m := managedFixture(t)
	for _, manual := range []bool{false, true} {
		for _, external := range []bool{false, true} {
			require(t, m.SetEnabled("GPU-a", manual))
			require(t, m.setExternalPermission("GPU-a", external))
			s := m.Snapshot()[0]
			if s.Enabled != manual || s.externalAllowed != external || s.Eligible() != (manual && external) || s.Drained() != !manual || s.externalDrained() != !external {
				t.Fatal(s)
			}
			token, err := m.BeginClaim("GPU-a", "peer")
			if manual && external {
				require(t, err)
				require(t, m.ResolveClaim(token, NoGrant, ""))
			} else {
				expect(t, err, ErrBlocked)
			}
		}
	}
	require(t, m.SetEnabled("GPU-b", true))
	b := claim(t, m, "GPU-b")
	require(t, m.ResolveClaim(b, NoGrant, ""))
	expect(t, m.setExternalPermission("GPU-b", false), ErrBlocked)
	if !m.Snapshot()[1].Eligible() || m.Snapshot()[1].externalDrained() {
		t.Fatal("unmanaged semantics changed")
	}
}

func TestExternalManagedSelectionAndDefault(t *testing.T) {
	m := managedFixture(t)
	require(t, m.SetEnabled("GPU-a", true))
	_, err := m.BeginClaim("GPU-a", "peer")
	expect(t, err, ErrBlocked)
	if !m.Snapshot()[0].externalDrained() || m.Snapshot()[0].Drained() {
		t.Fatal("default deny must be separate from manual drain")
	}
	for _, selected := range [][]string{{"unknown"}, {"GPU-a", "GPU-a"}} {
		_, err := newWithManaged([]Identity{{"GPU-a", 0}}, selected)
		expect(t, err, ErrIdentity)
	}
	expect(t, m.setExternalPermission("unknown", true), ErrIdentity)
}

func TestExternalVetoPreservesAdmittedWork(t *testing.T) {
	for _, outcome := range []Outcome{NoGrant, Granted, Ambiguous} {
		m := managedFixture(t)
		require(t, m.SetEnabled("GPU-a", true))
		require(t, m.setExternalPermission("GPU-a", true))
		token := claim(t, m, "GPU-a")
		require(t, m.setExternalPermission("GPU-a", false))
		if m.Snapshot()[0].externalDrained() {
			t.Fatal("premature external drain")
		}
		job := ""
		if outcome == Granted {
			job = "job"
		}
		require(t, m.ResolveClaim(token, outcome, job))
		if outcome == Granted {
			require(t, m.Start(token))
			require(t, m.Finish(token))
			require(t, m.Complete(token))
		}
		s := m.Snapshot()[0]
		if !s.Enabled || !s.managed || s.externalAllowed || s.Eligible() || s.externalDrained() != (outcome != Ambiguous) {
			t.Fatal(s)
		}
		_, err := m.BeginClaim("GPU-a", "peer")
		expect(t, err, ErrBlocked)
	}
}

func TestExternalPermissionSurvivesManualDrainAll(t *testing.T) {
	m := managedFixture(t)
	require(t, m.setExternalPermission("GPU-a", true))
	require(t, m.SetEnabled("GPU-a", true))
	m.DrainAll()
	s := m.Snapshot()[0]
	if !s.externalAllowed || s.Enabled || !s.Drained() || s.externalDrained() {
		t.Fatal(s)
	}
	require(t, m.SetEnabled("GPU-a", true))
	if !m.Snapshot()[0].Eligible() {
		t.Fatal("manual drain changed external permission")
	}
}

func TestExternalVetoClaimRace(t *testing.T) {
	for i := 0; i < 32; i++ {
		m := managedFixture(t)
		require(t, m.SetEnabled("GPU-a", true))
		require(t, m.setExternalPermission("GPU-a", true))
		start := make(chan struct{})
		var wg sync.WaitGroup
		var token Token
		var claimErr, vetoErr error
		wg.Add(2)
		go func() { defer wg.Done(); <-start; token, claimErr = m.BeginClaim("GPU-a", "peer") }()
		go func() { defer wg.Done(); <-start; vetoErr = m.setExternalPermission("GPU-a", false) }()
		close(start)
		wg.Wait()
		require(t, vetoErr)
		if claimErr == nil {
			if m.Snapshot()[0].Token != token || m.Snapshot()[0].externalDrained() {
				t.Fatal("accepted claim lost")
			}
			require(t, m.ResolveClaim(token, NoGrant, ""))
		} else if !errors.Is(claimErr, ErrBlocked) {
			t.Fatal(claimErr)
		}
		_, err := m.BeginClaim("GPU-a", "peer")
		expect(t, err, ErrBlocked)
		if !m.Snapshot()[0].externalDrained() {
			t.Fatal("veto lost")
		}
	}
}
