package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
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
		{"default author", nil, "claude", 0, true, ""},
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

// TestRunMCPStopsNormallyWhenStdinEndsBeforeTheAnswer is `printf '<initialize>\n' | board mcp`: stdin ends
// right after the request, so its answer may be refused. The client has hung up, so that's a normal stop.
func TestRunMCPStopsNormallyWhenStdinEndsBeforeTheAnswer(t *testing.T) {
	old := dataDir
	t.Cleanup(func() { dataDir = old })
	dataDir = filepath.Join(t.TempDir(), "data")

	stdin := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"v0"}}}` + "\n")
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
