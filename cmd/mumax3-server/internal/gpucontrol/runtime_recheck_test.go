package gpucontrol

import (
	"os"
	"testing"
)

func TestPreparedRecheckRejectsChangedEffectiveBinary(t *testing.T) {
	w, o, ids := runtimeFixture(t)
	first, e := prepareManagedWorker(w, o, ids, testCoordToken)
	require(t, e)
	same, e := prepareManagedWorker(w, o, ids, testCoordToken)
	require(t, e)
	require(t, first.samePrepared(same))
	require(t, os.WriteFile(w.Executable, []byte("replacement"), 0600))
	changed, e := prepareManagedWorker(w, o, ids, testCoordToken)
	require(t, e)
	expect(t, first.samePrepared(changed), ErrIdentity)
}
