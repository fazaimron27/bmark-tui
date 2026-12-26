package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/backup"
	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/errtext"
)

// collapsedViewText joins card lines and whitespace so tests can assert on
// prose that wraps inside narrow card bodies.
func collapsedViewText(view string) string {
	var b strings.Builder
	for _, line := range strings.Split(view, "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "│")
		line = strings.TrimSuffix(line, "│")
		b.WriteString(strings.TrimSpace(line))
		b.WriteString(" ")
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func importPreviewRows(count int) []backup.PreviewRow {
	rows := make([]backup.PreviewRow, 0, count)
	for i := 0; i < count; i++ {
		rows = append(rows, backup.PreviewRow{
			Action:      "create",
			ShortAlias:  "imported-" + itoa(i),
			OriginalURL: "https://example.com/imported/" + itoa(i),
			Tags:        "imported",
			VisitCount:  i,
		})
	}
	return rows
}

func TestBackupModalSuccessDefaultDirAndErrors(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	svc := &fakeBackup{createCount: 4}
	m := newTestModel(t, Deps{Store: st, Backup: svc, DefaultBackupDir: "custom/backups"})
	loadModel(t, m, sampleLinks(), sampleTags())

	press(m, "b")
	if m.overlay != overlayBackup || m.backupModal == nil {
		t.Fatalf("backup modal not open: overlay=%v state=%+v", m.overlay, m.backupModal)
	}
	if got := m.backupModal.input.Value(); got != "custom/backups" {
		t.Fatalf("default backup dir = %q", got)
	}
	if view := m.render(); !strings.Contains(view, "Backup") || !strings.Contains(view, "custom/backups") {
		t.Fatalf("backup view wrong:\n%s", view)
	}

	cmd := press(m, "enter")
	if cmd == nil || !m.backupModal.running {
		t.Fatalf("enter did not start backup: cmd=%v state=%+v", cmd, m.backupModal)
	}
	if again := press(m, "enter"); again != nil {
		t.Fatal("duplicate backup enter returned command")
	}
	wantPath := backup.BuildBackupFilePath("custom/backups", fixedNow)
	msg := batchCommands(t, cmd)[0]()
	exportMsg, ok := msg.(exportDoneMsg)
	if !ok {
		t.Fatalf("backup msg = %T", msg)
	}
	if exportMsg.kind != exportBackup || exportMsg.path != wantPath || exportMsg.reqID != m.backupModal.reqID {
		t.Fatalf("backup export msg = %+v, want path %q", exportMsg, wantPath)
	}
	if len(svc.createCalls) != 1 || svc.createCalls[0].dir != "custom/backups" || !svc.createCalls[0].now.Equal(fixedNow) {
		t.Fatalf("create calls = %+v", svc.createCalls)
	}
	if len(svc.exportCalls) != 0 {
		t.Fatalf("backup unexpectedly used explicit export path: %+v", svc.exportCalls)
	}
	if cmd := pressMsg(m, exportMsg); cmd != nil {
		t.Fatal("backup completion returned refresh command")
	}
	if m.backupModal.running || !m.backupModal.resultOK {
		t.Fatalf("backup state after success = %+v", m.backupModal)
	}
	wantResult := errtext.BackupSuccess(4, wantPath)
	if m.backupModal.result != wantResult {
		t.Fatalf("backup result = %q, want %q", m.backupModal.result, wantResult)
	}
	if view := m.render(); !strings.Contains(collapsedViewText(view), wantResult) {
		t.Fatalf("backup result missing from view:\n%s", view)
	}
	// Stale result ignored.
	pressMsg(m, exportDoneMsg{reqID: exportMsg.reqID + 99, kind: exportBackup, err: errors.New("stale")})
	if m.backupModal.result != wantResult {
		t.Fatal("stale backup result mutated state")
	}
	press(m, "esc")
	if m.overlay != overlayNone || m.backupModal != nil {
		t.Fatal("esc did not close backup modal")
	}

	// Empty directory falls back to backups.
	press(m, "b")
	m.backupModal.input.SetValue("   ")
	cmd = press(m, "enter")
	msg = batchCommands(t, cmd)[0]()
	exportMsg = msg.(exportDoneMsg)
	wantDefault := backup.BuildBackupFilePath(backup.DefaultBackupDir, fixedNow)
	if exportMsg.path != wantDefault {
		t.Fatalf("empty dir path = %q, want %q", exportMsg.path, wantDefault)
	}
	pressMsg(m, exportMsg)

	// Error result stays in modal and uses shared text.
	press(m, "esc")
	svc.createErr = errors.New("disk full")
	press(m, "b")
	cmd = press(m, "enter")
	exportMsg = batchCommands(t, cmd)[0]().(exportDoneMsg)
	pressMsg(m, exportMsg)
	if m.backupModal.resultOK || m.backupModal.result != errtext.BackupError(errors.New("disk full")) {
		t.Fatalf("backup error state = %+v", m.backupModal)
	}
	if view := m.render(); !strings.Contains(view, "Failed to create backup: disk full") {
		t.Fatalf("backup error missing:\n%s", view)
	}
	press(m, "esc")
}

func TestBackupCancelWhileRunningCancelsContext(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	finished := make(chan tea.Msg, 1)
	svc := &fakeBackup{
		onCreate: func(ctx context.Context, _ string, _ time.Time) (int, string, error) {
			close(started)
			<-ctx.Done()
			return 0, "", ctx.Err()
		},
	}
	m := newTestModel(t, Deps{Store: newFakeStore(), Backup: svc})
	loadModel(t, m, sampleLinks(), sampleTags())
	press(m, "b")
	cmd := press(m, "enter")
	batch := batchCommands(t, cmd)
	go func() { finished <- batch[0]() }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("backup export did not start")
	}
	press(m, "esc")
	if m.overlay != overlayNone || m.backupModal != nil {
		t.Fatal("esc did not close running backup modal")
	}
	select {
	case msg := <-finished:
		exportMsg, ok := msg.(exportDoneMsg)
		if !ok || !errors.Is(exportMsg.err, context.Canceled) {
			t.Fatalf("canceled backup msg = %#v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("backup command did not return after cancel")
	}
}

func TestExportModalValidationSuccessErrorAndCancel(t *testing.T) {
	t.Parallel()

	svc := &fakeBackup{exportCount: 3}
	m := newTestModel(t, Deps{Store: newFakeStore(), Backup: svc})
	loadModel(t, m, sampleLinks(), sampleTags())

	press(m, "x")
	if m.overlay != overlayExport || m.exportModal == nil {
		t.Fatalf("export modal not open: overlay=%v state=%+v", m.overlay, m.exportModal)
	}
	if view := m.render(); !strings.Contains(view, "Export links") || !strings.Contains(view, "File path:") {
		t.Fatalf("export view wrong:\n%s", view)
	}
	// Empty path is rejected without calling the service.
	if cmd := press(m, "enter"); cmd != nil {
		t.Fatal("empty export path returned command")
	}
	if len(svc.exportCalls) != 0 || m.exportModal.running {
		t.Fatalf("empty path called service: %+v", svc.exportCalls)
	}
	if m.exportModal.result != "file path cannot be empty" {
		t.Fatalf("empty path result = %q", m.exportModal.result)
	}
	if view := m.render(); !strings.Contains(view, "file path cannot be empty") {
		t.Fatalf("empty path error missing:\n%s", view)
	}

	m.exportModal.input.SetValue("/tmp/opencode/export.json")
	cmd := press(m, "enter")
	if cmd == nil || !m.exportModal.running {
		t.Fatalf("export did not start: cmd=%v state=%+v", cmd, m.exportModal)
	}
	if again := press(m, "enter"); again != nil {
		t.Fatal("duplicate export enter returned command")
	}
	msg := batchCommands(t, cmd)[0]().(exportDoneMsg)
	if msg.kind != exportFile || msg.path != "/tmp/opencode/export.json" || msg.reqID != m.exportModal.reqID {
		t.Fatalf("export msg = %+v", msg)
	}
	if len(svc.exportCalls) != 1 || svc.exportCalls[0] != "/tmp/opencode/export.json" {
		t.Fatalf("export calls = %+v", svc.exportCalls)
	}
	pressMsg(m, msg)
	if !m.exportModal.resultOK || m.exportModal.result != errtext.ExportSuccess(3, "/tmp/opencode/export.json") {
		t.Fatalf("export success state = %+v", m.exportModal)
	}
	if view := m.render(); !strings.Contains(view, "Exported 3 links to /tmp/opencode/export.json") {
		t.Fatalf("export success missing:\n%s", view)
	}

	// Overwrite is allowed: running again uses the same path.
	cmd = press(m, "enter")
	msg = batchCommands(t, cmd)[0]().(exportDoneMsg)
	pressMsg(m, msg)
	if len(svc.exportCalls) != 2 || svc.exportCalls[1] != "/tmp/opencode/export.json" {
		t.Fatalf("overwrite export calls = %+v", svc.exportCalls)
	}

	svc.exportErr = errors.New("permission denied")
	cmd = press(m, "enter")
	msg = batchCommands(t, cmd)[0]().(exportDoneMsg)
	pressMsg(m, msg)
	if m.exportModal.resultOK || m.exportModal.result != errtext.ExportError(errors.New("permission denied")) {
		t.Fatalf("export error state = %+v", m.exportModal)
	}
	if view := m.render(); !strings.Contains(view, "Failed to export links: permission denied") {
		t.Fatalf("export error missing:\n%s", view)
	}
	// Stale result ignored.
	pressMsg(m, exportDoneMsg{reqID: msg.reqID + 99, kind: exportFile, count: 99, path: "stale"})
	if m.exportModal.result != errtext.ExportError(errors.New("permission denied")) {
		t.Fatal("stale export result mutated state")
	}
	press(m, "esc")
	if m.overlay != overlayNone || m.exportModal != nil {
		t.Fatal("esc did not close export modal")
	}
}

func TestImportWizardPreviewModeConfirmScrollAndRefresh(t *testing.T) {
	t.Parallel()

	skipResult := backup.ImportResult{
		Created: 2,
		Updated: 1,
		Skipped: 1,
		Failed:  1,
		Preview: importPreviewRows(3),
	}
	upsertResult := backup.ImportResult{
		Created: 1,
		Updated: 3,
		Skipped: 0,
		Failed:  0,
		Preview: importPreviewRows(30),
	}
	realResult := backup.ImportResult{Created: 1, Updated: 3, Skipped: 0, Failed: 0}
	svc := &fakeBackup{
		onImport: func(_ string, opts backup.ImportOptions) (backup.ImportResult, error) {
			if opts.DryRun {
				if opts.Mode == "upsert" {
					return upsertResult, nil
				}
				return skipResult, nil
			}
			return realResult, nil
		},
	}
	st := newFakeStore()
	m := newTestModel(t, Deps{Store: st, Backup: svc})
	loadModel(t, m, sampleLinks(), sampleTags())

	press(m, "i")
	if m.overlay != overlayImport || m.importModal == nil || m.importModal.step != importStepInput {
		t.Fatalf("import modal not open: overlay=%v state=%+v", m.overlay, m.importModal)
	}
	if view := m.render(); !strings.Contains(view, "Import links") || !strings.Contains(view, "Path:") {
		t.Fatalf("import input view wrong:\n%s", view)
	}
	if cmd := press(m, "enter"); cmd != nil {
		t.Fatal("empty import path returned command")
	}
	if m.importModal.errorText != "file path cannot be empty" || len(svc.importCalls) != 0 {
		t.Fatalf("empty import path state=%+v calls=%+v", m.importModal, svc.importCalls)
	}
	if view := m.render(); !strings.Contains(view, "Error: file path cannot be empty") {
		t.Fatalf("empty import path error missing:\n%s", view)
	}

	m.importModal.input.SetValue("/tmp/opencode/import.json")
	cmd := press(m, "enter")
	if cmd == nil || !m.importModal.busy {
		t.Fatalf("preview did not start: cmd=%v state=%+v", cmd, m.importModal)
	}
	if again := press(m, "enter"); again != nil {
		t.Fatal("enter while preview busy returned command")
	}
	previewMsg := batchCommands(t, cmd)[0]().(importPreviewMsg)
	if previewMsg.reqID != m.importModal.reqID || previewMsg.err != nil {
		t.Fatalf("preview msg = %+v", previewMsg)
	}
	// Stale preview result ignored while busy.
	pressMsg(m, importPreviewMsg{reqID: previewMsg.reqID + 99, result: realResult})
	if !m.importModal.busy || m.importModal.step != importStepInput {
		t.Fatalf("stale preview mutated state: %+v", m.importModal)
	}
	pressMsg(m, previewMsg)
	if m.importModal.busy || m.importModal.step != importStepPreview {
		t.Fatalf("preview state = %+v", m.importModal)
	}
	if len(svc.importCalls) != 1 {
		t.Fatalf("import calls = %+v", svc.importCalls)
	}
	call := svc.importCalls[0]
	if call.path != "/tmp/opencode/import.json" || call.opts.Mode != "skip" || !call.opts.DryRun {
		t.Fatalf("skip preview call = %+v", call)
	}
	if m.importModal.summary != errtext.ImportSummary(true, skipResult) {
		t.Fatalf("skip summary = %q", m.importModal.summary)
	}
	view := m.render()
	for _, want := range []string{
		"Import preview",
		"Mode: skip",
		"Dry run import completed: created=2, updated=1, skipped=1, failed=1",
		"ALIAS", "URL", "TAGS", "VISITS",
		"imported-0", "imported-1", "imported-2",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("preview view missing %q:\n%s", want, view)
		}
	}

	// Toggle mode re-runs dry-run preview with upsert and does not write.
	cmd = press(m, "m")
	if cmd == nil || !m.importModal.busy || m.importModal.mode != "upsert" {
		t.Fatalf("mode toggle state = %+v cmd=%v", m.importModal, cmd)
	}
	previewMsg = batchCommands(t, cmd)[0]().(importPreviewMsg)
	pressMsg(m, previewMsg)
	if len(svc.importCalls) != 2 {
		t.Fatalf("upsert preview calls = %+v", svc.importCalls)
	}
	call = svc.importCalls[1]
	if call.opts.Mode != "upsert" || !call.opts.DryRun {
		t.Fatalf("upsert preview call = %+v", call)
	}
	if m.importModal.summary != errtext.ImportSummary(true, upsertResult) {
		t.Fatalf("upsert summary = %q", m.importModal.summary)
	}
	// Preview is scrollable.
	if m.importModal.viewport.YOffset() != 0 {
		t.Fatalf("initial preview offset = %d", m.importModal.viewport.YOffset())
	}
	press(m, "pgdown")
	if m.importModal.viewport.YOffset() == 0 {
		t.Fatal("pgdown did not scroll import preview")
	}
	press(m, "pgup")
	if m.importModal.viewport.YOffset() != 0 {
		t.Fatalf("pgup did not return preview to top: %d", m.importModal.viewport.YOffset())
	}

	// Enter confirms real import; double confirm guarded.
	oldLinksReq := m.linksReqID
	oldTagsReq := m.tagsReqID
	cmd = press(m, "enter")
	if cmd == nil || !m.importModal.busy {
		t.Fatalf("real import did not start: cmd=%v state=%+v", cmd, m.importModal)
	}
	if again := press(m, "enter"); again != nil {
		t.Fatal("double confirm returned command")
	}
	if len(svc.importCalls) != 2 {
		t.Fatal("service called before real import command executed")
	}
	doneMsg := batchCommands(t, cmd)[0]().(importDoneMsg)
	if len(svc.importCalls) != 3 {
		t.Fatalf("real import calls = %+v", svc.importCalls)
	}
	call = svc.importCalls[2]
	if call.opts.Mode != "upsert" || call.opts.DryRun {
		t.Fatalf("real import call = %+v", call)
	}
	refreshCmd := pressMsg(m, doneMsg)
	if m.importModal.busy || m.importModal.step != importStepResult || !m.importModal.resultOK {
		t.Fatalf("import result state = %+v", m.importModal)
	}
	if m.importModal.summary != errtext.ImportSummary(false, realResult) {
		t.Fatalf("real summary = %q", m.importModal.summary)
	}
	view = m.render()
	for _, want := range []string{"Import result", "Import completed: created=1, updated=3, skipped=0, failed=0"} {
		if !strings.Contains(view, want) {
			t.Fatalf("result view missing %q:\n%s", want, view)
		}
	}
	if refreshCmd == nil || m.linksReqID == oldLinksReq || m.tagsReqID == oldTagsReq {
		t.Fatal("successful import did not trigger links/tags refresh")
	}
	// Execute refresh and ensure list shows imported state from fake store (unchanged here).
	refreshBatch := batchCommands(t, refreshCmd)
	pressMsg(m, refreshBatch[0]().(linksLoadedMsg))
	pressMsg(m, refreshBatch[1]().(tagsLoadedMsg))
	// Stale done ignored.
	pressMsg(m, importDoneMsg{reqID: doneMsg.reqID + 99, result: backup.ImportResult{Created: 99}})
	if m.importModal.summary != errtext.ImportSummary(false, realResult) {
		t.Fatal("stale import done mutated result")
	}
	press(m, "esc")
	if m.overlay != overlayNone || m.importModal != nil {
		t.Fatal("esc did not close import result")
	}
}

func TestImportErrorsAndCancelNoWriteBeforeConfirm(t *testing.T) {
	t.Parallel()

	t.Run("preview error mapping stays in input", func(t *testing.T) {
		for _, tt := range []struct {
			name string
			err  error
			want string
		}{
			{"file not found", errs.ErrFileNotFound, "Import file not found"},
			{"invalid json", errs.ErrInvalidJSON, "Import file is not valid JSON"},
			{"invalid format", errs.ErrInvalidFormat, "Import JSON must be an array of links or an object with a 'links' array"},
			{"generic", errors.New("disk failure"), "Failed to import links: disk failure"},
		} {
			tt := tt
			t.Run(tt.name, func(t *testing.T) {
				svc := &fakeBackup{importErr: tt.err}
				m := newTestModel(t, Deps{Store: newFakeStore(), Backup: svc})
				loadModel(t, m, sampleLinks(), sampleTags())
				press(m, "i")
				m.importModal.input.SetValue("/tmp/opencode/import.json")
				cmd := press(m, "enter")
				msg := batchCommands(t, cmd)[0]().(importPreviewMsg)
				pressMsg(m, msg)
				if m.importModal.step != importStepInput || m.importModal.busy || m.importModal.resultOK {
					t.Fatalf("preview error state = %+v", m.importModal)
				}
				if m.importModal.errorText != tt.want {
					t.Fatalf("errorText = %q, want %q", m.importModal.errorText, tt.want)
				}
				if view := m.render(); !strings.Contains(collapsedViewText(view), "Error: "+tt.want) {
					t.Fatalf("preview error view missing %q:\n%s", tt.want, view)
				}
				// Stale preview error ignored once reqID changes.
				pressMsg(m, importPreviewMsg{reqID: msg.reqID + 99, err: errors.New("stale")})
				if m.importModal.errorText != tt.want {
					t.Fatal("stale preview error mutated state")
				}
			})
		}
	})

	t.Run("real import error stays on preview", func(t *testing.T) {
		svc := &fakeBackup{
			onImport: func(_ string, opts backup.ImportOptions) (backup.ImportResult, error) {
				if opts.DryRun {
					return backup.ImportResult{Created: 1, Preview: importPreviewRows(1)}, nil
				}
				return backup.ImportResult{}, errs.ErrInvalidJSON
			},
		}
		m := newTestModel(t, Deps{Store: newFakeStore(), Backup: svc})
		loadModel(t, m, sampleLinks(), sampleTags())
		press(m, "i")
		m.importModal.input.SetValue("/tmp/opencode/import.json")
		cmd := press(m, "enter")
		pressMsg(m, batchCommands(t, cmd)[0]().(importPreviewMsg))
		if m.importModal.step != importStepPreview {
			t.Fatalf("preview step = %v", m.importModal.step)
		}
		cmd = press(m, "enter")
		msg := batchCommands(t, cmd)[0]().(importDoneMsg)
		refresh := pressMsg(m, msg)
		if refresh != nil {
			t.Fatal("failed real import returned refresh")
		}
		if m.importModal.step != importStepPreview || m.importModal.resultOK || m.importModal.busy {
			t.Fatalf("real import error state = %+v", m.importModal)
		}
		if m.importModal.errorText != "Import file is not valid JSON" {
			t.Fatalf("real error text = %q", m.importModal.errorText)
		}
		if view := m.render(); !strings.Contains(view, "Error: Import file is not valid JSON") {
			t.Fatalf("real error view missing:\n%s", view)
		}
	})

	t.Run("esc cancels preview without real import", func(t *testing.T) {
		svc := &fakeBackup{importResult: backup.ImportResult{Created: 1, Preview: importPreviewRows(2)}}
		m := newTestModel(t, Deps{Store: newFakeStore(), Backup: svc})
		loadModel(t, m, sampleLinks(), sampleTags())
		press(m, "i")
		m.importModal.input.SetValue("/tmp/opencode/import.json")
		cmd := press(m, "enter")
		pressMsg(m, batchCommands(t, cmd)[0]().(importPreviewMsg))
		if len(svc.importCalls) != 1 || !svc.importCalls[0].opts.DryRun {
			t.Fatalf("preview calls = %+v", svc.importCalls)
		}
		press(m, "esc")
		if m.overlay != overlayNone || m.importModal != nil {
			t.Fatal("esc did not close preview")
		}
		if len(svc.importCalls) != 1 {
			t.Fatalf("real import ran after cancel: %+v", svc.importCalls)
		}
	})

	t.Run("esc cancels in-flight preview context", func(t *testing.T) {
		started := make(chan struct{})
		finished := make(chan tea.Msg, 1)
		svc := &fakeBackup{
			onImportCtx: func(ctx context.Context, _ string, _ backup.ImportOptions) (backup.ImportResult, error) {
				close(started)
				<-ctx.Done()
				return backup.ImportResult{}, ctx.Err()
			},
		}
		m := newTestModel(t, Deps{Store: newFakeStore(), Backup: svc})
		loadModel(t, m, sampleLinks(), sampleTags())
		press(m, "i")
		m.importModal.input.SetValue("/tmp/opencode/import.json")
		cmd := press(m, "enter")
		batch := batchCommands(t, cmd)
		go func() { finished <- batch[0]() }()
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("import preview did not start")
		}
		press(m, "esc")
		if m.overlay != overlayNone || m.importModal != nil {
			t.Fatal("esc did not close busy import modal")
		}
		select {
		case msg := <-finished:
			previewMsg, ok := msg.(importPreviewMsg)
			if !ok || !errors.Is(previewMsg.err, context.Canceled) {
				t.Fatalf("canceled import msg = %#v", msg)
			}
		case <-time.After(time.Second):
			t.Fatal("import command did not return after cancel")
		}
	})
}

func TestExportCancelWhileRunningCancelsContext(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	finished := make(chan tea.Msg, 1)
	svc := &fakeBackup{
		onExport: func(ctx context.Context, _ string) (int, error) {
			close(started)
			<-ctx.Done()
			return 0, ctx.Err()
		},
	}
	m := newTestModel(t, Deps{Store: newFakeStore(), Backup: svc})
	loadModel(t, m, sampleLinks(), sampleTags())
	press(m, "x")
	m.exportModal.input.SetValue("/tmp/opencode/export.json")
	cmd := press(m, "enter")
	batch := batchCommands(t, cmd)
	go func() { finished <- batch[0]() }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("export did not start")
	}
	press(m, "esc")
	if m.overlay != overlayNone || m.exportModal != nil {
		t.Fatal("esc did not close running export modal")
	}
	select {
	case msg := <-finished:
		exportMsg, ok := msg.(exportDoneMsg)
		if !ok || !errors.Is(exportMsg.err, context.Canceled) {
			t.Fatalf("canceled export msg = %#v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("export command did not return after cancel")
	}
}

func TestModalResizeUpdatesViewportsAndRendering(t *testing.T) {
	t.Parallel()

	m := newTestModel(t, Deps{})
	loadModel(t, m, sampleLinks(), sampleTags())
	svc := m.deps.Backup.(*fakeBackup)
	svc.importResult = backup.ImportResult{Created: 1, Preview: importPreviewRows(20)}
	press(m, "i")
	m.importModal.input.SetValue("/tmp/opencode/import.json")
	cmd := press(m, "enter")
	pressMsg(m, batchCommands(t, cmd)[0]().(importPreviewMsg))
	if m.importModal.viewport.Width() != 80 {
		t.Fatalf("import viewport width = %d", m.importModal.viewport.Width())
	}
	pressMsg(m, tea.WindowSizeMsg{Width: 60, Height: 14})
	if m.importModal.viewport.Width() != 60 {
		t.Fatalf("import viewport width after resize = %d", m.importModal.viewport.Width())
	}
	lines := strings.Split(m.render(), "\n")
	if len(lines) != 14 {
		t.Fatalf("resized import lines = %d", len(lines))
	}
	for i, line := range lines {
		if w := displayWidth(line); w != 60 {
			t.Fatalf("resized import line %d width = %d: %q", i, w, line)
		}
	}
	press(m, "esc")

	m.deps.ResolveTurso = configuredTurso
	openConfiguredSync(t, m)
	pressMsg(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.syncModal.viewport.Width() != 100 {
		t.Fatalf("sync viewport width after resize = %d", m.syncModal.viewport.Width())
	}
	if m.syncModal.viewport.Height() <= 0 {
		t.Fatalf("sync viewport height after resize = %d", m.syncModal.viewport.Height())
	}
	lines = strings.Split(m.render(), "\n")
	if len(lines) != 30 {
		t.Fatalf("resized sync lines = %d", len(lines))
	}
	for i, line := range lines {
		if w := displayWidth(line); w != 100 {
			t.Fatalf("resized sync line %d width = %d: %q", i, w, line)
		}
	}
}
