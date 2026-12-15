package httpapi

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

const (
	readyBlock   = "retry: 2000\nevent: ready\ndata: {}\n\n"
	changedBlock = "event: changed\ndata: {}\n\n"
	pingBlock    = ": ping\n\n"
)

// streamRecorder is a ResponseWriter for an event stream. Each Flush hands what was written since the last one
// to chunks, which is unbuffered: a test that doesn't read is a client that's slow to read.
type streamRecorder struct {
	header        http.Header
	chunks        chan string
	onWriteHeader func() // if set, runs when the status is written

	mu      sync.Mutex
	status  int
	pending strings.Builder
}

func newStreamRecorder() *streamRecorder {
	return &streamRecorder{header: http.Header{}, chunks: make(chan string)}
}

func (r *streamRecorder) Header() http.Header { return r.header }

func (r *streamRecorder) WriteHeader(status int) {
	r.mu.Lock()
	r.status = status
	r.mu.Unlock()
	if r.onWriteHeader != nil {
		r.onWriteHeader()
	}
}

func (r *streamRecorder) Write(b []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.pending.Write(b)
}

func (r *streamRecorder) Flush() {
	r.mu.Lock()
	chunk := r.pending.String()
	r.pending.Reset()
	r.mu.Unlock()
	r.chunks <- chunk
}

// stream is one GET /events in progress.
type stream struct {
	rec    *streamRecorder
	cancel context.CancelFunc // disconnects the client
	done   chan struct{}      // closed when the handler returns
}

// openStream starts GET /events on srv, with rec, in a new goroutine.
func openStream(srv *Server, rec *streamRecorder) *stream {
	ctx, cancel := context.WithCancel(context.Background())
	s := &stream{rec: rec, cancel: cancel, done: make(chan struct{})}
	req := newRequest("GET", "/api/v1/events", "").WithContext(ctx)
	go func() {
		defer close(s.done)
		srv.ServeHTTP(rec, req)
	}()
	return s
}

// next waits until every goroutine in the bubble is blocked, then returns the chunk the stream is flushing.
// It fails if the stream has nothing to send. Waiting this way never lets the fake clock run on to a ping.
func (s *stream) next(t *testing.T) string {
	t.Helper()
	synctest.Wait()
	select {
	case c := <-s.rec.chunks:
		return c
	default:
		t.Fatal("the stream sent nothing")
		return ""
	}
}

// wantNothing fails if the stream has something to send.
func (s *stream) wantNothing(t *testing.T) {
	t.Helper()
	synctest.Wait()
	select {
	case c := <-s.rec.chunks:
		t.Fatalf("the stream sent %q, want nothing", c)
	default:
	}
}

func (s *stream) ended() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// newEventServer is a Server whose Changes the test sends on. stop drains it and closes Changes, so every
// goroutine it started ends.
func newEventServer() (srv *Server, changes chan struct{}, stop func()) {
	changes = make(chan struct{})
	srv = New(Deps{Changes: changes})
	return srv, changes, func() {
		srv.Drain()
		close(changes)
	}
}

func TestEventsSendReadyOnConnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, _, stop := newEventServer()
		defer stop()
		s := openStream(srv, newStreamRecorder())
		if got := s.next(t); got != readyBlock {
			t.Errorf("first chunk = %q, want %q", got, readyBlock)
		}
		h := s.rec.Header()
		for name, want := range map[string]string{
			"Content-Type":           "text/event-stream",
			"Cache-Control":          "no-cache",
			"X-Content-Type-Options": "nosniff",
		} {
			if got := h.Get(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
		if s.rec.status != http.StatusOK {
			t.Errorf("status = %d, want 200", s.rec.status)
		}
		s.wantNothing(t)
	})
}

func TestEventsChangeRightAfterSubscribingIsNotLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, _, stop := newEventServer()
		defer stop()
		rec := newStreamRecorder()
		// The handler has subscribed, but not sent ready yet.
		rec.onWriteHeader = srv.changes.publish
		s := openStream(srv, rec)
		if got := s.next(t); got != readyBlock {
			t.Fatalf("first chunk = %q, want ready", got)
		}
		if got := s.next(t); got != changedBlock {
			t.Errorf("second chunk = %q, want changed", got)
		}
	})
}

func TestEventsChangedAfterASignal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, changes, stop := newEventServer()
		defer stop()
		a := openStream(srv, newStreamRecorder())
		b := openStream(srv, newStreamRecorder())
		for _, s := range []*stream{a, b} {
			if got := s.next(t); got != readyBlock {
				t.Fatalf("first chunk = %q, want ready", got)
			}
		}
		for range 2 {
			changes <- struct{}{}
			for _, s := range []*stream{a, b} {
				if got := s.next(t); got != changedBlock {
					t.Fatalf("chunk = %q, want changed", got)
				}
			}
		}
		a.wantNothing(t)
		b.wantNothing(t)
	})
}

func TestEventsCoalesceForASlowClient(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, changes, stop := newEventServer()
		defer stop()
		s := openStream(srv, newStreamRecorder())
		if got := s.next(t); got != readyBlock {
			t.Fatalf("first chunk = %q, want ready", got)
		}
		// The client doesn't read: the first changed is stuck in Flush, and the rest pile up as one.
		changes <- struct{}{}
		synctest.Wait()
		for range 4 {
			changes <- struct{}{}
		}
		for range 2 {
			if got := s.next(t); got != changedBlock {
				t.Fatalf("chunk = %q, want changed", got)
			}
		}
		s.wantNothing(t)
	})
}

func TestEventsPing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, _, stop := newEventServer()
		defer stop()
		srv.pingInterval = time.Second
		s := openStream(srv, newStreamRecorder())
		if got := s.next(t); got != readyBlock {
			t.Fatalf("first chunk = %q, want ready", got)
		}
		for range 2 {
			time.Sleep(time.Second)
			if got := s.next(t); got != pingBlock {
				t.Fatalf("chunk = %q, want a ping", got)
			}
		}
		time.Sleep(time.Second / 2)
		s.wantNothing(t)
	})
}

func TestEventsDefaultPingInterval(t *testing.T) {
	if got := New(Deps{}).pingInterval; got != 25*time.Second {
		t.Errorf("pingInterval = %v, want 25s", got)
	}
}

func TestDrainEndsEveryStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, changes, _ := newEventServer()
		defer close(changes)
		streams := []*stream{openStream(srv, newStreamRecorder()), openStream(srv, newStreamRecorder())}
		for _, s := range streams {
			s.next(t)
		}
		srv.Drain()
		synctest.Wait()
		for i, s := range streams {
			if !s.ended() {
				t.Errorf("stream %d is still open after Drain", i)
			}
		}
		if err := srv.Wait(context.Background()); err != nil {
			t.Errorf("Wait = %v, want nil", err)
		}
	})
}

func TestWaitWithoutDrainEndsEveryStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, changes, _ := newEventServer()
		defer close(changes)
		s := openStream(srv, newStreamRecorder())
		s.next(t)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Wait(ctx); err != nil {
			t.Errorf("Wait = %v, want nil", err)
		}
		// Wait returns once the handler has, which can be just before openStream's goroutine marks the stream
		// as ended.
		synctest.Wait()
		if !s.ended() {
			t.Error("the stream is still open after Wait")
		}
	})
}

func TestEventsEndWhenTheClientGoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, _, stop := newEventServer()
		defer stop()
		s := openStream(srv, newStreamRecorder())
		s.next(t)
		s.cancel()
		synctest.Wait()
		if !s.ended() {
			t.Fatal("the stream is still open after the client went")
		}
		srv.changes.mu.Lock()
		n := len(srv.changes.subs)
		srv.changes.mu.Unlock()
		if n != 0 {
			t.Errorf("%d subscribers left, want 0", n)
		}
	})
}

func TestEventsSubscribeAfterCloseIsUnavailable(t *testing.T) {
	// A request that got past the gate just before Drain must not hang on a closed broadcaster.
	srv, changes, _ := newEventServer()
	defer close(changes)
	srv.changes.close()
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, newRequest("GET", "/api/v1/events", ""))
	wantError(t, rec, http.StatusServiceUnavailable, "unavailable")
}

func TestBroadcasterStopsWhenChangesCloses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBroadcaster()
		changes := make(chan struct{})
		done := make(chan struct{})
		go func() {
			b.run(changes)
			close(done)
		}()
		close(changes)
		<-done
	})
}

// TestEventsRefuseHEAD runs through a real server, because the hang it guards against was on the connection: a HEAD
// stream never ended, so the next request on the same connection never got an answer.
func TestEventsRefuseHEAD(t *testing.T) {
	srv, changes, _ := newEventServer()
	defer close(changes)
	ts := httptest.NewServer(srv)
	defer ts.Close()
	// Runs before ts.Close, which waits for every handler: a HEAD stream that never ends fails the test instead
	// of hanging it.
	defer srv.Drain()

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Head(ts.URL + "/api/v1/events")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed || resp.Header.Get("Allow") != "GET" {
		t.Errorf("status, Allow = %d, %q; want 405, GET", resp.StatusCode, resp.Header.Get("Allow"))
	}
	resp, err = client.Get(ts.URL + "/api/v1/nowhere")
	if err != nil {
		t.Fatalf("request after HEAD: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("request after HEAD: status %d, want 404", resp.StatusCode)
	}

	// The other methods' 405 must not offer HEAD either.
	for _, method := range []string{"HEAD", "POST", "DELETE"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, newRequest(method, "/api/v1/events", ""))
		wantError(t, rec, http.StatusMethodNotAllowed, "method_not_allowed")
		if got := rec.Header().Get("Allow"); got != "GET" {
			t.Errorf("%s: Allow = %q, want GET", method, got)
		}
	}
}

// TestEventsOverHTTP runs a stream through a real server, so flushing goes through every layer of the handler.
func TestEventsOverHTTP(t *testing.T) {
	srv, changes, _ := newEventServer()
	defer close(changes)
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// The timeout covers reading the body too, so a stream that never ends fails the test instead of hanging it.
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(ts.URL + "/api/v1/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("status, Content-Type = %d, %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	r := bufio.NewReader(resp.Body)
	readBlock := func() string {
		t.Helper()
		var b strings.Builder
		for {
			line, err := r.ReadString('\n')
			b.WriteString(line)
			if err != nil {
				t.Fatalf("read stream: %v (got %q)", err, b.String())
			}
			if line == "\n" {
				return b.String()
			}
		}
	}
	if got := readBlock(); got != readyBlock {
		t.Fatalf("first block = %q, want ready", got)
	}
	changes <- struct{}{}
	if got := readBlock(); got != changedBlock {
		t.Fatalf("second block = %q, want changed", got)
	}
	srv.Drain()
	if rest, err := io.ReadAll(r); err != nil || len(rest) != 0 {
		t.Errorf("after Drain: rest %q, err %v; want the stream to end", rest, err)
	}
}
