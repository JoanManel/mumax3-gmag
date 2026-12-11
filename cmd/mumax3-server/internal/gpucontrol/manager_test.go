package gpucontrol

import (
	"errors"
	"math"
	"sync"
	"testing"
)

func manager(t *testing.T) *Manager {
	t.Helper()
	m, e := New([]Identity{{"GPU-a", 1}, {"GPU-b", 0}})
	require(t, e)
	return m
}
func require(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func expect(t *testing.T, e, w error) {
	t.Helper()
	if !errors.Is(e, w) {
		t.Fatalf("got %v, want %v", e, w)
	}
}
func claim(t *testing.T, m *Manager, u string) Token {
	t.Helper()
	a, e := m.BeginClaim(u, "peer")
	require(t, e)
	return a
}
func TestInventoryAndDefaults(t *testing.T) {
	for _, ids := range [][]Identity{{{"", 0}}, {{" GPU-a", 0}}, {{"GPU-a", -1}}, {{"GPU-a", 0}, {"GPU-a", 1}}, {{"GPU-a", 0}, {"GPU-b", 0}}} {
		_, e := New(ids)
		expect(t, e, ErrIdentity)
	}
	m := manager(t)
	s := m.Snapshot()
	if len(s) != 2 || s[0].Identity.Ordinal != 1 || !s[0].Drained() || s[0].Eligible() {
		t.Fatal(s)
	}
	_, e := m.BeginClaim("GPU-a", "peer")
	expect(t, e, ErrBlocked)
	expect(t, m.SetEnabled("unknown", true), ErrIdentity)
	s[0].Enabled = true
	if m.Snapshot()[0].Enabled {
		t.Fatal("snapshot aliases state")
	}
	empty, e := New(nil)
	require(t, e)
	if len(empty.Snapshot()) != 0 {
		t.Fatal("unexpected devices")
	}
}
func TestLifecycleAndStaleTokens(t *testing.T) {
	m := manager(t)
	require(t, m.SetEnabled("GPU-a", true))
	require(t, m.SetEnabled("GPU-a", true))
	a := claim(t, m, "GPU-a")
	_, e := m.BeginClaim("GPU-a", "peer")
	expect(t, e, ErrBlocked)
	expect(t, m.Start(a), ErrState)
	expect(t, m.ResolveClaim(a, Granted, ""), ErrState)
	require(t, m.ResolveClaim(a, Granted, "job"))
	expect(t, m.ResolveClaim(a, NoGrant, ""), ErrState)
	require(t, m.Start(a))
	expect(t, m.Complete(a), ErrState)
	require(t, m.Finish(a))
	if m.Snapshot()[0].Eligible() {
		t.Fatal("eligible during finalization")
	}
	require(t, m.Complete(a))
	b := claim(t, m, "GPU-a")
	if a == b {
		t.Fatal("token reused")
	}
	expect(t, m.Complete(a), ErrToken)
	require(t, m.ResolveClaim(b, NoGrant, ""))
	if !m.Snapshot()[0].Eligible() {
		t.Fatal("not released")
	}
}
func TestDisableDuringClaim(t *testing.T) {
	for _, outcome := range []Outcome{NoGrant, Granted, Ambiguous} {
		t.Run(map[Outcome]string{NoGrant: "empty", Granted: "granted", Ambiguous: "ambiguous"}[outcome], func(t *testing.T) {
			m := manager(t)
			require(t, m.SetEnabled("GPU-a", true))
			a := claim(t, m, "GPU-a")
			release, done := make(chan struct{}), make(chan error)
			go func() {
				<-release
				id := ""
				if outcome == Granted {
					id = "job"
				}
				done <- m.ResolveClaim(a, outcome, id)
			}()
			require(t, m.SetEnabled("GPU-a", false))
			if m.Snapshot()[0].Drained() {
				t.Fatal("premature drain")
			}
			close(release)
			require(t, <-done)
			_, e := m.BeginClaim("GPU-a", "next-peer")
			expect(t, e, ErrBlocked)
			s := m.Snapshot()[0]
			switch outcome {
			case NoGrant:
				if !s.Drained() {
					t.Fatal(s)
				}
			case Granted:
				if s.JobID != "job" || s.Drained() {
					t.Fatal(s)
				}
				require(t, m.Start(a))
				require(t, m.Finish(a))
				require(t, m.Complete(a))
				if !m.Snapshot()[0].Drained() {
					t.Fatal("not drained")
				}
			case Ambiguous:
				if !s.Uncertain || s.Drained() || s.Peer != "peer" {
					t.Fatal(s)
				}
				require(t, m.SetEnabled("GPU-a", true))
				_, e = m.BeginClaim("GPU-a", "peer")
				expect(t, e, ErrBlocked)
				expect(t, m.ResolveClaim(a, NoGrant, ""), ErrBlocked)
			}
		})
	}
}
func TestDrainAllAndPublicationUncertainty(t *testing.T) {
	m := manager(t)
	for _, u := range []string{"GPU-a", "GPU-b"} {
		require(t, m.SetEnabled(u, true))
	}
	a, b := claim(t, m, "GPU-a"), claim(t, m, "GPU-b")
	require(t, m.ResolveClaim(a, Granted, "job"))
	require(t, m.Start(a))
	m.DrainAll()
	require(t, m.ResolveClaim(b, NoGrant, ""))
	require(t, m.Finish(a))
	require(t, m.MarkUncertain(a, "publication unknown"))
	expect(t, m.Complete(a), ErrBlocked)
	s := m.Snapshot()
	if s[0].Drained() || !s[0].Uncertain || s[0].Enabled || !s[1].Drained() {
		t.Fatal(s)
	}
}
func TestConcurrentClaims(t *testing.T) {
	m := manager(t)
	require(t, m.SetEnabled("GPU-a", true))
	const n = 32
	start, results := make(chan struct{}), make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; _, e := m.BeginClaim("GPU-a", "peer"); results <- e }()
	}
	close(start)
	wg.Wait()
	close(results)
	success := 0
	for e := range results {
		if e == nil {
			success++
		} else {
			expect(t, e, ErrBlocked)
		}
	}
	if success != 1 {
		t.Fatalf("%d grants", success)
	}
}
func TestSequenceExhaustion(t *testing.T) {
	m := manager(t)
	require(t, m.SetEnabled("GPU-a", true))
	m.sequence = math.MaxUint64
	_, e := m.BeginClaim("GPU-a", "peer")
	expect(t, e, ErrBlocked)
}
