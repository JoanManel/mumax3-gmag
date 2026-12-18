package main

/*
	Compute service runs jobs on this node's GPUs, if any.
*/

import (
	"fmt"
	"io"
	"log"
	"os/exec"
	"strings"
	"time"

	"github.com/mumax/3/httpfs"
	"github.com/mumax/3/util"
)

var (
	MumaxVersion string
	GPUs         []string
	Processes    = make(map[string]*Process) // job id -> process
)

// Process is a running simulation process
type Process struct {
	*exec.Cmd
	Start     time.Time
	Out       io.WriteCloser
	ID        string
	OutputURL string
	GUI       string
	Killed    bool
}

func (p *Process) Host() string {
	return JobHost(p.OutputURL)
}

// Runs a compute service on this node, if GPUs are available.
// The compute service asks storage nodes for a job, runs it,
// saves results over httpfs and notifies storage when ready.
func RunComputeService() {

	if len(GPUs) == 0 {
		return
	}

	// queue of available GPU numbers
	idle := make(chan int, len(GPUs))
	for i := range GPUs {
		idle <- i
	}

	for {
		gpu := <-idle // take an available GPU
		GUIAddr := fmt.Sprint(thisHost+":", GUI_PORT+gpu)
		ID := WaitForGPUJob(gpu) // take an available job
		if ID == "" {
			idle <- gpu
			time.Sleep(200 * time.Millisecond)
			continue
		}
		go func() {
			var p *Process
			defer func() {
				// remove from "running" list
				WLock()
				if p != nil && Processes[ID] == p { delete(Processes, ID) }
				WUnlock()
				// add GPU number back to idle stack
				gpuPermissions.finish(gpu)
				idle <- gpu
			}()

			p = NewProcess(ID, gpu, GUIAddr)
			if p == nil {
				return
			}

			WLock()
			Processes[ID] = p
			WUnlock()

			p.Run()

			reply, err := RPCCall(JobHost(ID), "UpdateJob", ID)
			if err != nil || reply == "" { log.Println("UpdateJob failed", ID, reply, err) }

		}()
	}
}

func WaitForJob() string {
	ID := FindJob()
	for ID == "" {
		time.Sleep(2 * time.Second) // TODO: don't poll
		ID = FindJob()
	}
	return ID
}

func FindJob() string { return findJobForGPU(-1) }

func findJobForGPU(gpu int) string {

	// quickly list peers first
	RLock()
	p := make([]string, 0, len(peers))
	for addr := range peers {
		p = append(p, addr)
	}
	RUnlock()
	// TODO: pick peers fairly

	// then do slow RPC calls without blocking the rest of the program
	for _, addr := range p {
		if gpu >= 0 && !gpuPermissions.begin(gpu) { return "" }
		ID, _ := RPCCall(addr, "GiveJob", thisAddr)
		ID = normalizeJobID(ID)
		if gpu >= 0 && ID == "" { gpuPermissions.finish(gpu) }
		if ID != "" {
			return ID
		}
	}
	return ""
}

// RPC-callable function kills job corresponding to given job id.
// The job has to be running on this node.
func Kill(id string) string {
	log.Println("KILL", id)

	WLock() // modifies Cmd state
	defer WUnlock()

	job := Processes[normalizeJobID(id)]
	if job == nil {
		return fmt.Sprintf("kill %v: job not running.", id)
	}
	if job.Cmd.Process == nil { return "job is starting" }
	err := job.Cmd.Process.Kill()
	if err != nil {
		return err.Error()
	}
	job.Killed = true
	return "" // OK
}

// prepare exec.Cmd to run mumax3 compute process
func NewProcess(ID string, gpu int, webAddr string) *Process {
	// prepare command
	inputURL := "http://" + ID
	command := *flag_mumax
	gpuFlag := fmt.Sprint(`-gpu=`, gpu)
	httpFlag := fmt.Sprint(`-http=`, webAddr)
	cacheFlag := fmt.Sprint(`-cache=`, *flag_cachedir)
	forceFlag := `-f=0`
	cmd := exec.Command(command, gpuFlag, httpFlag, cacheFlag, forceFlag, inputURL)
	if len(gpuUUIDs) > 0 {
		cmd = exec.Command(command, "-gpu=0", httpFlag, cacheFlag, forceFlag, inputURL)
		cmd.Env = singleGPUEnv(cmd.Environ(), gpuUUIDs[gpu])
	}

	// Pipe stdout, stderr to log file over httpfs
	outDir := util.NoExt(inputURL) + ".out"
	errMkdir := httpfs.Mkdir(outDir)
	if errMkdir != nil {
		log.Println("makeProcess", ID, errMkdir) // leave the assignment uncertain
		return nil
	}

	out, errD := httpfs.Create(outDir + "/stdout.txt")
	if errD != nil {
		log.Println("makeProcess", ID, errD)
		if err := httpfs.Put(outDir+"/exitstatus", []byte("1")); err != nil { log.Println(err) }
		RPCCall(JobHost(ID), "UpdateJob", ID)
		return nil
	}
	cmd.Stderr = out
	cmd.Stdout = out

	return &Process{ID: ID, Cmd: cmd, Start: time.Now(), Out: out, OutputURL: OutputDir(inputURL), GUI: webAddr}
}

// Positive evidence only: absence does not prove that a reserved attempt
// has stopped (the request could still be in flight or the server restarted).
func JobActivity(id string) string {
 RLock()
 defer RUnlock()
 if Processes[normalizeJobID(id)] != nil { return "active" }
 return "unknown"
}

func (p *Process) Run() {
 log.Println("=> exec  ", p.Path, p.Args)
 put := func(name, value string) bool {
  if err := httpfs.PutTimeout(p.OutputURL+name, []byte(value), 5*time.Second); err != nil {
   log.Println("job metadata", p.ID, name, err)
   return false
  }
  return true
 }
 // Current origins provide a timezone-independent clock. Retain the old
 // timestamp representation for an older origin during a rolling upgrade.
 localStart := time.Now()
 remoteStart, modern := askJobClock(p.Host())
 if remoteStart.IsZero() { remoteStart = localStart }
 offset := jobClockOffset(localStart, remoteStart)
 format := time.UnixDate
 if modern { format = time.RFC3339Nano }
 stamp := func(t time.Time) string {
  adjusted := t.Add(offset)
  if modern { return adjusted.UTC().Format(format) }
  return adjusted.In(remoteStart.Location()).Format(format)
 }
 put("host", thisAddr)
 put("start", stamp(localStart))
 put("alive", stamp(time.Now()))

 WLock()
 err1 := p.Cmd.Start()
 WUnlock()
 stop, done := make(chan struct{}), make(chan struct{})
 go func() {
  defer close(done)
  tick := time.NewTicker(KeepaliveInterval)
  defer tick.Stop()
  for {
   select {
   case <-stop: return
   case t := <-tick.C: put("alive", stamp(t))
   }
  }
 }()
 var err2 error
 if err1 == nil { err2 = p.Cmd.Wait() }
 close(stop)
 <-done
 nanos := time.Since(localStart).Nanoseconds()
 WLock()
 killed := p.Killed
 WUnlock()
 status := 0
 if err1 != nil || err2 != nil {
  log.Println(p.Path, p.Args, err1, err2)
  status = 1
 }
 // Complete all output and metadata before publishing terminal evidence.
 if err := p.Out.Close(); err != nil {
  log.Println("close job output", p.ID, err)
  return // fail closed; do not authorize a retry
 }
 if !put("duration", fmt.Sprint(nanos)) { return }
 if killed {
  put("killed", stamp(time.Now()))
  // An operator cancellation is terminal, not permission to retry.
  put("exitstatus", cancelledExitStatus)
 } else {
  put("exitstatus", fmt.Sprint(status))
 }
 if status == 0 && !killed {
  ret, err := RPCCall(p.Host(), "AddFairShare", JobUser(p.ID)+"/"+fmt.Sprint(nanos/1e9))
  if err != nil || ret != "" { log.Println("***ERR: AddFairShare", JobUser(p.ID), ret, err) }
 }
 log.Println("job process ended", p.ID, "status", status, "killed", killed)
}

func (p *Process) Duration() time.Duration { return Since(time.Now(), p.Start) }

func DetectGPUs() {
	if GPUs != nil {
		panic("multiple DetectGPUs() calls")
	}

	for i := 0; i < MAXGPU; i++ {
		gpuflag := fmt.Sprint("-gpu=", i)
		out, err := exec.Command(*flag_mumax, "-test", gpuflag).Output()
		if err == nil {
			info := string(out)
			if strings.HasSuffix(info, "\n") {
				info = info[:len(info)-1]
			}
			log.Println("gpu", i, ":", info)
			GPUs = append(GPUs, info)
		}
	}
}

func DetectMumax() {
	out, err := exec.Command(*flag_mumax, "-test", "-v").CombinedOutput()
	info := string(out)
	if err == nil {
		split := strings.SplitN(info, "\n", 2)
		version := split[0]
		log.Println("have", version)
		MumaxVersion = version
	} else {
		MumaxVersion = fmt.Sprint(*flag_mumax, "-test", ": ", err, info)
	}
}

// RPC-callable function, answers by this node's time
func WhatsTheTime(string) string {
	return time.Now().Format(time.UnixDate)
}

func AskTime(host string) time.Time {
	str, _ := RPCCall(host, "WhatsTheTime", "")
	return parseTime(str)
}

func WhatsTheTimeUTC(string) string { return time.Now().UTC().Format(time.RFC3339Nano) }

func askJobClock(host string) (time.Time, bool) {
 str, err := RPCCall(host, "WhatsTheTimeUTC", "")
 if err == nil {
  if t, e := time.Parse(time.RFC3339Nano, str); e == nil { return t, true }
 }
 return AskTime(host), false
}

func parseTime(str string) time.Time {
 if t, err := time.Parse(time.RFC3339Nano, str); err == nil { return t }
 t, _ := time.ParseInLocation(time.UnixDate, str, time.Local)
 return t
}

func jobClockOffset(local, remote time.Time) time.Duration { return remote.Sub(local) }
