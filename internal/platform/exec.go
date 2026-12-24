package platform

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

const launchGracePeriod = 2 * time.Second

// runCaptured runs name with args, feeding stdin when non-nil, and returns the
// combined stdout/stderr output.
//
// Output is captured through a temporary file rather than an os/exec pipe.
// Clipboard helpers (wl-copy, xclip) and some browser launchers fork a
// long-lived background process that inherits stdout/stderr. With pipes,
// os/exec waits for every holder of the write end to close it, so Wait can
// block until the background process exits — which for a clipboard owner may
// be never. A regular file has no such lifetime coupling, so Wait returns as
// soon as the launcher process itself exits.
func runCaptured(ctx context.Context, name string, args []string, stdin io.Reader) (string, error) {
	out, err := os.CreateTemp("", "bmark-tui-cmd-*")
	if err != nil {
		return "", err
	}
	path := out.Name()
	defer func() { _ = os.Remove(path) }()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = stdin
	cmd.Stdout = out
	cmd.Stderr = out

	runErr := cmd.Run()
	closeErr := out.Close()
	if runErr == nil {
		runErr = closeErr
	}

	data, readErr := os.ReadFile(path)
	if runErr != nil {
		return string(data), runErr
	}
	if readErr != nil {
		return "", readErr
	}
	return string(data), nil
}

// runLauncher starts a launcher command and waits briefly for it to exit so
// immediate failures (missing browser profile, bad arguments, etc.) are still
// reported. If the process is still running after grace, it is detached and
// treated as launched; this keeps browsers that stay in the foreground (for
// example a newly started Firefox window) from blocking the CLI or TUI.
func runLauncher(ctx context.Context, grace time.Duration, name string, args ...string) (string, error) {
	out, err := os.CreateTemp("", "bmark-tui-launch-*")
	if err != nil {
		return "", err
	}
	path := out.Name()
	defer func() { _ = os.Remove(path) }()

	cmd := exec.Command(name, args...)
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Start(); err != nil {
		_ = out.Close()
		return "", err
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	finish := func(runErr error) (string, error) {
		closeErr := out.Close()
		if runErr == nil {
			runErr = closeErr
		}
		data, readErr := os.ReadFile(path)
		if runErr != nil {
			return string(data), runErr
		}
		if readErr != nil {
			return "", readErr
		}
		return string(data), nil
	}

	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case runErr := <-done:
		return finish(runErr)
	case <-timer.C:
		// The launcher/browser is still alive; detach it. The Wait goroutine
		// remains responsible for reaping the process when it eventually exits.
		_ = out.Close()
		return "", nil
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		select {
		case runErr := <-done:
			data, _ := finish(runErr)
			if ctxErr := ctx.Err(); ctxErr != nil {
				return data, fmt.Errorf("%w: %v", ctxErr, runErr)
			}
			return data, runErr
		case <-time.After(500 * time.Millisecond):
			_ = out.Close()
			return "", ctx.Err()
		}
	}
}

func runCommand(ctx context.Context, name string, args ...string) (string, error) {
	return runLauncher(ctx, launchGracePeriod, name, args...)
}
