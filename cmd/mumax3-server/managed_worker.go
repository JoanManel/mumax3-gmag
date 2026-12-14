package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/controlhttp"
	"github.com/mumax/3/cmd/mumax3-server/internal/gpubinding"
	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
	"github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
	"github.com/mumax/3/cmd/mumax3-server/internal/workerloop"
)

// runManagedWorker is an explicit opt-in development runtime. Its coordination
// policy is explicitly enrolled; there is no migration or implicit initialization.
func runManagedWorker(settings workerSettings, env []string, origins []protectedworker.Config, probe, request, heartbeat, poll time.Duration) (err error) {
	options := *settings.Coordination
	w := gpucontrol.EffectiveWorker{Database: settings.Database, NvidiaSMI: settings.NvidiaSMI, Executable: settings.Executable, WorkDir: settings.WorkDir, SpoolDir: settings.SpoolDir, Cache: settings.Cache, CgroupRoot: settings.CgroupRoot, AdminListen: settings.Listen, AdminToken: settings.AdminToken, UUIDs: settings.UUIDs, Environment: env, ProbeTimeout: probe, RequestTimeout: request, BulkTimeout: origins[0].BulkTimeout, SimulationGUI: settings.SimulationGUI, SimulationKill: settings.SimulationKill, SimulationGUIRemote: settings.remoteGUIFingerprint, HeartbeatInterval: heartbeat, PollInterval: poll}
	for _, o := range origins {
		w.Origins = append(w.Origins, gpucontrol.EffectiveOrigin{Address: o.Origin, OriginID: o.OriginID, Worker: o.Worker, Credential: o.Credential, CA: o.CAPEM})
	}
	// Validate the configured effective descriptor before invoking any GPU probe.
	expected := []gpucontrol.Identity{}
	for slot, uuid := range w.UUIDs {
		expected = append(expected, gpucontrol.Identity{UUID: uuid, Slot: slot})
	}
	prepared, e := gpucontrol.PrepareManagedWorker(w, options, expected)
	if e != nil {
		return e
	}
	if *managedRecoveryInspect{
  report,e:=prepared.InspectRecovery(func()error{return prepared.Verify(w,options,expected)})
  if e!=nil{return e}
  enc:=json.NewEncoder(os.Stdout);enc.SetIndent("","  ")
  return enc.Encode(report)
 }
	if *workerInitialize {
		for _, path := range []string{w.Database, options.Marker} {
			if _, e = os.Lstat(path); !os.IsNotExist(e) {
				return errors.New("managed initialization requires absent database and witness")
			}
		}
	}
	signals, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	var bindings []gpubinding.Binding
	if *workerInitialize {
		bindings, e = gpubinding.Discover(signals, w.NvidiaSMI, w.Executable, w.UUIDs, env, probe)
	} else {
		bindings, e = gpubinding.Inventory(signals, w.NvidiaSMI, w.UUIDs, env, probe)
	}
	if e != nil {
		return e
	}
	inventory := []gpucontrol.Identity{}
	for _, b := range bindings {
		inventory = append(inventory, gpucontrol.Identity{UUID: b.UUID, Slot: b.Slot})
	}
	verify := func() error { return prepared.Verify(w, options, inventory) }
	if e = verify(); e != nil {
		return e
	}
	if signals.Err() != nil {
		return signals.Err()
	}
	if *workerInitialize {
		if e = prepared.Initialize(); e != nil {
			return e
		}
		fmt.Println("Managed development worker initialized; all GPU admissions disabled")
		return nil
	}
	// Bind both separate loopback listeners before opening a managed epoch.
	admin, e := net.Listen("tcp", w.AdminListen)
	if e != nil {
		return e
	}
	defer admin.Close()
	coordination, e := net.Listen("tcp", options.Listen)
	if e != nil {
		return e
	}
	defer coordination.Close()
	if e = verify(); e != nil {
		return e
	}
	rt, e := prepared.Open(verify)
	if e != nil {
		return e
	}
	defer func() { err = errors.Join(err, rt.Close()) }()
	loop, e := workerloop.New(rt.Manager(), bindings, origins, poll)
	if e != nil {
		return e
	}
	control, e := controlhttp.NewWithRecovery(rt.Manager(), w.AdminListen, w.AdminToken, settings.SpoolDir, origins)
	if e != nil {
		return e
	}
	if settings.TrustedLocalBrowser { if e=control.TrustLocalBrowser();e!=nil{return e} }
	// The request budget is explicit in the effective configuration. It bounds
	// HTTP I/O and shutdown of listeners, not the duration of admitted GPU work.
	server := func(h http.Handler) *http.Server {
		return &http.Server{Handler: h, ReadHeaderTimeout: request, ReadTimeout: request, WriteTimeout: request, IdleTimeout: request}
	}
	endpoints := []workerloop.ManagedEndpoint{{Server: server(control), Listener: admin}, {Server: server(rt.Handler()), Listener: coordination}}
	var guardErr error
	e = workerloop.ServeManaged(signals, func(ctx context.Context) { guardErr = loop.ServeGuarded(ctx, rt.VerifyConfiguration, rt.Quiesce) }, rt.Quiesce, endpoints, request)
	return errors.Join(e, guardErr)
}
