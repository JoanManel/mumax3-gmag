package main

import (
 "log"
 "time"
)

const JobStaleAfter = 120 * time.Second

var runWatchdog = make(chan struct{})

func init() {
 go func() { for range runWatchdog { DoWatchdog() } }()
}

func LoopWatchdog() {
 for {
  WakeupWatchdog("")
  time.Sleep(3 * KeepaliveInterval)
 }
}

func WakeupWatchdog(string) string {
 select {
 default: return "already running"
 case runWatchdog <- struct{}{}: return ""
 }
}

type activityProbe struct { id, host string; job *Job }

// Reconcile disk state first. Only explicit terminal evidence permits recovery;
// network timeouts, old workers and missing processes remain uncertain.
func DoWatchdog() {
 var probes []activityProbe
 WLock()
 for _, u := range Users {
  for _, j := range u.Jobs {
   if !j.active() && !j.Stopped { continue }
   wasUncertain := j.Uncertain
   j.Update()
   if j.ExitStatus != "" { continue }
   if j.Stopped {
    if err := j.Reque(); err != nil { log.Println("requeue failed", j.ID, err) } else { u.nextPtr = 0 }
    continue
   }
   if j.active() && j.Uncertain {
    if !wasUncertain { log.Println("job activity uncertain", j.ID, j.Host) }
    if j.Host != "" { probes = append(probes, activityProbe{j.ID,j.Host,j}) }
   }
  }
  if u.nextPtr >= len(u.Jobs) { u.nextPtr = 0 }
 }
 WUnlock()
 for _, p := range probes {
  result, err := RPCCall(p.host, "JobActivity", p.id)
  WLock()
  if j := JobByName(p.id); j == p.job && j.Host == p.host && j.active() {
   // Refresh again in case completion arrived during the RPC.
   j.Update()
   if j.active() && result == "active" && err == nil { j.Uncertain = false }
  }
  WUnlock()
 }
}
