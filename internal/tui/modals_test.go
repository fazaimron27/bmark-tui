package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/errtext"
	"github.com/fazaimron27/bmark-tui/internal/purge"
	"github.com/fazaimron27/bmark-tui/internal/sync"
	"github.com/fazaimron27/bmark-tui/internal/turso"
)

func configuredTurso() (turso.Config, error) {
	return turso.Config{URL: "https://demo.turso.io", AuthToken: "secret-token"}, nil
}

func openConfiguredSync(t *testing.T, m *Model) {
	t.Helper()
	cmd := press(m, "S")
	if cmd == nil {
		t.Fatal("S returned nil command")
	}
	msg := runFirst(t, cmd)
	cfgMsg, ok := msg.(configResolvedMsg)
	if !ok {
		t.Fatalf("resolve config msg = %T", msg)
	}
	pressMsg(m, cfgMsg)
	if m.syncModal == nil || m.syncModal.configStatus != configConfigured {
		t.Fatalf("sync modal config status = %+v", m.syncModal)
	}
}

func openPurgeAndResolve(t *testing.T, m *Model) {
	t.Helper()
	cmd := press(m, "P")
	if cmd == nil {
		t.Fatal("P returned nil command")
	}
	for _, sub := range batchCommands(t, cmd) {
		pressMsg(m, sub())
	}
	if m.purgeModal == nil {
		t.Fatal("purge modal not open")
	}
}

func TestSyncModalConfigDryRunProgressSuccess(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	st.tombstones = 3
	started := make(chan sync.Options, 1)
	release := make(chan struct{})
	runner := func(_ context.Context, opts sync.Options) (sync.Result, error) {
		started <- opts
		if opts.OnProgress != nil {
			opts.OnProgress("Connecting to remote...")
		}
		<-release
		if opts.OnProgress != nil {
			opts.OnProgress("Merging 6 links...")
		}
		return sync.Result{Pulled: 2, Pushed: 1, Unchanged: 3, DryRun: opts.DryRun}, nil
	}
	m := newTestModel(t, Deps{Store: st, ResolveTurso: configuredTurso, RunSync: runner})
	loadModel(t, m, sampleLinks(), sampleTags())

	openConfiguredSync(t, m)
	view := m.render()
	for _, want := range []string{"Sync", "Remote: configured (demo.turso.io)", "Dry run: off"} {
		if !strings.Contains(view, want) {
			t.Fatalf("sync view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "secret-token") {
		t.Fatalf("sync view leaked auth token:\n%s", view)
	}

	press(m, "d")
	if !m.syncModal.dryRun {
		t.Fatal("d did not enable dry-run")
	}
	if view := m.render(); !strings.Contains(view, "Dry run: on") {
		t.Fatalf("dry-run label missing:\n%s", view)
	}

	cmd := press(m, "enter")
	if cmd == nil || !m.syncModal.running {
		t.Fatalf("enter did not start sync: cmd=%v state=%+v", cmd, m.syncModal)
	}
	if again := press(m, "enter"); again != nil {
		t.Fatal("duplicate enter returned command while running")
	}
	if q := press(m, "q"); q != nil {
		t.Fatal("q while running returned command")
	}
	batch := batchCommands(t, cmd)
	if len(batch) < 1 {
		t.Fatal("empty start batch")
	}
	first := batch[0]()
	progressMsg, ok := first.(syncProgressMsg)
	if !ok {
		t.Fatalf("first sync msg = %T, want syncProgressMsg", first)
	}
	opts := <-started
	if !opts.DryRun {
		t.Fatal("RunSync did not receive DryRun=true")
	}
	if opts.OnProgress == nil {
		t.Fatal("RunSync OnProgress is nil")
	}
	waitCmd := pressMsg(m, progressMsg)
	if waitCmd == nil {
		t.Fatal("progress did not return wait command")
	}
	if got := strings.Join(m.syncModal.lines, "\n"); got != "Connecting to remote..." {
		t.Fatalf("progress lines = %q", got)
	}
	view = m.render()
	for _, want := range []string{"Running", "Connecting to remote..."} {
		if !strings.Contains(view, want) {
			t.Fatalf("running sync view missing %q:\n%s", want, view)
		}
	}

	oldLinksReq := m.linksReqID
	oldTagsReq := m.tagsReqID
	close(release)
	var refreshCmd tea.Cmd
	for i := 0; i < 10; i++ {
		msg := waitCmd()
		next := pressMsg(m, msg)
		if m.syncModal.finished {
			refreshCmd = next
			break
		}
		if next == nil {
			t.Fatalf("message %T returned nil wait command", msg)
		}
		waitCmd = next
	}
	if !m.syncModal.finished || !m.syncModal.resultOK || m.syncModal.running {
		t.Fatalf("sync final state = %+v", m.syncModal)
	}
	wantSummary := "Dry run sync completed: pulled=2, pushed=1, unchanged=3"
	if got := strings.Join(m.syncModal.lines, "\n"); !strings.Contains(got, wantSummary) {
		t.Fatalf("sync lines = %q, want %q", got, wantSummary)
	}
	view = m.render()
	for _, want := range []string{"Completed", wantSummary, "Connecting to remote...", "Merging 6 links..."} {
		if !strings.Contains(view, want) {
			t.Fatalf("completed sync view missing %q:\n%s", want, view)
		}
	}
	if refreshCmd == nil {
		t.Fatal("successful sync did not refresh")
	}
	if m.linksReqID == oldLinksReq || m.tagsReqID == oldTagsReq {
		t.Fatal("successful sync did not issue refresh request IDs")
	}

	// Stale done message after completion is ignored.
	if cmd := pressMsg(m, syncDoneMsg{runID: m.syncModal.runID + 999, err: errors.New("stale")}); cmd != nil {
		t.Fatal("stale sync done returned command")
	}
	press(m, "q")
	if m.overlay != overlayNone || m.syncModal != nil {
		t.Fatal("q did not close finished sync modal")
	}
}

func TestSyncNotConfiguredAndConfigErrors(t *testing.T) {
	t.Parallel()

	t.Run("not configured", func(t *testing.T) {
		runnerCalls := 0
		m := newTestModel(t, Deps{
			Store: newFakeStore(),
			ResolveTurso: func() (turso.Config, error) {
				return turso.Config{}, errs.ErrNotConfigured
			},
			RunSync: func(context.Context, sync.Options) (sync.Result, error) {
				runnerCalls++
				return sync.Result{}, nil
			},
		})
		loadModel(t, m, sampleLinks(), sampleTags())
		cmd := press(m, "S")
		cfgMsg := runFirst(t, cmd).(configResolvedMsg)
		// Wrong request ID must be ignored.
		pressMsg(m, configResolvedMsg{reqID: cfgMsg.reqID + 999, cfg: turso.Config{URL: "https://wrong.example"}})
		if m.syncModal.configStatus != configLoading {
			t.Fatalf("stale config resolved applied: %+v", m.syncModal)
		}
		pressMsg(m, cfgMsg)
		if m.syncModal.configStatus != configNotConfigured {
			t.Fatalf("config status = %v, want not configured", m.syncModal.configStatus)
		}
		view := m.render()
		if !strings.Contains(view, "Turso sync is not configured") {
			t.Fatalf("setup message missing:\n%s", view)
		}
		if cmd := press(m, "enter"); cmd != nil {
			t.Fatal("enter on unconfigured sync returned command")
		}
		if runnerCalls != 0 || m.syncModal.running {
			t.Fatalf("sync ran while unconfigured: calls=%d state=%+v", runnerCalls, m.syncModal)
		}
		press(m, "esc")
		if m.overlay != overlayNone {
			t.Fatal("esc did not close unconfigured sync modal")
		}
	})

	t.Run("generic config error", func(t *testing.T) {
		runnerCalls := 0
		m := newTestModel(t, Deps{
			Store: newFakeStore(),
			ResolveTurso: func() (turso.Config, error) {
				return turso.Config{}, errors.New("bad config")
			},
			RunSync: func(context.Context, sync.Options) (sync.Result, error) {
				runnerCalls++
				return sync.Result{}, nil
			},
		})
		loadModel(t, m, sampleLinks(), sampleTags())
		cmd := press(m, "S")
		cfgMsg := runFirst(t, cmd).(configResolvedMsg)
		pressMsg(m, cfgMsg)
		if m.syncModal.configStatus != configError {
			t.Fatalf("config status = %v, want error", m.syncModal.configStatus)
		}
		if view := m.render(); !strings.Contains(view, "configuration error: bad config") {
			t.Fatalf("config error missing:\n%s", view)
		}
		if cmd := press(m, "enter"); cmd != nil || runnerCalls != 0 || m.syncModal.running {
			t.Fatalf("sync ran with invalid config: cmd=%v calls=%d state=%+v", cmd, runnerCalls, m.syncModal)
		}
	})
}

func TestSyncCancelRunningStopsAndMapsError(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	exited := make(chan struct{})
	runner := func(ctx context.Context, opts sync.Options) (sync.Result, error) {
		if opts.OnProgress != nil {
			opts.OnProgress("starting")
		}
		<-ctx.Done()
		close(exited)
		return sync.Result{}, ctx.Err()
	}
	m := newTestModel(t, Deps{Store: st, ResolveTurso: configuredTurso, RunSync: runner})
	loadModel(t, m, sampleLinks(), sampleTags())
	openConfiguredSync(t, m)

	cmd := press(m, "enter")
	if cmd == nil || !m.syncModal.running {
		t.Fatal("sync did not start")
	}
	batch := batchCommands(t, cmd)
	progressMsg := batch[0]().(syncProgressMsg)
	waitCmd := pressMsg(m, progressMsg)
	if waitCmd == nil {
		t.Fatal("progress did not return wait command")
	}

	// Esc requests cancellation; state waits for the done/ctx message.
	if cancelCmd := press(m, "esc"); cancelCmd != nil {
		t.Fatal("esc cancel returned command")
	}
	if !m.syncModal.cancelling || !m.syncModal.running {
		t.Fatalf("cancel state = %+v", m.syncModal)
	}
	if view := m.render(); !strings.Contains(view, "Cancelling...") {
		t.Fatalf("cancelling indicator missing:\n%s", view)
	}
	// A second esc while cancelling is a no-op.
	press(m, "esc")

	doneMsg := waitCmd()
	if _, ok := doneMsg.(syncDoneMsg); !ok {
		t.Fatalf("cancel wait msg = %T, want syncDoneMsg", doneMsg)
	}
	pressMsg(m, doneMsg)
	if m.syncModal.running || m.syncModal.cancelling || !m.syncModal.finished || m.syncModal.resultOK {
		t.Fatalf("cancel final state = %+v", m.syncModal)
	}
	if got := strings.Join(m.syncModal.lines, "\n"); !strings.Contains(got, "Failed to sync: context canceled") {
		t.Fatalf("cancel error text = %q", got)
	}
	if view := m.render(); !strings.Contains(view, "Failed") {
		t.Fatalf("failed label missing:\n%s", view)
	}
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("runner goroutine did not exit after cancellation")
	}
}

func TestSyncErrorMappingUsesSharedErrtext(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		err  error
	}{
		{"remote encrypted", errs.ErrRemoteEncrypted},
		{"decryption failed", errs.ErrDecryptionFailed},
		{"http 401", &turso.HTTPError{Status: 401, Body: []byte(`{"error":"nope"}`)}},
		{"http 500", &turso.HTTPError{Status: 500, Body: []byte(`{"error":"boom"}`)}},
		{"transport", &turso.TransportError{Err: errors.New("dial failed")}},
		{"generic", errors.New("unexpected")},
	}
	for _, tt := range cases {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			m := newTestModel(t, Deps{Store: newFakeStore(), ResolveTurso: configuredTurso})
			loadModel(t, m, sampleLinks(), sampleTags())
			openConfiguredSync(t, m)
			_ = press(m, "enter")
			runID := m.syncModal.runID
			// Wrong run ID is ignored.
			if cmd := pressMsg(m, syncDoneMsg{runID: runID + 99, err: errors.New("stale")}); cmd != nil {
				t.Fatal("stale done returned command")
			}
			if !m.syncModal.running || m.syncModal.finished {
				t.Fatal("stale done mutated state")
			}
			cmd := pressMsg(m, syncDoneMsg{runID: runID, err: tt.err})
			if cmd != nil {
				t.Fatal("failed sync returned refresh command")
			}
			if !m.syncModal.finished || m.syncModal.resultOK {
				t.Fatalf("error state = %+v", m.syncModal)
			}
			want := strings.TrimRight(errtext.OperationError("sync", tt.err), "\n")
			if got := strings.Join(m.syncModal.lines, "\n"); !strings.Contains(got, want) {
				t.Fatalf("lines = %q, want mapped %q", got, want)
			}
			if view := m.render(); !strings.Contains(view, "Failed") {
				t.Fatalf("failed view missing label:\n%s", view)
			}
		})
	}
}

func TestPurgeModalCountsDryRunProgressSuccess(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	st.tombstones = 3
	started := make(chan purge.Options, 1)
	release := make(chan struct{})
	runner := func(_ context.Context, opts purge.Options) (purge.Result, error) {
		started <- opts
		if opts.OnProgress != nil {
			opts.OnProgress("Purging local tombstones...")
		}
		<-release
		if opts.OnProgress != nil {
			opts.OnProgress("Purging remote tombstones...")
		}
		st.mu.Lock()
		st.tombstones = 1
		st.mu.Unlock()
		return purge.Result{Local: 2, Remote: 1, RemoteSynced: true, DryRun: opts.DryRun}, nil
	}
	m := newTestModel(t, Deps{Store: st, ResolveTurso: configuredTurso, RunPurge: runner})
	loadModel(t, m, sampleLinks(), sampleTags())
	openPurgeAndResolve(t, m)

	view := m.render()
	for _, want := range []string{
		"Purge",
		"Permanently deletes soft-deleted tombstones locally and remotely.",
		"Local tombstones: 3",
		"Remote: configured (demo.turso.io)",
		"Dry run: off",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("purge view missing %q:\n%s", want, view)
		}
	}
	press(m, "d")
	if !m.purgeModal.dryRun {
		t.Fatal("d did not toggle purge dry-run")
	}

	cmd := press(m, "enter")
	if cmd == nil || !m.purgeModal.running {
		t.Fatalf("enter did not start purge: cmd=%v state=%+v", cmd, m.purgeModal)
	}
	if again := press(m, "enter"); again != nil {
		t.Fatal("duplicate purge enter returned command")
	}
	if again := press(m, "y"); again != nil {
		t.Fatal("duplicate purge y returned command")
	}
	batch := batchCommands(t, cmd)
	progressMsg := batch[0]().(purgeProgressMsg)
	opts := <-started
	if !opts.DryRun || opts.OnProgress == nil {
		t.Fatalf("purge options = %+v", opts)
	}
	waitCmd := pressMsg(m, progressMsg)
	if waitCmd == nil {
		t.Fatal("purge progress did not return wait command")
	}
	if view := m.render(); !strings.Contains(view, "Purging local tombstones...") {
		t.Fatalf("purge progress missing:\n%s", view)
	}

	oldLinksReq := m.linksReqID
	oldTagsReq := m.tagsReqID
	oldTombReq := m.purgeModal.tombstonesReqID
	close(release)
	var refreshCmd tea.Cmd
	for i := 0; i < 10; i++ {
		msg := waitCmd()
		next := pressMsg(m, msg)
		if m.purgeModal.finished {
			refreshCmd = next
			break
		}
		if next == nil {
			t.Fatalf("purge message %T returned nil wait", msg)
		}
		waitCmd = next
	}
	if !m.purgeModal.finished || !m.purgeModal.resultOK {
		t.Fatalf("purge final state = %+v", m.purgeModal)
	}
	wantSummary := "Dry run purge completed: local=2, remote=1"
	if got := strings.Join(m.purgeModal.lines, "\n"); !strings.Contains(got, wantSummary) {
		t.Fatalf("purge lines = %q, want %q", got, wantSummary)
	}
	view = m.render()
	for _, want := range []string{"Completed", wantSummary, "Purging local tombstones...", "Purging remote tombstones..."} {
		if !strings.Contains(view, want) {
			t.Fatalf("purge completed view missing %q:\n%s", want, view)
		}
	}
	if refreshCmd == nil {
		t.Fatal("purge success did not refresh")
	}
	if m.linksReqID == oldLinksReq || m.tagsReqID == oldTagsReq {
		t.Fatal("purge success did not issue links/tags refresh")
	}
	if m.purgeModal.tombstonesReqID == oldTombReq {
		t.Fatal("purge success did not reload tombstone count")
	}
	// Execute the refresh batch: links/tags plus tombstone count.
	refreshBatch := batchCommands(t, refreshCmd)
	if len(refreshBatch) != 2 {
		t.Fatalf("purge refresh batch size = %d", len(refreshBatch))
	}
	linksTags := refreshBatch[0]().(tea.BatchMsg)
	pressMsg(m, linksTags[0]().(linksLoadedMsg))
	pressMsg(m, linksTags[1]().(tagsLoadedMsg))
	pressMsg(m, refreshBatch[1]().(tombstonesLoadedMsg))
	if m.purgeModal.tombstoneCount != 1 {
		t.Fatalf("tombstone count = %d, want 1", m.purgeModal.tombstoneCount)
	}
	press(m, "q")
	if m.overlay != overlayNone || m.purgeModal != nil {
		t.Fatal("q did not close purge modal")
	}
}

func TestPurgeLocalOnlyAndTombstoneError(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	st.tombstones = 2
	m := newTestModel(t, Deps{
		Store: st,
		ResolveTurso: func() (turso.Config, error) {
			return turso.Config{}, errs.ErrNotConfigured
		},
		RunPurge: func(_ context.Context, opts purge.Options) (purge.Result, error) {
			return purge.Result{Local: 2, RemoteSynced: false, DryRun: opts.DryRun}, nil
		},
	})
	loadModel(t, m, sampleLinks(), sampleTags())
	openPurgeAndResolve(t, m)
	view := m.render()
	for _, want := range []string{"Local tombstones: 2", "Remote: not configured (local-only purge)"} {
		if !strings.Contains(view, want) {
			t.Fatalf("local-only purge view missing %q:\n%s", want, view)
		}
	}
	cmd := press(m, "y")
	if cmd == nil || !m.purgeModal.running {
		t.Fatal("y did not start local-only purge")
	}
	// No goroutine needs to run; feed done directly for the run ID.
	pressMsg(m, purgeDoneMsg{
		runID:  m.purgeModal.runID,
		result: purge.Result{Local: 2, RemoteSynced: false},
	})
	if !m.purgeModal.finished || !m.purgeModal.resultOK {
		t.Fatalf("local-only purge state = %+v", m.purgeModal)
	}
	wantSummary := "Purge completed: local=2, remote=skipped (not configured)"
	if got := strings.Join(m.purgeModal.lines, "\n"); !strings.Contains(got, wantSummary) {
		t.Fatalf("local-only summary = %q, want %q", got, wantSummary)
	}

	press(m, "q")
	if m.overlay != overlayNone {
		t.Fatal("q did not close local-only purge modal")
	}
	// Tombstone count errors are surfaced in the modal header without blocking.
	st.setError("count", errors.New("count fail"))
	openPurgeAndResolve(t, m)
	if view := m.render(); !strings.Contains(view, "Local tombstones: unavailable (count fail)") {
		t.Fatalf("tombstone error missing:\n%s", view)
	}
}

func TestPurgeCancelRunningAndErrorMapping(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	exited := make(chan struct{})
	m := newTestModel(t, Deps{
		Store: st,
		ResolveTurso: func() (turso.Config, error) {
			return turso.Config{}, errs.ErrNotConfigured
		},
		RunPurge: func(ctx context.Context, opts purge.Options) (purge.Result, error) {
			if opts.OnProgress != nil {
				opts.OnProgress("starting purge")
			}
			<-ctx.Done()
			close(exited)
			return purge.Result{}, ctx.Err()
		},
	})
	loadModel(t, m, sampleLinks(), sampleTags())
	openPurgeAndResolve(t, m)
	cmd := press(m, "enter")
	if cmd == nil || !m.purgeModal.running {
		t.Fatal("purge did not start")
	}
	batch := batchCommands(t, cmd)
	progressMsg := batch[0]().(purgeProgressMsg)
	waitCmd := pressMsg(m, progressMsg)
	if waitCmd == nil {
		t.Fatal("purge progress returned nil wait")
	}
	press(m, "esc")
	if !m.purgeModal.cancelling || !m.purgeModal.running {
		t.Fatalf("purge cancel state = %+v", m.purgeModal)
	}
	doneMsg := waitCmd()
	pressMsg(m, doneMsg)
	if m.purgeModal.running || m.purgeModal.cancelling || !m.purgeModal.finished || m.purgeModal.resultOK {
		t.Fatalf("purge cancel final = %+v", m.purgeModal)
	}
	if got := strings.Join(m.purgeModal.lines, "\n"); !strings.Contains(got, "Failed to purge: context canceled") {
		t.Fatalf("purge cancel lines = %q", got)
	}
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("purge runner did not exit after cancellation")
	}

	// Error mapping table via direct done messages.
	cases := []struct {
		name string
		err  error
	}{
		{"remote encrypted", errs.ErrRemoteEncrypted},
		{"decryption failed", errs.ErrDecryptionFailed},
		{"http 403", &turso.HTTPError{Status: 403}},
		{"http 502", &turso.HTTPError{Status: 502, Body: []byte("bad gateway")}},
		{"transport", &turso.TransportError{Err: errors.New("refused")}},
		{"generic", fmt.Errorf("disk full")},
	}
	for _, tt := range cases {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			mm := newTestModel(t, Deps{
				Store: newFakeStore(),
				ResolveTurso: func() (turso.Config, error) {
					return turso.Config{}, errs.ErrNotConfigured
				},
			})
			loadModel(t, mm, sampleLinks(), sampleTags())
			openPurgeAndResolve(t, mm)
			_ = press(mm, "enter")
			runID := mm.purgeModal.runID
			if cmd := pressMsg(mm, purgeDoneMsg{runID: runID + 99, err: errors.New("stale")}); cmd != nil {
				t.Fatal("stale purge done returned command")
			}
			if !mm.purgeModal.running || mm.purgeModal.finished {
				t.Fatal("stale purge done mutated state")
			}
			if cmd := pressMsg(mm, purgeDoneMsg{runID: runID, err: tt.err}); cmd != nil {
				t.Fatal("failed purge returned refresh command")
			}
			if !mm.purgeModal.finished || mm.purgeModal.resultOK {
				t.Fatalf("purge error state = %+v", mm.purgeModal)
			}
			want := strings.TrimRight(errtext.OperationError("purge", tt.err), "\n")
			if got := strings.Join(mm.purgeModal.lines, "\n"); !strings.Contains(got, want) {
				t.Fatalf("purge lines = %q, want %q", got, want)
			}
		})
	}
}

func TestPurgeConfigErrorBlocksRun(t *testing.T) {
	t.Parallel()

	runnerCalls := 0
	m := newTestModel(t, Deps{
		Store: newFakeStore(),
		ResolveTurso: func() (turso.Config, error) {
			return turso.Config{}, errors.New("bad config")
		},
		RunPurge: func(context.Context, purge.Options) (purge.Result, error) {
			runnerCalls++
			return purge.Result{}, nil
		},
	})
	loadModel(t, m, sampleLinks(), sampleTags())
	cmd := press(m, "P")
	batch := batchCommands(t, cmd)
	pressMsg(m, batch[0]().(configResolvedMsg))
	pressMsg(m, batch[1]().(tombstonesLoadedMsg))
	if m.purgeModal.configStatus != configError {
		t.Fatalf("config status = %v, want error", m.purgeModal.configStatus)
	}
	if view := m.render(); !strings.Contains(view, "Remote: configuration error: bad config") {
		t.Fatalf("config error missing:\n%s", view)
	}
	if cmd := press(m, "enter"); cmd != nil || runnerCalls != 0 || m.purgeModal.running {
		t.Fatalf("purge ran with invalid config: cmd=%v calls=%d state=%+v", cmd, runnerCalls, m.purgeModal)
	}
	if cmd := press(m, "y"); cmd != nil || runnerCalls != 0 || m.purgeModal.running {
		t.Fatalf("purge y ran with invalid config: cmd=%v calls=%d state=%+v", cmd, runnerCalls, m.purgeModal)
	}
}
