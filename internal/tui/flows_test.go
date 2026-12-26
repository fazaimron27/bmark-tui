package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
	testhelpers "github.com/fazaimron27/bmark-tui/test/helpers"
)

func TestAddFormFocusPasteValidationAndSuccess(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	m := newTestModel(t, Deps{Store: st})
	loadModel(t, m, sampleLinks(), sampleTags())

	press(m, "a")
	if m.overlay != overlayForm || m.form == nil || m.form.kind != formAdd {
		t.Fatalf("add form not open: overlay=%v form=%+v", m.overlay, m.form)
	}
	if got := m.render(); !strings.Contains(got, "Add bookmark") || !strings.Contains(got, "short_alias") {
		t.Fatalf("add form view wrong:\n%s", got)
	}
	if m.form.focus != 0 {
		t.Fatalf("initial focus = %d", m.form.focus)
	}
	press(m, "tab")
	if m.form.focus != 1 {
		t.Fatalf("tab focus = %d", m.form.focus)
	}
	press(m, "tab")
	if m.form.focus != 2 {
		t.Fatalf("tab2 focus = %d", m.form.focus)
	}
	press(m, "tab")
	if m.form.focus != 0 {
		t.Fatalf("tab wrap focus = %d", m.form.focus)
	}
	press(m, "shift+tab")
	if m.form.focus != 2 {
		t.Fatalf("shift+tab focus = %d", m.form.focus)
	}

	// Paste into focused input.
	pressMsg(m, tea.PasteMsg{Content: "tag1, tag2"})
	if got := m.form.inputs[2].Value(); got != "tag1, tag2" {
		t.Fatalf("pasted tags = %q", got)
	}

	// Fill invalid values and submit.
	m.form.inputs[0].SetValue("bad alias")
	m.form.inputs[1].SetValue("ftp://example.com")
	m.form.inputs[2].SetValue("bad tag!")
	cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("submit returned nil")
	}
	if !m.form.submitting || m.form.reqID == 0 {
		t.Fatalf("form not marked submitting: %+v", m.form)
	}
	// Double submit guard.
	if again := press(m, "enter"); again != nil {
		t.Fatal("second submit while saving returned cmd")
	}
	// Inputs are disabled while saving.
	before := m.form.inputs[0].Value()
	press(m, "x")
	if m.form.inputs[0].Value() != before {
		t.Fatal("input changed while submitting")
	}
	if st.createCalls != 0 {
		t.Fatal("store called before command executed")
	}

	msg := runFirst(t, cmd)
	saveMsg, ok := msg.(saveResultMsg)
	if !ok {
		t.Fatalf("save msg = %T", msg)
	}
	if saveMsg.err == nil {
		t.Fatal("expected validation error")
	}
	pressMsg(m, saveMsg)
	if m.form == nil || m.form.submitting {
		t.Fatalf("form state after validation error: %+v", m.form)
	}
	if st.createCalls != 1 {
		t.Fatalf("create calls = %d, want 1", st.createCalls)
	}
	if m.form.fieldErrors["short_alias"] == "" || m.form.fieldErrors["original_url"] == "" || m.form.fieldErrors["tags"] == "" {
		t.Fatalf("field errors = %+v", m.form.fieldErrors)
	}
	wantBanner := "short_alias must not contain spaces; original_url must be a valid http or https URL; tags contains invalid tag 'bad tag!'"
	if m.form.banner != wantBanner {
		t.Fatalf("banner = %q, want %q", m.form.banner, wantBanner)
	}
	if m.form.focus != 0 {
		t.Fatalf("focus first invalid = %d", m.form.focus)
	}
	view := m.render()
	for _, want := range []string{
		"error: must not contain spaces",
		"error: must be a valid http or https URL",
		"error: contains invalid tag 'bad tag!'",
		"Error: short_alias must not contain spaces; original_url must be a",
		"valid http or https URL; tags contains invalid tag 'bad tag!'",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("form view missing %q:\n%s", want, view)
		}
	}
	// Inputs keep user values after failure.
	if m.form.inputs[0].Value() != "bad alias" {
		t.Fatal("input lost on failed save")
	}

	// Duplicate alias maps to short_alias.
	m.form.inputs[0].SetValue("alpha")
	m.form.inputs[1].SetValue("https://github.com")
	m.form.inputs[2].SetValue("Dev, GO, dev")
	cmd = press(m, "enter")
	saveMsg = runFirst(t, cmd).(saveResultMsg)
	pressMsg(m, saveMsg)
	if m.form.fieldErrors["short_alias"] != "has already been taken" {
		t.Fatalf("duplicate field error = %+v", m.form.fieldErrors)
	}
	if m.form.banner != "short_alias has already been taken" {
		t.Fatalf("duplicate banner = %q", m.form.banner)
	}

	// Fix and submit successfully.
	m.form.inputs[0].SetValue("gh")
	m.form.inputs[1].SetValue("https://github.com")
	m.form.inputs[2].SetValue("Dev, GO, dev")
	oldLinksReq := m.linksReqID
	oldTagsReq := m.tagsReqID
	cmd = press(m, "enter")
	saveMsg = runFirst(t, cmd).(saveResultMsg)
	if saveMsg.err != nil {
		t.Fatalf("unexpected save error: %v", saveMsg.err)
	}
	if saveMsg.link.ShortAlias != "gh" || saveMsg.link.Tags != "dev,go" {
		t.Fatalf("saved link = %+v", saveMsg.link)
	}
	if len(st.created) == 0 || st.created[len(st.created)-1].Tags != "dev,go" {
		t.Fatalf("created params = %+v", st.created)
	}
	// The successful save triggers a refresh; execute its links/tags commands.
	// The cmd above is the save result command; the refresh is returned by
	// handleSaveResult below.
	refreshCmd := pressMsg(m, saveMsg)
	if m.form != nil || m.overlay != overlayNone || m.screen != screenList {
		t.Fatalf("form not closed after save: form=%v overlay=%v screen=%v", m.form, m.overlay, m.screen)
	}
	if m.toast != "Saved gh -> https://github.com" {
		t.Fatalf("toast = %q", m.toast)
	}
	if m.linksReqID == oldLinksReq || m.tagsReqID == oldTagsReq {
		t.Fatal("refresh not triggered after save")
	}
	if refreshCmd == nil {
		t.Fatal("handleSaveResult returned nil")
	}
	batch := batchCommands(t, refreshCmd)
	// batch: toast tick, refresh batch (links, tags, spinner tick)
	refreshBatchMsg := batch[1]()
	refreshBatch, ok := refreshBatchMsg.(tea.BatchMsg)
	if !ok {
		t.Fatalf("refresh batch = %T", refreshBatchMsg)
	}
	linksMsg := refreshBatch[0]().(linksLoadedMsg)
	tagsMsg := refreshBatch[1]().(tagsLoadedMsg)
	pressMsg(m, linksMsg)
	pressMsg(m, tagsMsg)
	if len(m.links) != 5 {
		t.Fatalf("links after add = %d", len(m.links))
	}
	if got := m.currentLink(); got == nil || got.ShortAlias != "gh" {
		t.Fatalf("created alias not selected: %+v", m.currentLink())
	}
}

func TestAddFormGenericStoreErrorKeepsInput(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	st.setError("create", errors.New("disk full"))
	m := newTestModel(t, Deps{Store: st})
	loadModel(t, m, sampleLinks(), sampleTags())
	press(m, "a")
	m.form.inputs[0].SetValue("gh")
	m.form.inputs[1].SetValue("https://github.com")
	cmd := press(m, "enter")
	msg := runFirst(t, cmd).(saveResultMsg)
	pressMsg(m, msg)
	if m.form == nil || m.form.submitting {
		t.Fatal("form closed on generic error")
	}
	if m.form.banner != "Failed to save link: disk full" {
		t.Fatalf("banner = %q", m.form.banner)
	}
	if m.form.inputs[0].Value() != "gh" {
		t.Fatal("input lost on generic error")
	}
}

func TestEditFormRenameAndEmptyTagClearing(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	m := newTestModel(t, Deps{Store: st})
	loadModel(t, m, sampleLinks(), sampleTags())
	// Select alpha (tags dev,go).
	press(m, "e")
	if m.overlay != overlayForm || m.form == nil || m.form.kind != formEdit {
		t.Fatal("edit form not open")
	}
	if m.form.inputs[0].Value() != "alpha" || m.form.inputs[1].Value() != "https://alpha.example.com/docs" || m.form.inputs[2].Value() != "dev,go" {
		t.Fatalf("edit prefill = %q %q %q", m.form.inputs[0].Value(), m.form.inputs[1].Value(), m.form.inputs[2].Value())
	}
	if view := m.render(); !strings.Contains(view, "Edit bookmark") || !strings.Contains(view, "Editing alpha") {
		t.Fatalf("edit view wrong:\n%s", view)
	}
	m.form.inputs[0].SetValue("alpha2")
	m.form.inputs[1].SetValue("https://new.example.com")
	m.form.inputs[2].SetValue("") // TUI-only: allow clearing tags
	cmd := press(m, "enter")
	msg := runFirst(t, cmd).(saveResultMsg)
	if msg.err != nil {
		t.Fatalf("edit error: %v", msg.err)
	}
	if len(st.updateAliases) != 1 || st.updateAliases[0] != "alpha" {
		t.Fatalf("update aliases = %+v", st.updateAliases)
	}
	params := st.updatedParams[0]
	if params.URL == nil || *params.URL != "https://new.example.com" {
		t.Fatalf("update URL = %+v", params.URL)
	}
	if params.Tags == nil || *params.Tags != "" {
		t.Fatalf("update Tags = %+v", params.Tags)
	}
	if params.Rename == nil || *params.Rename != "alpha2" {
		t.Fatalf("update Rename = %+v", params.Rename)
	}
	refreshCmd := pressMsg(m, msg)
	if m.form != nil || m.toast != "Updated alpha -> alpha2 (https://new.example.com)" {
		t.Fatalf("edit success state: form=%v toast=%q", m.form, m.toast)
	}
	batch := batchCommands(t, refreshCmd)
	refreshBatch := batch[1]().(tea.BatchMsg)
	pressMsg(m, refreshBatch[0]().(linksLoadedMsg))
	pressMsg(m, refreshBatch[1]().(tagsLoadedMsg))
	got := m.currentLink()
	if got == nil || got.ShortAlias != "alpha2" || got.Tags != "" {
		t.Fatalf("edited link not selected/cleared: %+v", got)
	}

	// Editing without renaming sends no Rename pointer.
	press(m, "e")
	m.form.inputs[1].SetValue("https://alpha2.example.com")
	cmd = press(m, "enter")
	msg = runFirst(t, cmd).(saveResultMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	params = st.updatedParams[len(st.updatedParams)-1]
	if params.Rename != nil {
		t.Fatalf("unchanged alias sent Rename=%q", *params.Rename)
	}
}

func TestEditFormNotFoundAndDuplicateRename(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	m := newTestModel(t, Deps{Store: st})
	loadModel(t, m, sampleLinks(), sampleTags())

	// Rename onto existing beta fails with validation error on short_alias.
	press(m, "e")
	m.form.inputs[0].SetValue("beta")
	cmd := press(m, "enter")
	msg := runFirst(t, cmd).(saveResultMsg)
	pressMsg(m, msg)
	if m.form == nil || m.form.fieldErrors["short_alias"] != "has already been taken" {
		t.Fatalf("duplicate rename field errors = %+v", m.form.fieldErrors)
	}
	if m.form.banner != "short_alias has already been taken" {
		t.Fatalf("duplicate rename banner = %q", m.form.banner)
	}

	// Simulate the link disappearing before submit.
	st.mu.Lock()
	st.links = st.links[1:] // remove alpha
	st.mu.Unlock()
	m.form.inputs[0].SetValue("alpha")
	cmd = press(m, "enter")
	msg = runFirst(t, cmd).(saveResultMsg)
	if !errors.Is(msg.err, errs.ErrNotFound) {
		t.Fatalf("expected not found, got %v", msg.err)
	}
	refreshCmd := pressMsg(m, msg)
	if m.form == nil || !m.form.notFound {
		t.Fatal("notFound flag not set")
	}
	if m.form.banner != "No link found for alias: alpha" {
		t.Fatalf("not found banner = %q", m.form.banner)
	}
	if view := m.render(); !strings.Contains(view, "Press esc to return to the list.") {
		t.Fatalf("not found view missing return hint:\n%s", view)
	}
	if refreshCmd == nil {
		t.Fatal("not found did not refresh")
	}
	press(m, "esc")
	if m.form != nil || m.overlay != overlayNone || m.screen != screenList {
		t.Fatalf("esc after not found: form=%v overlay=%v screen=%v", m.form, m.overlay, m.screen)
	}
}

func TestDeleteConfirmSoftForceCancelAndErrors(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	m := newTestModel(t, Deps{Store: st})
	loadModel(t, m, sampleLinks(), sampleTags())

	press(m, "d")
	if m.overlay != overlayConfirmDelete || m.confirm == nil {
		t.Fatal("delete confirm not open")
	}
	if m.confirm.alias != "alpha" || m.confirm.force {
		t.Fatalf("confirm state = %+v", m.confirm)
	}
	view := m.render()
	for _, want := range []string{"Delete bookmark", "Alias: alpha", "https://alpha.example.com/docs", "Mode: soft delete", "Press f to toggle force delete"} {
		if !strings.Contains(view, want) {
			t.Fatalf("soft confirm missing %q:\n%s", want, view)
		}
	}
	press(m, "f")
	if !m.confirm.force {
		t.Fatal("f did not toggle force")
	}
	view = m.render()
	for _, want := range []string{"Mode: FORCE delete", "WARNING: this cannot be undone or restored."} {
		if !strings.Contains(view, want) {
			t.Fatalf("force confirm missing %q:\n%s", want, view)
		}
	}
	press(m, "f")
	if m.confirm.force {
		t.Fatal("second f did not toggle back")
	}
	press(m, "esc")
	if m.overlay != overlayNone || m.confirm != nil {
		t.Fatal("esc did not cancel delete")
	}

	// Soft delete with restore hint and selection moving to next row.
	press(m, "d")
	cmd := press(m, "enter")
	if cmd == nil || !m.confirm.deleting {
		t.Fatal("confirm enter did not start delete")
	}
	if again := press(m, "enter"); again != nil {
		t.Fatal("double confirm returned cmd")
	}
	msg := runFirst(t, cmd)
	deleteMsg, ok := msg.(deleteResultMsg)
	if !ok {
		t.Fatalf("delete msg = %T", msg)
	}
	if deleteMsg.err != nil {
		t.Fatalf("delete err: %v", deleteMsg.err)
	}
	refreshCmd := pressMsg(m, deleteMsg)
	if m.overlay != overlayNone || m.confirm != nil {
		t.Fatal("confirm did not close on success")
	}
	if m.toast != "Removed alias: alpha" {
		t.Fatalf("soft toast = %q", m.toast)
	}
	if !strings.Contains(m.toastHint, "Restore with: bmark-tui add 'alpha' 'https://alpha.example.com/docs' --tags 'dev,go'") {
		t.Fatalf("restore hint = %q", m.toastHint)
	}
	if len(st.deleteSoftCalls) != 1 || st.deleteSoftCalls[0] != "alpha" {
		t.Fatalf("soft delete calls = %+v", st.deleteSoftCalls)
	}
	batch := batchCommands(t, refreshCmd)
	refreshBatch := batch[1]().(tea.BatchMsg)
	pressMsg(m, refreshBatch[0]().(linksLoadedMsg))
	pressMsg(m, refreshBatch[1]().(tagsLoadedMsg))
	if len(m.links) != 3 {
		t.Fatalf("links after soft delete = %d", len(m.links))
	}
	if got := m.currentLink(); got == nil || got.ShortAlias != "beta" {
		t.Fatalf("selection after soft delete = %+v", m.currentLink())
	}

	// Force delete has no restore hint.
	press(m, "d")
	press(m, "f")
	cmd = press(m, "enter")
	deleteMsg = runFirst(t, cmd).(deleteResultMsg)
	if deleteMsg.err != nil {
		t.Fatal(deleteMsg.err)
	}
	refreshCmd = pressMsg(m, deleteMsg)
	if m.toast != "Force-removed alias: beta" || m.toastHint != "" {
		t.Fatalf("force toast = %q hint=%q", m.toast, m.toastHint)
	}
	if len(st.deleteHardCalls) != 1 || st.deleteHardCalls[0] != "beta" {
		t.Fatalf("hard delete calls = %+v", st.deleteHardCalls)
	}
	batch = batchCommands(t, refreshCmd)
	refreshBatch = batch[1]().(tea.BatchMsg)
	pressMsg(m, refreshBatch[0]().(linksLoadedMsg))
	pressMsg(m, refreshBatch[1]().(tagsLoadedMsg))
	if got := m.currentLink(); got == nil || got.ShortAlias != "delta" {
		t.Fatalf("selection after force delete = %+v", m.currentLink())
	}

	// Generic error keeps banner and closes confirm.
	st.setError("delete", errors.New("db locked"))
	press(m, "d")
	cmd = press(m, "enter")
	deleteMsg = runFirst(t, cmd).(deleteResultMsg)
	refresh := pressMsg(m, deleteMsg)
	if refresh != nil {
		t.Fatal("generic delete error returned refresh")
	}
	if m.confirm != nil || m.overlay != overlayNone {
		t.Fatal("confirm not closed on error")
	}
	if m.errorBanner != "Failed to remove link: db locked" {
		t.Fatalf("delete error banner = %q", m.errorBanner)
	}

	// Not found error refreshes and returns detail to list.
	st.setError("delete", errs.ErrNotFound)
	m.screen = screenDetail
	press(m, "d")
	cmd = press(m, "enter")
	deleteMsg = runFirst(t, cmd).(deleteResultMsg)
	refresh = pressMsg(m, deleteMsg)
	if refresh == nil {
		t.Fatal("not found delete did not refresh")
	}
	if m.screen != screenList {
		t.Fatalf("not found from detail screen = %v", m.screen)
	}
	if m.errorBanner != "No link found for alias: delta" {
		t.Fatalf("not found delete banner = %q", m.errorBanner)
	}
}

func TestDeleteCancelFromDetailStaysDetail(t *testing.T) {
	t.Parallel()

	m := newTestModel(t, Deps{})
	loadModel(t, m, sampleLinks(), sampleTags())
	press(m, "enter")
	press(m, "d")
	if m.overlay != overlayConfirmDelete {
		t.Fatal("confirm not open")
	}
	press(m, "n")
	if m.overlay != overlayNone || m.screen != screenDetail {
		t.Fatalf("cancel from detail: overlay=%v screen=%v", m.overlay, m.screen)
	}
}

func TestOpenAndCopyFlows(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	opener := &testhelpers.FakeOpener{}
	clipboard := &testhelpers.FakeClipboard{}
	m := newTestModel(t, Deps{Store: st, Opener: opener, Clipboard: clipboard})
	loadModel(t, m, sampleLinks(), sampleTags())

	// Normal open.
	cmd := press(m, "o")
	if cmd == nil || !m.opening || m.openReqID == 0 {
		t.Fatalf("open not started: cmd=%v opening=%v id=%d", cmd, m.opening, m.openReqID)
	}
	if again := press(m, "o"); again != nil {
		t.Fatal("repeated open returned cmd")
	}
	if len(opener.Calls) != 0 {
		t.Fatal("opener called before command execution")
	}
	msg := runFirst(t, cmd)
	openMsg, ok := msg.(openFinishedMsg)
	if !ok {
		t.Fatalf("open msg = %T", msg)
	}
	if openMsg.err != nil || !openMsg.incremented || openMsg.incrementErr != nil {
		t.Fatalf("open result = %+v", openMsg)
	}
	if len(opener.Calls) != 1 || opener.Calls[0].URL != "https://alpha.example.com/docs" || opener.Calls[0].Incognito {
		t.Fatalf("opener calls = %+v", opener.Calls)
	}
	if st.incrementCalls != 1 || len(st.incrementIDs) != 1 || st.incrementIDs[0] != 1 {
		t.Fatalf("increment calls = %d ids=%+v", st.incrementCalls, st.incrementIDs)
	}
	oldReq := m.linksReqID
	pressMsg(m, openMsg)
	if m.opening {
		t.Fatal("opening flag not cleared")
	}
	if m.toast != "Opened alpha -> https://alpha.example.com/docs" {
		t.Fatalf("open toast = %q", m.toast)
	}
	if m.errorBanner != "" {
		t.Fatalf("open error banner = %q", m.errorBanner)
	}
	if got := m.currentLink(); got == nil || got.VisitCount != 4 {
		t.Fatalf("visit count not updated in memory: %+v", m.currentLink())
	}
	if m.linksReqID == oldReq {
		t.Fatal("open success did not refresh links")
	}

	// Stale open result ignored.
	cmd = press(m, "o")
	staleReq := m.openReqID
	pressMsg(m, openFinishedMsg{reqID: staleReq + 99, link: model.Link{ShortAlias: "alpha"}})
	if !m.opening {
		t.Fatal("stale open result cleared opening")
	}
	msg = runFirst(t, cmd)
	pressMsg(m, msg)

	// Incognito open.
	before := len(opener.Calls)
	cmd = press(m, "O")
	msg = runFirst(t, cmd)
	pressMsg(m, msg)
	if len(opener.Calls) != before+1 || !opener.Calls[len(opener.Calls)-1].Incognito {
		t.Fatalf("incognito open calls = %+v", opener.Calls)
	}

	// Open failure does not increment visits.
	opener.Err = errors.New("no browser")
	incrementsBefore := st.incrementCalls
	cmd = press(m, "o")
	msg = runFirst(t, cmd)
	if msg.(openFinishedMsg).err == nil {
		t.Fatal("expected open error")
	}
	pressMsg(m, msg)
	if m.opening {
		t.Fatal("opening flag not cleared on error")
	}
	if st.incrementCalls != incrementsBefore {
		t.Fatalf("increment called on open failure: %d -> %d", incrementsBefore, st.incrementCalls)
	}
	if m.errorBanner != "Failed to open link: no browser" {
		t.Fatalf("open failure banner = %q", m.errorBanner)
	}
	if m.toast != "" {
		t.Fatalf("open failure showed toast: %q", m.toast)
	}

	// Increment failure after successful open warns instead of failing.
	opener.Err = nil
	st.setError("increment", errors.New("db busy"))
	cmd = press(m, "o")
	msg = runFirst(t, cmd)
	openMsg = msg.(openFinishedMsg)
	if openMsg.err != nil || openMsg.incrementErr == nil || openMsg.incremented {
		t.Fatalf("increment failure msg = %+v", openMsg)
	}
	oldReq = m.linksReqID
	pressMsg(m, openMsg)
	if m.toast != "Opened, but failed to update visit count: db busy" || !m.toastWarn {
		t.Fatalf("increment warning toast = %q warn=%v", m.toast, m.toastWarn)
	}
	if m.errorBanner != "" {
		t.Fatalf("increment warning set error banner: %q", m.errorBanner)
	}
	if m.linksReqID == oldReq {
		t.Fatal("increment failure did not refresh")
	}

	// Copy success.
	st.setError("increment", nil)
	cmd = press(m, "y")
	if cmd == nil || !m.copying {
		t.Fatal("copy not started")
	}
	if again := press(m, "y"); again != nil {
		t.Fatal("repeated copy returned cmd")
	}
	msg = runFirst(t, cmd)
	copyMsg, ok := msg.(copyFinishedMsg)
	if !ok || copyMsg.err != nil {
		t.Fatalf("copy msg = %#v", msg)
	}
	if len(clipboard.Calls) != 1 || clipboard.Calls[0].Text != "https://alpha.example.com/docs" {
		t.Fatalf("clipboard calls = %+v", clipboard.Calls)
	}
	pressMsg(m, copyMsg)
	if m.copying || m.toast != "Copied to clipboard" || m.errorBanner != "" {
		t.Fatalf("copy success state: copying=%v toast=%q banner=%q", m.copying, m.toast, m.errorBanner)
	}

	// Copy failure shows banner and leaves visits/selection unchanged.
	clipboard.Err = errors.New("no xclip")
	visitsBefore := m.currentLink().VisitCount
	selectedBefore := m.selected
	cmd = press(m, "y")
	msg = runFirst(t, cmd)
	pressMsg(m, msg)
	if m.copying || m.errorBanner != "Failed to copy to clipboard: no xclip" {
		t.Fatalf("copy failure state: copying=%v banner=%q", m.copying, m.errorBanner)
	}
	if m.currentLink().VisitCount != visitsBefore || m.selected != selectedBefore {
		t.Fatal("copy failure mutated selection/visits")
	}

	// Copy from detail operates on the current link.
	m.screen = screenDetail
	m.selected = 1
	clipboard.Err = nil
	cmd = press(m, "y")
	msg = runFirst(t, cmd)
	pressMsg(m, msg)
	if len(clipboard.Calls) < 2 || clipboard.Calls[len(clipboard.Calls)-1].Text != "https://beta.example.com/very/long/path/that/needs/truncation" {
		t.Fatalf("detail copy call = %+v", clipboard.Calls)
	}
}

func TestStaleFormAndDeleteResultsIgnored(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	m := newTestModel(t, Deps{Store: st})
	loadModel(t, m, sampleLinks(), sampleTags())

	press(m, "a")
	cmd := press(m, "enter")
	_ = cmd
	req := m.form.reqID
	// A result for an older request must not close the form.
	pressMsg(m, saveResultMsg{reqID: req + 99, link: model.Link{ShortAlias: "other"}})
	if m.form == nil || !m.form.submitting {
		t.Fatal("stale save result mutated form")
	}
	// Esc must not dismiss the form while a save is in flight; keep it open
	// so the eventual result is surfaced rather than hiding a commit.
	if cmd := press(m, "esc"); cmd != nil {
		t.Fatalf("esc while submitting returned cmd %v", cmd)
	}
	if m.form == nil || !m.form.submitting {
		t.Fatal("esc dismissed submitting form")
	}
	// The matching result now completes and closes the form normally.
	pressMsg(m, saveResultMsg{reqID: req, link: model.Link{ID: 5, ShortAlias: "alpha", OriginalURL: "https://example.com"}})
	if m.form != nil || m.overlay != overlayNone {
		t.Fatalf("matching save result did not close form: form=%+v overlay=%v", m.form, m.overlay)
	}

	press(m, "d")
	cmd = press(m, "enter")
	delReq := m.confirm.reqID
	pressMsg(m, deleteResultMsg{reqID: delReq + 99, alias: "alpha"})
	if m.confirm == nil || !m.confirm.deleting || m.overlay != overlayConfirmDelete {
		t.Fatal("stale delete result mutated confirm")
	}
	_ = cmd
}
