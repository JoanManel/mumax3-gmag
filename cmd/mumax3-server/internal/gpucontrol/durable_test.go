package gpucontrol

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func durableFixture(t *testing.T) (string, []Identity, *DurableManager) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("Linux journal backend")
	}
	path := filepath.Join(t.TempDir(), "state.jsonl")
	ids := []Identity{{"GPU-a", 0}, {"GPU-b", 1}}
	m, err := Initialize(path, ids)
	require(t, err)
	return path, ids, m
}

func TestDurablePermissionsAndSequence(t *testing.T) {
	path, ids, m := durableFixture(t)
	require(t, m.SetEnabled("GPU-a", true))
	a, err := m.BeginClaim("GPU-a", "peer")
	require(t, err)
	require(t, m.ResolveClaim(a, NoGrant, ""))
	require(t, m.Close())
	m, err = Open(path, ids)
	require(t, err)
	if !m.Snapshot()[0].Eligible() || !m.Snapshot()[1].Drained() {
		t.Fatal(m.Snapshot())
	}
	b, err := m.BeginClaim("GPU-a", "peer")
	require(t, err)
	if b.Sequence <= a.Sequence {
		t.Fatal("sequence reused")
	}
	expect(t, m.ResolveClaim(a, NoGrant, ""), ErrToken)
	require(t, m.ResolveClaim(b, NoGrant, ""))
	require(t, m.DrainAll())
	require(t, m.Close())
	m, err = Open(path, ids)
	require(t, err)
	for _, s := range m.Snapshot() {
		if !s.Drained() {
			t.Fatal(s)
		}
	}
	require(t, m.Close())
}

func TestDurableUnfinishedOperations(t *testing.T) {
	for _, phase := range []Activity{Claiming, Running, Finishing} {
		t.Run(string(phase), func(t *testing.T) {
			path, ids, m := durableFixture(t)
			require(t, m.SetEnabled("GPU-a", true))
			a, err := m.BeginClaim("GPU-a", "peer")
			require(t, err)
			if phase != Claiming {
				require(t, m.ResolveClaim(a, Granted, "job"))
				require(t, m.Start(a))
			}
			if phase == Finishing {
				require(t, m.Finish(a))
			}
			require(t, m.SetEnabled("GPU-a", false))
			require(t, m.Close())
			m, err = Open(path, ids)
			require(t, err)
			s := m.Snapshot()[0]
			if !s.Uncertain || s.Drained() || s.Eligible() || s.Token != a || s.Activity != phase || s.Peer != "peer" || s.Enabled {
				t.Fatal(s)
			}
			require(t, m.SetEnabled("GPU-a", true))
			_, err = m.BeginClaim("GPU-a", "other")
			expect(t, err, ErrBlocked)
			expect(t, m.Complete(a), ErrBlocked)
			require(t, m.Close())
		})
	}
}

func TestDurableExclusiveOwnershipAndMissingState(t *testing.T) {
	path, ids, m := durableFixture(t)
	_, err := Open(path, ids)
	expect(t, err, ErrPersistence)
	require(t, m.Close())
	_, err = Initialize(path, ids)
	expect(t, err, ErrPersistence)
	_, err = Open(filepath.Join(t.TempDir(), "missing.jsonl"), ids)
	expect(t, err, ErrPersistence)
	m, err = Open(path, ids)
	require(t, err)
	require(t, m.Close())
}

func TestDurableRejectsCorruptTail(t *testing.T) {
	path, ids, m := durableFixture(t)
	require(t, m.Close())
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	require(t, err)
	_, err = f.WriteString("{\"partial\":")
	require(t, err)
	require(t, f.Close())
	_, err = Open(path, ids)
	expect(t, err, ErrPersistence)
	if _, err = os.Stat(path + ".lock"); err != nil {
		t.Fatal(err)
	}
}

func TestDurableRejectsInventoryChange(t *testing.T) {
	path, ids, m := durableFixture(t)
	require(t, m.Close())
	ids[0].Ordinal, ids[1].Ordinal = ids[1].Ordinal, ids[0].Ordinal
	_, err := Open(path, ids)
	expect(t, err, ErrIdentity)
}

func TestDurableWriteFailureBlocksAdmission(t *testing.T) {
	path, ids, m := durableFixture(t)
	require(t, m.SetEnabled("GPU-a", true))
	require(t, m.journal.file.Close()) // deterministic write failure injection
	a, err := m.BeginClaim("GPU-a", "peer")
	expect(t, err, ErrPersistence)
	if a != (Token{}) {
		t.Fatal("uncommitted token escaped")
	}
	for _, s := range m.Snapshot() {
		if s.Healthy || s.Eligible() || s.Drained() {
			t.Fatal(s)
		}
	}
	expect(t, m.SetEnabled("GPU-a", false), ErrPersistence)
	expect(t, m.Close(), ErrPersistence)
	_, err = Open(path, ids)
	expect(t, err, ErrPersistence)
}
