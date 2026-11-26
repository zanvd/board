package main

import (
	"bytes"
	"strings"
	"testing"

	"board/version"
)

func TestCheckDataDir(t *testing.T) {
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
	if code := run([]string{"-version"}, &out, &errOut); code != 0 {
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
	if code := run(nil, &out, &errOut); code == 0 {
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
			if got := run(tt.args, &out, &errOut); got != tt.want {
				t.Errorf("run(%v) = %d, want %d (stderr %q)", tt.args, got, tt.want, errOut.String())
			}
		})
	}
}
