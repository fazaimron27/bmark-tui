package platform

import (
	"context"
	"errors"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func fakeLookPath(available ...string) (LookPathFunc, *[]string) {
	set := make(map[string]bool, len(available))
	for _, name := range available {
		set[name] = true
	}

	var calls []string
	fn := func(file string) (string, error) {
		calls = append(calls, file)
		if set[file] {
			return "/usr/bin/" + file, nil
		}
		return "", errors.New("not found")
	}
	return fn, &calls
}

func TestNormalCommand(t *testing.T) {
	t.Parallel()

	const url = "https://example.com/a?b=1"
	tests := []struct {
		name string
		goos string
		want Command
	}{
		{
			name: "darwin",
			goos: "darwin",
			want: Command{Name: "open", Args: []string{url}},
		},
		{
			name: "windows",
			goos: "windows",
			want: Command{Name: "rundll32", Args: []string{"url.dll,FileProtocolHandler", url}},
		},
		{
			name: "linux",
			goos: "linux",
			want: Command{Name: "xdg-open", Args: []string{url}},
		},
		{
			name: "other unix",
			goos: "freebsd",
			want: Command{Name: "xdg-open", Args: []string{url}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := NormalCommand(url, tt.goos)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("NormalCommand(%q, %q) = %#v, want %#v", url, tt.goos, got, tt.want)
			}
		})
	}
}

func TestIncognitoCandidates(t *testing.T) {
	t.Parallel()

	const url = "https://example.com/a?b=1"
	tests := []struct {
		name string
		goos string
		want []Command
	}{
		{
			name: "linux",
			goos: "linux",
			want: []Command{
				{Name: "zen-browser", Args: []string{"--private-window", url}},
				{Name: "google-chrome", Args: []string{"--incognito", url}},
				{Name: "chromium", Args: []string{"--incognito", url}},
				{Name: "chromium-browser", Args: []string{"--incognito", url}},
				{Name: "brave-browser", Args: []string{"--incognito", url}},
				{Name: "firefox", Args: []string{"--private-window", url}},
			},
		},
		{
			name: "darwin",
			goos: "darwin",
			want: []Command{
				{Name: "open", Args: []string{"-na", "Google Chrome", "--args", "--incognito", url}},
				{Name: "open", Args: []string{"-na", "Brave Browser", "--args", "--incognito", url}},
				{Name: "open", Args: []string{"-na", "Chromium", "--args", "--incognito", url}},
				{Name: "open", Args: []string{"-na", "Microsoft Edge", "--args", "--inprivate", url}},
				{Name: "open", Args: []string{"-na", "Firefox", "--args", "--private-window", url}},
			},
		},
		{
			name: "windows",
			goos: "windows",
			want: []Command{
				{Name: "chrome", Args: []string{"--incognito", url}},
				{Name: "msedge", Args: []string{"--inprivate", url}},
				{Name: "brave", Args: []string{"--incognito", url}},
				{Name: "firefox", Args: []string{"--private-window", url}},
			},
		},
		{
			name: "unsupported",
			goos: "plan9",
			want: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := IncognitoCandidates(url, tt.goos)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("IncognitoCandidates(%q, %q) = %#v, want %#v", url, tt.goos, got, tt.want)
			}
		})
	}
}

func TestIncognitoCommand(t *testing.T) {
	t.Parallel()

	const url = "https://example.com"

	t.Run("linux picks first installed candidate", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath("firefox", "google-chrome")
		got, err := IncognitoCommand(url, "linux", lookPath)
		if err != nil {
			t.Fatalf("IncognitoCommand() error = %v", err)
		}
		want := Command{Name: "google-chrome", Args: []string{"--incognito", url}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("IncognitoCommand() = %#v, want %#v", got, want)
		}
	})

	t.Run("linux falls back to firefox", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath("firefox")
		got, err := IncognitoCommand(url, "linux", lookPath)
		if err != nil {
			t.Fatalf("IncognitoCommand() error = %v", err)
		}
		want := Command{Name: "firefox", Args: []string{"--private-window", url}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("IncognitoCommand() = %#v, want %#v", got, want)
		}
	})

	t.Run("linux without browser", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath()
		_, err := IncognitoCommand(url, "linux", lookPath)
		if !errors.Is(err, ErrNoSupportedBrowser) {
			t.Fatalf("IncognitoCommand() error = %v, want ErrNoSupportedBrowser", err)
		}
	})

	t.Run("darwin uses first candidate when open exists", func(t *testing.T) {
		t.Parallel()

		lookPath, calls := fakeLookPath("open")
		got, err := IncognitoCommand(url, "darwin", lookPath)
		if err != nil {
			t.Fatalf("IncognitoCommand() error = %v", err)
		}
		want := Command{Name: "open", Args: []string{"-na", "Google Chrome", "--args", "--incognito", url}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("IncognitoCommand() = %#v, want %#v", got, want)
		}
		if !reflect.DeepEqual(*calls, []string{"open"}) {
			t.Fatalf("LookPath calls = %#v, want [open]", *calls)
		}
	})

	t.Run("darwin without launcher", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath()
		_, err := IncognitoCommand(url, "darwin", lookPath)
		if !errors.Is(err, ErrNoSupportedBrowser) {
			t.Fatalf("IncognitoCommand() error = %v, want ErrNoSupportedBrowser", err)
		}
	})

	t.Run("windows picks first installed browser", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath("firefox")
		got, err := IncognitoCommand(url, "windows", lookPath)
		if err != nil {
			t.Fatalf("IncognitoCommand() error = %v", err)
		}
		want := Command{Name: "firefox", Args: []string{"--private-window", url}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("IncognitoCommand() = %#v, want %#v", got, want)
		}
	})

	t.Run("windows without browser", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath()
		_, err := IncognitoCommand(url, "windows", lookPath)
		if !errors.Is(err, ErrNoSupportedBrowser) {
			t.Fatalf("IncognitoCommand() error = %v, want ErrNoSupportedBrowser", err)
		}
	})

	t.Run("unsupported OS", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath()
		_, err := IncognitoCommand(url, "plan9", lookPath)
		if !errors.Is(err, ErrIncognitoUnsupported) {
			t.Fatalf("IncognitoCommand() error = %v, want ErrIncognitoUnsupported", err)
		}
	})
}

func TestDefaultOpener(t *testing.T) {
	t.Parallel()

	const url = "https://example.com"

	t.Run("normal success", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath("xdg-open")
		var gotName string
		var gotArgs []string
		run := func(_ context.Context, name string, args ...string) (string, error) {
			gotName = name
			gotArgs = args
			return "", nil
		}

		opener := DefaultOpener{GOOS: "linux", LookPath: lookPath, Run: run}
		if err := opener.Open(context.Background(), url, false); err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		if gotName != "/usr/bin/xdg-open" {
			t.Fatalf("run name = %q, want /usr/bin/xdg-open", gotName)
		}
		if !reflect.DeepEqual(gotArgs, []string{url}) {
			t.Fatalf("run args = %#v, want [%q]", gotArgs, url)
		}
	})

	t.Run("missing executable", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath()
		opener := DefaultOpener{GOOS: "linux", LookPath: lookPath, Run: func(context.Context, string, ...string) (string, error) {
			t.Fatal("run must not be called when executable is missing")
			return "", nil
		}}
		err := opener.Open(context.Background(), url, false)
		if !errors.Is(err, ErrOpenerNotFound) {
			t.Fatalf("Open() error = %v, want ErrOpenerNotFound", err)
		}
	})

	t.Run("non-zero exit includes output", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath("xdg-open")
		opener := DefaultOpener{
			GOOS:     "linux",
			LookPath: lookPath,
			Run: func(context.Context, string, ...string) (string, error) {
				return "  browser exploded \n", errors.New("exit status 1")
			},
		}
		err := opener.Open(context.Background(), url, false)
		if !errors.Is(err, ErrOpenerFailed) {
			t.Fatalf("Open() error = %v, want ErrOpenerFailed", err)
		}
		if !strings.Contains(err.Error(), "browser exploded") {
			t.Fatalf("Open() error = %q, want trimmed output", err)
		}
	})

	t.Run("incognito success", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath("firefox")
		var gotName string
		var gotArgs []string
		run := func(_ context.Context, name string, args ...string) (string, error) {
			gotName = name
			gotArgs = args
			return "", nil
		}

		opener := DefaultOpener{GOOS: "linux", LookPath: lookPath, Run: run}
		if err := opener.Open(context.Background(), url, true); err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		if gotName != "/usr/bin/firefox" {
			t.Fatalf("run name = %q, want /usr/bin/firefox", gotName)
		}
		if !reflect.DeepEqual(gotArgs, []string{"--private-window", url}) {
			t.Fatalf("run args = %#v, want private window args", gotArgs)
		}
	})

	t.Run("incognito no browser", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath()
		opener := DefaultOpener{GOOS: "linux", LookPath: lookPath, Run: func(context.Context, string, ...string) (string, error) {
			t.Fatal("run must not be called when no browser is available")
			return "", nil
		}}
		err := opener.Open(context.Background(), url, true)
		if !errors.Is(err, ErrNoSupportedBrowser) {
			t.Fatalf("Open() error = %v, want ErrNoSupportedBrowser", err)
		}
	})
}

func TestClipboardCommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		goos    string
		avail   []string
		want    Command
		wantErr error
	}{
		{
			name:  "darwin pbcopy",
			goos:  "darwin",
			want:  Command{Name: "pbcopy"},
			avail: nil,
		},
		{
			name:  "windows clip",
			goos:  "windows",
			want:  Command{Name: "clip"},
			avail: nil,
		},
		{
			name:  "linux prefers wl-copy",
			goos:  "linux",
			avail: []string{"wl-copy", "xclip"},
			want:  Command{Name: "wl-copy"},
		},
		{
			name:  "linux falls back to xclip",
			goos:  "linux",
			avail: []string{"xclip"},
			want:  Command{Name: "xclip", Args: []string{"-selection", "clipboard"}},
		},
		{
			name:    "linux missing tools",
			goos:    "linux",
			avail:   nil,
			wantErr: ErrClipboardNotFound,
		},
		{
			name:    "unsupported OS",
			goos:    "plan9",
			avail:   nil,
			wantErr: ErrClipboardUnsupported,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			lookPath, _ := fakeLookPath(tt.avail...)
			got, err := ClipboardCommand(tt.goos, lookPath)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ClipboardCommand() error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ClipboardCommand() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ClipboardCommand() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestDefaultClipboard(t *testing.T) {
	t.Parallel()

	t.Run("success feeds stdin", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath("wl-copy")
		var gotName string
		var gotArgs []string
		var gotStdin string
		run := func(_ context.Context, name string, args []string, stdin string) (string, error) {
			gotName = name
			gotArgs = args
			gotStdin = stdin
			return "", nil
		}

		clipboard := DefaultClipboard{GOOS: "linux", LookPath: lookPath, Run: run}
		if err := clipboard.Copy(context.Background(), "https://example.com"); err != nil {
			t.Fatalf("Copy() error = %v", err)
		}
		if gotName != "/usr/bin/wl-copy" {
			t.Fatalf("run name = %q, want /usr/bin/wl-copy", gotName)
		}
		if len(gotArgs) != 0 {
			t.Fatalf("run args = %#v, want none", gotArgs)
		}
		if gotStdin != "https://example.com" {
			t.Fatalf("run stdin = %q, want url", gotStdin)
		}
	})

	t.Run("missing tool", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath()
		clipboard := DefaultClipboard{
			GOOS:     "linux",
			LookPath: lookPath,
			Run: func(context.Context, string, []string, string) (string, error) {
				t.Fatal("run must not be called when tool is missing")
				return "", nil
			},
		}
		err := clipboard.Copy(context.Background(), "text")
		if !errors.Is(err, ErrClipboardNotFound) {
			t.Fatalf("Copy() error = %v, want ErrClipboardNotFound", err)
		}
	})

	t.Run("non-zero exit includes output", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath("wl-copy")
		clipboard := DefaultClipboard{
			GOOS:     "linux",
			LookPath: lookPath,
			Run: func(context.Context, string, []string, string) (string, error) {
				return " clipboard broke ", errors.New("exit status 1")
			},
		}
		err := clipboard.Copy(context.Background(), "text")
		if !errors.Is(err, ErrClipboardFailed) {
			t.Fatalf("Copy() error = %v, want ErrClipboardFailed", err)
		}
		if !strings.Contains(err.Error(), "clipboard broke") {
			t.Fatalf("Copy() error = %q, want trimmed output", err)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		t.Parallel()

		lookPath, _ := fakeLookPath("wl-copy")
		clipboard := DefaultClipboard{
			GOOS:     "linux",
			LookPath: lookPath,
			Timeout:  10 * time.Millisecond,
			Run: func(ctx context.Context, _ string, _ []string, _ string) (string, error) {
				<-ctx.Done()
				return "", ctx.Err()
			},
		}
		err := clipboard.Copy(context.Background(), "text")
		if !errors.Is(err, ErrClipboardTimeout) {
			t.Fatalf("Copy() error = %v, want ErrClipboardTimeout", err)
		}
	})
}

func TestDefaultClipboardFallsBackAfterRuntimeFailure(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	lookPath, _ := fakeLookPath("wl-copy", "xclip")
	var names []string
	run := func(_ context.Context, name string, _ []string, _ string) (string, error) {
		names = append(names, name)
		if strings.HasSuffix(name, "wl-copy") {
			return "no compositor", errors.New("exit status 1")
		}
		return "", nil
	}
	clipboard := DefaultClipboard{GOOS: "linux", LookPath: lookPath, Run: run}
	if err := clipboard.Copy(context.Background(), "text"); err != nil {
		t.Fatalf("Copy() error = %v, want fallback success", err)
	}
	if len(names) != 2 || !strings.HasSuffix(names[0], "wl-copy") || !strings.HasSuffix(names[1], "xclip") {
		t.Fatalf("copy attempts = %#v, want wl-copy then xclip", names)
	}
}

func TestDefaultClipboardFallsBackAfterTimeout(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	lookPath, _ := fakeLookPath("wl-copy", "xclip")
	var names []string
	run := func(runCtx context.Context, name string, _ []string, _ string) (string, error) {
		names = append(names, name)
		if strings.HasSuffix(name, "wl-copy") {
			<-runCtx.Done()
			return "", runCtx.Err()
		}
		return "", nil
	}
	clipboard := DefaultClipboard{GOOS: "linux", LookPath: lookPath, Timeout: 10 * time.Millisecond, Run: run}
	if err := clipboard.Copy(context.Background(), "text"); err != nil {
		t.Fatalf("Copy() error = %v, want fallback success after timeout", err)
	}
	if len(names) != 2 || !strings.HasSuffix(names[0], "wl-copy") || !strings.HasSuffix(names[1], "xclip") {
		t.Fatalf("copy attempts = %#v, want wl-copy then xclip", names)
	}
}

func TestDefaultClipboardParentDeadlineIsNotTimeout(t *testing.T) {
	lookPath, _ := fakeLookPath("wl-copy")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	run := func(runCtx context.Context, _ string, _ []string, _ string) (string, error) {
		<-runCtx.Done()
		return "", runCtx.Err()
	}
	clipboard := DefaultClipboard{GOOS: "linux", LookPath: lookPath, Timeout: time.Second, Run: run}
	err := clipboard.Copy(ctx, "text")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Copy() error = %v, want parent context.DeadlineExceeded", err)
	}
	if errors.Is(err, ErrClipboardTimeout) {
		t.Fatalf("Copy() error = %v, parent deadline misclassified as clipboard timeout", err)
	}
}

func TestDefaultClipboardParentCancellationIsNotTimeout(t *testing.T) {
	lookPath, _ := fakeLookPath("wl-copy")
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	run := func(runCtx context.Context, _ string, _ []string, _ string) (string, error) {
		close(started)
		<-runCtx.Done()
		return "", runCtx.Err()
	}
	go func() {
		<-started
		cancel()
	}()
	clipboard := DefaultClipboard{GOOS: "linux", LookPath: lookPath, Timeout: time.Second, Run: run}
	err := clipboard.Copy(ctx, "text")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Copy() error = %v, want context.Canceled", err)
	}
	if errors.Is(err, ErrClipboardTimeout) {
		t.Fatalf("Copy() error = %v, parent cancellation misclassified as clipboard timeout", err)
	}
	if errors.Is(err, ErrClipboardFailed) {
		t.Fatalf("Copy() error = %v, parent cancellation misclassified as clipboard failure", err)
	}
}

func TestRunWithInputDoesNotWaitForInheritedPipes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell background-child behavior")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	start := time.Now()
	// The background child inherits stdout/stderr and outlives the shell, like
	// wl-copy/xclip do when they fork to keep owning the clipboard.
	output, err := runWithInput(ctx, "sh", []string{"-c", "(sleep 3) & printf copied"}, "ignored")
	if err != nil {
		t.Fatalf("runWithInput() error = %v", err)
	}
	if output != "copied" {
		t.Fatalf("runWithInput() output = %q, want %q", output, "copied")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("runWithInput() waited %s for background child, want prompt return", elapsed)
	}
}

func TestNormalCommandWindowsDoesNotUseShell(t *testing.T) {
	t.Parallel()

	url := "https://example.com/?a=1&calc"
	cmd := NormalCommand(url, "windows")
	if cmd.Name == "cmd" || cmd.Name == "cmd.exe" {
		t.Fatalf("NormalCommand(windows) = %#v, must not invoke cmd.exe", cmd)
	}
	if !reflect.DeepEqual(cmd.Args, []string{"url.dll,FileProtocolHandler", url}) {
		t.Fatalf("NormalCommand(windows) args = %#v", cmd.Args)
	}
}

func TestIncognitoOpenFallsBackAcrossCandidates(t *testing.T) {
	t.Parallel()

	const url = "https://example.com"
	lookPath, _ := fakeLookPath("open")
	var calls [][]string
	run := func(_ context.Context, name string, args ...string) (string, error) {
		calls = append(calls, append([]string{name}, args...))
		if len(calls) == 1 {
			return "Chrome not found", errors.New("exit status 1")
		}
		return "", nil
	}
	opener := DefaultOpener{GOOS: "darwin", LookPath: lookPath, Run: run}
	if err := opener.Open(context.Background(), url, true); err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("calls = %#v, want 2 candidates tried", calls)
	}
	if calls[1][0] != "/usr/bin/open" || !strings.Contains(strings.Join(calls[1], " "), "Brave Browser") {
		t.Fatalf("second call = %#v, want Brave fallback", calls[1])
	}
}

func TestClipboardCommandForDisplay(t *testing.T) {
	t.Parallel()

	lookPath, _ := fakeLookPath("wl-copy", "xclip")

	wayland, err := clipboardCommandForDisplay("linux", lookPath, true)
	if err != nil {
		t.Fatalf("wayland selection error = %v", err)
	}
	if wayland.Name != "wl-copy" {
		t.Fatalf("wayland selection = %#v, want wl-copy", wayland)
	}

	x11, err := clipboardCommandForDisplay("linux", lookPath, false)
	if err != nil {
		t.Fatalf("x11 selection error = %v", err)
	}
	want := Command{Name: "xclip", Args: []string{"-selection", "clipboard"}}
	if !reflect.DeepEqual(x11, want) {
		t.Fatalf("x11 selection = %#v, want %#v", x11, want)
	}

	onlyWayland, _ := fakeLookPath("wl-copy")
	fallback, err := clipboardCommandForDisplay("linux", onlyWayland, false)
	if err != nil || fallback.Name != "wl-copy" {
		t.Fatalf("x11 fallback with only wl-copy = (%#v, %v), want wl-copy", fallback, err)
	}
}

func TestRunLauncherDetachesLongRunningProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell behavior")
	}

	start := time.Now()
	output, err := runLauncher(context.Background(), 100*time.Millisecond, "sh", "-c", "sleep 3")
	if err != nil {
		t.Fatalf("runLauncher() error = %v", err)
	}
	if output != "" {
		t.Fatalf("runLauncher() output = %q, want empty", output)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("runLauncher() waited %s, want detach after grace", elapsed)
	}
}

func TestRunLauncherCancellationKillsProcessGroup(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process-group descendant verification uses /proc")
	}
	dir := t.TempDir()
	pidFile := dir + "/child.pid"
	ctx, cancel := context.WithCancel(context.Background())
	script := `sleep 30 & echo $! > ` + pidFile + `; wait`
	started := make(chan struct{})
	go func() {
		// Give the shell a moment to write the descendant pid.
		for i := 0; i < 100; i++ {
			if _, err := os.Stat(pidFile); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		close(started)
		cancel()
	}()
	_, err := runLauncher(ctx, time.Hour, "sh", "-c", script)
	<-started
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("runLauncher() error = %v, want context.Canceled", err)
	}
	data, readErr := os.ReadFile(pidFile)
	if readErr != nil {
		t.Fatalf("read child pid: %v", readErr)
	}
	pid, convErr := strconv.Atoi(strings.TrimSpace(string(data)))
	if convErr != nil || pid <= 0 {
		t.Fatalf("child pid = %q", data)
	}
	deadline := time.Now().Add(time.Second)
	for {
		state, alive := linuxProcessState(pid)
		if !alive || state == "Z" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("descendant pid %d still alive (state %q) after cancellation", pid, state)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func linuxProcessState(pid int) (string, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", false
	}
	// stat format: pid (comm) state ...; comm may contain spaces/parens.
	text := string(data)
	closeParen := strings.LastIndex(text, ")")
	if closeParen < 0 || closeParen+2 >= len(text) {
		return "", false
	}
	return string(text[closeParen+2]), true
}

func TestRunLauncherReportsImmediateFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell behavior")
	}

	output, err := runLauncher(context.Background(), time.Second, "sh", "-c", "printf boom >&2; exit 3")
	if err == nil {
		t.Fatal("runLauncher() error = nil, want failure")
	}
	if !strings.Contains(output, "boom") {
		t.Fatalf("runLauncher() output = %q, want stderr", output)
	}
}
