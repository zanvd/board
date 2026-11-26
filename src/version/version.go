// Package version holds values that the Makefile sets at build time with
// -ldflags -X.
package version

var (
	// Version is the build's version, from `git describe`, or "dev".
	Version = "dev"
	// Repo is the GitHub "owner/name" used by the update check. Empty disables it.
	Repo = ""
)
