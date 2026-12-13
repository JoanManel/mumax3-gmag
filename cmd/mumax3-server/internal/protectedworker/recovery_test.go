package protectedworker

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

func TestRecoveryDiagnosticsEvidencePresenceAndRedaction(t *testing.T) {
	dir:=t.TempDir()
	path:=filepath.Join(dir,"db")
	m,err:=gpucontrol.Initialize(path,[]gpucontrol.Identity{{UUID:"GPU-b",Slot:1},{UUID:"GPU-a",Slot:0}})
	if err!=nil{t.Fatal(err)}
	defer m.Close()
	secret:=strings.Repeat("ab",32)
	cfg:=Config{Origin:"127.0.0.1:8123",OriginID:strings.Repeat("1",32),Worker:"worker",Credential:secret}
	i:=NewRecoveryInspector(m,dir,[]Config{cfg})
	initial:=i.Inspect()
	if initial.Mode!="standalone"||initial.TotalDevices!=2||initial.Devices[0].UUID!="GPU-a"||
		initial.Devices[0].Log!="not_applicable"||initial.ProcessEvidence!="not_checked"{t.Fatal(initial)}
	raw,_:=json.Marshal(i.peers[0])
	if err=m.SetEnabled("GPU-a",true);err!=nil{t.Fatal(err)}
	tok,err:=m.BeginClaim("GPU-a",string(raw));if err!=nil{t.Fatal(err)}
	if err=m.ResolveClaim(tok,gpucontrol.Ambiguous,"");err!=nil{t.Fatal(err)}
	if err=m.SetEnabled("GPU-b",true);err!=nil{t.Fatal(err)}
	b,err:=m.BeginClaim("GPU-b","malformed "+secret);if err!=nil{t.Fatal(err)}
	if err=m.ResolveClaim(b,gpucontrol.Ambiguous,"");err!=nil{t.Fatal(err)}
	log:=filepath.Join(dir,tok.OperationID+".log")
	if err=os.WriteFile(log,[]byte(secret),0600);err!=nil{t.Fatal(err)}
	// A directory is not a report. A malformed regular receipt is merely
	// present_unverified; R2 will validate content, not R1.
	if err=os.Mkdir(filepath.Join(dir,tok.OperationID+".report.json"),0700);err!=nil{t.Fatal(err)}
	if err=os.WriteFile(filepath.Join(dir,tok.OperationID+".receipt.json"),[]byte("{"),0600);err!=nil{t.Fatal(err)}
	db,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
	before:=m.ObserveRecovery()
	got:=i.Inspect()
	a:=got.Devices[0]
	if got.StateChanged||a.OperationID!=tok.OperationID||!a.Uncertain||a.PeerMatch!="configured"||
		a.OriginID!=cfg.OriginID||a.Log!="present_unverified"||a.Report!="invalid_type"||a.Receipt!="present_unverified"||
		got.Devices[1].PeerMatch!="invalid"||got.Devices[1].Log!="missing"{t.Fatal(got)}
	if !reflect.DeepEqual(got,i.Inspect())||!reflect.DeepEqual(before,m.ObserveRecovery()){t.Fatal("non-deterministic or mutating report")}
	encoded,_:=json.Marshal(got)
	for _, forbidden:=range []string{secret,dir,cfg.Origin,cfg.Worker,"malformed"} {
		if strings.Contains(string(encoded),forbidden){t.Fatal("private evidence disclosed")}
	}
	after,err:=os.ReadFile(path);if err!=nil||!bytes.Equal(db,after){t.Fatal("database changed",err)}
	mismatch:=NewRecoveryInspector(m,dir,[]Config{Config{Origin:cfg.Origin,OriginID:cfg.OriginID,Worker:"different"}}).Inspect()
	if mismatch.Devices[0].PeerMatch!="not_configured"||mismatch.Devices[0].OriginID!=""{t.Fatal(mismatch)}
	unavailable:=NewRecoveryInspector(m,filepath.Join(dir,"missing"),[]Config{cfg}).Inspect()
	if unavailable.Devices[0].Log!="unavailable"{t.Fatal(unavailable)}
}

func TestRecoveryDiagnosticsBoundedAndStrictPeer(t *testing.T) {
	i:=&RecoveryInspector{}
	for _, raw:=range []string{"",strings.Repeat("x",8193),"{","{}","{\"Protocol\":\"protected-v1\",\"Protocol\":\"protected-v1\"}"}{
		if state,id:=i.peerMatch(raw);state!="invalid"||id!=""{t.Fatal(state,id)}
	}
	ids:=make([]gpucontrol.Identity,maxRecoveryDevices+1)
	for n:=range ids{ids[n]=gpucontrol.Identity{UUID:strings.Repeat("x",n+1),Slot:n}}
	m,err:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"db"),ids);if err!=nil{t.Fatal(err)}
	defer m.Close()
	got:=NewRecoveryInspector(m,"",nil).Inspect()
	if !got.Truncated||got.TotalDevices!=len(ids)||len(got.Devices)!=maxRecoveryDevices{t.Fatal("unbounded report")}
}
