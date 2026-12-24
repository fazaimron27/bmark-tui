package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/fazaimron27/bmark-tui/internal/update"
)

type fakeUpdateService struct {
	checkResult   update.CheckResult
	checkErr      error
	upgradeResult update.Result
	upgradeErr    error
	progress      []string

	checkCalls   int
	upgradeCalls int
	lastCurrent  string
	lastCtx      context.Context
}

func (f *fakeUpdateService) Check(ctx context.Context, currentVersion string) (update.CheckResult, error) {
	f.checkCalls++
	f.lastCtx = ctx
	f.lastCurrent = currentVersion
	return f.checkResult, f.checkErr
}

func (f *fakeUpdateService) Upgrade(ctx context.Context, currentVersion string, onProgress func(string)) (update.Result, error) {
	f.upgradeCalls++
	f.lastCtx = ctx
	f.lastCurrent = currentVersion
	for _, line := range f.progress {
		if onProgress != nil {
			onProgress(line)
		}
	}
	return f.upgradeResult, f.upgradeErr
}

func TestUpgradeCheckOutputs(t *testing.T) {
	tests := []struct {
		name       string
		check      update.CheckResult
		checkErr   error
		wantCode   int
		wantStdout string
	}{
		{
			name: "update available",
			check: update.CheckResult{
				Current: "v0.2.0", Latest: "v0.3.0", UpdateAvailable: true,
				ReleaseURL: "https://github.com/fazaimron27/bmark-tui/releases/tag/v0.3.0",
			},
			wantCode: 0,
			wantStdout: "Update available: v0.2.0 -> v0.3.0\n" +
				"Release: https://github.com/fazaimron27/bmark-tui/releases/tag/v0.3.0\n",
		},
		{
			name:       "up to date",
			check:      update.CheckResult{Current: "v0.2.0", Latest: "v0.2.0", UpToDate: true},
			wantCode:   0,
			wantStdout: "bmark-tui v0.2.0 is up to date\n",
		},
		{
			name:       "newer than latest",
			check:      update.CheckResult{Current: "v0.4.0", Latest: "v0.3.0", UpToDate: true, NewerThanLatest: true},
			wantCode:   0,
			wantStdout: "bmark-tui v0.4.0 is newer than the latest release (v0.3.0)\n",
		},
		{
			name: "development build",
			check: update.CheckResult{
				Current: "dev", Latest: "v0.3.0", Development: true,
				ReleaseURL: "https://github.com/fazaimron27/bmark-tui/releases/tag/v0.3.0",
			},
			wantCode: 0,
			wantStdout: "Current version dev is a development build; latest release is v0.3.0\n" +
				"Release: https://github.com/fazaimron27/bmark-tui/releases/tag/v0.3.0\n",
		},
		{
			name:       "error",
			checkErr:   errors.New("GitHub API rate limit exceeded; try again later"),
			wantCode:   1,
			wantStdout: "Failed to check for updates: GitHub API rate limit exceeded; try again later\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCLIHarness(t)
			fake := &fakeUpdateService{checkResult: tt.check, checkErr: tt.checkErr}
			h.updater = fake
			result := h.run("upgrade", "--check")
			assertResult(t, result, tt.wantCode, tt.wantStdout, "")
			if fake.checkCalls != 1 || fake.upgradeCalls != 0 {
				t.Fatalf("calls check=%d upgrade=%d, want 1/0", fake.checkCalls, fake.upgradeCalls)
			}
			if fake.lastCurrent == "" {
				t.Fatal("check did not receive current version")
			}
		})
	}
}

func TestUpgradeCommand(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		h := newCLIHarness(t)
		fake := &fakeUpdateService{
			progress: []string{"Checking for updates...", "Downloading bmark-tui_0.3.0_linux_amd64.tar.gz...", "Verifying checksum...", "Installing to /usr/local/bin/bmark-tui..."},
			upgradeResult: update.Result{
				Current: "v0.2.0", Latest: "v0.3.0", Updated: true,
				InstallPath: "/usr/local/bin/bmark-tui",
			},
		}
		h.updater = fake
		result := h.run("upgrade")
		want := strings.Join(fake.progress, "\n") + "\n" +
			"Updated bmark-tui v0.2.0 -> v0.3.0 (/usr/local/bin/bmark-tui)\n"
		assertResult(t, result, 0, want, "")
		if fake.upgradeCalls != 1 || fake.checkCalls != 0 {
			t.Fatalf("calls check=%d upgrade=%d, want 0/1", fake.checkCalls, fake.upgradeCalls)
		}
	})

	t.Run("success with restart hint", func(t *testing.T) {
		h := newCLIHarness(t)
		fake := &fakeUpdateService{
			upgradeResult: update.Result{
				Current: "v0.2.0", Latest: "v0.3.0", Updated: true,
				InstallPath: `C:\bmark-tui.exe`, RestartRequired: true,
			},
		}
		h.updater = fake
		result := h.run("upgrade")
		want := "Updated bmark-tui v0.2.0 -> v0.3.0 (C:\\bmark-tui.exe)\n" +
			"Restart bmark-tui to use the new version.\n"
		assertResult(t, result, 0, want, "")
	})

	t.Run("up to date", func(t *testing.T) {
		h := newCLIHarness(t)
		h.updater = &fakeUpdateService{upgradeResult: update.Result{
			Current: "v0.2.0", Latest: "v0.2.0", UpToDate: true,
		}}
		result := h.run("upgrade")
		assertResult(t, result, 0, "bmark-tui v0.2.0 is up to date\n", "")
	})

	t.Run("newer than latest", func(t *testing.T) {
		h := newCLIHarness(t)
		h.updater = &fakeUpdateService{upgradeResult: update.Result{
			Current: "v0.4.0", Latest: "v0.3.0", UpToDate: true, NewerThanLatest: true,
		}}
		result := h.run("upgrade")
		assertResult(t, result, 0, "bmark-tui v0.4.0 is newer than the latest release (v0.3.0)\n", "")
	})

	t.Run("development build", func(t *testing.T) {
		h := newCLIHarness(t)
		h.updater = &fakeUpdateService{upgradeResult: update.Result{
			Current: "dev", Latest: "v0.3.0", Development: true,
			ReleaseURL: "https://github.com/fazaimron27/bmark-tui/releases/tag/v0.3.0",
		}}
		result := h.run("upgrade")
		want := "Current version dev is a development build; latest release is v0.3.0\n" +
			"Release: https://github.com/fazaimron27/bmark-tui/releases/tag/v0.3.0\n"
		assertResult(t, result, 0, want, "")
	})

	t.Run("failure", func(t *testing.T) {
		h := newCLIHarness(t)
		h.updater = &fakeUpdateService{upgradeErr: errors.New("checksum mismatch for bmark-tui_0.3.0_linux_amd64.tar.gz")}
		result := h.run("upgrade")
		assertResult(t, result, 1, "Failed to upgrade: checksum mismatch for bmark-tui_0.3.0_linux_amd64.tar.gz\n", "")
	})
}

func TestParseUpgrade(t *testing.T) {
	opts, err := parseUpgrade(nil, &strings.Builder{})
	if err != nil || opts.check {
		t.Fatalf("parseUpgrade(nil) = %+v, %v", opts, err)
	}
	opts, err = parseUpgrade([]string{"--check"}, &strings.Builder{})
	if err != nil || !opts.check {
		t.Fatalf("parseUpgrade(--check) = %+v, %v", opts, err)
	}
	var out strings.Builder
	if _, err := parseUpgrade([]string{"--bogus"}, &out); err == nil {
		t.Fatal("parseUpgrade(--bogus) did not error")
	}
	if !strings.Contains(out.String(), "Invalid upgrade options") {
		t.Fatalf("invalid option output = %q", out.String())
	}
	out.Reset()
	if _, err := parseUpgrade([]string{"extra"}, &out); err == nil {
		t.Fatal("parseUpgrade(extra) did not error")
	}
	if !strings.Contains(out.String(), "Usage: bmark-tui upgrade [--check]") {
		t.Fatalf("positional output = %q", out.String())
	}
}
