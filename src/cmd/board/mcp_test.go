package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"board/version"
)

func TestParseMCPArgs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		args       []string
		wantAuthor string
		wantCode   int
		wantOK     bool
		wantStderr string // part of stderr, when the command ends
	}{
		{"default author", nil, "agent", 0, true, ""},
		{"-author", []string{"-author", "ada"}, "ada", 0, true, ""},
		{"-author=", []string{"-author=Ada Lovelace"}, "Ada Lovelace", 0, true, ""},
		{"empty author", []string{"-author", " "}, "", 2, false, "comment author must not be empty"},
		{"author with a line break", []string{"-author", "ada\nbob"}, "", 2, false, "must not contain a line break"},
		{"unknown flag", []string{"-bogus"}, "", 2, false, "flag provided but not defined: -bogus"},
		{"extra argument", []string{"extra"}, "", 2, false, `unexpected argument "extra"`},
		{"extra argument after -author", []string{"-author", "ada", "extra"}, "", 2, false, `unexpected argument "extra"`},
		{"help", []string{"-h"}, "", 0, false, "-author"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var errOut bytes.Buffer
			author, code, ok := parseMCPArgs(tt.args, &errOut)
			if author != tt.wantAuthor || code != tt.wantCode || ok != tt.wantOK {
				t.Fatalf("parseMCPArgs(%q) = %q, %d, %v; want %q, %d, %v (stderr %q)",
					tt.args, author, code, ok, tt.wantAuthor, tt.wantCode, tt.wantOK, errOut.String())
			}
			if tt.wantOK && errOut.Len() > 0 {
				t.Errorf("stderr = %q, want nothing", errOut.String())
			}
			if !strings.Contains(errOut.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", errOut.String(), tt.wantStderr)
			}
		})
	}
}

func TestRunMCPRefusesBadArguments(t *testing.T) {
	old := dataDir
	t.Cleanup(func() { dataDir = old })
	dataDir = filepath.Join(t.TempDir(), "data")

	for _, args := range [][]string{
		{"mcp", "-author", ""},
		{"mcp", "-author", "a\rb"},
		{"mcp", "-bogus"},
		{"mcp", "extra"},
	} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut, noUI); code != 2 {
			t.Errorf("run(%q) = %d, want 2", args, code)
		}
		if out.Len() > 0 {
			t.Errorf("run(%q) wrote %q to stdout, which carries only MCP messages", args, out.String())
		}
		if !strings.Contains(errOut.String(), "board mcp") {
			t.Errorf("run(%q): stderr %q should say what was wrong", args, errOut.String())
		}
	}
	if _, err := os.Stat(dataDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused command still created the data folder (stat: %v)", err)
	}
}

func TestRunMCPWithoutDataDir(t *testing.T) {
	old := dataDir
	t.Cleanup(func() { dataDir = old })
	dataDir = ""
	var out, errOut bytes.Buffer
	if code := run([]string{"mcp"}, &out, &errOut, noUI); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "make") {
		t.Errorf("stderr %q should mention make", errOut.String())
	}
}

// initLine is the request that opens an MCP session, as it goes over stdin.
const initLine = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"v0"}}}` + "\n"

// TestRunMCPStopsNormallyWhenStdinEndsBeforeTheAnswer is `printf '<initialize>\n' | board mcp`: stdin ends
// right after the request, so its answer may be refused. The client has hung up, so that's a normal stop.
func TestRunMCPStopsNormallyWhenStdinEndsBeforeTheAnswer(t *testing.T) {
	old := dataDir
	t.Cleanup(func() { dataDir = old })
	dataDir = filepath.Join(t.TempDir(), "data")

	stdin := strings.NewReader(initLine)
	var out, errOut bytes.Buffer
	if code := runMCP(nil, stdin, &out, &errOut); code != 0 {
		t.Errorf("exit code = %d, want 0 (stderr %q)", code, errOut.String())
	}
	if errOut.Len() > 0 {
		t.Errorf("stderr = %q, want nothing", errOut.String())
	}
	// Whether or not the answer went out, stdout carries only MCP messages.
	for line := range strings.Lines(out.String()) {
		if !json.Valid([]byte(line)) || !strings.Contains(line, `"jsonrpc":"2.0"`) {
			t.Errorf("stdout line %q isn't a JSON-RPC message", line)
		}
	}
}

// TestRunMCPClosesTheStoreWhenStdoutBreaks runs itself in a child process, which is `board mcp` on the real file
// descriptors: only a broken pipe on stdout or stderr kills a process. The client stops reading stdout, keeps stdin
// open and sends a call.
func TestRunMCPClosesTheStoreWhenStdoutBreaks(t *testing.T) {
	t.Parallel()
	// The child gets its data folder as an argument, so that nothing in the environment can point it at another one.
	if dir := flag.Arg(0); dir != "" {
		dataDir = dir
		os.Exit(run([]string{"mcp"}, os.Stdout, os.Stderr, noUI))
	}

	dir := filepath.Join(t.TempDir(), "data")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel) // for t.Fatal before command starts.
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRunMCPClosesTheStoreWhenStdoutBreaks$", "--", dir)
	var stderr syncBuffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// A t.Fatal below must not leave the child running with the data folder open: t.TempDir's cleanup, which runs after
	// this one, would then race with it. So kill the child (cancel) and reap it on every path.
	waited := false
	t.Cleanup(func() {
		cancel()
		if !waited {
			_ = cmd.Wait()
		}
	})
	send := func(line string) {
		t.Helper()
		if _, err := io.WriteString(stdin, line); err != nil {
			t.Fatalf("write to stdin: %v (stderr %q)", err, stderr.String())
		}
	}

	// The answer shows that the server is running, with the database open.
	send(initLine)
	if _, err := bufio.NewReader(stdout).ReadString('\n'); err != nil {
		t.Fatalf("read the answer to initialize: %v (stderr %q)", err, stderr.String())
	}
	wal := filepath.Join(dir, "board.db-wal")
	if _, err := os.Stat(wal); err != nil {
		t.Fatalf("no write-ahead log while the server runs: %v", err)
	}

	if err := stdout.Close(); err != nil {
		t.Fatalf("close stdout: %v", err)
	}
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n")
	send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"info","arguments":{}}}` + "\n")
	// Wait closes stdin only after the child has exited.
	err = cmd.Wait()
	waited = true
	if code := cmd.ProcessState.ExitCode(); code != 1 {
		t.Errorf("child = %v, want exit code 1", err)
	}
	if s := stderr.String(); !strings.HasPrefix(s, "board mcp: ") || !strings.Contains(s, syscall.EPIPE.Error()) {
		t.Errorf("stderr = %q, want board mcp's broken pipe error", s)
	}
	if _, err := os.Stat(wal); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the database wasn't closed: the write-ahead log is still there (stat: %v)", err)
	}
}

// startMCP runs mcpServe on store in the background, and connects a client to it.
func startMCP(t *testing.T, ctx context.Context, store mcpStore, dbPath string) (*mcp.ClientSession, chan error) {
	t.Helper()
	st, ct := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- mcpServe(ctx, store, st, mcpConfig{author: "claude", dbPath: dbPath}) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil)
	cs, err := client.Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	return cs, done
}

func mcpResult(t *testing.T, done chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("mcpServe didn't return")
		return nil
	}
}

func TestMCPServeStopsWhenTheClientHangsUp(t *testing.T) {
	t.Parallel()
	store, path := openTestStore(t)
	cs, done := startMCP(t, context.Background(), store, path)

	init := cs.InitializeResult()
	if init.ServerInfo.Name != "board" || init.ServerInfo.Version != version.Version {
		t.Errorf("server info = %q %q, want board %q", init.ServerInfo.Name, init.ServerInfo.Version, version.Version)
	}
	if !strings.Contains(init.Instructions, "in_progress") {
		t.Errorf("instructions %q should carry the vocabulary", init.Instructions)
	}

	cs.Close()
	if err := mcpResult(t, done); err != nil {
		t.Errorf("mcpServe = %v, want nil", err)
	}
	wantClosed(t, store)
}

func TestMCPServeStopsWhenCancelled(t *testing.T) {
	t.Parallel()
	store, path := openTestStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cs, done := startMCP(t, ctx, store, path)
	defer cs.Close()

	cancel()
	if err := mcpResult(t, done); err != nil {
		t.Errorf("mcpServe = %v, want nil", err)
	}
	wantClosed(t, store)
}

func TestMCPServeClosesTheStoreWhenSettingsAreBroken(t *testing.T) {
	t.Parallel()
	store, path := openTestStore(t)
	if err := store.SetSetting("check_updates_on_startup", "maybe"); err != nil {
		t.Fatal(err)
	}
	st, _ := mcp.NewInMemoryTransports()
	err := mcpServe(context.Background(), store, st, mcpConfig{author: "claude", dbPath: path})
	if err == nil || !strings.HasPrefix(err.Error(), "load settings: ") {
		t.Fatalf("mcpServe = %v, want a load settings error", err)
	}
	wantClosed(t, store)
}

// mcpRun is `board mcp` running in-process through run, as main runs it: on OS pipes as stdin and stdout, on a data
// folder of the test's own, with an SDK client on the other ends.
type mcpRun struct {
	dbPath string
	stdin  *os.File // the client's end: closing it is the client hanging up
	stdout syncBuffer
	stderr syncBuffer
	cs     *mcp.ClientSession
	exit   chan struct{} // closed when run has returned
	code   int           // run's exit code, once exit is closed
}

// startMCPRun starts `board mcp` with args and connects a client to it. It replaces dataDir, os.Stdin and os.Stdout
// until the test ends, so the test can't be parallel.
func startMCPRun(t *testing.T, ctx context.Context, args ...string) *mcpRun {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	serverIn, clientOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	clientIn, serverOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r := &mcpRun{dbPath: filepath.Join(dir, "board.db"), stdin: clientOut, exit: make(chan struct{})}

	oldDir, oldIn, oldOut := dataDir, os.Stdin, os.Stdout
	// Registered before the cleanup that stops the server, so it runs after it, when the server has stopped. A server
	// that doesn't stop fails the test there, but this still runs, and restores them under the running server.
	t.Cleanup(func() { dataDir, os.Stdin, os.Stdout = oldDir, oldIn, oldOut })
	dataDir, os.Stdin, os.Stdout = dir, serverIn, serverOut
	go func() {
		defer close(r.exit)
		r.code = run(append([]string{"mcp"}, args...), os.Stdout, &r.stderr, noUI)
		// A process that exits closes its ends of the pipes.
		serverIn.Close()
		serverOut.Close()
	}()
	t.Cleanup(func() {
		clientOut.Close()
		r.wait(t)
		if r.cs != nil {
			r.cs.Close()
		}
		clientIn.Close()
	})

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil)
	// The copy of everything the server writes is for checking that it's all MCP messages.
	transport := &mcp.IOTransport{Reader: io.NopCloser(io.TeeReader(clientIn, &r.stdout)), Writer: clientOut}
	r.cs, err = client.Connect(ctx, transport, nil)
	if err != nil {
		t.Fatalf("connect: %v (stderr %q)", err, r.stderr.String())
	}
	return r
}

func (r *mcpRun) wait(t *testing.T) {
	t.Helper()
	select {
	case <-r.exit:
	case <-time.After(10 * time.Second):
		t.Fatal("board mcp didn't stop")
	}
}

// call calls a tool and returns the text of its result, which must be an error exactly when wantError is true.
func (r *mcpRun) call(t *testing.T, ctx context.Context, wantError bool, name string, args map[string]any) string {
	t.Helper()
	res, err := r.cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v (stderr %q)", name, err, r.stderr.String())
	}
	if len(res.Content) != 1 {
		t.Fatalf("%s: result has %d contents, want 1", name, len(res.Content))
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("%s: result content is %T, want text", name, res.Content[0])
	}
	if res.IsError != wantError {
		t.Fatalf("%s: isError = %v, want %v: %s", name, res.IsError, wantError, text.Text)
	}
	return text.Text
}

// e2eTask is the part of a task result that the end-to-end test looks at. updated_at stays a string, so that it goes
// back as base_updated_at exactly as it came, as an agent would send it.
type e2eTask struct {
	ID        string `json:"id"`
	Summary   string `json:"summary"`
	Status    string `json:"status"`
	Rank      int    `json:"rank"`
	UpdatedAt string `json:"updated_at"`
	Links     []struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	} `json:"links"`
	Comments []struct {
		Author string `json:"author"`
		Body   string `json:"body"`
	} `json:"comments"`
}

func decodeJSON[T any](t *testing.T, text string) T {
	t.Helper()
	var out T
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("decode %q: %v", text, err)
	}
	return out
}

func checkToolList(t *testing.T, ctx context.Context, cs *mcp.ClientSession) {
	t.Helper()
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)}
	online := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(true)}
	writes := &mcp.ToolAnnotations{DestructiveHint: new(false), OpenWorldHint: new(false)}
	deletes := &mcp.ToolAnnotations{DestructiveHint: new(true), OpenWorldHint: new(false)}
	want := map[string]*mcp.ToolAnnotations{
		"info":             readOnly,
		"list_projects":    readOnly,
		"get_project":      readOnly,
		"create_project":   writes,
		"rename_project":   writes,
		"delete_project":   deletes,
		"get_board":        readOnly,
		"get_task":         readOnly,
		"create_task":      writes,
		"update_task":      writes,
		"move_task":        writes,
		"delete_task":      deletes,
		"add_link":         writes,
		"remove_link":      writes,
		"add_comment":      writes,
		"edit_comment":     writes,
		"delete_comment":   deletes,
		"get_settings":     readOnly,
		"update_settings":  writes,
		"check_for_update": online,
	}
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			t.Fatalf("list tools: %v", err)
		}
		labels, ok := want[tool.Name]
		if !ok {
			t.Errorf("unexpected tool %q", tool.Name)
			continue
		}
		delete(want, tool.Name)
		if !reflect.DeepEqual(tool.Annotations, labels) {
			got, _ := json.Marshal(tool.Annotations)
			wanted, _ := json.Marshal(labels)
			t.Errorf("%s annotations = %s, want %s", tool.Name, got, wanted)
		}
	}
	for name := range want {
		t.Errorf("tool %q isn't listed", name)
	}
}

func TestMCPEndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r := startMCPRun(t, ctx, "-author", "ada")

	checkToolList(t, ctx, r.cs)

	info := decodeJSON[struct {
		DBPath string `json:"db_path"`
	}](t, r.call(t, ctx, false, "info", nil))
	if info.DBPath != r.dbPath {
		t.Fatalf("db_path = %q, want %q", info.DBPath, r.dbPath)
	}

	r.call(t, ctx, false, "create_project", map[string]any{"key": "BRD", "name": "Board"})
	r.call(t, ctx, false, "create_task", map[string]any{"project_key": "BRD", "summary": "First"})
	created := decodeJSON[e2eTask](t, r.call(t, ctx, false, "create_task", map[string]any{
		"project_key": "BRD",
		"summary":     "Second",
		"links":       []any{map[string]any{"kind": "blocked_by", "task_id": "BRD-1"}},
	}))
	if created.ID != "BRD-2" || len(created.Links) != 1 ||
		created.Links[0].Kind != "blocked_by" || created.Links[0].ID != "BRD-1" {
		t.Fatalf("created task = %+v, want BRD-2 blocked by BRD-1", created)
	}

	task := map[string]any{"id": "BRD-2"}
	read := decodeJSON[e2eTask](t, r.call(t, ctx, false, "get_task", task))
	if len(read.Links) != 1 || read.Links[0].Kind != "blocked_by" || read.Links[0].ID != "BRD-1" {
		t.Errorf("stored links = %+v, want blocked_by BRD-1", read.Links)
	}
	update := map[string]any{"id": "BRD-2", "summary": "Second, revised", "base_updated_at": read.UpdatedAt}
	updated := decodeJSON[e2eTask](t, r.call(t, ctx, false, "update_task", update))
	if updated.Summary != "Second, revised" || updated.UpdatedAt == read.UpdatedAt {
		t.Fatalf("updated task = %+v, want the new summary and a new updated_at", updated)
	}

	// The same base again, which the update above made stale.
	update["summary"] = "Overwritten"
	conflict := decodeJSON[struct {
		Error struct {
			Code    string  `json:"code"`
			Current e2eTask `json:"current"`
		} `json:"error"`
	}](t, r.call(t, ctx, true, "update_task", update))
	if conflict.Error.Code != "conflict" || conflict.Error.Current.Summary != "Second, revised" ||
		conflict.Error.Current.UpdatedAt != updated.UpdatedAt {
		t.Errorf("conflict = %+v, want code conflict with the stored task", conflict.Error)
	}

	r.call(t, ctx, false, "create_task", map[string]any{"project_key": "BRD", "summary": "Third", "status": "in_progress"})
	r.call(t, ctx, false, "move_task", map[string]any{"id": "BRD-2", "status": "in_progress", "position": 0})
	r.call(t, ctx, false, "add_comment", map[string]any{"id": "BRD-2", "body": "Started."})
	got := decodeJSON[e2eTask](t, r.call(t, ctx, false, "get_task", task))
	if got.Summary != "Second, revised" || got.Status != "in_progress" || got.Rank != 0 {
		t.Errorf("task = %+v, want the revised summary at the top of in_progress", got)
	}
	other := decodeJSON[e2eTask](t, r.call(t, ctx, false, "get_task", map[string]any{"id": "BRD-3"}))
	if other.Status != "in_progress" || other.Rank != 1 {
		t.Errorf("other task = %+v, want it below the moved one in in_progress", other)
	}
	if len(got.Comments) != 1 || got.Comments[0].Author != "ada" || got.Comments[0].Body != "Started." {
		t.Errorf("comments = %+v, want one by the -author name", got.Comments)
	}

	r.call(t, ctx, false, "delete_task", task)
	if text := r.call(t, ctx, true, "get_task", task); !strings.Contains(text, `"code":"not_found"`) {
		t.Errorf("get_task of the deleted task = %s, want not_found", text)
	}

	// SQLite removes the write-ahead log when the last connection to the database closes, so the log tells
	// whether the server closed the database.
	wal := r.dbPath + "-wal"
	if _, err := os.Stat(wal); err != nil {
		t.Fatalf("no write-ahead log while the server runs: %v", err)
	}
	if err := r.stdin.Close(); err != nil {
		t.Fatalf("close stdin: %v", err)
	}
	r.wait(t)
	if r.code != 0 {
		t.Errorf("exit code = %d, want 0", r.code)
	}
	if s := r.stderr.String(); s != "" {
		t.Errorf("stderr = %q, want nothing", s)
	}
	if _, err := os.Stat(wal); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the database wasn't closed: the write-ahead log is still there (stat: %v)", err)
	}
	// Returns once the client has read the server's output to its end.
	r.cs.Wait()
	for line := range strings.Lines(r.stdout.String()) {
		if !strings.Contains(line, `"jsonrpc":"2.0"`) || !json.Valid([]byte(line)) {
			t.Errorf("stdout line %q isn't a JSON-RPC message", line)
		}
	}
}
