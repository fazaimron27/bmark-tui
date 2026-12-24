// Package version exposes build metadata injected via -ldflags.
package version

import "fmt"

// Build metadata. Override with:
//
//	-ldflags "-X github.com/fazaimron27/bmark-tui/internal/version.Version=v0.1.0 ..."
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// String returns a human-readable version line.
func String() string {
	return fmt.Sprintf("bmark-tui %s (commit %s, built %s)", Version, Commit, Date)
}
