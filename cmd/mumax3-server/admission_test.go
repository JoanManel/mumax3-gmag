package main

import (
	"errors"
	"testing"

	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

func testAdmissionManager(t *testing.T) *gpucontrol.Manager {
	t.Helper()
	m, err := gpucontrol.New([]gpucontrol.Identity{{UUID:"test-gpu", Slot:0}})
	if err != nil { t.Fatal(err) }
	if err := m.SetEnabled("test-gpu",true); err != nil { t.Fatal(err) }
	return m
}

func TestLegacyVetoBeforeNextPeer(t *testing.T) {
	m := testAdmissionManager(t)
	calls := 0
	_, _, err := claimLegacy(m,"test-gpu",[]string{"a","b"},func(string)(string,error){
		calls++
		if e := m.SetEnabled("test-gpu",false); e != nil { t.Fatal(e) }
		return "",nil
	})
	if !errors.Is(err,gpucontrol.ErrBlocked) || calls != 1 || !m.Snapshot()[0].Drained() { t.Fatalf("calls=%d err=%v state=%+v",calls,err,m.Snapshot()) }
}

func TestLegacyAcceptedDuringVeto(t *testing.T) {
	m := testAdmissionManager(t)
	id, token, err := claimLegacy(m,"test-gpu",[]string{"a"},func(string)(string,error){
		if e := m.SetEnabled("test-gpu",false); e != nil { t.Fatal(e) }
		return "a/user/job.mx3",nil
	})
	if err != nil || id == "" || m.Snapshot()[0].Drained() { t.Fatalf("id=%q err=%v",id,err) }
	if err := m.Start(token); err != nil { t.Fatal(err) }
	if err := m.Finish(token); err != nil { t.Fatal(err) }
	if m.Snapshot()[0].Drained() { t.Fatal("premature drain before publication") }
	if err := m.Complete(token); err != nil { t.Fatal(err) }
	if !m.Snapshot()[0].Drained() { t.Fatal("not drained after verified completion") }
}

func TestLegacyLostReplyBlocksAdmission(t *testing.T) {
	m := testAdmissionManager(t)
	calls := 0
	_, _, err := claimLegacy(m,"test-gpu",[]string{"a","b"},func(string)(string,error){
		calls++
		return "",errors.New("lost response")
	})
	if err == nil || calls != 1 { t.Fatalf("calls=%d err=%v",calls,err) }
	if err := m.SetEnabled("test-gpu",false); err != nil { t.Fatal(err) }
	s := m.Snapshot()[0]
	if !s.Uncertain || s.Drained() || s.Eligible() { t.Fatalf("unsafe state: %+v",s) }
}
