// Package version exposes the build-time version stamp. The value is
// injected by the Makefile via
//
//	-ldflags "-X github.com/dutraph/azdo-tui/internal/version.Version=<x.y.z>"
//
// reading the VERSION file at the repo root. When the binary is built
// without that flag (e.g. `go run`, or a bare `go build`) the value
// stays at "dev" so the TUI never displays an empty banner.
//
// Why a separate package instead of stamping main.version?
// `cmd/azdo/main.go` is the only file that lives in `package main`,
// and other packages (notably `internal/ui` for the projects banner)
// also want to print the version on screen. Putting Version in its
// own importable package solves the cycle without exposing the rest
// of `main` to the world.
package version

// Version is the current build identifier (e.g. "0.1.1"). Override at
// link time with -X.
var Version = "dev"

// String returns Version prefixed with "v" so the standard form is
// what's printed everywhere ("v0.1.1"). Falls back to plain "dev"
// when the build was unstamped, since "vdev" looks wrong.
func String() string {
	if Version == "" || Version == "dev" {
		return "dev"
	}
	return "v" + Version
}
