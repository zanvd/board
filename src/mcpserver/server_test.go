package mcpserver

import (
	"bytes"
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"board/config"
	"board/tracker"
	"board/tracker/trackertest"
	"board/update"
)

type fakeSettings struct {
	mu   sync.Mutex
	rows map[string]string
}

func (s *fakeSettings) GetSetting(key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.rows[key]
	return v, ok, nil
}

func (s *fakeSettings) SetSetting(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rows == nil {
		s.rows = map[string]string{}
	}
	s.rows[key] = value
	return nil
}

var _ config.Store = (*fakeSettings)(nil)

// fakeChecker answers every update check with what answer last set: at first a result with nothing newer.
type fakeChecker struct {
	mu     sync.Mutex
	result update.Result
	err    error
}

func (c *fakeChecker) Check(context.Context) (update.Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.result, c.err
}

// answer sets what every later check returns, such as update.ErrNotConfigured or a failure as err.
func (c *fakeChecker) answer(result update.Result, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.result, c.err = result, err
}

// testClockStart is the time a test server's clock reads until the test moves it.
var testClockStart = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func testDeps(store tracker.Store, clock tracker.Clock) Deps {
	return Deps{
		Service:  tracker.NewService(store, clock),
		Settings: &fakeSettings{},
		Checker:  &fakeChecker{},
		Author:   "claude",
		Version:  "v1.2.3",
		DBPath:   "/data/board.db",
	}
}

// newServer is a test server on store, for a test that needs a store of its own. Tool tests use newTestServer.
func newServer(store tracker.Store) *Server {
	return New(testDeps(store, trackertest.NewClock(testClockStart)))
}

// testServer is a server on the in-memory store, with what it was built from in the test's reach: store, to
// set up data (see seedProject) or make a call fail (FailOn); clock, to move time on, such as before a write
// that should make an earlier updated_at stale; settings, to store a value directly; checker, to set what the
// update check answers.
type testServer struct {
	*Server
	store    *trackertest.Store
	clock    *trackertest.Clock
	settings *fakeSettings
	checker  *fakeChecker
}

// newTestServer is a test server on an empty store. Each edit changes the dependencies before New, such as
// the default comment author. An edit that replaces Settings or Checker leaves that field of the test server unused.
func newTestServer(edits ...func(*Deps)) *testServer {
	store, clock := trackertest.NewStore(), trackertest.NewClock(testClockStart)
	d := testDeps(store, clock)
	ts := &testServer{store: store, clock: clock, settings: d.Settings.(*fakeSettings), checker: d.Checker.(*fakeChecker)}
	for _, edit := range edits {
		edit(&d)
	}
	ts.Server = New(d)
	return ts
}

// runningServer is a server running in the background on one end of an in-memory transport.
type runningServer struct {
	cancel context.CancelFunc
	done   chan error // gets Run's result
}

func startInMemory(srv *Server) (*runningServer, mcp.Transport) {
	st, ct := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	r := &runningServer{cancel: cancel, done: make(chan error, 1)}
	go func() { r.done <- srv.Run(ctx, st) }()
	return r, ct
}

func connectClient(t *testing.T, ct mcp.Transport) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil)
	cs, err := client.Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	return cs
}

func TestClientReceivesNameVersionAndInstructions(t *testing.T) {
	t.Parallel()
	r, ct := startInMemory(newServer(trackertest.NewStore()))
	defer r.cancel()
	cs := connectClient(t, ct)

	init := cs.InitializeResult()
	if init.ServerInfo.Name != "board" || init.ServerInfo.Version != "v1.2.3" {
		t.Errorf("server info = %q %q, want board v1.2.3", init.ServerInfo.Name, init.ServerInfo.Version)
	}
	if init.Instructions != instructions() {
		t.Errorf("instructions = %q, want %q", init.Instructions, instructions())
	}

	// The client hanging up, like stdin closing, is a normal stop.
	if err := cs.Close(); err != nil {
		t.Fatalf("close client: %v", err)
	}
	select {
	case err := <-r.done:
		if err != nil {
			t.Errorf("Run = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run didn't return after the client hung up")
	}
}

func TestRunReturnsNilWhenCancelled(t *testing.T) {
	t.Parallel()
	r, ct := startInMemory(newServer(trackertest.NewStore()))
	cs := connectClient(t, ct)
	defer cs.Close()
	r.cancel()
	select {
	case err := <-r.done:
		if err != nil {
			t.Errorf("Run = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run didn't return after its context ended")
	}
}

func TestInstructionsNameEveryStatusAndLinkKind(t *testing.T) {
	t.Parallel()
	got := instructions()
	for _, s := range tracker.Statuses {
		if want := "- " + string(s) + " (" + s.Label() + ")\n"; !strings.Contains(got, want) {
			t.Errorf("instructions lack the status line %q", want)
		}
	}
	for _, k := range tracker.LinkKinds {
		sentence := linkSentences[k]
		if sentence == "" {
			t.Errorf("link kind %q has no sentence", k)
			continue
		}
		if want := "- " + string(k) + ": " + sentence + " Label: " + k.Label() + ".\n"; !strings.Contains(got, want) {
			t.Errorf("instructions lack the link kind line %q", want)
		}
	}
	for _, want := range []string{
		"0 is the top",
		"<KEY>-<number>, such as BRD-12",
		"2-10 characters: A-Z first, then A-Z or 0-9",
		"Confirm with the user before any delete",
		"On an update conflict, don't overwrite unless the user says so",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("instructions lack %q", want)
		}
	}
}

// closingStore is the in-memory store with a Close, like the real one. Close records whether a store call was
// still running.
type closingStore struct {
	*trackertest.Store
	mu          sync.Mutex
	running     int
	closed      bool
	closedUnder bool // Close ran while a call was running
}

func (s *closingStore) View(fn func(tracker.Tx) error) error {
	s.enter()
	defer s.leave()
	return s.Store.View(fn)
}

func (s *closingStore) Update(fn func(tracker.Tx) error) error {
	s.enter()
	defer s.leave()
	return s.Store.Update(fn)
}

func (s *closingStore) enter() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running++
}

func (s *closingStore) leave() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running--
}

func (s *closingStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.closedUnder = s.running > 0
	return nil
}

// blockingServer is a server with a test-only tool, "block", that lists the projects while the store's
// LoadProjects waits for release. entered is closed once the call has reached the store.
func blockingServer() (srv *Server, store *closingStore, entered, release chan struct{}) {
	store = &closingStore{Store: trackertest.NewStore()}
	entered, release = make(chan struct{}), make(chan struct{})
	store.FailOn(func(op, _ string) error {
		if op == "LoadProjects" {
			close(entered)
			<-release
		}
		return nil
	})
	srv = newServer(store)
	mcp.AddTool(
		srv.mcp,
		&mcp.Tool{Name: "block"},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			_, err := srv.deps.Service.ListProjects()
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "done"}}}, nil, err
		},
	)
	return srv, store, entered, release
}

// pipes connects a server over an IOTransport, as on stdin and stdout, to a client transport. Closing the
// client's connection ends the server's input, like stdin closing. The server leaves its output open, as it
// does stdout, so exit closes it, as the process ending would.
func pipes() (server *IOTransport, client mcp.Transport, exit func()) {
	toServer, fromClient := io.Pipe()
	fromServer, toClient := io.Pipe()
	return NewIOTransport(toServer, toClient), &mcp.IOTransport{Reader: fromServer, Writer: fromClient},
		func() { toClient.Close() }
}

// TestStoreIsNotClosedUnderARunningToolCall stops the server while a tool call waits in the store, both ways
// it can stop, and closes the store as soon as Run returns, as main does. Either way is a normal stop, even
// though the call's answer can no longer be sent.
func TestStoreIsNotClosedUnderARunningToolCall(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// stop stops the server: hangup is the client's end of the transport, cancel ends Run's context.
		stop func(hangup io.Closer, cancel context.CancelFunc)
	}{
		{"cancelled", func(_ io.Closer, cancel context.CancelFunc) { cancel() }},
		{"stdin closed", func(hangup io.Closer, _ context.CancelFunc) { hangup.Close() }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv, store, entered, release := blockingServer()
				st, ct, exit := pipes()
				hangup := &hangupTransport{Transport: ct}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				done := make(chan error, 1)
				go func() {
					err := srv.Run(ctx, st)
					store.Close()
					exit()
					done <- err
				}()
				cs := connectClient(t, hangup)
				defer cs.Close()
				// Let the call finish even if the test fails early, so no goroutine is left blocked.
				unblock := sync.OnceFunc(func() { close(release) })
				defer unblock()
				go cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "block"})
				<-entered

				tt.stop(hangup, cancel)
				// Every goroutine is now blocked: the server would have returned by now if it didn't wait.
				synctest.Wait()
				select {
				case err := <-done:
					t.Fatalf("Run returned (%v) while a tool call was still running", err)
				default:
				}

				unblock()
				if err := <-done; err != nil {
					t.Errorf("Run = %v, want nil", err)
				}
				if !store.closed || store.closedUnder {
					t.Errorf("closed = %v, closed under a running call = %v; want true, false", store.closed, store.closedUnder)
				}
			})
		})
	}
}

// TestAnswerRefusedAfterTheInputEndedIsANormalStop speaks raw JSON-RPC, with no client to hang up, and ends the
// input while a tool call is running, like `printf ... | board mcp`. Once the SDK has read to the end of the
// input, it refuses to send the call's answer, and Run still returns nil.
func TestAnswerRefusedAfterTheInputEndedIsANormalStop(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		srv, store, entered, release := blockingServer()
		in, stdin := io.Pipe()
		var out lockedBuffer
		done := make(chan error, 1)
		go func() {
			err := srv.Run(t.Context(), NewIOTransport(in, &out))
			store.Close()
			done <- err
		}()
		for _, line := range []string{
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"v0"}}}`,
			`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"block","arguments":{}}}`,
		} {
			if _, err := io.WriteString(stdin, line+"\n"); err != nil {
				t.Fatal(err)
			}
		}
		<-entered
		stdin.Close()
		// The server has read to the end of its input, and only the call is left, waiting for release.
		synctest.Wait()
		close(release)

		if err := <-done; err != nil {
			t.Errorf("Run = %v, want nil", err)
		}
		if !store.closed || store.closedUnder {
			t.Errorf("closed = %v, closed under a running call = %v; want true, false", store.closed, store.closedUnder)
		}
		got := out.String()
		if !strings.Contains(got, `"id":1,"result"`) {
			t.Errorf("output %q lacks the answer to initialize", got)
		}
		if strings.Contains(got, `"id":2`) {
			t.Errorf("the call was answered after the input ended, so its answer wasn't refused: %q", got)
		}
	})
}

// lockedBuffer is a bytes.Buffer that the server's goroutines may write to at once.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// hangupTransport is a client transport whose connection the test can close, which the server sees as its
// input ending, like stdin closing.
type hangupTransport struct {
	mcp.Transport
	mu   sync.Mutex
	conn mcp.Connection
}

func (h *hangupTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	conn, err := h.Transport.Connect(ctx)
	h.mu.Lock()
	h.conn = conn
	h.mu.Unlock()
	return conn, err
}

func (h *hangupTransport) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.conn.Close()
}
