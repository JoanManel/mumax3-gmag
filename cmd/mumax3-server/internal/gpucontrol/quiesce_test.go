package gpucontrol

import (
	"sync"
	"testing"
)

func TestQuiescingStatusIndependentOfPermissions(t *testing.T) {
	s := DurableStatus{Status: Status{Enabled: true, Activity: Idle, managed: true, externalAllowed: true}, Healthy: true}
	if !s.Eligible() {
		t.Fatal("expected eligibility")
	}
	s.quiescing = true
	if s.Eligible() || s.Drained() || s.externalDrained() || !s.Enabled || !s.externalAllowed || !s.Healthy {
		t.Fatal(s)
	}
}

func TestProtectedQuiescePreservesPermissionAndAcceptedClaim(t *testing.T) {
	path, marker := protectedPaths(t)
	ids, s := wireFixture()
	s.Control = testPolicy(profileAccess{"Profile-A", true, true})
	m, err := initializeProtected(path, marker, ids, s)
	require(t, err)
	defer func() { _ = m.Close() }()
	h, err := newCoordinationHandler(m, testCoordAddress, 8192, 128)
	require(t, err)
	require(t, m.SetEnabled(wireA, true))
	require(t, m.SetEnabled(wireB, true))
	grant := wireOp(t, m, "grant", "33333333-4444-5555-6666-777777777777", "2")
	_, err = m.wirePermission(wireRaw(t, grant))
	require(t, err)
	token, err := m.BeginClaim(wireA, "peer")
	require(t, err)
	revision, _ := m.View()
	before := m.controlRevision
	require(t, m.Quiesce())
	require(t, m.Quiesce())
	if current, _ := m.View(); current != revision || m.controlRevision != before {
		t.Fatal("quiescence changed revisions")
	}
	_, err = m.BeginClaim(wireB, "peer")
	expect(t, err, ErrBlocked)
	expect(t, m.SetEnabled(wireA, false), ErrBlocked)
	expect(t, m.DrainAll(), ErrBlocked)
	expect(t, m.PermissionAt(revision, wireA, false), ErrBlocked)
	expect(t, m.DrainAt(revision), ErrBlocked)
	deny := wireOp(t, m, "deny", "44444444-5555-6666-7777-888888888888", "3")
	_, err = m.wirePermission(wireRaw(t, deny))
	expect(t, err, ErrBlocked)
	coordCall(t, h, "GET", coordinationPrefix+"status", testCoordToken, nil, 423)
	require(t, m.ResolveClaim(token, Granted, "job"))
	require(t, m.Start(token))
	require(t, m.Finish(token))
	require(t, m.Complete(token))
	for _, d := range m.Snapshot() {
		if d.managed && (!d.Enabled || !d.externalAllowed || d.Eligible()) {
			t.Fatal(d)
		}
	}
	require(t, m.Close())
	m, err = openProtected(path, marker, ids, s)
	require(t, err)
	if m.controlRevision != before {
		t.Fatal(m.controlRevision, before)
	}
	for _, d := range m.Snapshot() {
		if d.managed && !d.Eligible() {
			t.Fatal(d)
		}
	}
}

func TestProtectedQuiesceClaimRace(t *testing.T) {
	path, marker := protectedPaths(t)
	ids, s := wireFixture()
	m, err := initializeProtected(path, marker, ids, s)
	require(t, err)
	defer func() { _ = m.Close() }()
	require(t, m.SetEnabled(wireA, true))
	require(t, m.SetEnabled(wireB, true))
	grant := wireOp(t, m, "grant", "33333333-4444-5555-6666-777777777777", "2")
	_, err = m.wirePermission(wireRaw(t, grant))
	require(t, err)
	var wg sync.WaitGroup
	var token Token
	var claimErr, stopErr error
	start := make(chan struct{})
	wg.Add(2)
	go func() { defer wg.Done(); <-start; token, claimErr = m.BeginClaim(wireA, "peer") }()
	go func() { defer wg.Done(); <-start; stopErr = m.Quiesce() }()
	close(start)
	wg.Wait()
	require(t, stopErr)
	if claimErr == nil {
		require(t, m.ResolveClaim(token, NoGrant, ""))
	} else {
		expect(t, claimErr, ErrBlocked)
	}
	for _, gpu := range []string{wireA, wireB} {
		_, err = m.BeginClaim(gpu, "peer")
		expect(t, err, ErrBlocked)
	}
}
