package main

import (
 "bytes"
 "strings"
 "os"
 "path/filepath"
 "sync"
 "testing"
 "time"
)

func queueFixture(t *testing.T) string {
 t.Helper()
 cwd, err := os.Getwd()
 if err != nil { t.Fatal(err) }
 if err := os.Chdir(t.TempDir()); err != nil { t.Fatal(err) }
 t.Cleanup(func(){ if err := os.Chdir(cwd); err != nil { t.Error(err) } })
 oldUsers, oldAddr := Users, thisAddr
 t.Cleanup(func(){ Users, thisAddr = oldUsers, oldAddr })
 Users = make(map[string]*User)
 thisAddr = "origin:35360"
 if err := os.MkdirAll("user/sub", 0700); err != nil { t.Fatal(err) }
 if err := os.WriteFile("user/sub/job.mx3", nil, 0600); err != nil { t.Fatal(err) }
 if err := LoadUserJobs("user"); err != "" { t.Fatal(err) }
 return thisAddr+"/user/sub/job.mx3"
}

func writeJobMetadata(t *testing.T, name, value string) {
 t.Helper()
 dir := "user/sub/job.out"
 if err := os.MkdirAll(dir,0700); err != nil { t.Fatal(err) }
 if err := os.WriteFile(filepath.Join(dir,name),[]byte(value),0600); err != nil { t.Fatal(err) }
}

func TestWindowsJobIdentityAndCompletion(t *testing.T) {
 id := queueFixture(t)
 oldID := thisAddr+ `/user\sub\job.mx3`
 if JobUser(oldID) != "user" || JobByName(oldID) == nil { t.Fatal("Windows path not recognized") }
 if GiveJob("worker:35360") != id { t.Fatal("assignment") }
 if AddFairShare("user/5") != "" { t.Fatal("fair share") }
 writeJobMetadata(t,"host","worker:35360")
 writeJobMetadata(t,"alive",time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano))
 writeJobMetadata(t,"exitstatus","0")
 writeJobMetadata(t,"result.ovf","keep")
 // Deliberately omit the completion RPC: watchdog must discover completion.
 DoWatchdog()
 if JobByName(id).Status() != "FINISHED" { t.Fatal("completion lost") }
 if GiveJob("other:35360") != "" { t.Fatal("completed job offered again") }
 if b,err:=os.ReadFile("user/sub/job.out/result.ovf"); err!=nil || string(b)!="keep" { t.Fatal("results lost") }
 if UpdateJob(oldID)=="" { t.Fatal("legacy completion RPC") }
}

func TestAssignmentSurvivesConcurrentClaimsReloadRestart(t *testing.T) {
 id := queueFixture(t)
 var wg sync.WaitGroup
 grants := make(chan string,16)
 for i:=0;i<16;i++ { wg.Add(1);go func(){ defer wg.Done(); grants<-GiveJob("worker:35360") }() }
 wg.Wait();close(grants)
 n:=0
 for grant:=range grants { if grant!="" { n++; if grant!=id { t.Fatal(grant) } } }
 if n!=1 { t.Fatalf("got %d grants",n) }
 if LoadUserJobs("user")!="" || GiveJob("other:35360")!="" { t.Fatal("reload lost reservation") }
 Users=map[string]*User{}
 if LoadUserJobs("user")!="" || GiveJob("other:35360")!="" { t.Fatal("restart lost reservation") }
 if Rm(id)=="" { t.Fatal("removed an active assignment") }
}

func TestStaleHeartbeatPreservesResultsAndReservation(t *testing.T) {
 id := queueFixture(t)
 if GiveJob("127.0.0.1:1")!=id { t.Fatal("assignment") }
 writeJobMetadata(t,"host","127.0.0.1:1")
 writeJobMetadata(t,"alive",time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano))
 writeJobMetadata(t,"result.ovf","partial")
 DoWatchdog()
 if JobByName(id).Status()!="UNKNOWN" || GiveJob("other:35360")!="" { t.Fatal("uncertain job was not protected") }
 if Rm(id)=="" { t.Fatal("uncertain job deleted") }
 if _,err:=os.Stat("user/sub/job.out/result.ovf");err!=nil { t.Fatal(err) }
 // The prior worker marker is also terminal cancellation, not automatic retry.
 writeJobMetadata(t,"gmag-stopped","1")
 DoWatchdog()
 if JobByName(id).Status()!="CANCELLED" || GiveJob("other:35360")!="" { t.Fatal("cancelled job was offered again") }
 if _,err:=os.Stat("user/sub/job.out/result.ovf");err!=nil { t.Fatal("partial output removed",err) }
 if Rm(id)!="" || GiveJob("other:35360")!=id { t.Fatal("explicit Redo did not requeue") }
}

func TestJobClockOffset(t *testing.T) {
 local := time.Date(2026,1,1,12,0,0,0,time.UTC)
 for _, delta:=range []time.Duration{-time.Minute,time.Minute} {
  remote:=local.Add(delta)
  if !local.Add(jobClockOffset(local,remote)).Equal(remote) { t.Fatal("clock offset sign") }
  if !parseTime(remote.Format(time.RFC3339Nano)).Equal(remote) { t.Fatal("UTC round trip") }
 }
}

func TestCancellationPersistsAcrossReloadAndRestart(t *testing.T) {
 id := queueFixture(t)
 if GiveJob("worker:35360")!=id { t.Fatal("assignment") }
 writeJobMetadata(t,"host","worker:35360")
 writeJobMetadata(t,"alive",time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano))
 writeJobMetadata(t,"result.ovf","partial")
 writeJobMetadata(t,"exitstatus",cancelledExitStatus)
 DoWatchdog()
 if JobByName(id).Status()!="CANCELLED" || !JobByName(id).CanRedo() { t.Fatal("cancelled result not recognized") }
 if GiveJob("other:35360")!="" { t.Fatal("cancelled job offered again") }
 if LoadUserJobs("user")!="" || GiveJob("other:35360")!="" { t.Fatal("reload requeued cancellation") }
 Users=map[string]*User{}
 if LoadUserJobs("user")!="" || GiveJob("other:35360")!="" { t.Fatal("restart requeued cancellation") }
 if JobByName(id).Status()!="CANCELLED" { t.Fatal("lost cancelled state") }
 if b,err:=os.ReadFile("user/sub/job.out/result.ovf");err!=nil || string(b)!="partial" { t.Fatal("partial results lost") }
 if Rm(id)!="" || GiveJob("other:35360")!=id { t.Fatal("explicit Redo failed") }
}

func TestCancellationActionsRendered(t *testing.T) {
 j:=&Job{ID:"origin:35360/user/job.mx3",Output:"origin:35360/user/job.out/",Host:"worker:35360",ExitStatus:cancelledExitStatus}
 var buf bytes.Buffer
 if err:=templ.ExecuteTemplate(&buf,"Job",j);err!=nil { t.Fatal(err) }
 if !strings.Contains(buf.String(),"Cancelled") || !strings.Contains(buf.String(),">Redo</a>") { t.Fatal(buf.String()) }
 j.ExitStatus=""
 j.Reserved=true
 buf.Reset()
 if err:=templ.ExecuteTemplate(&buf,"Job",j);err!=nil { t.Fatal(err) }
 if strings.Contains(buf.String(),">Redo</a>") { t.Fatal("active job exposes Redo") }
}
