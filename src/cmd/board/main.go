package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/user"
	"path/filepath"

	"board/config"
	"board/sqlitestore"
	"board/tracker"
	"board/tui"
	"board/update"
	"board/version"
)

// dataDir is the data folder, baked in by the Makefile with -ldflags -X. A plain `go build` leaves it empty,
// so the binary refuses to run.
var dataDir string

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, tui.Run))
}

func run(args []string, stdout, stderr io.Writer, ui func(tui.Deps) error) int {
	fs := flag.NewFlagSet("board", flag.ContinueOnError)
	fs.SetOutput(stderr)
	showVersion := fs.Bool("version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, version.Version)
		return 0
	}
	if err := checkDataDir(dataDir); err != nil {
		fmt.Fprintln(stderr, "board:", err)
		return 1
	}
	if err := start(dataDir, ui); err != nil {
		fmt.Fprintln(stderr, "board:", err)
		return 1
	}
	return 0
}

// start opens the database in dir, wires the packages together and runs the UI until it exits.
func start(dir string, ui func(tui.Deps) error) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create data folder: %w", err)
	}
	dbPath := filepath.Join(dir, "board.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		return err
	}
	defer store.Close()

	settings, err := config.Load(store)
	if err != nil {
		return err
	}
	svc := tracker.NewService(store, tracker.SystemClock{})

	ctx, cancel := context.WithCancel(context.Background())
	changes, err := store.Watch(ctx)
	if err != nil {
		cancel()
		return err
	}
	// Runs before the deferred store.Close: stop Watch and wait until it has closed its channel, which it
	// does after its last query, so the store isn't closed under a running poll.
	defer func() {
		cancel()
		for range changes {
		}
	}()

	return ui(tui.Deps{
		Service:  svc,
		Settings: store,
		Startup:  settings,
		Checker:  update.Checker{Client: http.DefaultClient, Repo: version.Repo, Current: version.Version},
		Changes:  changes,
		Author:   author(user.Current, os.Getenv),
		DBPath:   dbPath,
		DataDir:  dir,
		Version:  version.Version,
		Editor:   tui.NewEditor(os.Getenv),
	})
}

// checkDataDir rejects a data folder that the build did not set to an absolute path.
func checkDataDir(dir string) error {
	if dir == "" || !filepath.IsAbs(dir) {
		return errors.New("the data folder is not set; build with `make build` (or `make run`) instead of `go build`")
	}
	return nil
}

// author is the name written on comments: the OS username, then $USER, then "unknown".
func author(lookup func() (*user.User, error), getenv func(string) string) string {
	if u, err := lookup(); err == nil && u.Username != "" {
		return u.Username
	}
	if name := getenv("USER"); name != "" {
		return name
	}
	return "unknown"
}
