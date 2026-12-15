package main

import (
	"bytes"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"board/tui"
	"board/version"
)

// noUI stands in for the terminal UI.
func noUI(tui.Deps) error { return nil }

func TestCheckDataDir(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		dir     string
		wantErr bool
	}{
		{"empty", "", true},
		{"relative", "data", true},
		{"dot relative", "./data", true},
		{"absolute", t.TempDir(), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkDataDir(tt.dir)
			if (err != nil) != tt.wantErr {
				t.Fatalf("checkDataDir(%q) error = %v, wantErr %v", tt.dir, err, tt.wantErr)
			}
			if err != nil && !strings.Contains(err.Error(), "make") {
				t.Errorf("error %q should tell the user to build with make", err)
			}
		})
	}
}

func TestRunVersion(t *testing.T) {
	old := version.Version
	t.Cleanup(func() { version.Version = old })
	version.Version = "v1.2.3"

	var out, errOut bytes.Buffer
	if code := run([]string{"-version"}, &out, &errOut, noUI); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if got := strings.TrimSpace(out.String()); got != "v1.2.3" {
		t.Errorf("-version printed %q, want %q", got, "v1.2.3")
	}
}

func TestRunWithoutDataDir(t *testing.T) {
	old := dataDir
	t.Cleanup(func() { dataDir = old })
	dataDir = ""
	var out, errOut bytes.Buffer
	if code := run(nil, &out, &errOut, noUI); code == 0 {
		t.Fatal("exit code = 0, want non-zero")
	}
	if !strings.Contains(errOut.String(), "make") {
		t.Errorf("stderr %q should mention make", errOut.String())
	}
}

func TestRunExitCodes(t *testing.T) {
	old := dataDir
	t.Cleanup(func() { dataDir = old })

	tests := []struct {
		name    string
		dataDir string
		args    []string
		want    int
	}{
		{"valid data dir", t.TempDir(), nil, 0},
		{"help", "", []string{"-h"}, 0},
		{"unknown flag", t.TempDir(), []string{"-bogus"}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dataDir = tt.dataDir
			var out, errOut bytes.Buffer
			if got := run(tt.args, &out, &errOut, noUI); got != tt.want {
				t.Errorf("run(%v) = %d, want %d (stderr %q)", tt.args, got, tt.want, errOut.String())
			}
		})
	}
}

func TestRunStartsUIWithDeps(t *testing.T) {
	old := dataDir
	t.Cleanup(func() { dataDir = old })
	// A folder that doesn't exist yet: run creates it.
	dataDir = filepath.Join(t.TempDir(), "data")

	var got tui.Deps
	called := false
	ui := func(d tui.Deps) error {
		called = true
		got = d
		// The store is open while the UI runs.
		if _, err := d.Service.ListProjects(); err != nil {
			t.Errorf("ListProjects: %v", err)
		}
		return nil
	}
	var out, errOut bytes.Buffer
	if code := run(nil, &out, &errOut, ui); code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, errOut.String())
	}
	if !called {
		t.Fatal("the UI was not started")
	}
	wantDB := filepath.Join(dataDir, "board.db")
	if _, err := os.Stat(wantDB); err != nil {
		t.Errorf("database not created: %v", err)
	}
	if got.DBPath != wantDB || got.DataDir != dataDir {
		t.Errorf("DBPath, DataDir = %q, %q; want %q, %q", got.DBPath, got.DataDir, wantDB, dataDir)
	}
	if got.Service == nil || got.Settings == nil || got.Checker == nil || got.Changes == nil {
		t.Errorf("Deps has nil parts: %+v", got)
	}
	if !got.Startup.CheckUpdatesOnStartup {
		t.Error("a new database should have the startup check on")
	}
	if got.Author == "" || got.Version != version.Version {
		t.Errorf("Author, Version = %q, %q", got.Author, got.Version)
	}
	// Watch is stopped before the store closes, so its channel is closed by the time run returns.
	select {
	case _, ok := <-got.Changes:
		if ok {
			t.Error("Changes still delivers signals after run returned")
		}
	case <-time.After(time.Second):
		t.Error("Changes is still open after run returned")
	}
}

func TestRunReportsUIError(t *testing.T) {
	old := dataDir
	t.Cleanup(func() { dataDir = old })
	dataDir = t.TempDir()

	var out, errOut bytes.Buffer
	ui := func(tui.Deps) error { return errors.New("terminal gone") }
	if code := run(nil, &out, &errOut, ui); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "terminal gone") {
		t.Errorf("stderr %q should contain the UI error", errOut.String())
	}
}

func TestAuthor(t *testing.T) {
	t.Parallel()
	userOK := func() (*user.User, error) { return &user.User{Username: "ada"}, nil }
	userErr := func() (*user.User, error) { return nil, errors.New("no user") }
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "USER" {
				return v
			}
			return ""
		}
	}
	tests := []struct {
		name   string
		lookup func() (*user.User, error)
		getenv func(string) string
		want   string
	}{
		{"os user", userOK, env("bob"), "ada"},
		{"USER fallback", userErr, env("bob"), "bob"},
		{"unknown", userErr, env(""), "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := author(tt.lookup, tt.getenv); got != tt.want {
				t.Errorf("author() = %q, want %q", got, tt.want)
			}
		})
	}
}
