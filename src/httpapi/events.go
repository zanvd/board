package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// pingInterval is how often an event stream sends a comment line, to keep the connection open through
// browsers and to notice clients that have gone.
const pingInterval = 25 * time.Second

// broadcaster passes the one Watch's signals on to every connected event stream.
type broadcaster struct {
	mu     sync.Mutex
	subs   map[chan struct{}]struct{}
	closed bool
	done   chan struct{} // done is closed by close, which ends every stream
}

func newBroadcaster() *broadcaster {
	return &broadcaster{subs: map[chan struct{}]struct{}{}, done: make(chan struct{})}
}

// run publishes every signal from changes until it's closed.
func (b *broadcaster) run(changes <-chan struct{}) {
	for range changes {
		b.publish()
	}
}

// subscribe returns a channel that receives a value after every signal, or false once the broadcaster is closed.
// The channel holds one value, so a stream that's slow to read has at most one change pending.
func (b *broadcaster) subscribe() (chan struct{}, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, false
	}
	ch := make(chan struct{}, 1)
	b.subs[ch] = struct{}{}
	return ch, true
}

func (b *broadcaster) unsubscribe(ch chan struct{}) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.subs, ch)
}

func (b *broadcaster) publish() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- struct{}{}:
		default: // one is already pending
		}
	}
}

// close ends every stream, and makes later subscribes fail.
func (b *broadcaster) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.closed {
		b.closed = true
		close(b.done)
	}
}

// streamEvents is GET /events, a Server-Sent Events stream with only ready and changed.
func (s *Server) streamEvents(w http.ResponseWriter, r *http.Request) error {
	// The router refuses HEAD here.
	// Subscribe before anything is sent, so that no change can slip in between ready and the subscription.
	sub, ok := s.changes.subscribe()
	if !ok {
		return fmt.Errorf("event stream: %w", errUnavailable)
	}
	defer s.changes.unsubscribe(sub)

	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)

	// send writes one block and flushes it. Once the status is written, there's no error response left to give,
	// so a failed write just ends the stream: the client has gone.
	send := func(block string) bool {
		if _, err := io.WriteString(w, block); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	// One block: a client reconnects after 2s, and reloads what it shows on every ready.
	if !send("retry: 2000\nevent: ready\ndata: {}\n\n") {
		return nil
	}
	ping := time.NewTicker(s.pingInterval)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case <-s.changes.done:
			return nil
		case <-sub:
			if !send("event: changed\ndata: {}\n\n") {
				return nil
			}
		case <-ping.C:
			if !send(": ping\n\n") {
				return nil
			}
		}
	}
}
