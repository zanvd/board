package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"board/config"
	"board/httpapi"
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
	rest := fs.Args()
	if len(rest) > 0 && rest[0] == "serve" {
		return runServe(rest[1:], stdout, stderr)
	}
	if len(rest) > 0 && rest[0] == "mcp" {
		return runMCP(rest[1:], os.Stdin, stdout, stderr)
	}
	if len(rest) > 0 {
		fmt.Fprintf(stderr, "board: unknown command %q\n", rest[0])
		return 2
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

// runServe is `board serve` until SIGINT or SIGTERM.
func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("board serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "127.0.0.1:7878", "the loopback `ip:port` to listen on")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "board serve: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if err := checkAddr(*addr); err != nil {
		fmt.Fprintln(stderr, "board serve:", err)
		return 2
	}
	if err := checkDataDir(dataDir); err != nil {
		fmt.Fprintln(stderr, "board:", err)
		return 1
	}
	store, dbPath, err := openStore(dataDir)
	if err != nil {
		fmt.Fprintln(stderr, "board:", err)
		return 1
	}
	// Signals become a cancelled ctx here. serve knows only ctx.
	ctx, stop := shutdownSignals()
	defer stop()
	err = serve(ctx, store, serveConfig{
		addr:   *addr,
		dbPath: dbPath,
		stdout: stdout,
		logger: slog.New(slog.NewTextHandler(stderr, nil)),
		limit:  5 * time.Second,
	})
	if err != nil {
		fmt.Fprintln(stderr, "board serve:", err)
		return 1
	}
	return 0
}

// shutdownSignals returns a context that ends on the first SIGINT or SIGTERM. By the time it ends, Go's
// default handling is back, so a second signal kills the process at once if the shutdown hangs.
func shutdownSignals() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case <-sigs:
		case <-ctx.Done():
		}
		// Before cancel, so a second signal can't land in sigs after the first has ended ctx.
		signal.Stop(sigs)
		cancel()
	}()
	return ctx, cancel
}

// openStore creates the data folder dir if it is missing, and opens the database in it.
func openStore(dir string) (store *sqlitestore.Store, dbPath string, err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, "", fmt.Errorf("create data folder: %w", err)
	}
	dbPath = filepath.Join(dir, "board.db")
	store, err = sqlitestore.Open(dbPath, 500*time.Millisecond)
	if err != nil {
		return nil, "", err
	}
	return store, dbPath, nil
}

// start opens the database in dir, wires the packages together and runs the UI until it exits.
func start(dir string, ui func(tui.Deps) error) error {
	store, dbPath, err := openStore(dir)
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

// errNotLoopback is the refusal of an address whose host isn't 127.0.0.1 or ::1.
var errNotLoopback = errors.New("serve listens only on 127.0.0.1 or [::1] because the API has no authentication")

// errBadPort is the refusal of a port that isn't a number net.Listen can bind.
var errBadPort = errors.New("the port must be a number from 0 to 65535")

// listenIP reports whether serve may listen on ip.
func listenIP(ip netip.Addr) bool {
	return ip == netip.AddrFrom4([4]byte{127, 0, 0, 1}) || ip == netip.IPv6Loopback()
}

// checkAddr accepts only 127.0.0.1 or [::1] and a numeric port.
func checkAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("-addr %q: %w", addr, err)
	}
	// A zoned ::1 or an IPv4-mapped 127.0.0.1 doesn't compare equal, so it is refused too.
	if ip, err := netip.ParseAddr(host); err != nil || !listenIP(ip) {
		return fmt.Errorf("-addr %q: %w", addr, errNotLoopback)
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return fmt.Errorf("-addr %q: %w", addr, errBadPort)
	}
	return nil
}

// checkBound checks the address the listener actually got, in case it differs from the one asked for.
func checkBound(addr net.Addr) error {
	tcp, ok := addr.(*net.TCPAddr)
	if !ok || !listenIP(tcp.AddrPort().Addr().Unmap()) {
		return fmt.Errorf("listening on %s: %w", addr, errNotLoopback)
	}
	return nil
}

type serveStore interface {
	tracker.Store
	config.Store
	Watch(ctx context.Context) (<-chan struct{}, error)
	Close() error
}

type serveConfig struct {
	addr   string
	dbPath string
	stdout io.Writer // gets the "listening" line
	logger *slog.Logger
	// limit is how long Shutdown waits for the requests in progress, and then how long Wait waits for the
	// handlers behind the connections Close dropped.
	limit time.Duration
}

// serve runs the HTTP API on store until ctx is cancelled or Watch stops, then gracefully shuts down and closes
// the store. It closes the store on every path. It returns an error if Watch stopped or a handler was still
// running when the limit ran out.
func serve(ctx context.Context, store serveStore, cfg serveConfig) (err error) {
	defer func() {
		if cerr := store.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("close store: %w", cerr))
		}
	}()

	if _, err := config.Load(store); err != nil {
		return fmt.Errorf("load settings: %w", err)
	}
	svc := tracker.NewService(store, tracker.SystemClock{})

	ln, err := net.Listen("tcp", cfg.addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	if err := checkBound(ln.Addr()); err != nil {
		ln.Close()
		return err
	}

	// Watch gets its own context, and is stopped only once no handler can still be using the store. Tied to
	// ctx, it would stop on the same signal and look like a failed poll.
	watchCtx, stopWatch := context.WithCancel(context.Background())
	defer stopWatch()
	watched, err := store.Watch(watchCtx)
	if err != nil {
		ln.Close()
		return err
	}
	// The API reads changes, and watchDone tells serve that Watch has closed its channel, whether it failed
	// or was stopped.
	changes := make(chan struct{}, 1)
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		defer close(changes)
		for range watched {
			select {
			case changes <- struct{}{}:
			default:
			}
		}
	}()

	api := httpapi.New(httpapi.Deps{
		Service:  svc,
		Settings: store,
		Checker:  update.Checker{Client: http.DefaultClient, Repo: version.Repo, Current: version.Version},
		Changes:  changes,
		Author:   author(user.Current, os.Getenv),
		DBPath:   cfg.dbPath,
		Version:  version.Version,
		Logger:   cfg.logger,
	})
	srv := &http.Server{
		Handler:           api,
		ReadHeaderTimeout: 10 * time.Second,
		// No WriteTimeout, because event streams stay open.
		IdleTimeout: 120 * time.Second,
		ErrorLog:    slog.NewLogLogger(cfg.logger.Handler(), slog.LevelError),
	}
	var idle newConns
	srv.ConnState = idle.track
	// Streams never end on their own, so Shutdown could never finish without this.
	srv.RegisterOnShutdown(api.Drain)
	srv.RegisterOnShutdown(idle.closeAll)
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	fmt.Fprintf(cfg.stdout, "board API listening on http://%s\n", ln.Addr())

	var errs []error
	select {
	case <-ctx.Done():
	case <-watchDone:
		cfg.logger.Error("live updates stopped")
		errs = append(errs, errors.New("live updates stopped"))
	case err := <-serveErr:
		errs = append(errs, fmt.Errorf("serve: %w", err))
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.limit)
	if err := srv.Shutdown(shutdownCtx); err != nil {
		// Go doesn't stop the handlers behind the connections Close drops, so Wait is still needed.
		srv.Close()
	}
	cancel()

	// A new limit: Wait only has work when Shutdown's ran out, so that context has always expired by now.
	waitCtx, cancel := context.WithTimeout(context.Background(), cfg.limit)
	// Wait logs how many handlers are still running.
	if err := api.Wait(waitCtx); err != nil {
		errs = append(errs, fmt.Errorf("wait for handlers: %w", err))
	}
	cancel()

	// The store isn't closed under a running poll.
	stopWatch()
	<-watchDone
	return errors.Join(errs...)
}
