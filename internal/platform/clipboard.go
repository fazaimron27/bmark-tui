package platform

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// ClipboardCommand selects the clipboard tool for goos using lookPath.
func ClipboardCommand(goos string, lookPath LookPathFunc) (Command, error) {
	lookPath = orDefaultLookPath(lookPath)

	switch goos {
	case "darwin":
		return Command{Name: "pbcopy"}, nil
	case "windows":
		return Command{Name: "clip"}, nil
	case "linux":
		if _, err := lookPath("wl-copy"); err == nil {
			return Command{Name: "wl-copy"}, nil
		}
		if _, err := lookPath("xclip"); err == nil {
			return Command{Name: "xclip", Args: []string{"-selection", "clipboard"}}, nil
		}
		return Command{}, fmt.Errorf("%w: no wl-copy or xclip", ErrClipboardNotFound)
	default:
		return Command{}, fmt.Errorf("%w: %s", ErrClipboardUnsupported, goos)
	}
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

	cmd, err := ClipboardCommand(goos, lookPath)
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
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(stdin)
	output, err := cmd.CombinedOutput()
	return string(output), err
}
