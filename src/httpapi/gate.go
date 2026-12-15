package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"sync"
)

// gate counts the requests in progress, and once closed answers new ones with 503. Checking for closed and joining
// the count happen under one lock, so no request can join once the gate is closed, and waiting for the count
// to reach zero is safe.
type gate struct {
	mu      sync.Mutex
	closed  bool
	running int
	idle    chan struct{} // closed once the gate is closed and nothing is running
}

func newGate() *gate {
	return &gate{idle: make(chan struct{})}
}

func (g *gate) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.enter() {
			writeError(w, fmt.Errorf("%s %s: %w", r.Method, r.URL.Path, errUnavailable))
			return
		}
		defer g.leave()
		next.ServeHTTP(w, r)
	})
}

func (g *gate) enter() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return false
	}
	g.running++
	return true
}

func (g *gate) leave() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.running--
	g.signalIdle()
}

func (g *gate) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = true
	g.signalIdle()
}

// signalIdle closes idle when the gate is closed and empty. The caller holds mu.
func (g *gate) signalIdle() {
	if !g.closed || g.running > 0 {
		return
	}
	select {
	case <-g.idle:
	default:
		close(g.idle)
	}
}

// wait closes the gate and waits until no request is running, or until ctx ends. Then it returns ctx.Err()
// and how many requests are still running.
func (g *gate) wait(ctx context.Context) (running int, err error) {
	g.close()
	select {
	case <-g.idle:
		return 0, nil
	case <-ctx.Done():
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.running, ctx.Err()
	}
}

// Drain starts the shutdown: new requests get 503 unavailable, and every event stream ends, since streams never end
// on their own. It's meant for http.Server.RegisterOnShutdown, so that Shutdown can finish.
func (s *Server) Drain() {
	s.gate.close()
	s.changes.close()
}

// Wait does what Drain does, in case Drain hasn't run, and waits until no handler is running. Ending the streams
// matters there too: they never end on their own, so they would hold Wait until ctx ends. If ctx ends first,
// it logs how many are still running and returns ctx.Err(). The count goes only to the server's log.
//
// After http.Server.Close, Go doesn't stop the handlers behind the dropped connections, so one may still be
// inside a Store.Update. Wait is what makes it safe to close the store afterwards.
func (s *Server) Wait(ctx context.Context) error {
	s.Drain()
	running, err := s.gate.wait(ctx)
	if err != nil {
		s.deps.Logger.Error("handlers still running at shutdown", "count", running)
	}
	return err
}
