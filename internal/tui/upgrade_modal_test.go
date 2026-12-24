package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/update"
)

func driveUpgradeRun(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	for i := 0; i < 20; i++ {
		if cmd == nil {
			t.Fatal("upgrade command became nil before completion")
		}
		msg := runFirst(t, cmd)
		switch msg.(type) {
		case upgradeProgressMsg:
			cmd = pressMsg(m, msg)
		case upgradeDoneMsg:
			pressMsg(m, msg)
			return
		default:
			t.Fatalf("unexpected upgrade message %T", msg)
		}
	}
	t.Fatal("upgrade did not finish")
}

func TestUpgradeModalAvailableAndSuccess(t *testing.T) {
	fake := &fakeUpdateService{
		checkResult: update.CheckResult{
			Current: "v0.2.0", Latest: "v0.3.0", UpdateAvailable: true,
			ReleaseURL: "https://github.com/fazaimron27/bmark-tui/releases/tag/v0.3.0",
			Notes:      "Fixed sync edge cases\nAdded Views sidebar",
		},
		progress: []string{"Checking for updates...", "Downloading bmark-tui_0.3.0_linux_amd64.tar.gz...", "Verifying checksum...", "Installing to /usr/local/bin/bmark-tui..."},
		upgradeResult: update.Result{
			Current: "v0.2.0", Latest: "v0.3.0", Updated: true,
			InstallPath: "/usr/local/bin/bmark-tui",
		},
	}
	m := newTestModel(t, Deps{Updater: fake})
	loadModel(t, m, sampleLinks(), sampleTags())

	cmd := press(m, "u")
	if m.overlay != overlayUpgrade || m.upgradeModal == nil || !m.upgradeModal.checking {
		t.Fatalf("upgrade modal not checking: overlay=%v state=%+v", m.overlay, m.upgradeModal)
	}
	if m.viewName() != "Upgrade" {
		t.Fatalf("viewName = %q", m.viewName())
	}
	if !m.anyLoading() {
		t.Fatal("checking should count as loading")
	}
	if !strings.Contains(m.render(), "Checking for updates...") {
		t.Fatalf("checking view missing status:\n%s", m.render())
	}
	checkMsg := runFirst(t, cmd)
	if _, ok := checkMsg.(upgradeCheckedMsg); !ok {
		t.Fatalf("check msg = %T", checkMsg)
	}
	pressMsg(m, checkMsg)
	if m.upgradeModal.checking || !m.upgradeModal.canUpgrade() {
		t.Fatalf("check result not applied: %+v", m.upgradeModal)
	}
	if m.anyLoading() {
		t.Fatal("checked modal should not count as loading")
	}
	view := m.render()
	for _, want := range []string{"Upgrade", "Current: v0.2.0", "Latest:  v0.3.0", "Release: https://github.com/fazaimron27/bmark-tui/releases/tag/v0.3.0", "Notes:", "Fixed sync edge cases", "Added Views sidebar", "Press enter/y to update, esc to cancel"} {
		if !strings.Contains(view, want) {
			t.Fatalf("available view missing %q:\n%s", want, view)
		}
	}
	if footer := footerHintsFor(m.footerActions()...); !strings.Contains(footer, "enter") || !strings.Contains(footer, "esc") {
		t.Fatalf("available footer = %q", footer)
	}

	cmd = press(m, "enter")
	if m.upgradeModal == nil || !m.upgradeModal.running {
		t.Fatalf("upgrade did not start: %+v", m.upgradeModal)
	}
	if !m.anyLoading() {
		t.Fatal("running upgrade should count as loading")
	}
	driveUpgradeRun(t, m, cmd)

	if !m.upgradeModal.finished || !m.upgradeModal.resultOK || m.upgradeModal.running {
		t.Fatalf("upgrade finish state = %+v", m.upgradeModal)
	}
	if m.upgradeModal.canUpgrade() {
		t.Fatal("completed upgrade should not remain upgradable")
	}
	view = m.render()
	for _, want := range []string{
		"Updated bmark-tui v0.2.0 -> v0.3.0 (/usr/local/bin/bmark-tui)",
		"Restart bmark-tui to use the new version.",
		"Press esc to close",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("finished view missing %q:\n%s", want, view)
		}
	}
	if checkCalls, upgradeCalls := fake.calls(); checkCalls != 1 || upgradeCalls != 1 {
		t.Fatalf("calls check=%d upgrade=%d, want 1/1", checkCalls, upgradeCalls)
	}
	if m.overlay != overlayUpgrade || m.upgradeModal == nil {
		t.Fatal("modal closed before user dismissed it")
	}
	press(m, "esc")
	if m.overlay != overlayNone || m.upgradeModal != nil {
		t.Fatal("esc did not close upgrade modal")
	}
}

func TestUpgradeModalReopenAfterRestartPending(t *testing.T) {
	fake := &fakeUpdateService{
		checkResult: update.CheckResult{
			Current: "v0.2.0", Latest: "v0.3.0", UpdateAvailable: true,
		},
		upgradeResult: update.Result{
			Current: "v0.2.0", Latest: "v0.3.0", Updated: true,
			InstallPath: "/usr/local/bin/bmark-tui",
		},
	}
	m := newTestModel(t, Deps{Updater: fake, Version: "bmark-tui v0.2.0"})
	loadModel(t, m, sampleLinks(), sampleTags())

	cmd := press(m, "u")
	pressMsg(m, runFirst(t, cmd))
	driveUpgradeRun(t, m, press(m, "enter"))
	press(m, "esc")

	fake.setCheckResult(update.CheckResult{
		Current: "v0.3.0", Latest: "v0.3.0", UpToDate: true,
	}, nil)
	cmd = press(m, "u")
	checkMsg := runFirst(t, cmd)
	if got := fake.lastCurrentVersion(); got != "v0.3.0" {
		t.Fatalf("reopened check version = %q, want v0.3.0", got)
	}
	pressMsg(m, checkMsg)

	if m.upgradeModal == nil || m.upgradeModal.canUpgrade() {
		t.Fatalf("reopened modal should not offer the same upgrade: %+v", m.upgradeModal)
	}
	view := m.render()
	for _, want := range []string{
		"Current: v0.3.0",
		"Updated to v0.3.0 — restart bmark-tui to use it.",
		"bmark-tui v0.3.0 is up to date",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("reopened view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Press enter/y to update") {
		t.Fatalf("reopened view still offers upgrade:\n%s", view)
	}
	if cmd := press(m, "enter"); cmd != nil {
		t.Fatal("enter on reopened up-to-date modal returned command")
	}
	if _, upgradeCalls := fake.calls(); upgradeCalls != 1 {
		t.Fatalf("upgrade calls = %d, want 1", upgradeCalls)
	}
}

func TestUpgradeModalCheckStates(t *testing.T) {
	t.Run("up to date", func(t *testing.T) {
		fake := &fakeUpdateService{checkResult: update.CheckResult{
			Current: "v0.2.0", Latest: "v0.2.0", UpToDate: true,
		}}
		m := newTestModel(t, Deps{Updater: fake})
		loadModel(t, m, sampleLinks(), sampleTags())
		cmd := press(m, "u")
		pressMsg(m, runFirst(t, cmd))
		view := m.render()
		for _, want := range []string{"Current: v0.2.0", "Latest:  v0.2.0", "bmark-tui v0.2.0 is up to date", "Press esc to close"} {
			if !strings.Contains(view, want) {
				t.Fatalf("up-to-date view missing %q:\n%s", want, view)
			}
		}
		if footer := footerHintsFor(m.footerActions()...); strings.Contains(footer, "run") {
			t.Fatalf("up-to-date footer should not offer run: %q", footer)
		}
		if cmd := press(m, "enter"); cmd != nil {
			t.Fatal("enter on up-to-date modal returned command")
		}
		press(m, "q")
		if m.overlay != overlayNone || m.upgradeModal != nil {
			t.Fatal("q did not close up-to-date modal")
		}
		if _, upgradeCalls := fake.calls(); upgradeCalls != 0 {
			t.Fatalf("upgrade calls = %d, want 0", upgradeCalls)
		}
	})

	t.Run("development build", func(t *testing.T) {
		fake := &fakeUpdateService{checkResult: update.CheckResult{
			Current: "dev", Latest: "v0.3.0", Development: true,
			ReleaseURL: "https://github.com/fazaimron27/bmark-tui/releases/tag/v0.3.0",
		}}
		m := newTestModel(t, Deps{Updater: fake, Version: "bmark-tui dev (commit abc1234)"})
		loadModel(t, m, sampleLinks(), sampleTags())
		cmd := press(m, "u")
		pressMsg(m, runFirst(t, cmd))
		view := m.render()
		for _, want := range []string{"Current: dev", "Latest:  v0.3.0", "Automatic update is unavailable for development builds.", "Press esc to close"} {
			if !strings.Contains(view, want) {
				t.Fatalf("development view missing %q:\n%s", want, view)
			}
		}
		if cmd := press(m, "enter"); cmd != nil {
			t.Fatal("enter on development modal returned command")
		}
		if _, upgradeCalls := fake.calls(); upgradeCalls != 0 {
			t.Fatalf("upgrade calls = %d, want 0", upgradeCalls)
		}
	})

	t.Run("check error", func(t *testing.T) {
		fake := &fakeUpdateService{checkErr: errors.New("GitHub API rate limit exceeded; try again later")}
		m := newTestModel(t, Deps{Updater: fake})
		loadModel(t, m, sampleLinks(), sampleTags())
		cmd := press(m, "u")
		pressMsg(m, runFirst(t, cmd))
		view := m.render()
		for _, want := range []string{"Failed to check for updates: GitHub API rate limit exceeded; try again", "later", "Press esc to close"} {
			if !strings.Contains(view, want) {
				t.Fatalf("error view missing %q:\n%s", want, view)
			}
		}
		if m.upgradeModal.checkErr == nil {
			t.Fatal("check error not recorded")
		}
	})

	t.Run("cancel while checking", func(t *testing.T) {
		fake := &fakeUpdateService{checkResult: update.CheckResult{Current: "v0.2.0", Latest: "v0.3.0", UpdateAvailable: true}}
		m := newTestModel(t, Deps{Updater: fake})
		loadModel(t, m, sampleLinks(), sampleTags())
		cmd := press(m, "u")
		press(m, "esc")
		if m.overlay != overlayNone || m.upgradeModal != nil {
			t.Fatal("esc did not close checking modal")
		}
		pressMsg(m, runFirst(t, cmd))
		if m.upgradeModal != nil || m.overlay != overlayNone {
			t.Fatal("late check result reopened modal")
		}
	})
}

func TestUpgradeModalErrorRetryAndCancel(t *testing.T) {
	t.Run("error allows retry", func(t *testing.T) {
		fake := &fakeUpdateService{
			checkResult: update.CheckResult{Current: "v0.2.0", Latest: "v0.3.0", UpdateAvailable: true},
			upgradeErr:  errors.New("checksum mismatch for bmark-tui_0.3.0_linux_amd64.tar.gz"),
		}
		m := newTestModel(t, Deps{Updater: fake})
		loadModel(t, m, sampleLinks(), sampleTags())
		cmd := press(m, "u")
		pressMsg(m, runFirst(t, cmd))
		cmd = press(m, "y")
		if cmd == nil {
			t.Fatal("y did not start upgrade")
		}
		driveUpgradeRun(t, m, cmd)
		if !m.upgradeModal.finished || m.upgradeModal.resultOK || m.upgradeModal.err == nil {
			t.Fatalf("failed upgrade state = %+v", m.upgradeModal)
		}
		view := m.render()
		for _, want := range []string{"Failed to upgrade: checksum mismatch", "Press enter/y to retry, esc to close"} {
			if !strings.Contains(view, want) {
				t.Fatalf("error view missing %q:\n%s", want, view)
			}
		}
		if !m.upgradeModal.canUpgrade() {
			t.Fatal("failed upgrade should remain retryable")
		}
		fake.setUpgradeResult(update.Result{Current: "v0.2.0", Latest: "v0.3.0", Updated: true, InstallPath: "/usr/local/bin/bmark-tui"}, nil)
		cmd = press(m, "enter")
		if cmd == nil {
			t.Fatal("retry did not start upgrade")
		}
		driveUpgradeRun(t, m, cmd)
		if !m.upgradeModal.resultOK || !m.upgradeModal.result.Updated {
			t.Fatalf("retry result = %+v", m.upgradeModal)
		}
		if _, upgradeCalls := fake.calls(); upgradeCalls != 2 {
			t.Fatalf("upgrade calls = %d, want 2", upgradeCalls)
		}
	})

	t.Run("cancel while running", func(t *testing.T) {
		fake := &fakeUpdateService{
			checkResult: update.CheckResult{Current: "v0.2.0", Latest: "v0.3.0", UpdateAvailable: true},
			onUpgrade: func(ctx context.Context, onProgress func(string)) (update.Result, error) {
				onProgress("Downloading bmark-tui_0.3.0_linux_amd64.tar.gz...")
				<-ctx.Done()
				return update.Result{}, ctx.Err()
			},
		}
		m := newTestModel(t, Deps{Updater: fake})
		loadModel(t, m, sampleLinks(), sampleTags())
		cmd := press(m, "u")
		pressMsg(m, runFirst(t, cmd))
		cmd = press(m, "enter")
		if cmd == nil || !m.upgradeModal.running {
			t.Fatal("upgrade did not start")
		}
		// Wait for the first progress line before cancelling so the goroutine
		// is active, then cancel with esc.
		progressMsg := runFirst(t, cmd)
		if _, ok := progressMsg.(upgradeProgressMsg); !ok {
			t.Fatalf("first message = %T, want progress", progressMsg)
		}
		cmd = pressMsg(m, progressMsg)
		press(m, "esc")
		if !m.upgradeModal.cancelling {
			t.Fatal("esc did not mark upgrade cancelling")
		}
		driveUpgradeRun(t, m, cmd)
		if !m.upgradeModal.finished || !m.upgradeModal.cancelled || m.upgradeModal.resultOK {
			t.Fatalf("cancelled state = %+v", m.upgradeModal)
		}
		view := m.render()
		for _, want := range []string{"Upgrade cancelled.", "Press esc to close"} {
			if !strings.Contains(view, want) {
				t.Fatalf("cancelled view missing %q:\n%s", want, view)
			}
		}
	})
}

func TestUpgradeKeyFromDetailAndHelp(t *testing.T) {
	fake := &fakeUpdateService{checkResult: update.CheckResult{Current: "v0.2.0", Latest: "v0.2.0", UpToDate: true}}
	m := newTestModel(t, Deps{Updater: fake})
	loadModel(t, m, sampleLinks(), sampleTags())
	press(m, "enter")
	if m.screen != screenDetail {
		t.Fatal("did not enter detail")
	}
	cmd := press(m, "u")
	if m.overlay != overlayUpgrade || cmd == nil {
		t.Fatalf("u in detail did not open upgrade modal: overlay=%v cmd=%v", m.overlay, cmd)
	}
	help := m.helpContent(120)
	if !strings.Contains(help, "Check for updates and upgrade bmark-tui") {
		t.Fatalf("help missing upgrade binding:\n%s", help)
	}
}

func TestWaitUpgradeMsgHonorsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	progressCh := make(chan string)
	doneCh := make(chan upgradeDoneMsg)
	msg := waitUpgradeMsg(ctx, 42, progressCh, doneCh)()
	done, ok := msg.(upgradeDoneMsg)
	if !ok {
		t.Fatalf("waitUpgradeMsg() message = %T, want upgradeDoneMsg", msg)
	}
	if done.runID != 42 || !errors.Is(done.err, context.Canceled) {
		t.Fatalf("waitUpgradeMsg() done = %+v, want canceled run 42", done)
	}

	// A live context still delivers progress messages.
	liveCtx, liveCancel := context.WithCancel(context.Background())
	defer liveCancel()
	buffered := make(chan string, 1)
	buffered <- "Downloading..."
	msg = waitUpgradeMsg(liveCtx, 7, buffered, doneCh)()
	if progress, ok := msg.(upgradeProgressMsg); !ok || progress.runID != 7 || progress.line != "Downloading..." {
		t.Fatalf("waitUpgradeMsg() message = %#v, want progress", msg)
	}
}
