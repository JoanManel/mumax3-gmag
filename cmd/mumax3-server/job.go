package main

import (
	"log"
	"os"
	"strconv"
	"strings"
	"fmt"
	"time"

	"github.com/mumax/3/httpfs"
	"github.com/mumax/3/util"
)

const cancelledExitStatus = "cancelled"

const MaxRequeue = 10 // maximum number of re-queues, don't run job if re-queued too many times

// compute Job
type Job struct {
	ID string // host/path of the input file, e.g., hostname:port/user/inputfile.mx3
	// in-memory properties:
	RequeCount int         // how many times requeued.
	Error      interface{} // error that cannot be consolidated to disk
	// all of this is cache:
	Output     string    // if exists, points to output ID
	Host       string    // node address in host file (=last host who started this job)
	ExitStatus string    // what's in the exitstatus file
	Start      time.Time // When this job was started, if applicable
	Alive      time.Time // Last time when this job was seen alive
	duration   time.Duration
	Reserved bool
	Uncertain bool
	Stopped bool
}

// Find job belonging to ID
func normalizeJobID(id string) string { return strings.ReplaceAll(id, "\\", "/") }

func JobByName(ID string) *Job {
	ID = normalizeJobID(ID)
	user := Users[BaseDir(LocalPath(ID))]
	if user == nil {
		log.Println("JobByName: no user for", ID)
		return nil
	}
	jobs := user.Jobs

	low := 0
	high := len(jobs) - 1
	mid := -1

	for low <= high {
		mid = (low + high) / 2
		switch {
		case jobs[mid].ID > ID:
			high = mid - 1
		case jobs[mid].ID < ID:
			low = mid + 1
		default:
			low = high + 1 // break for loop :-(
		}
	}

	if mid >= 0 && mid < len(jobs) && jobs[mid].ID == ID {
		return jobs[mid]
	} else {
		log.Println("JobByName: not found:", ID)
		return nil
	}
}

// read job files from storage and update status cache
// A reservation is written before the assignment leaves the origin. It is
// independent of the output directory so reloads/restarts cannot lose it.
func (j *Job) reservationPath() string { return j.LocalPath() + ".gmag-reservation" }

func (j *Job) reserve(node string) error {
 if node == "" { return fmt.Errorf("empty worker") }
 if _, err := os.Stat(j.LocalPath()); err != nil { return err }
 f, err := os.OpenFile(j.reservationPath(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
 if err != nil { return err }
 _, err = f.WriteString(node)
 if err == nil { err = f.Sync() }
 closeErr := f.Close()
 if err == nil { err = closeErr }
 // On any failure leave the reservation in place, fail closed.
 j.Update()
 return err
}

func (j *Job) Update() {
 out := j.LocalOutputDir()
 j.Output, j.Host, j.ExitStatus = "", "", ""
 j.Start, j.Alive, j.duration = time.Time{}, time.Time{}, 0
 j.Reserved, j.Uncertain, j.Stopped = false, false, false
 reservation, err := os.ReadFile(j.reservationPath())
 if err == nil || !os.IsNotExist(err) {
  j.Reserved = true
  j.Host = string(reservation)
  if info, e := os.Stat(j.reservationPath()); e == nil { j.Start = info.ModTime() }
 }
 if _, err := os.Stat(out); err == nil || !os.IsNotExist(err) {
  j.Output = thisAddr + "/" + out
  if host := httpfsRead(out+"host"); host != "" && !j.Reserved { j.Host = host }
  j.ExitStatus = httpfsRead(out+"exitstatus")
  if start := parseTime(httpfsRead(out+"start")); !start.IsZero() { j.Start = start }
  j.Alive = parseTime(httpfsRead(out+"alive"))
  j.duration = time.Duration(atoi(httpfsRead(out+"duration")))
  // Previous queue-safety workers publish this marker after process exit and all writes.
  // Treat it as cancellation, including during a rolling update.
  j.Stopped = httpfsRead(out+"gmag-stopped") == "1"
 }
 if j.active() {
  last := j.Alive
  if last.IsZero() { last = j.Start }
  j.Uncertain = j.Host == "" || time.Since(last) > JobStaleAfter || time.Until(last) > JobStaleAfter
 }
}

// A missing heartbeat or a negative RPC is never proof of termination.
func (j *Job) active() bool {
 return j.ExitStatus == "" && !j.Stopped && (j.Reserved || (j.Output != "" && j.Host != ""))
}

// Called only with the queue lock held, after verifying terminal state.
func (j *Job) Reque() error {
 j.Update()
 if j.active() { return fmt.Errorf("job still active or uncertain") }
 if err := os.RemoveAll(j.LocalOutputDir()); err != nil { return err }
 if err := os.Remove(j.reservationPath()); err != nil && !os.IsNotExist(err) { return err }
 log.Println("requeue", j.ID)
 j.RequeCount++
 j.Update()
 return nil
}

func SetJobError(ID string, err interface{}) {
	log.Println("SetJobErr", ID, err)
	WLock()
	defer WUnlock()
	j := JobByName(ID)
	if j == nil {
		return
	}
	j.Error = err
}

// How long job has been running, if running.
func (j *Job) Duration() time.Duration {
	if j.Start.IsZero() {
		return 0
	}
	if j.duration != 0 {
		return j.duration
	}
	if j.IsRunning() {
		return Since(time.Now(), j.Start)
	}
	return 0 // unknown duration
}

// user name for this job ID
func (j *Job) User() string {
	return JobUser(j.ID)
}

// user name for this job ID
func JobUser(ID string) string {
	return BaseDir(LocalPath(ID))
}

// local path of input file
func (j *Job) LocalPath() string {
	return LocalPath(j.ID)
}

// local path of input file, without host prefix. E.g.:
//
//	host:123/user/file.mx3 -> user/file.mx3
func LocalPath(ID string) string {
	host := JobHost(ID)
	if len(host)+1 >= len(ID) {
		log.Println("Invalid LocalPath call on", ID)
		return ""
	}
	return ID[len(host)+1:]
}

// local path of output dir
func (j *Job) LocalOutputDir() string {
	return OutputDir(j.LocalPath())
}

// output directory for input file
func OutputDir(path string) string {
	return util.NoExt(path) + ".out/"
}

// insert "/fs" in front of url path
func (*Job) FS(id string) string {
	return FS(id)
}

// insert "/fs" in front of url path
func FS(id string) string {
	return BaseDir(id) + "/fs/" + LocalPath(id)
}

// is job queued?
func (j *Job) IsQueued() bool {
	return !j.Reserved && !j.Uncertain && j.Output == "" && j.RequeCount < MaxRequeue
}

// is job running?
func (j *Job) IsRunning() bool {
	return j.active() && !j.Uncertain
}

// Host of job with this ID (=first path element). E.g.:
//
//	host:123/user/file.mx3 -> host:123
func JobHost(ID string) string {
	return BaseDir(ID)
}

// Job status number queued, running,...
type Status int

const (
	QUEUED Status = iota
	RUNNING
	FINISHED
	FAILED
	CANCELLED
)

var statusString = map[Status]string{
	QUEUED:   "QUEUED",
	RUNNING:  "RUNNING",
	FINISHED: "FINISHED",
	FAILED:   "FAILED",
	CANCELLED: "CANCELLED",
}

func (s Status) String() string {
	return statusString[s]
}

// human-readable status string (for gui)
func (j *Job) Status() string {
	if j.IsQueued() {
		return QUEUED.String()
	}
	if j.ExitStatus == "0" {
		return FINISHED.String()
	}
	if j.ExitStatus == cancelledExitStatus || (j.ExitStatus == "" && j.Stopped) {
		return CANCELLED.String()
	}
	if j.Uncertain { return "UNKNOWN" }
	if j.ExitStatus == "" && j.Host == "" {
		return FINISHED.String()
	}
	if j.IsRunning() {
		return RUNNING.String()
	}
	if j.ExitStatus != "" && j.ExitStatus != "0" {
		return FAILED.String()
	}
	return "UNKNOWN"
}

// Redo is only available for terminal output, never active or uncertain work.
func (j *Job) CanRedo() bool { return j.Output != "" && !j.active() && !j.Uncertain }

// remove job output and explicitly requeue
func Rm(URL string) string {
 WLock()
 defer WUnlock()
 j := JobByName(URL)
 if j == nil { return "no such job" }
 if err := j.Reque(); err != nil { return err.Error() }
 if u := Users[j.User()]; u != nil { u.nextPtr = 0 }
 return ""
}

// check if path exists
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// atoi, does not return error
func atoi(a string) int64 {
	i, _ := strconv.ParseInt(a, 10, 64)
	return i
}

// return file content as string, no errors
func httpfsRead(fname string) string {
	data, err := httpfs.Read(fname)
	if err != nil {
		return ""
	}
	return string(data)
}

