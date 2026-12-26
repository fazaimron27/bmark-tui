package platform

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
)

// ClipboardCommand selects the clipboard tool for goos using lookPath,
// preferring wl-copy on Linux. Use clipboardCommandForDisplay when the active
// display server is known.
func ClipboardCommand(goos string, lookPath LookPathFunc) (Command, error) {
	return clipboardCommandForDisplay(goos, lookPath, true)
}

// clipboardCommandForDisplay selects a clipboard tool for goos. On Linux,
// wayland controls whether wl-copy or xclip is preferred so an X11 session with
// wl-copy installed does not fail trying to reach a Wayland compositor.
func clipboardCommandForDisplay(goos string, lookPath LookPathFunc, wayland bool) (Command, error) {
	commands, err := clipboardCommandsForDisplay(goos, lookPath, wayland)
	if err != nil {
		return Command{}, err
	}
	return commands[0], nil
}

// clipboardCommandsForDisplay returns the ordered list of available clipboard
// tools for goos. Copy tries each in order so a tool that is installed but
// fails at runtime (for example wl-copy without a compositor) falls back to
// the next one.
func clipboardCommandsForDisplay(goos string, lookPath LookPathFunc, wayland bool) ([]Command, error) {
	lookPath = orDefaultLookPath(lookPath)

	switch goos {
	case "darwin":
		return []Command{{Name: "pbcopy"}}, nil
	case "windows":
		return []Command{{Name: "clip"}}, nil
	case "linux":
		candidates := []Command{
			{Name: "xclip", Args: []string{"-selection", "clipboard"}},
			{Name: "wl-copy"},
		}
		if wayland {
			candidates = []Command{
				{Name: "wl-copy"},
				{Name: "xclip", Args: []string{"-selection", "clipboard"}},
			}
		}
		available := make([]Command, 0, len(candidates))
		for _, candidate := range candidates {
			if _, err := lookPath(candidate.Name); err == nil {
				available = append(available, candidate)
			}
		}
		if len(available) == 0 {
			return nil, fmt.Errorf("%w: no wl-copy or xclip", ErrClipboardNotFound)
		}
		return available, nil
	default:
		return nil, fmt.Errorf("%w: %s", ErrClipboardUnsupported, goos)
	}
}

func isWaylandSession() bool {
	return os.Getenv("WAYLAND_DISPLAY") != ""
}

// RunWithInputFunc runs a command with stdin text and returns combined output.
type RunWithInputFunc func(ctx context.Context, name string, args []string, stdin string) (string, error)

// DefaultClipboard implements Clipboard using OS clipboard tools.
type DefaultClipboard struct {
	GOOS     string
	LookPath LookPathFunc
	Timeout  time.Duration
	Run      RunWithInputFunc
}

// Copy feeds text to the OS clipboard tool using the configured timeout,
// falling back to the next installed tool if one fails at runtime.
func (c DefaultClipboard) Copy(ctx context.Context, text string) error {
	goos := c.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	lookPath := orDefaultLookPath(c.LookPath)

	commands, err := clipboardCommandsForDisplay(goos, lookPath, isWaylandSession())
	if err != nil {
		return err
	}

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	run := c.Run
	if run == nil {
		run = runWithInput
	}

	var (
		lastErr    error
		lastOutput string
		ranAny     bool
		timedOut   bool
	)
	for _, cmd := range commands {
		path, pathErr := lookPath(cmd.Name)
		if pathErr != nil {
			lastErr = fmt.Errorf("%w: %s", ErrClipboardNotFound, cmd.Name)
			continue
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}

		runCtx, cancel := context.WithTimeout(ctx, timeout)
		output, runErr := run(runCtx, path, cmd.Args, text)
		parentErr := ctx.Err()
		runCtxErr := runCtx.Err()
		cancel()

		if parentErr != nil {
			// Parent cancellation/deadline is not a clipboard timeout.
			return parentErr
		}
		if runErr == nil {
			return nil
		}
		ranAny = true
		if runCtxErr == context.DeadlineExceeded {
			timedOut = true
			lastErr = runCtxErr
			lastOutput = output
			continue
		}
		lastErr = runErr
		lastOutput = output
	}
	if timedOut {
		return fmt.Errorf("%w: %v", ErrClipboardTimeout, lastErr)
	}

	if lastErr != nil && !ranAny {
		return lastErr
	}
	if lastErr != nil {
		return fmt.Errorf("%w: %v: %s", ErrClipboardFailed, lastErr, strings.TrimSpace(lastOutput))
	}
	return fmt.Errorf("%w: no clipboard tool available", ErrClipboardNotFound)
}

func runWithInput(ctx context.Context, name string, args []string, stdin string) (string, error) {
	return runCaptured(ctx, name, args, strings.NewReader(stdin))
}
