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
	lookPath = orDefaultLookPath(lookPath)

	switch goos {
	case "darwin":
		return Command{Name: "pbcopy"}, nil
	case "windows":
		return Command{Name: "clip"}, nil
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
		for _, candidate := range candidates {
			if _, err := lookPath(candidate.Name); err == nil {
				return candidate, nil
			}
		}
		return Command{}, fmt.Errorf("%w: no wl-copy or xclip", ErrClipboardNotFound)
	default:
		return Command{}, fmt.Errorf("%w: %s", ErrClipboardUnsupported, goos)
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

// Copy feeds text to the OS clipboard tool using the configured timeout.
func (c DefaultClipboard) Copy(ctx context.Context, text string) error {
	goos := c.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	lookPath := orDefaultLookPath(c.LookPath)

	cmd, err := clipboardCommandForDisplay(goos, lookPath, isWaylandSession())
	if err != nil {
		return err
	}

	path, err := lookPath(cmd.Name)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrClipboardNotFound, cmd.Name)
	}

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	run := c.Run
	if run == nil {
		run = runWithInput
	}

	output, err := run(runCtx, path, cmd.Args, text)
	if err != nil {
		if runCtx.Err() != nil {
			return fmt.Errorf("%w: %v", ErrClipboardTimeout, runCtx.Err())
		}
		return fmt.Errorf("%w: %v: %s", ErrClipboardFailed, err, strings.TrimSpace(output))
	}

	return nil
}

func runWithInput(ctx context.Context, name string, args []string, stdin string) (string, error) {
	return runCaptured(ctx, name, args, strings.NewReader(stdin))
}
