package gpucontrol

import (
	"bytes"
	"os"
	"reflect"
	"testing"
)

func TestObserveRecoveryDoesNotChangeManagedCheckpoint(t *testing.T) {
	w,o,ids:=runtimeFixture(t)
	p,e:=prepareManagedWorker(w,o,ids,testCoordToken)
	require(t,e)
	require(t,p.Initialize())
	r,e:=p.Open(func()error{return nil})
	require(t,e)
	m:=r.Manager()
	db,e:=os.ReadFile(w.Database);require(t,e)
	witness,e:=os.ReadFile(o.Marker);require(t,e)
	a:=m.ObserveRecovery()
	b:=m.ObserveRecovery()
	if !a.Managed||a.RecoveryRequired||a.FaultObserved||len(a.Devices)!=2||!reflect.DeepEqual(a,b){t.Fatal(a,b)}
	got,e:=os.ReadFile(w.Database);require(t,e)
	marker,e:=os.ReadFile(o.Marker);require(t,e)
	if !bytes.Equal(db,got)||!bytes.Equal(witness,marker){t.Fatal("diagnosis changed durable state")}
	require(t,r.Close())
}

func TestObserveRecoveryDoesNotVerifyOrLatchFault(t *testing.T) {
	path,_,m:=durableFixture(t)
	require(t,m.SetEnabled("GPU-a",true))
	token,e:=m.BeginClaim("GPU-a","peer");require(t,e)
	require(t,m.ResolveClaim(token,Ambiguous,""))
	before:=m.ObserveRecovery()
	db,e:=os.ReadFile(path);require(t,e)
	if !before.Devices[0].Uncertain||before.Devices[0].Token!=token||before.FaultObserved{t.Fatal(before)}
	for j:=0;j<3;j++{if !reflect.DeepEqual(before,m.ObserveRecovery()){t.Fatal("snapshot changed")}}
	after,e:=os.ReadFile(path);require(t,e)
	if !bytes.Equal(db,after){t.Fatal("diagnosis changed database")}
	// A diagnostic observation must not invoke even an installed guard.
	m.configGuard=func()error{t.Fatal("diagnosis called config guard");return ErrBlocked}
	_ = m.ObserveRecovery()
	require(t,m.Close())
}

func TestObserveRecoveryRetainsObservedFault(t *testing.T) {
 _,_,m:=durableFixture(t)
 require(t,m.store.db.Close())
 expect(t,m.SetEnabled("GPU-a",true),ErrPersistence)
 s:=m.ObserveRecovery()
 if !s.FaultObserved||s.Devices[0].Enabled{t.Fatal(s)}
 expect(t,m.Close(),ErrPersistence)
}
