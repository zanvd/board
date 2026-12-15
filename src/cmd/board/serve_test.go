package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"board/sqlitestore"
	"board/tracker"
)

func TestCheckAddr(t *testing.T) {
	t.Parallel()
	tests := []struct {
		addr string
		ok   bool
	}{
		{"127.0.0.1:0", true},
		{"127.0.0.1:7878", true},
		{"127.0.0.1:65535", true},
		{"[::1]:0", true},
		// Loopback, but the Host check would refuse every request.
		{"127.0.0.2:7878", false},
		{"127.1.2.3:7878", false},
		{"[::ffff:127.0.0.1]:7878", false},
		{"[::1%lo]:7878", false},
		{"localhost:0", false},
		{"0.0.0.0:7878", false},
		{"[::]:7878", false},
		{":7878", false},
		{"192.168.1.10:7878", false},
		{"evil.example:7878", false},
		{"127.0.0.1", false}, // no port
		{"127.0.0.1:", false},
		{"127.0.0.1:65536", false},
		{"127.0.0.1:99999", false},
		{"127.0.0.1:-1", false},
		{"127.0.0.1:http", false},
	}
	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			err := checkAddr(tt.addr)
			if (err == nil) != tt.ok {
				t.Fatalf("checkAddr(%q) = %v, want ok %v", tt.addr, err, tt.ok)
			}
		})
	}
	err := checkAddr("0.0.0.0:7878")
	if !errors.Is(err, errNotLoopback) ||
		!strings.Contains(err.Error(), "serve listens only on 127.0.0.1 or [::1] because the API has no authentication") {
		t.Errorf("refusal = %v, want the loopback message", err)
	}
	if err := checkAddr("127.0.0.1:99999"); !errors.Is(err, errBadPort) {
		t.Errorf("refusal of a bad port = %v, want errBadPort", err)
	}
}

func TestCheckBound(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		addr net.Addr
		ok   bool
	}{
		{"IPv4 loopback", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 7878}, true},
		{"IPv6 loopback", &net.TCPAddr{IP: net.IPv6loopback, Port: 7878}, true},
		{"other IPv4 loopback", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 2), Port: 7878}, false},
		{"LAN", &net.TCPAddr{IP: net.IPv4(192, 168, 1, 10), Port: 7878}, false},
		{"any", &net.TCPAddr{IP: net.IPv4zero, Port: 7878}, false},
		{"not TCP", &net.UnixAddr{Name: "/tmp/sock", Net: "unix"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := checkBound(tt.addr); (err == nil) != tt.ok {
				t.Errorf("checkBound(%v) = %v, want ok %v", tt.addr, err, tt.ok)
			}
		})
	}
}

func TestRunServeRefusesABadAddress(t *testing.T) {
	old := dataDir
	t.Cleanup(func() { dataDir = old })
	dataDir = filepath.Join(t.TempDir(), "data")

	tests := []struct{ addr, reason string }{
		{"0.0.0.0:7878", "because the API has no authentication"},
		{"localhost:7878", "because the API has no authentication"},
		{"127.0.0.2:7878", "because the API has no authentication"},
		{"127.0.0.1:99999", "the port must be a number from 0 to 65535"},
	}
	for _, tt := range tests {
		var out, errOut bytes.Buffer
		if code := run([]string{"serve", "-addr", tt.addr}, &out, &errOut, noUI); code != 2 {
			t.Errorf("serve -addr %s: exit code = %d, want 2", tt.addr, code)
		}
		if !strings.Contains(errOut.String(), tt.reason) {
			t.Errorf("serve -addr %s: stderr %q should say %q", tt.addr, errOut.String(), tt.reason)
		}
	}
	if _, err := os.Stat(dataDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused address still created the data folder (stat: %v)", err)
	}
}

func TestRunArguments(t *testing.T) {
	old := dataDir
	t.Cleanup(func() { dataDir = old })
	dataDir = t.TempDir()
	tests := []struct {
		args []string
		want int
	}{
		{[]string{"bogus"}, 2},
		{[]string{"serve", "extra"}, 2},
		{[]string{"serve", "-bogus"}, 2},
		{[]string{"serve", "-h"}, 0},
	}
	for _, tt := range tests {
		var out, errOut bytes.Buffer
		if got := run(tt.args, &out, &errOut, noUI); got != tt.want {
			t.Errorf("run(%q) = %d, want %d (stderr %q)", tt.args, got, tt.want, errOut.String())
		}
	}
}

// syncBuffer is a log destination that tests can read while serve writes to it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// running is serve running in the background.
type running struct {
	base   string // http://127.0.0.1:<port>/api/v1
	cancel context.CancelFunc
	done   chan error // gets serve's result
	log    *syncBuffer
}

// startServe runs serve on store at 127.0.0.1:0 and waits for its "listening" line.
func startServe(t *testing.T, store serveStore, dbPath string, limit time.Duration) *running {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	r := &running{cancel: cancel, done: make(chan error, 1), log: &syncBuffer{}}
	go func() {
		r.done <- serve(ctx, store, serveConfig{
			addr:   "127.0.0.1:0",
			dbPath: dbPath,
			stdout: pw,
			logger: slog.New(slog.NewTextHandler(r.log, nil)),
			limit:  limit,
		})
		pw.Close()
	}()
	line, err := bufio.NewReader(pr).ReadString('\n')
	if err != nil {
		cancel()
		t.Fatalf("no listening line: %v (serve: %v)", err, <-r.done)
	}
	const prefix = "board API listening on http://127.0.0.1:"
	if !strings.HasPrefix(line, prefix) || strings.HasSuffix(line, ":0\n") {
		t.Fatalf("listening line = %q", line)
	}
	r.base = strings.TrimPrefix(strings.TrimSpace(line), "board API listening on ") + "/api/v1"
	go io.Copy(io.Discard, pr)
	t.Cleanup(cancel)
	return r
}

// stop cancels serve's context and returns its result, failing if it takes longer than within.
func (r *running) stop(t *testing.T, within time.Duration) error {
	t.Helper()
	start := time.Now()
	r.cancel()
	select {
	case err := <-r.done:
		if d := time.Since(start); d > within {
			t.Errorf("serve took %v to return, want at most %v", d, within)
		}
		return err
	case <-time.After(within + 5*time.Second):
		t.Fatalf("serve didn't return within %v", within)
		return nil
	}
}

func post(t *testing.T, url, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// testPoll is how often the stores in these tests poll data_version.
const testPoll = 10 * time.Millisecond

// openTestStore opens a database in a new temporary folder.
func openTestStore(t *testing.T) (*sqlitestore.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "board.db")
	store, err := sqlitestore.Open(path, testPoll)
	if err != nil {
		t.Fatal(err)
	}
	return store, path
}

// wantClosed checks that serve closed store.
func wantClosed(t *testing.T, store *sqlitestore.Store) {
	t.Helper()
	if err := store.View(func(tracker.Tx) error { return nil }); err == nil {
		t.Error("the store is still open after serve returned")
	}
}

// events reads an event stream's blocks in the background.
func events(t *testing.T, url string) (blocks <-chan string, body io.Closer) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status %d", url, resp.StatusCode)
	}
	ch := make(chan string, 16)
	go func() {
		defer close(ch)
		r := bufio.NewReader(resp.Body)
		var block strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			block.WriteString(line)
			if line == "\n" {
				ch <- block.String()
				block.Reset()
			}
		}
	}()
	return ch, resp.Body
}

func nextBlock(t *testing.T, blocks <-chan string, within time.Duration) string {
	t.Helper()
	select {
	case b, ok := <-blocks:
		if !ok {
			t.Fatal("the event stream ended")
		}
		return b
	case <-time.After(within):
		t.Fatalf("no event within %v", within)
		return ""
	}
}

func TestServeEndToEnd(t *testing.T) {
	t.Parallel()
	store, path := openTestStore(t)
	r := startServe(t, store, path, 5*time.Second)

	if resp := post(t, r.base+"/projects", `{"key":"PROJ","name":"Project"}`); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project: %d %s", resp.StatusCode, readAll(t, resp))
	}
	resp := post(t, r.base+"/projects/PROJ/tasks", `{"summary":"Write the spec"}`)
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("Location") != "/api/v1/tasks/PROJ-1" {
		t.Fatalf("create task: %d %s", resp.StatusCode, readAll(t, resp))
	}
	resp.Body.Close()
	resp, err := http.Get(r.base + "/projects/PROJ/board")
	if err != nil {
		t.Fatal(err)
	}
	if body := readAll(t, resp); resp.StatusCode != http.StatusOK || !strings.Contains(body, `"id":"PROJ-1"`) {
		t.Fatalf("board: %d %s", resp.StatusCode, body)
	}
	resp, err = http.Get(r.base + "/info")
	if err != nil {
		t.Fatal(err)
	}
	if body := readAll(t, resp); !strings.Contains(body, `"db_path":"`+path+`"`) {
		t.Errorf("info %s should name %s", body, path)
	}

	blocks, body := events(t, r.base+"/events")
	defer body.Close()
	if got := nextBlock(t, blocks, 5*time.Second); !strings.Contains(got, "event: ready") {
		t.Fatalf("first event %q, want ready", got)
	}
	// The server's own writes above signal too. Let them pass (no event for 10 polls), so the next changed can only
	// come from below.
	for quiet := false; !quiet; {
		select {
		case _, ok := <-blocks:
			if !ok {
				t.Fatal("the event stream ended")
			}
		case <-time.After(10 * testPoll):
			quiet = true
		}
	}

	// Another process commits.
	other, err := sqlitestore.Open(path, testPoll)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := tracker.NewService(other, tracker.SystemClock{}).CreateProject("TWO", "Two"); err != nil {
		t.Fatal(err)
	}
	if got := nextBlock(t, blocks, 5*time.Second); got != "event: changed\ndata: {}\n\n" {
		t.Fatalf("event %q, want changed", got)
	}

	// Stopping with a stream open: the stream doesn't hold up the shutdown. Well under the 5s limit, which Shutdown
	// would wait out, and then Close would end the stream anyway, if Drain didn't end it.
	if err := r.stop(t, time.Second); err != nil {
		t.Errorf("serve = %v, want nil", err)
	}
	wantClosed(t, store)
	select {
	case _, ok := <-blocks:
		for ok {
			_, ok = <-blocks
		}
	case <-time.After(5 * time.Second):
		t.Error("the event stream is still open after serve returned")
	}
	if log := r.log.String(); !strings.Contains(log, "path=/api/v1/projects status=201") {
		t.Errorf("log %q should have a line per request", log)
	}
}

func TestServeIsNotHeldUpByAConnectionWithoutARequest(t *testing.T) {
	t.Parallel()
	store, path := openTestStore(t)
	r := startServe(t, store, path, 5*time.Second)
	// Like a browser's spare connection: open, but nothing sent. Shutdown on its own would wait for it until it's
	// 5s old.
	conn, err := net.Dial("tcp", strings.TrimSuffix(strings.TrimPrefix(r.base, "http://"), "/api/v1"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// Wait until the server has accepted it. The server accepts connections one at a time, in order, and tracks
	// each before taking the next, so once a request on a later connection is answered, this one is tracked.
	// (This test has made no request before, so http.Get dials a new connection.)
	resp, err := http.Get(r.base + "/projects")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	if err := r.stop(t, time.Second); err != nil {
		t.Errorf("serve = %v, want nil", err)
	}
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("read from the idle connection after serve returned: %v, want it closed by the server", err)
	}
}

// TestSecondSignalKillsTheProcess runs itself in a child process, which stands for a shutdown that hangs after
// the first signal.
func TestSecondSignalKillsTheProcess(t *testing.T) {
	t.Parallel()
	if os.Getenv("BOARD_TEST_SIGNAL_CHILD") == "1" {
		ctx, stop := shutdownSignals()
		defer stop()
		fmt.Println("ready")
		<-ctx.Done()
		fmt.Println("stopping")
		time.Sleep(time.Minute)
		os.Exit(0)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestSecondSignalKillsTheProcess$")
	cmd.Env = append(os.Environ(), "BOARD_TEST_SIGNAL_CHILD=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	lines := bufio.NewReader(stdout)
	expect := func(want string) {
		t.Helper()
		got := make(chan string, 1)
		go func() {
			line, _ := lines.ReadString('\n')
			got <- line
		}()
		select {
		case line := <-got:
			if line != want+"\n" {
				cmd.Process.Kill()
				t.Fatalf("child printed %q, want %q", line, want)
			}
		case <-time.After(10 * time.Second):
			cmd.Process.Kill()
			t.Fatalf("child didn't print %q", want)
		}
	}
	expect("ready")
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	expect("stopping")
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	go func() {
		io.Copy(io.Discard, stdout)
		done <- cmd.Wait()
	}()
	select {
	case err := <-done:
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("child = %v, want it killed by SIGINT", err)
		}
		if ws, ok := exit.Sys().(syscall.WaitStatus); !ok || !ws.Signaled() || ws.Signal() != syscall.SIGINT {
			t.Errorf("child = %v, want it killed by SIGINT", err)
		}
	case <-time.After(10 * time.Second):
		cmd.Process.Kill()
		t.Fatal("the second SIGINT didn't kill the child")
	}
}

func TestServeGivesUpOnAHandlerThatDoesNotReturn(t *testing.T) {
	t.Parallel()
	store, path := openTestStore(t)
	const limit = 100 * time.Millisecond
	updating := make(chan struct{}, 1)
	r := startServe(t, signallingUpdate{Store: store, calls: updating}, path, limit)

	// Another process holds the write lock, so the handler below waits in SQLite's busy timeout (5s), far beyond
	// both limits.
	other, err := sqlitestore.Open(path, testPoll)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	locked, release, otherDone := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		otherDone <- other.Update(func(tracker.Tx) error {
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked
	// Release the lock even if the test fails early.
	unlock := sync.OnceFunc(func() { close(release) })
	defer unlock()

	clientDone := make(chan struct{})
	go func() {
		defer close(clientDone)
		resp, err := http.Post(r.base+"/projects", "application/json", strings.NewReader(`{"key":"PROJ","name":"P"}`))
		if err == nil {
			resp.Body.Close()
		}
	}()
	select {
	case <-updating: // the request reached the store
	case <-time.After(5 * time.Second):
		t.Fatal("the request didn't reach the store")
	}

	err = r.stop(t, 2*time.Second)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("serve = %v, want an error wrapping context.DeadlineExceeded", err)
	}
	wantClosed(t, store)
	if log := r.log.String(); !strings.Contains(log, `msg="handlers still running at shutdown" count=1`) {
		t.Errorf("log %q should say how many handlers are still running", log)
	}
	<-clientDone

	// Let the handler finish before the temporary folder is removed. It logs its request once it has.
	unlock()
	if err := <-otherDone; err != nil {
		t.Errorf("the other store's Update: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(r.log.String(), "path=/api/v1/projects") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
}

// signallingUpdate is a store that signals on calls when Update is called, before it runs. A signal the test
// hasn't read yet absorbs the next ones, so Update never blocks on the test.
type signallingUpdate struct {
	*sqlitestore.Store
	calls chan struct{} // buffered, of 1
}

func (s signallingUpdate) Update(fn func(tracker.Tx) error) error {
	select {
	case s.calls <- struct{}{}:
	default:
	}
	return s.Store.Update(fn)
}

// stoppingWatch is a store whose Watch the test stops by closing ch.
type stoppingWatch struct {
	*sqlitestore.Store
	ch chan struct{}
}

func (s stoppingWatch) Watch(context.Context) (<-chan struct{}, error) { return s.ch, nil }

func TestServeShutsDownWhenWatchStops(t *testing.T) {
	t.Parallel()
	store, path := openTestStore(t)
	ch := make(chan struct{})
	r := startServe(t, stoppingWatch{Store: store, ch: ch}, path, 5*time.Second)
	blocks, body := events(t, r.base+"/events")
	defer body.Close()
	nextBlock(t, blocks, 5*time.Second)

	close(ch)
	select {
	case err := <-r.done:
		if err == nil || !strings.Contains(err.Error(), "live updates stopped") {
			t.Errorf("serve = %v, want live updates stopped", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serve didn't return after Watch stopped")
	}
	wantClosed(t, store)
	if log := r.log.String(); !strings.Contains(log, "live updates stopped") {
		t.Errorf("log %q should say live updates stopped", log)
	}
}

func TestServeClosesTheStoreWhenListenFails(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	store, path := openTestStore(t)
	err = serve(context.Background(), store, serveConfig{
		addr: ln.Addr().String(), dbPath: path, stdout: io.Discard,
		logger: slog.New(slog.DiscardHandler), limit: time.Second,
	})
	if err == nil || !strings.HasPrefix(err.Error(), "listen: ") {
		t.Fatalf("serve on a port in use = %v, want a listen error", err)
	}
	wantClosed(t, store)
}
