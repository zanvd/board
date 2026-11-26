package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"board/version"
)

// dataDir is the data folder, baked in by the Makefile with -ldflags -X.
// A plain `go build` leaves it empty, so the binary refuses to run.
var dataDir string

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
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
	return 0
}

// checkDataDir rejects a data folder that the build did not set to an absolute path.
func checkDataDir(dir string) error {
	if dir == "" || !filepath.IsAbs(dir) {
		return errors.New("the data folder is not set; build with `make build` (or `make run`) instead of `go build`")
	}
	return nil
}
