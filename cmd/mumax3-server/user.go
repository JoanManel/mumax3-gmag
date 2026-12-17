package main

import "log"


type User struct {
	Jobs      []*Job
	FairShare float64 // Used-up compute time in the past (decays)
	nextPtr   int     // pointer suggesting next job to start. Reset on re-scan. len(Jobs) means no queued job
}

func NewUser() *User {
	return &User{}
}

// nextJob looks for the next free job in the list.
// it does a tiny bit of linear search, starting from nextPtr.
func (u *User) giveJob(node string) *Job {
	for {
		index := u.nextJobPtr()
		if index >= len(u.Jobs) { return nil }
		u.nextPtr++
		j := u.Jobs[index]
		j.Update() // recheck disk before admitting
		if !j.IsQueued() { continue }
		if err := j.reserve(node); err != nil {
			log.Println("reservation failed", j.ID, err)
			j.Update()
			continue
		}
		return j
	}
}

func (u *User) HasJob() bool {
	i := u.nextJobPtr()
	return i < len(u.Jobs)
}

// returns
func (u *User) nextJobPtr() int {
	for ; u.nextPtr < len(u.Jobs); u.nextPtr++ {
		j := u.Jobs[u.nextPtr]
		if j.IsQueued() {
			return u.nextPtr
		}
	}
	return u.nextPtr
}

