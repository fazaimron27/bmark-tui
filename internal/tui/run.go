package tui

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
)

// Run launches the Bubble Tea v2 program and blocks until it exits. The caller
// owns ctx; the TUI derives a cancellable child context for in-flight commands.
// If deps.Close is set (production store ownership) it is called on return.
func Run(ctx context.Context, deps Deps) (err error) {
	deps = deps.withDefaults()
	if deps.Close != nil {
		defer func() {
			if closeErr := deps.Close(); closeErr != nil && err == nil {
				err = closeErr
			}
		}()
	}
	if deps.IsTTY != nil && !deps.IsTTY() {
		return errors.New("bmark-tui tui requires an interactive terminal")
	}

	model := newModel(ctx, deps)
	defer model.cancel()

	opts := []tea.ProgramOption{
		tea.WithInput(deps.Input),
		tea.WithOutput(deps.Output),
		tea.WithContext(ctx),
	}
	if deps.InitialWidth > 0 && deps.InitialHeight > 0 {
		opts = append(opts, tea.WithWindowSize(deps.InitialWidth, deps.InitialHeight))
	}
	if deps.NoColor {
		opts = append(opts, tea.WithColorProfile(colorprofile.ASCII))
	}

	program := tea.NewProgram(model, opts...)
	_, runErr := program.Run()
	model.cancel()
	if runErr != nil {
		return runErr
	}
	return nil
}
