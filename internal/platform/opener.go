// Package platform wraps OS-specific actions (browser opening, clipboard) and
// exposes pure command-selection helpers so every OS branch is testable on any
// host. Tests must inject fakes instead of launching real browsers/clipboards.
package platform

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

var (
	// ErrIncognitoUnsupported indicates private browsing is unsupported on the OS.
	ErrIncognitoUnsupported = errors.New("incognito_not_supported_on_this_os")
	// ErrNoSupportedBrowser indicates no supported incognito browser is available.
	ErrNoSupportedBrowser = errors.New("no_supported_browser_for_incognito")
	// ErrOpenerNotFound indicates the browser opener executable is missing.
	ErrOpenerNotFound = errors.New("opener_not_found")
	// ErrOpenerFailed indicates the browser opener exited with an error.
	ErrOpenerFailed = errors.New("opener_failed")
	// ErrClipboardUnsupported indicates clipboard access is unsupported on the OS.
	ErrClipboardUnsupported = errors.New("clipboard_not_supported_on_this_os")
	// ErrClipboardNotFound indicates no supported clipboard tool is installed.
	ErrClipboardNotFound = errors.New("clipboard_tool_not_found")
	// ErrClipboardFailed indicates the clipboard tool exited with an error.
	ErrClipboardFailed = errors.New("clipboard_failed")
	// ErrClipboardTimeout indicates the clipboard tool did not finish in time.
	ErrClipboardTimeout = errors.New("clipboard_timeout")
)

// Command is an executable and its argument vector.
type Command struct {
	Name string
	Args []string
}

// Opener launches a URL, optionally in an incognito/private browser window.
type Opener interface {
	Open(ctx context.Context, url string, incognito bool) error
}

// Clipboard copies text to the OS clipboard.
type Clipboard interface {
	Copy(ctx context.Context, text string) error
}

// LookPathFunc matches exec.LookPath.
type LookPathFunc func(file string) (string, error)

// RunFunc runs a command and returns combined output.
type RunFunc func(ctx context.Context, name string, args ...string) (string, error)

// NormalCommand returns the non-incognito browser command for goos.
//
// Windows uses rundll32 rather than `cmd /c start` so URL metacharacters such
// as & and | are passed directly to the URL handler and never interpreted by
// cmd.exe.
func NormalCommand(url, goos string) Command {
	switch goos {
	case "darwin":
		return Command{Name: "open", Args: []string{url}}
	case "windows":
		return Command{Name: "rundll32", Args: []string{"url.dll,FileProtocolHandler", url}}
	default:
		return Command{Name: "xdg-open", Args: []string{url}}
	}
}

// IncognitoCandidates returns the ordered private-browsing candidates for goos.
// On Linux and Windows each candidate is a browser executable resolved via
// LookPath; on macOS each uses `open -na` so Open can fall back across
// installed browsers.
func IncognitoCandidates(url, goos string) []Command {
	switch goos {
	case "linux":
		return []Command{
			{Name: "zen-browser", Args: []string{"--private-window", url}},
			{Name: "google-chrome", Args: []string{"--incognito", url}},
			{Name: "chromium", Args: []string{"--incognito", url}},
			{Name: "chromium-browser", Args: []string{"--incognito", url}},
			{Name: "brave-browser", Args: []string{"--incognito", url}},
			{Name: "firefox", Args: []string{"--private-window", url}},
		}
	case "darwin":
		return []Command{
			{Name: "open", Args: []string{"-na", "Google Chrome", "--args", "--incognito", url}},
			{Name: "open", Args: []string{"-na", "Brave Browser", "--args", "--incognito", url}},
			{Name: "open", Args: []string{"-na", "Chromium", "--args", "--incognito", url}},
			{Name: "open", Args: []string{"-na", "Microsoft Edge", "--args", "--inprivate", url}},
			{Name: "open", Args: []string{"-na", "Firefox", "--args", "--private-window", url}},
		}
	case "windows":
		return []Command{
			{Name: "chrome", Args: []string{"--incognito", url}},
			{Name: "msedge", Args: []string{"--inprivate", url}},
			{Name: "brave", Args: []string{"--incognito", url}},
			{Name: "firefox", Args: []string{"--private-window", url}},
		}
	default:
		return nil
	}
}

// IncognitoCommand resolves the first available incognito command for goos
// using lookPath. On macOS it returns the first candidate when the `open`
// launcher exists; Open falls back across the remaining candidates if opening
// a particular app fails.
func IncognitoCommand(url, goos string, lookPath LookPathFunc) (Command, error) {
	lookPath = orDefaultLookPath(lookPath)
	candidates := IncognitoCandidates(url, goos)
	if len(candidates) == 0 {
		return Command{}, fmt.Errorf("%w: %s", ErrIncognitoUnsupported, goos)
	}

	switch goos {
	case "linux", "windows":
		for _, candidate := range candidates {
			if _, err := lookPath(candidate.Name); err == nil {
				return candidate, nil
			}
		}
		return Command{}, fmt.Errorf("%w: %s", ErrNoSupportedBrowser, goos)
	case "darwin":
		if _, err := lookPath(candidates[0].Name); err != nil {
			return Command{}, fmt.Errorf("%w: %s", ErrNoSupportedBrowser, goos)
		}
		return candidates[0], nil
	default:
		return Command{}, fmt.Errorf("%w: %s", ErrIncognitoUnsupported, goos)
	}
}

// DefaultOpener implements Opener using OS commands. LookPath and Run are
// injectable for tests; zero values default to exec.LookPath and runCommand.
type DefaultOpener struct {
	GOOS     string
	LookPath LookPathFunc
	Run      RunFunc
}

// Open launches url normally or in an incognito/private browser window.
func (o DefaultOpener) Open(ctx context.Context, url string, incognito bool) error {
	goos := o.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	lookPath := orDefaultLookPath(o.LookPath)
	run := o.Run
	if run == nil {
		run = runCommand
	}

	if !incognito {
		cmd := NormalCommand(url, goos)
		path, err := lookPath(cmd.Name)
		if err != nil {
			return fmt.Errorf("%w: %s", ErrOpenerNotFound, cmd.Name)
		}
		output, err := run(ctx, path, cmd.Args...)
		if err != nil {
			return fmt.Errorf("%w: %v: %s", ErrOpenerFailed, err, strings.TrimSpace(output))
		}
		return nil
	}

	candidates := IncognitoCandidates(url, goos)
	if len(candidates) == 0 {
		return fmt.Errorf("%w: %s", ErrIncognitoUnsupported, goos)
	}

	found := false
	var lastErr error
	for _, cmd := range candidates {
		path, err := lookPath(cmd.Name)
		if err != nil {
			continue
		}
		found = true
		output, err := run(ctx, path, cmd.Args...)
		if err == nil {
			return nil
		}
		lastErr = fmt.Errorf("%w: %v: %s", ErrOpenerFailed, err, strings.TrimSpace(output))
		if ctx.Err() != nil {
			return lastErr
		}
	}
	if !found {
		return fmt.Errorf("%w: %s", ErrNoSupportedBrowser, goos)
	}
	return lastErr
}

func orDefaultLookPath(lookPath LookPathFunc) LookPathFunc {
	if lookPath != nil {
		return lookPath
	}
	return exec.LookPath
}
