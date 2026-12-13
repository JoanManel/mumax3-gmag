package workerloop

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/gpubinding"
	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
	"github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
)

func TestGuardedLoopFencesBeforeAttempt(t *testing.T) {
	m, e := gpucontrol.Initialize(filepath.Join(t.TempDir(), "worker.sqlite3"), []gpucontrol.Identity{{UUID: "gpu", Slot: 0}})
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.SetEnabled("gpu", true); e != nil {
		t.Fatal(e)
	}
	l, e := New(m, []gpubinding.Binding{{UUID: "gpu", Slot: 0}}, []protectedworker.Config{{Contain: true}}, time.Millisecond)
	if e != nil {
		t.Fatal(e)
	}
	l.ready = func(protectedworker.Config, gpubinding.Binding) error { return nil }
	l.run = func(*gpucontrol.DurableManager, gpubinding.Binding, protectedworker.Config) (protectedworker.Result, error) {
		t.Error("attempt escaped failed guard")
		return protectedworker.Result{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	changed := errors.New("configuration changed")
	e = l.ServeGuarded(ctx, func() error { return changed }, m.DrainAll)
	if !errors.Is(e, changed) || !m.Snapshot()[0].Drained() {
		t.Fatal(e, m.Snapshot())
	}
}
