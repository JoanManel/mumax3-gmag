package workerloop

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func lifecycleEndpoints(t *testing.T) []ManagedEndpoint {
	t.Helper()
	endpoints := []ManagedEndpoint{}
	for i := 0; i < 2; i++ {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _ = l.Close() })
		srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }), ReadHeaderTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second}
		endpoints = append(endpoints, ManagedEndpoint{srv, l})
	}
	return endpoints
}
func TestManagedLifecycleFenceBeforeCancelAndJoin(t *testing.T) {
	eps := lifecycleEndpoints(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var fenced atomic.Bool
	var finished atomic.Bool
	started := make(chan struct{})
	allowFinish := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		result <- ServeManaged(ctx, func(c context.Context) {
			close(started)
			<-c.Done()
			if !fenced.Load() {
				t.Error("cancel before fence")
			}
			<-allowFinish
			finished.Store(true)
		}, func() error { fenced.Store(true); return nil }, eps, time.Second)
	}()
	<-started
	client := &http.Client{Timeout: time.Second}
	for _, ep := range eps {
		resp, e := client.Get("http://" + ep.Listener.Addr().String())
		if e != nil {
			t.Fatal(e)
		}
		resp.Body.Close()
		if resp.StatusCode != 204 {
			t.Fatal(resp.StatusCode)
		}
	}
	stop()
	deadline := time.After(2 * time.Second)
	for !fenced.Load() {
		select {
		case <-deadline:
			t.Fatal("fence not reached")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	select {
	case <-result:
		t.Fatal("returned before worker completion")
	default:
	}
	close(allowFinish)
	if e := <-result; e != nil {
		t.Fatal(e)
	}
	if !finished.Load() {
		t.Fatal("worker not joined")
	}
	for _, ep := range eps {
		if c, e := net.DialTimeout("tcp", ep.Listener.Addr().String(), time.Second); e == nil {
			c.Close()
			t.Fatal("listener remains open")
		}
	}
}
func TestManagedLifecycleListenerFailureFences(t *testing.T) {
	eps := lifecycleEndpoints(t)
	_ = eps[0].Listener.Close()
	var fenced atomic.Bool
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := ServeManaged(ctx, func(c context.Context) {
		<-c.Done()
		if !fenced.Load() {
			t.Error("missing fence")
		}
	}, func() error { fenced.Store(true); return nil }, eps, time.Second)
	if err == nil || !fenced.Load() {
		t.Fatal(err)
	}
}
func TestManagedLifecycleQuiesceFailurePropagates(t *testing.T) {
	eps := lifecycleEndpoints(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	failure := errors.New("fence failed")
	if err := ServeManaged(ctx, func(context.Context) { t.Error("worker started after cancel") }, func() error { return failure }, eps, time.Second); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}
