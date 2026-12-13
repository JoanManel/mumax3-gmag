package gpucontrol

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestManagedGrantNativeVetoAndReopen(t *testing.T) {
	w, o, ids := runtimeFixture(t)
	o.Access[0].Grant = true
	o.NativeEnabledUUIDs = []string{wireA}
	p, err := prepareManagedWorker(w, o, ids, testCoordToken)
	require(t, err)
	require(t, p.Initialize())
	guard := func() error { return nil }
	r, err := p.Open(guard)
	require(t, err)
	m := r.Manager()
	if !m.ManualReadOnly() || m.Snapshot()[0].Eligible() || m.Snapshot()[1].Eligible() {
		t.Fatal("initial deny or manual fence missing")
	}
	revision, before := m.View()
	expect(t, m.PermissionAt(revision, wireB, true), ErrBlocked)
	expect(t, m.PermissionAt(revision-1, wireA, false), ErrBlocked)
	expect(t, m.DrainAt(revision), ErrBlocked)
	expect(t, m.SetEnabled(wireB, true), ErrBlocked)
	expect(t, m.DrainAll(), ErrBlocked)
	after, states := m.View()
	if after != revision || states[0] != before[0] || states[1] != before[1] {
		t.Fatal("manual mutation changed authority")
	}
	grant := wireOp(t, m, "grant", "33333333-4444-5555-6666-777777777777", "0")
	receipt := coordCall(t, r.Handler(), "POST", coordinationPrefix+"permission", testCoordToken, wireRaw(t, grant), 200)
	if !m.Snapshot()[0].Eligible() || m.Snapshot()[1].Eligible() || !m.Snapshot()[1].externalAllowed {
		t.Fatal("grant failed or overrode native veto")
	}
	_, err = m.BeginClaim(wireB, "peer")
	expect(t, err, ErrBlocked)
	require(t, r.Close())

	// Explicit native eligibility and ACL are immutable enrollment inputs.
	o.NativeEnabledUUIDs = []string{wireA, wireB}
	changed, err := prepareManagedWorker(w, o, ids, testCoordToken)
	require(t, err)
	_, err = changed.Open(guard)
	expect(t, err, ErrPersistence)
	r, err = p.Open(guard)
	require(t, err)
	m = r.Manager()
	if !m.Snapshot()[0].Eligible() || m.Snapshot()[1].Eligible() || m.controlRevision != 1 {
		t.Fatal("clean restart changed grant or native veto")
	}
	if got := coordCall(t, r.Handler(), "GET", coordinationPrefix+"operations/"+grant["operation_id"].(string), testCoordToken, nil, 200); !bytes.Equal(got, receipt) {
		t.Fatal("lost grant receipt")
	}
	deny := wireOp(t, m, "deny", "44444444-5555-6666-7777-888888888888", "1")
	coordCall(t, r.Handler(), "POST", coordinationPrefix+"permission", testCoordToken, wireRaw(t, deny), 200)
	if got := coordCall(t, r.Handler(), "POST", coordinationPrefix+"permission", testCoordToken, wireRaw(t, grant), 200); !bytes.Equal(got, receipt) || m.Snapshot()[0].Eligible() {
		t.Fatal("historical replay restored superseded permission")
	}
	require(t, r.Close())
	r, err = p.Open(guard)
	require(t, err)
	if !r.Manager().Snapshot()[0].externalDrained() || r.Manager().controlRevision != 2 {
		t.Fatal("clean reopen lost deny")
	}
	require(t, r.Close())
}

func TestManagedIndependentProfilesDrainAndGrant(t *testing.T) {
	w, o, ids := runtimeFixture(t)
	a, b := []any{o.HostID, wireA}, []any{o.HostID, wireB}
	o.Profiles = [][]any{
		{"gmag-gpu-mapping/1", o.RecipientID, "Profile-A", "1", []any{a}, []any{[]any{"Scope-A", []any{a}}}},
		{"gmag-gpu-mapping/1", o.RecipientID, "Profile-B", "1", []any{b}, []any{[]any{"Scope-B", []any{b}}}},
	}
	o.Access = []CoordinationProfileAccess{{"Profile-A", true, true}, {"Profile-B", true, true}}
	o.NativeEnabledUUIDs = []string{wireA, wireB}
	p, err := prepareManagedWorker(w, o, ids, testCoordToken)
	require(t, err)
	require(t, p.Initialize())
	r, err := p.Open(func() error { return nil })
	require(t, err)
	m := r.Manager()
	post := func(profile, action, id, revision string, want int) {
		op := wireOp(t, m, action, id, revision)
		mapping := m.store.enrollment.profiles[profile]
		v := mapping.Values()
		op["profile_id"], op["profile_revision"], op["mapping_digest"], op["gpu_keys"], op["scope"] = v[2], v[3], mapping.Digest(), v[4], profileScope(mapping)
		coordCall(t, r.Handler(), "POST", coordinationPrefix+"permission", testCoordToken, wireRaw(t, op), want)
	}
	post("Profile-A", "grant", "33333333-4444-5555-6666-777777777777", "0", 200)
	post("Profile-B", "grant", "44444444-5555-6666-7777-888888888888", "0", 409)
	post("Profile-B", "grant", "55555555-6666-7777-8888-999999999999", "1", 200)
	tok, err := m.BeginClaim(wireA, "peer")
	require(t, err)
	require(t, m.ResolveClaim(tok, Granted, "synthetic-job"))
	require(t, m.Start(tok))
	post("Profile-A", "deny", "66666666-7777-8888-9999-aaaaaaaaaaaa", "2", 200)
	if m.Snapshot()[0].externalDrained() || !m.Snapshot()[1].Eligible() {
		t.Fatal("veto released running work or affected unrelated profile")
	}
	post("Profile-A", "grant", "77777777-8888-9999-aaaa-bbbbbbbbbbbb", "3", 423)
	require(t, m.Finish(tok))
	if m.Snapshot()[0].externalDrained() {
		t.Fatal("finishing was treated as drained before publication")
	}
	require(t, m.Complete(tok)) // represents verified publication by the existing worker
	if !m.Snapshot()[0].externalDrained() {
		t.Fatal("completed token did not drain")
	}
	post("Profile-A", "grant", "88888888-9999-aaaa-bbbb-cccccccccccc", "3", 200)
	again, err := m.BeginClaim(wireA, "peer")
	require(t, err)
	require(t, m.ResolveClaim(again, NoGrant, ""))
	post("Profile-B", "deny", "99999999-aaaa-bbbb-cccc-dddddddddddd", "4", 200)
	var status map[string]any
	require(t, json.Unmarshal(coordCall(t, r.Handler(), "GET", coordinationPrefix+"status", testCoordToken, nil, 200), &status))
	if status["control_revision"] != "5" || !m.Snapshot()[0].Eligible() || !m.Snapshot()[1].externalDrained() {
		t.Fatal(status)
	}
	require(t, r.Quiesce())
	_, err = m.BeginClaim(wireA, "peer")
	expect(t, err, ErrBlocked)
	require(t, r.Close())
}

func TestManagedConfigurationMismatchFencesWithoutAbandoningToken(t *testing.T) {
	w, o, ids := runtimeFixture(t)
	o.Access[0].Grant = true
	o.NativeEnabledUUIDs = []string{wireA}
	p, err := prepareManagedWorker(w, o, ids, testCoordToken)
	require(t, err)
	require(t, p.Initialize())
	changed := false
	guard := func() error {
		if changed {
			return ErrIdentity
		}
		return nil
	}
	r, err := p.Open(guard)
	require(t, err)
	m := r.Manager()
	op := wireOp(t, m, "grant", "33333333-4444-5555-6666-777777777777", "0")
	coordCall(t, r.Handler(), "POST", coordinationPrefix+"permission", testCoordToken, wireRaw(t, op), 200)
	tok, err := m.BeginClaim(wireA, "peer")
	require(t, err)
	changed = true
	coordCall(t, r.Handler(), "GET", coordinationPrefix+"status", testCoordToken, nil, 423)
	coordCall(t, r.Handler(), "POST", coordinationPrefix+"permission", testCoordToken, wireRaw(t, op), 423)
	require(t, m.ResolveClaim(tok, Granted, "synthetic-job"))
	require(t, m.Start(tok))
	require(t, m.Finish(tok))
	require(t, m.Complete(tok))
	expect(t, r.Close(), ErrBlocked)
	changed = false
	_, err = p.Open(guard)
	expect(t, err, ErrPersistence)
}

func TestManagedDenyEnrollmentCannotAcquireGrantACLOnReopen(t *testing.T) {
	w, o, ids := runtimeFixture(t)
	p, err := prepareManagedWorker(w, o, ids, testCoordToken)
	require(t, err)
	require(t, p.Initialize())
	o.Access[0].Grant = true
	changed, err := prepareManagedWorker(w, o, ids, testCoordToken)
	require(t, err)
	_, err = changed.Open(func() error { return nil })
	expect(t, err, ErrPersistence)
	r, err := p.Open(func() error { return nil })
	require(t, err)
	require(t, r.Close())
}
