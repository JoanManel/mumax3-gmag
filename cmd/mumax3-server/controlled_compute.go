package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

// controlledCompute reuses the upstream process and peer services. The
// integration is deliberately not selectable from main until durable admission,
// GPU identity and verified publication are available.
type controlledCompute struct {
	manager *gpucontrol.Manager
	// verify must prove terminal publication; a nil callback never certifies it.
	verify func(string) error
}

func (c *controlledCompute) run() {
	for _, s := range c.manager.Snapshot() {
		go c.slotLoop(s.Identity)
	}
}

func (c *controlledCompute) slotLoop(id gpucontrol.Identity) {
	for {
		RLock()
		addresses := make([]string, 0, len(peers))
		for addr := range peers {
			addresses = append(addresses, addr)
		}
		RUnlock()
		job, token, err := claimLegacy(c.manager, id.UUID, addresses, func(peer string) (string, error) {
			return legacyClaimRPC(context.Background(), peer, thisAddr)
		})
		if err != nil {
			if token != (gpucontrol.Token{}) {
				log.Printf("controlled claim %s: %v", id.UUID, err)
				return // uncertainty is retained; no automatic recovery
			}
		} else if job != "" {
			err = runAccepted(c.manager, token, job, func() error {
				return runOriginalProcess(job, id.Slot)
			}, c.verify)
			if err != nil {
				log.Printf("controlled execution %s: %v", id.UUID, err)
				return // retain ownership on any unverified completion
			}
		}
		time.Sleep(2 * time.Second)
	}
}

// runAccepted never consults eligibility again: the grant owns the slot even
// if permission was revoked during its RPC. Only verified completion clears it.
func runAccepted(m *gpucontrol.Manager, token gpucontrol.Token, job string, execute func() error, verify func(string) error) error {
	fail := func(err error) error {
		if e := m.MarkUncertain(token, err.Error()); e != nil {
			return fmt.Errorf("%v; retaining token: %w", err, e)
		}
		return err
	}
	if err := m.Start(token); err != nil { return fail(err) }
	if err := execute(); err != nil { return fail(err) }
	if err := m.Finish(token); err != nil { return fail(err) }
	if verify == nil { return fail(fmt.Errorf("terminal publication has no verifier")) }
	if err := verify(job); err != nil { return fail(err) }
	return m.Complete(token)
}

// Use the original constructor, process runner, running-process registry and
// origin notification. An UpdateJob acknowledgement alone is not proof of
// terminal publication, because upstream Process.Run ignores write failures.
func runOriginalProcess(job string, gpu int) error {
	p := NewProcess(job, gpu, fmt.Sprint(thisHost+":", GUI_PORT+gpu))
	if p == nil { return fmt.Errorf("original process preparation failed") }
	WLock()
	Processes[job] = p
	WUnlock()
	defer func() {
		WLock()
		delete(Processes, job)
		WUnlock()
	}()
	p.Run()
	reply, err := RPCCall(JobHost(job), "UpdateJob", job)
	if err != nil { return err }
	if reply != "updated "+job { return fmt.Errorf("origin did not acknowledge job update") }
	return nil
}
