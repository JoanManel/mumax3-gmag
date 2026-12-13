package workerloop

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// ManagedEndpoint is an already bound loopback listener with a bounded HTTP
// server. The caller transfers ownership of both endpoints to ServeManaged.
type ManagedEndpoint struct {
	Server   *http.Server
	Listener net.Listener
}

// ServeManaged is the process lifecycle, not an admission authority. Quiesce
// must fence all new authority mutations while preserving accepted work. The
// caller closes the durable manager only after this function has returned.
func ServeManaged(ctx context.Context, worker func(context.Context), quiesce func() error, endpoints []ManagedEndpoint, shutdownTimeout time.Duration) error {
	if worker == nil || quiesce == nil || len(endpoints) != 2 || shutdownTimeout <= 0 {
		return errors.New("invalid managed lifecycle")
	}
	for _, ep := range endpoints {
		if ep.Listener != nil {
			defer ep.Listener.Close()
		}
	}
	for _, ep := range endpoints {
		if ep.Listener == nil || ep.Server == nil || ep.Server.Handler == nil || ep.Server.ReadHeaderTimeout <= 0 || ep.Server.ReadTimeout <= 0 || ep.Server.WriteTimeout <= 0 || ep.Server.IdleTimeout <= 0 {
			return errors.New("invalid managed endpoint")
		}
		addr, ok := ep.Listener.Addr().(*net.TCPAddr)
		if !ok || !addr.IP.IsLoopback() {
			return errors.New("managed endpoint must be loopback")
		}
	}
	if endpoints[0].Server == endpoints[1].Server || endpoints[0].Listener == endpoints[1].Listener {
		return errors.New("managed endpoints must be independent")
	}
	if ctx.Err() != nil {
		return quiesce()
	}
	run, cancel := context.WithCancel(context.Background())
	defer cancel()
	joined := make(chan struct{})
	failures := make(chan error, len(endpoints))
	for _, ep := range endpoints {
		go func(ep ManagedEndpoint) { failures <- ep.Server.Serve(ep.Listener) }(ep)
	}
	go func() { defer close(joined); worker(run) }()
	var failure error
	select {
	case <-ctx.Done():
	case failure = <-failures:
		if failure == nil {
			failure = errors.New("managed listener stopped unexpectedly")
		}
	case <-joined:
		failure = errors.New("managed worker stopped unexpectedly")
	}
	// Quiesce BEFORE cancellation: a pending worker may have passed preflight,
	// but must not be able to acquire a new token after this barrier returns.
	fenceErr := quiesce()
	cancel()
	// Stop accepting HTTP traffic immediately; accepted GPU work is not killed.
	shutdown, stop := context.WithTimeout(context.Background(), shutdownTimeout)
	defer stop()
	var shutdownErr error
	for _, ep := range endpoints {
		if e := ep.Server.Shutdown(shutdown); e != nil {
			shutdownErr = errors.Join(shutdownErr, e, ep.Server.Close())
		}
	}
	<-joined
	return errors.Join(failure, fenceErr, shutdownErr)
}
