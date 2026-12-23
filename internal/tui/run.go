package tui

import (
	"context"
	"errors"
)

// ErrNotImplemented is returned by the Phase 3 placeholder runner; Phase 5
// replaces Run with the Bubble Tea program.
var ErrNotImplemented = errors.New("tui is not implemented yet")

// Run launches the interactive TUI. Phase 3 provides this placeholder so CLI
// dispatch and tests can wire the TTY launch paths.
func Run(context.Context) error {
	return ErrNotImplemented
}
