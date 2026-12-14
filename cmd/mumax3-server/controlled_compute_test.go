package main

import (
	"errors"
	"testing"

	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

func acceptedFixture(t *testing.T) (*gpucontrol.Manager, gpucontrol.Token) {
	t.Helper()
	m := testAdmissionManager(t)
	_, token, err := claimLegacy(m, "test-gpu", []string{"a"}, func(string)(string,error){
		return "a/user/job.mx3",nil
	})
	if err != nil { t.Fatal(err) }
	if err := m.SetEnabled("test-gpu",false); err != nil { t.Fatal(err) }
	return m,token
}

func TestControlledAcceptedJobDrainsOnlyAfterVerification(t *testing.T) {
	m,token:=acceptedFixture(t)
	executed:=false
	err:=runAccepted(m,token,"a/user/job.mx3",func()error{
		executed=true
		s:=m.Snapshot()[0]
		if s.Activity!=gpucontrol.Running || s.Drained(){t.Fatal(s)}
		return nil
	},func(job string)error{
		s:=m.Snapshot()[0]
		if job!="a/user/job.mx3" || s.Activity!=gpucontrol.Finishing || s.Drained(){t.Fatal(s)}
		return nil
	})
	if err!=nil || !executed || !m.Snapshot()[0].Drained(){t.Fatalf("%v %v",err,m.Snapshot())}
}
func TestControlledCompletionUncertain(t *testing.T){
	for _,tc:=range []struct{name string; execute func()error; verify func(string)error}{
		{"preparation",func()error{return errors.New("prepare failed")},nil},
		{"no verifier",func()error{return nil},nil},
		{"publication",func()error{return nil},func(string)error{return errors.New("publication failed")}},
	}{
		t.Run(tc.name,func(t *testing.T){
			m,token:=acceptedFixture(t)
			if err:=runAccepted(m,token,"a/user/job.mx3",tc.execute,tc.verify);err==nil{t.Fatal("expected error")}
			s:=m.Snapshot()[0]
			if !s.Uncertain || s.Drained() || s.Eligible() || s.Token!=token {t.Fatal(s)}
		})
	}
}
