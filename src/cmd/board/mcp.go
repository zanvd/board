package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"board/config"
	"board/mcpserver"
	"board/tracker"
	"board/update"
	"board/version"
)

// runMCP runs the MCP server over stdin and stdout, until stdin closes or SIGINT or SIGTERM. stdout is the MCP
// transport's alone, so everything else goes to stderr.
func runMCP(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	author, code, ok := parseMCPArgs(args, stderr)
	if !ok {
		return code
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
	ctx, stop := shutdownSignals()
	defer stop()
	// A client that closes stdout makes the next write raise SIGPIPE, which by default kills the process before the
	// store is closed. While a channel is registered with signal.Notify, the write fails with an error instead, which
	// ends the session normally. signal.Ignore would also work, but it's process-wide, would be inherited by child
	// processes and would stay in effect after this function returns. The channel is never read: the failed write
	// is the notification, and the buffer lets Go drop signals without blocking.
	brokenPipe := make(chan os.Signal, 1)
	signal.Notify(brokenPipe, syscall.SIGPIPE)
	defer signal.Stop(brokenPipe)
	cfg := mcpConfig{author: author, dbPath: dbPath}
	if err := mcpServe(ctx, store, mcpserver.NewIOTransport(stdin, stdout), cfg); err != nil {
		fmt.Fprintln(stderr, "board mcp:", err)
		return 1
	}
	return 0
}

// parseMCPArgs parses `board mcp`'s arguments. When ok is false, the command ends with exit code code,
// and the reason is already on stderr.
func parseMCPArgs(args []string, stderr io.Writer) (author string, code int, ok bool) {
	fs := flag.NewFlagSet("board mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&author, "author", "agent", "the default comment author `name`")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return "", 0, false
		}
		return "", 2, false
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "board mcp: unexpected argument %q\n", fs.Arg(0))
		return "", 2, false
	}
	if err := tracker.ValidateAuthor(author); err != nil {
		fmt.Fprintf(stderr, "board mcp: -author: %v\n", err)
		return "", 2, false
	}
	return author, 0, true
}

type mcpStore interface {
	tracker.Store
	config.Store
	Close() error
}

type mcpConfig struct {
	author string
	dbPath string
}

// mcpServe runs the MCP server on store over t until the client disconnects or ctx ends, and closes the store
// on every path. The server returns only once no tool call is still running, so the store is never closed
// under one.
func mcpServe(ctx context.Context, store mcpStore, t mcp.Transport, cfg mcpConfig) (err error) {
	defer func() {
		if cerr := store.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("close store: %w", cerr))
		}
	}()

	if _, err := config.Load(store); err != nil {
		return fmt.Errorf("load settings: %w", err)
	}
	srv := mcpserver.New(mcpserver.Deps{
		Service:  tracker.NewService(store, tracker.SystemClock{}),
		Settings: store,
		Checker:  update.Checker{Client: http.DefaultClient, Repo: version.Repo, Current: version.Version},
		Author:   cfg.author,
		Version:  version.Version,
		DBPath:   cfg.dbPath,
	})
	return srv.Run(ctx, t)
}
