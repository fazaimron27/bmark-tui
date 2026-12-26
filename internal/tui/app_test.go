package tui

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/store"
)

func TestKeyHelpersAndKeymapCoverage(t *testing.T) {
	t.Parallel()

	cases := []struct {
		key  string
		want string
	}{
		{"a", "a"},
		{"S", "S"},
		{"?", "?"},
		{"space", "space"},
		{"enter", "enter"},
		{"esc", "esc"},
		{"tab", "tab"},
		{"shift+tab", "shift+tab"},
		{"up", "up"},
		{"down", "down"},
		{"left", "left"},
		{"right", "right"},
		{"pgup", "pgup"},
		{"pgdown", "pgdown"},
		{"home", "home"},
		{"end", "end"},
		{"delete", "delete"},
		{"backspace", "backspace"},
		{"ctrl+c", "ctrl+c"},
		{"ctrl+s", "ctrl+s"},
		{"ctrl+u", "ctrl+u"},
	}
	for _, tt := range cases {
		msg := keyMsg(tt.key)
		if got := msg.String(); got != tt.want {
			t.Errorf("key %q String() = %q, want %q", tt.key, got, tt.want)
		}
		if !isKey(msg, tt.want) {
			t.Errorf("isKey(%q) = false", tt.want)
		}
	}

	if !matchAction(keyMsg("S"), actionSync) {
		t.Error("S should match sync")
	}
	if !matchAction(keyMsg("O"), actionOpenIncognito) {
		t.Error("O should match incognito open")
	}
	if !matchAction(keyMsg("G"), actionLast) {
		t.Error("G should match last row")
	}
	if !matchAction(keyMsg("delete"), actionDelete) {
		t.Error("delete should match delete action")
	}
	if matchAction(keyMsg("x"), actionDelete) {
		t.Error("x should not match delete")
	}

	m := newTestModel(t, Deps{})
	help := m.helpContent(120)
	for _, binding := range keyBindings {
		for _, key := range binding.Keys {
			if !strings.Contains(help, key) {
				t.Errorf("help missing bound key %q for action %s", key, binding.Action)
			}
		}
		if !strings.Contains(help, binding.Help) {
			t.Errorf("help missing description %q", binding.Help)
		}
	}
	groups := []string{groupGlobal, groupList, groupDetail, groupForms, groupModals, groupSync, groupImport, groupTransfer}
	for _, group := range groups {
		if !strings.Contains(help, group) {
			t.Errorf("help missing group %q", group)
		}
	}
	// Reverse coverage: every binding group is rendered and help has no
	// extra rows beyond the bindings table.
	knownGroups := make(map[string]bool, len(groups))
	for _, group := range groups {
		knownGroups[group] = true
	}
	keyWidth := 0
	for _, binding := range keyBindings {
		if w := displayWidth(strings.Join(binding.Keys, "/")); w > keyWidth {
			keyWidth = w
		}
	}
	helpWidth := 120 - 2 - keyWidth - 2
	if helpWidth < 10 {
		helpWidth = 10
	}
	expectedLines := 0
	for _, group := range groups {
		expectedLines++ // group header
		for _, binding := range keyBindings {
			if binding.Group != group {
				continue
			}
			expectedLines += len(wrapWords(binding.Help, helpWidth))
		}
		expectedLines++ // blank separator
	}
	if gotLines := len(strings.Split(help, "\n")); gotLines != expectedLines {
		t.Errorf("help lines = %d, want %d from bindings", gotLines, expectedLines)
	}
	actions := make(map[string]bool)
	for _, binding := range keyBindings {
		if !knownGroups[binding.Group] {
			t.Errorf("binding action %s uses unrendered group %q", binding.Action, binding.Group)
		}
		actions[binding.Action] = true
	}
	for _, action := range m.footerActions() {
		if !actions[action] {
			t.Errorf("footer action %q missing from key bindings", action)
		}
	}

	hints := footerHintsFor(m.footerActions()...)
	for _, want := range []string{"q", "enter", "a", "e", "d", "/", "S"} {
		if !strings.Contains(hints, want) {
			t.Errorf("list footer hints missing %q: %s", want, hints)
		}
	}
	if rendered := m.render(); !strings.Contains(rendered, "? all keys") {
		t.Errorf("list view footer missing all-keys hint: %s", rendered)
	}
}

func TestInitLoadsAndIgnoresStaleResults(t *testing.T) {
	t.Parallel()

	m := newTestModel(t, Deps{})
	cmd := m.Init()
	if cmd == nil {
		t.Fatal("Init returned nil")
	}
	if !m.loadingList || !m.loadingTags {
		t.Fatal("expected loading flags set by Init")
	}
	if m.linksReqID == 0 || m.tagsReqID == 0 {
		t.Fatal("expected request IDs assigned")
	}

	oldLinksReq := m.linksReqID
	oldTagsReq := m.tagsReqID
	links := sampleLinks()
	tags := sampleTags()

	pressMsg(m, linksLoadedMsg{reqID: oldLinksReq + 999, links: links})
	if len(m.links) != 0 || !m.loadingList {
		t.Fatal("stale links result was applied")
	}
	pressMsg(m, tagsLoadedMsg{reqID: oldTagsReq + 999, tags: tags})
	if len(m.tags) != 0 || !m.loadingTags {
		t.Fatal("stale tags result was applied")
	}

	pressMsg(m, linksLoadedMsg{reqID: oldLinksReq, links: links})
	if len(m.links) != len(links) || m.loadingList || !m.listLoaded {
		t.Fatalf("links not applied: %+v loading=%v", m.links, m.loadingList)
	}
	pressMsg(m, tagsLoadedMsg{reqID: oldTagsReq, tags: tags})
	if len(m.tags) != len(tags) || m.loadingTags {
		t.Fatalf("tags not applied: %+v loading=%v", m.tags, m.loadingTags)
	}
}

func TestListNavigationClampAndRefreshSelection(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	m := newTestModel(t, Deps{Store: st})
	loadModel(t, m, sampleLinks(), sampleTags())

	if m.selected != 0 {
		t.Fatalf("initial selected = %d", m.selected)
	}
	press(m, "j")
	if m.selected != 1 {
		t.Fatalf("j selected = %d", m.selected)
	}
	press(m, "down")
	if m.selected != 2 {
		t.Fatalf("down selected = %d", m.selected)
	}
	press(m, "G")
	if m.selected != 3 {
		t.Fatalf("G selected = %d", m.selected)
	}
	press(m, "j")
	if m.selected != 3 {
		t.Fatalf("j at end selected = %d", m.selected)
	}
	press(m, "g")
	if m.selected != 0 {
		t.Fatalf("g selected = %d", m.selected)
	}
	press(m, "up")
	if m.selected != 0 {
		t.Fatalf("up at start selected = %d", m.selected)
	}
	press(m, "k")
	if m.selected != 0 {
		t.Fatalf("k at start selected = %d", m.selected)
	}
	press(m, "end")
	if m.selected != 3 {
		t.Fatalf("end selected = %d", m.selected)
	}
	press(m, "home")
	if m.selected != 0 {
		t.Fatalf("home selected = %d", m.selected)
	}

	press(m, "j") // beta
	cmd := press(m, "r")
	if cmd == nil {
		t.Fatal("r returned nil")
	}
	if len(m.links) != 4 {
		t.Fatal("refresh cleared rows before result (stale-while-revalidate)")
	}
	reordered := []model.Link{sampleLinks()[3], sampleLinks()[1], sampleLinks()[0], sampleLinks()[2]}
	req := m.linksReqID
	pressMsg(m, linksLoadedMsg{reqID: req, links: reordered})
	if got := m.currentLink(); got == nil || got.ShortAlias != "beta" {
		t.Fatalf("selection not preserved by alias: %+v", m.currentLink())
	}
	if m.selected != 1 {
		t.Fatalf("selected = %d, want 1", m.selected)
	}

	// Removing the selected alias clamps to the fallback index.
	cmd = press(m, "r")
	if cmd == nil {
		t.Fatal("refresh cmd nil")
	}
	req = m.linksReqID
	withoutBeta := []model.Link{sampleLinks()[0], sampleLinks()[2]}
	pressMsg(m, linksLoadedMsg{reqID: req, links: withoutBeta})
	if m.selected != 1 || m.currentLink().ShortAlias != "gamma" {
		t.Fatalf("fallback selection = %d %+v", m.selected, m.currentLink())
	}
	// Shrinking below the fallback clamps to the last row.
	cmd = press(m, "r")
	if cmd == nil {
		t.Fatal("refresh cmd nil")
	}
	req = m.linksReqID
	pressMsg(m, linksLoadedMsg{reqID: req, links: []model.Link{sampleLinks()[0]}})
	if m.selected != 0 {
		t.Fatalf("clamped selection = %d", m.selected)
	}
}

func TestListEmptyStatesAndErrors(t *testing.T) {
	t.Parallel()

	m := newTestModel(t, Deps{})
	// Initial loading state.
	m.loadingList = true
	m.listLoaded = false
	if got := m.render(); !strings.Contains(got, "Loading...") {
		t.Fatalf("loading view missing loading state:\n%s", got)
	}

	loadModel(t, m, nil, nil)
	got := m.render()
	if !strings.Contains(got, "No bookmarks saved yet") || !strings.Contains(got, "Press a to add a bookmark") {
		t.Fatalf("empty view wrong:\n%s", got)
	}

	m.filter.Search = "zzz"
	got = m.render()
	if !strings.Contains(got, "No bookmarks match your filters") || !strings.Contains(got, "Press c to clear filters") {
		t.Fatalf("empty filter view wrong:\n%s", got)
	}
	m.filter.Search = ""

	m.setErrorBanner("list", "Failed to list links: boom")
	got = m.render()
	if !strings.Contains(got, "Error: Failed to list links: boom") {
		t.Fatalf("error banner missing:\n%s", got)
	}
	if len(m.links) != 0 {
		t.Fatal("unexpected links")
	}
	// esc dismisses banner before clearing filters.
	m.filter.Search = "abc"
	press(m, "esc")
	if m.errorBanner != "" || m.filter.Search != "abc" {
		t.Fatalf("esc precedence wrong: banner=%q search=%q", m.errorBanner, m.filter.Search)
	}
	press(m, "esc")
	if m.filter.Search != "" {
		t.Fatalf("second esc did not clear filters: %q", m.filter.Search)
	}
	// esc with nothing to clear is a no-op.
	if cmd := press(m, "esc"); cmd != nil {
		t.Fatal("esc no-op returned command")
	}

	// Failed refresh keeps old rows and shows dismissible banner.
	loadModel(t, m, sampleLinks(), sampleTags())
	oldLen := len(m.links)
	st := m.deps.Store.(*fakeStore)
	st.setError("list", errors.New("db locked"))
	cmd := press(m, "r")
	if cmd == nil {
		t.Fatal("refresh cmd nil")
	}
	msg := runFirst(t, cmd)
	pressMsg(m, msg)
	if len(m.links) != oldLen {
		t.Fatal("failed refresh dropped old rows")
	}
	if !strings.Contains(m.errorBanner, "Failed to list links: db locked") {
		t.Fatalf("banner = %q", m.errorBanner)
	}

	// Failed tags load shows tags error.
	st.setError("list", nil)
	st.setError("tags", errors.New("tags fail"))
	cmd = press(m, "r")
	batch := batchCommands(t, cmd)
	// batch[0] is links, batch[1] is tags, batch[2] spinner tick.
	for _, sub := range batch[:2] {
		pressMsg(m, sub())
	}
	if m.bannerKind != "tags" || !strings.Contains(m.errorBanner, "Failed to list tags: tags fail") {
		t.Fatalf("tags error not shown: kind=%q banner=%q", m.bannerKind, m.errorBanner)
	}
}

func TestFiltersSortClearAndCombination(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	m := newTestModel(t, Deps{Store: st})
	loadModel(t, m, sampleLinks(), sampleTags())

	// Sort cycle: alias -> visits -> recent -> created -> alias.
	wantSorts := []string{"visits", "recent", "created", "alias"}
	for _, want := range wantSorts {
		cmd := press(m, "s")
		if cmd == nil {
			t.Fatal("sort returned nil cmd")
		}
		if m.filter.Sort != want {
			t.Fatalf("sort = %q, want %q", m.filter.Sort, want)
		}
		msg := runFirst(t, cmd)
		loaded, ok := msg.(linksLoadedMsg)
		if !ok {
			t.Fatalf("sort cmd msg = %T", msg)
		}
		if st.lastFilter.Sort != want {
			t.Fatalf("store filter sort = %q, want %q", st.lastFilter.Sort, want)
		}
		pressMsg(m, loaded)
	}

	m.filter.Search = "example"
	m.filter.Prefix = "a"
	m.filter.Tag = "dev"
	m.filter.Sort = "visits"
	cmd := m.reloadLinksPreservingSelection()
	msg := runFirst(t, cmd).(linksLoadedMsg)
	if st.lastFilter.Search != "example" || st.lastFilter.Prefix != "a" || st.lastFilter.Tag != "dev" || st.lastFilter.Sort != "visits" {
		t.Fatalf("combined filter = %+v", st.lastFilter)
	}
	pressMsg(m, msg)
	if len(m.links) != 1 || m.links[0].ShortAlias != "alpha" {
		t.Fatalf("filtered links = %+v", m.links)
	}
	header := strings.Join(m.headerLines(), "\n")
	for _, chip := range []string{"search: example", "prefix: a", "tag: dev", "sort: visits", "1 link"} {
		if !strings.Contains(header, chip) {
			t.Fatalf("header missing %q:\n%s", chip, header)
		}
	}

	// c clears filters but keeps sort and refreshes.
	cmd = press(m, "c")
	if cmd == nil {
		t.Fatal("c returned nil")
	}
	if m.filter.Search != "" || m.filter.Prefix != "" || m.filter.Tag != "" {
		t.Fatalf("filters not cleared: %+v", m.filter)
	}
	if m.filter.Sort != "visits" {
		t.Fatalf("sort changed by clear: %q", m.filter.Sort)
	}
	msg = runFirst(t, cmd).(linksLoadedMsg)
	if st.lastFilter.Search != "" || st.lastFilter.Prefix != "" || st.lastFilter.Tag != "" || st.lastFilter.Sort != "visits" {
		t.Fatalf("clear filter query = %+v", st.lastFilter)
	}
	pressMsg(m, msg)
	if len(m.links) != 4 {
		t.Fatalf("links after clear = %d", len(m.links))
	}
	// c with no active filters is a no-op.
	if cmd := press(m, "c"); cmd != nil {
		t.Fatal("c with no filters returned cmd")
	}

	// esc on list clears active filters.
	m.filter.Prefix = "a"
	cmd = press(m, "esc")
	if cmd == nil || m.filter.Prefix != "" {
		t.Fatalf("esc clear filters failed: cmd=%v prefix=%q", cmd, m.filter.Prefix)
	}
}

func TestSearchDebounceStaleAndCommitCancel(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	m := newTestModel(t, Deps{Store: st})
	loadModel(t, m, sampleLinks(), sampleTags())

	_ = press(m, "/")
	if m.overlay != overlayFilterInput || m.filterInput == nil || m.filterInput.kind != "search" {
		t.Fatalf("search input not open: overlay=%v input=%+v", m.overlay, m.filterInput)
	}
	press(m, "a")
	press(m, "l")
	if got := m.filterInput.input.Value(); got != "al" {
		t.Fatalf("search input = %q", got)
	}
	if m.filterInput.debounceID == 0 {
		t.Fatal("debounce ID not assigned")
	}
	if m.filter.Search != "" {
		t.Fatalf("search applied before debounce: %q", m.filter.Search)
	}
	header := strings.Join(m.headerLines(), "\n")
	if !strings.Contains(header, "search: al") {
		t.Fatalf("live chip missing:\n%s", header)
	}

	// Stale debounce generation is ignored.
	staleDebounce := m.filterInput.debounceID - 1
	if cmd := pressMsg(m, searchDebounceMsg{reqID: staleDebounce}); cmd != nil {
		t.Fatal("stale debounce returned cmd")
	}
	if m.filter.Search != "" {
		t.Fatal("stale debounce applied")
	}

	oldReq := m.linksReqID
	cmd := pressMsg(m, searchDebounceMsg{reqID: m.filterInput.debounceID})
	if cmd == nil {
		t.Fatal("debounce did not trigger query")
	}
	if m.filter.Search != "al" {
		t.Fatalf("search = %q", m.filter.Search)
	}
	msg := runFirst(t, cmd).(linksLoadedMsg)
	if st.lastFilter.Search != "al" {
		t.Fatalf("store search = %q", st.lastFilter.Search)
	}
	// Stale list response ignored.
	pressMsg(m, linksLoadedMsg{reqID: oldReq, links: []model.Link{sampleLinks()[2]}})
	if len(m.links) != 4 {
		t.Fatalf("stale response applied: %d links", len(m.links))
	}
	pressMsg(m, msg)
	if len(m.links) != 1 || m.links[0].ShortAlias != "alpha" {
		t.Fatalf("filtered result = %+v", m.links)
	}

	// esc clears search and closes input.
	cmd = press(m, "esc")
	if cmd == nil {
		t.Fatal("esc clear search returned nil")
	}
	if m.overlay != overlayNone || m.filter.Search != "" {
		t.Fatalf("esc search state overlay=%v search=%q", m.overlay, m.filter.Search)
	}
	msg = runFirst(t, cmd).(linksLoadedMsg)
	pressMsg(m, msg)
	if len(m.links) != 4 {
		t.Fatalf("after clear links = %d", len(m.links))
	}

	// Enter commits the current value even without debounce.
	press(m, "/")
	press(m, "b")
	press(m, "e")
	cmd = press(m, "enter")
	if m.overlay != overlayNone || m.filter.Search != "be" {
		t.Fatalf("enter commit overlay=%v search=%q", m.overlay, m.filter.Search)
	}
	if cmd == nil {
		t.Fatal("enter commit returned nil")
	}
	pressMsg(m, runFirst(t, cmd))
	if len(m.links) != 1 || m.links[0].ShortAlias != "beta" {
		t.Fatalf("enter filtered links = %+v", m.links)
	}

	// Ctrl+u clears input and debounces.
	press(m, "/")
	press(m, "x")
	cmd = press(m, "ctrl+u")
	if m.filterInput.input.Value() != "" {
		t.Fatalf("ctrl+u value = %q", m.filterInput.input.Value())
	}
	if cmd == nil {
		t.Fatal("ctrl+u returned nil")
	}
	pressMsg(m, searchDebounceMsg{reqID: m.filterInput.debounceID})
	if m.filter.Search != "" {
		t.Fatalf("ctrl+u did not clear search: %q", m.filter.Search)
	}
	// q types into the input instead of quitting.
	press(m, "q")
	if m.quitting || m.filterInput == nil || m.filterInput.input.Value() != "q" {
		t.Fatalf("q in input wrong: quitting=%v input=%+v", m.quitting, m.filterInput)
	}
	press(m, "esc")
}

func TestPrefixEscRestoresPreviousValue(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	m := newTestModel(t, Deps{Store: st})
	loadModel(t, m, sampleLinks(), sampleTags())
	m.filter.Prefix = "al"

	press(m, "p")
	if m.overlay != overlayFilterInput || m.filterInput.kind != "prefix" {
		t.Fatalf("prefix input not open: %+v", m.filterInput)
	}
	if m.filterInput.input.Value() != "al" {
		t.Fatalf("prefix prefilled = %q", m.filterInput.input.Value())
	}
	press(m, "p")
	if m.filterInput.input.Value() != "alp" {
		t.Fatalf("prefix typed = %q", m.filterInput.input.Value())
	}
	cmd := pressMsg(m, searchDebounceMsg{reqID: m.filterInput.debounceID})
	if cmd == nil || m.filter.Prefix != "alp" {
		t.Fatalf("prefix debounce filter=%q cmd=%v", m.filter.Prefix, cmd)
	}
	cmd = press(m, "esc")
	if cmd == nil {
		t.Fatal("prefix esc returned nil")
	}
	if m.overlay != overlayNone || m.filter.Prefix != "al" {
		t.Fatalf("prefix esc restore failed: overlay=%v prefix=%q", m.overlay, m.filter.Prefix)
	}
	msg := runFirst(t, cmd).(linksLoadedMsg)
	if st.lastFilter.Prefix != "al" {
		t.Fatalf("restored prefix query = %q", st.lastFilter.Prefix)
	}
	pressMsg(m, msg)
}

func TestSearchEscRestoresPreviousValue(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	m := newTestModel(t, Deps{Store: st})
	loadModel(t, m, sampleLinks(), sampleTags())
	m.filter.Search = "al"

	press(m, "/")
	press(m, "p")
	cmd := pressMsg(m, searchDebounceMsg{reqID: m.filterInput.debounceID})
	if cmd == nil || m.filter.Search != "alp" {
		t.Fatalf("search debounce filter=%q cmd=%v", m.filter.Search, cmd)
	}
	cmd = press(m, "esc")
	if cmd == nil {
		t.Fatal("search esc returned nil")
	}
	if m.overlay != overlayNone || m.filter.Search != "al" {
		t.Fatalf("search esc restore failed: overlay=%v search=%q", m.overlay, m.filter.Search)
	}
	pressMsg(m, runFirst(t, cmd))
}

func TestTagPickerFlow(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	m := newTestModel(t, Deps{Store: st})
	loadModel(t, m, sampleLinks(), sampleTags())

	press(m, "f")
	if m.overlay != overlayTagPicker || m.tagPicker == nil {
		t.Fatal("tag picker not open")
	}
	press(m, "j")
	if m.tagPicker.index != 1 {
		t.Fatalf("index = %d", m.tagPicker.index)
	}
	press(m, "down")
	if m.tagPicker.index != 2 {
		t.Fatalf("index after down = %d", m.tagPicker.index)
	}
	press(m, "pgdown")
	if m.tagPicker.index != len(m.tags)+1 {
		t.Fatalf("index after pgdown = %d", m.tagPicker.index)
	}
	press(m, "pgup")
	if m.tagPicker.index != 0 {
		t.Fatalf("index after pgup = %d", m.tagPicker.index)
	}
	press(m, "g") // unbound key is ignored
	press(m, "home")
	press(m, "G")
	press(m, "end")
	press(m, "j")
	press(m, "j")
	press(m, "j")
	press(m, "j")
	press(m, "j") // clamp at All+Untagged+len(tags)
	if m.tagPicker.index != len(m.tags)+1 {
		t.Fatalf("index clamp = %d", m.tagPicker.index)
	}
	// Move to All, then down to the first real tag.
	for i := 0; i < len(m.tags)+1; i++ {
		press(m, "k")
	}
	if m.tagPicker.index != 0 {
		t.Fatalf("index at top = %d", m.tagPicker.index)
	}
	press(m, "j")
	press(m, "j")
	cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("tag select returned nil")
	}
	if m.overlay != overlayNone || m.filter.Tag != m.tags[0].Tag || m.filter.Untagged {
		t.Fatalf("tag select overlay=%v tag=%q untagged=%v", m.overlay, m.filter.Tag, m.filter.Untagged)
	}
	msg := runFirst(t, cmd).(linksLoadedMsg)
	if st.lastFilter.Tag != m.tags[0].Tag || st.lastFilter.Untagged {
		t.Fatalf("store tag filter = %+v", st.lastFilter)
	}
	pressMsg(m, msg)

	// Reopening selects the active tag; selecting All clears it.
	press(m, "f")
	if m.tagPicker.index != 2 {
		t.Fatalf("picker did not pre-select active tag: %d", m.tagPicker.index)
	}
	press(m, "k")
	press(m, "k")
	cmd = press(m, "enter")
	if m.filter.Tag != "" || m.filter.Untagged || cmd == nil {
		t.Fatalf("All did not clear: tag=%q untagged=%v cmd=%v", m.filter.Tag, m.filter.Untagged, cmd)
	}
	pressMsg(m, runFirst(t, cmd))

	// Untagged selects links with no tags.
	press(m, "f")
	press(m, "j")
	cmd = press(m, "enter")
	if !m.filter.Untagged || m.filter.Tag != "" || cmd == nil {
		t.Fatalf("Untagged not selected: filter=%+v cmd=%v", m.filter, cmd)
	}
	msg = runFirst(t, cmd).(linksLoadedMsg)
	if !st.lastFilter.Untagged || st.lastFilter.Tag != "" {
		t.Fatalf("store untagged filter = %+v", st.lastFilter)
	}
	pressMsg(m, msg)
	if len(m.links) != 1 || m.links[0].ShortAlias != "gamma" {
		t.Fatalf("untagged links = %+v", m.links)
	}

	// Esc and q cancel without changing filter.
	m.filter.Tag = "dev"
	m.filter.Untagged = false
	press(m, "f")
	press(m, "j")
	if cmd := press(m, "esc"); cmd != nil {
		t.Fatal("esc picker returned cmd")
	}
	if m.overlay != overlayNone || m.filter.Tag != "dev" {
		t.Fatalf("picker esc changed state: overlay=%v tag=%q", m.overlay, m.filter.Tag)
	}
	press(m, "f")
	if cmd := press(m, "q"); cmd != nil {
		t.Fatal("q picker returned cmd")
	}
	if m.overlay != overlayNone {
		t.Fatal("q did not close picker")
	}
}

func TestViewsSidebarFlow(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	m := newTestModel(t, Deps{Store: st, InitialWidth: 120, InitialHeight: 40})
	loadModel(t, m, sampleLinks(), sampleTags())

	if !m.viewsSidebarVisible() {
		t.Fatal("Views sidebar should be visible at 120 columns")
	}
	view := m.render()
	for _, want := range []string{"VIEWS", "> All", "Untagged", "dev", "(4)", "(1)", "(2)"} {
		if !strings.Contains(view, want) {
			t.Fatalf("sidebar missing %q:\n%s", want, view)
		}
	}

	// f focuses the sidebar on wide terminals instead of opening the overlay.
	press(m, "f")
	if !m.viewFocus || m.overlay != overlayNone {
		t.Fatalf("f focus=%v overlay=%v", m.viewFocus, m.overlay)
	}

	// Moving the Views selection applies the filter immediately.
	cmd := press(m, "j")
	if !m.filter.Untagged || m.filter.Tag != "" || cmd == nil {
		t.Fatalf("Untagged selection: filter=%+v cmd=%v", m.filter, cmd)
	}
	msg := runFirst(t, cmd).(linksLoadedMsg)
	if !st.lastFilter.Untagged || st.lastFilter.Tag != "" {
		t.Fatalf("store filter = %+v", st.lastFilter)
	}
	pressMsg(m, msg)
	if len(m.links) != 1 || m.links[0].ShortAlias != "gamma" {
		t.Fatalf("untagged links = %+v", m.links)
	}
	view = m.render()
	for _, tag := range m.tags {
		if !strings.Contains(view, tag.Tag) {
			t.Fatalf("sidebar lost tag view %q after selecting Untagged:\n%s", tag.Tag, view)
		}
	}
	if !strings.Contains(view, "> Untagged") {
		t.Fatalf("sidebar did not mark Untagged active:\n%s", view)
	}

	cmd = press(m, "j")
	if m.filter.Untagged || m.filter.Tag != "dev" || cmd == nil {
		t.Fatalf("tag selection: filter=%+v cmd=%v", m.filter, cmd)
	}
	pressMsg(m, runFirst(t, cmd))
	if len(m.links) != 2 || m.links[0].ShortAlias != "alpha" || m.links[1].ShortAlias != "delta" {
		t.Fatalf("dev links = %+v", m.links)
	}

	// Enter returns focus to the bookmark list while keeping the view.
	press(m, "enter")
	if m.viewFocus || m.filter.Tag != "dev" {
		t.Fatalf("enter focus=%v tag=%q", m.viewFocus, m.filter.Tag)
	}

	// h focuses the sidebar again, g jumps to All and clears the view.
	press(m, "h")
	if !m.viewFocus {
		t.Fatal("h did not focus sidebar")
	}
	cmd = press(m, "g")
	if cmd == nil || m.filter.Tag != "" || m.filter.Untagged {
		t.Fatalf("g did not select All: filter=%+v cmd=%v", m.filter, cmd)
	}
	pressMsg(m, runFirst(t, cmd))
	if len(m.links) != 4 {
		t.Fatalf("All links = %d", len(m.links))
	}
	// l returns focus to the list.
	press(m, "l")
	if m.viewFocus {
		t.Fatal("l did not return focus to list")
	}

	// G jumps to the last tag view; c clears the view back to All.
	press(m, "f")
	cmd = press(m, "G")
	if cmd == nil || m.filter.Tag != m.tags[len(m.tags)-1].Tag {
		t.Fatalf("G selection: filter=%+v cmd=%v", m.filter, cmd)
	}
	pressMsg(m, runFirst(t, cmd))
	cmd = press(m, "l")
	if cmd != nil {
		t.Fatal("l on list returned cmd")
	}
	cmd = press(m, "c")
	if cmd == nil || m.filter.Tag != "" || m.filter.Untagged {
		t.Fatalf("c did not clear view: filter=%+v cmd=%v", m.filter, cmd)
	}
	pressMsg(m, runFirst(t, cmd))

	// Resizing to a narrow terminal hides the sidebar and restores f picker.
	pressMsg(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if m.viewsSidebarVisible() || m.viewFocus {
		t.Fatalf("narrow resize: visible=%v focus=%v", m.viewsSidebarVisible(), m.viewFocus)
	}
	press(m, "f")
	if m.overlay != overlayTagPicker {
		t.Fatalf("narrow f overlay = %v, want tag picker", m.overlay)
	}
	press(m, "esc")
}

func TestDetailNavigationAndBack(t *testing.T) {
	t.Parallel()

	m := newTestModel(t, Deps{})
	loadModel(t, m, sampleLinks(), sampleTags())

	press(m, "enter")
	if m.screen != screenDetail {
		t.Fatal("enter did not open detail")
	}
	got := m.render()
	for _, want := range []string{"alpha", "dev,go", "https://alpha.example.com/docs", "Visits:", "Inserted:", "Updated:"} {
		if !strings.Contains(got, want) {
			t.Fatalf("detail missing %q:\n%s", want, got)
		}
	}
	press(m, "j")
	if m.selected != 1 || !strings.Contains(m.render(), "beta") {
		t.Fatalf("detail j did not move: selected=%d\n%s", m.selected, m.render())
	}
	press(m, "k")
	if m.selected != 0 {
		t.Fatalf("detail k selected=%d", m.selected)
	}
	press(m, "j")
	press(m, "esc")
	if m.screen != screenList || m.selected != 1 {
		t.Fatalf("esc back lost selection: screen=%v selected=%d", m.screen, m.selected)
	}
	press(m, "enter")
	press(m, "h")
	if m.screen != screenList || m.selected != 1 {
		t.Fatal("h back failed")
	}
	press(m, "enter")
	press(m, "left")
	if m.screen != screenList || m.selected != 1 {
		t.Fatal("left back failed")
	}
	press(m, "enter")
	press(m, "backspace")
	if m.screen != screenList || m.selected != 1 {
		t.Fatal("backspace back failed")
	}

	// Edit from detail returns to detail on cancel.
	press(m, "enter")
	press(m, "e")
	if m.overlay != overlayForm || m.form == nil || m.form.returnScreen != screenDetail {
		t.Fatalf("detail edit form wrong: overlay=%v form=%+v", m.overlay, m.form)
	}
	press(m, "esc")
	if m.overlay != overlayNone || m.screen != screenDetail {
		t.Fatalf("detail edit cancel: overlay=%v screen=%v", m.overlay, m.screen)
	}

	// Empty detail shows placeholder.
	m.links = nil
	m.selected = 0
	if got := m.render(); !strings.Contains(got, "No bookmark selected.") {
		t.Fatalf("empty detail wrong:\n%s", got)
	}
}

func TestHelpOverlayToggleAndContexts(t *testing.T) {
	t.Parallel()

	m := newTestModel(t, Deps{})
	loadModel(t, m, sampleLinks(), sampleTags())
	press(m, "?")
	if m.overlay != overlayHelp {
		t.Fatal("? did not open help")
	}
	fullHelp := m.helpContent(120)
	for _, want := range []string{"Global", "List", "Detail", "Forms", "Modals", "Sync/Purge", "Import/Export", "Backup/Export", "Toggle help overlay"} {
		if !strings.Contains(fullHelp, want) {
			t.Fatalf("help content missing %q:\n%s", want, fullHelp)
		}
	}
	got := m.render()
	if !strings.Contains(got, "Global") || !strings.Contains(got, "Toggle help overlay") {
		t.Fatalf("help view wrong:\n%s", got)
	}
	press(m, "pgdown")
	press(m, "j")
	press(m, "k")
	press(m, "pgup")
	press(m, "g")
	press(m, "G")
	press(m, "?")
	if m.overlay != overlayNone {
		t.Fatalf("? did not close help: %v", m.overlay)
	}

	// Help from detail returns to detail.
	press(m, "enter")
	press(m, "?")
	if m.overlay != overlayHelp {
		t.Fatal("help from detail not open")
	}
	press(m, "esc")
	if m.overlay != overlayNone || m.screen != screenDetail {
		t.Fatalf("help close restored overlay=%v screen=%v", m.overlay, m.screen)
	}

	// Help from another overlay restores that overlay.
	m.screen = screenList
	m.openSyncModal()
	m.overlay = overlaySync
	press(m, "?")
	if m.overlay != overlayHelp {
		t.Fatal("help from sync not open")
	}
	press(m, "q")
	if m.overlay != overlaySync {
		t.Fatalf("help q restored overlay=%v", m.overlay)
	}
}

func TestTooSmallResizeQuitAndContextSemantics(t *testing.T) {
	t.Parallel()

	m := newTestModel(t, Deps{InitialWidth: 40, InitialHeight: 10})
	loadModel(t, m, sampleLinks(), sampleTags())
	if !m.tooSmall() {
		t.Fatal("40x10 should be too small")
	}
	got := m.render()
	if !strings.Contains(got, "Terminal too small (need at least 50x10)") {
		t.Fatalf("too small view wrong:\n%s", got)
	}
	lines := strings.Split(got, "\n")
	if len(lines) != 10 {
		t.Fatalf("too small lines = %d", len(lines))
	}
	press(m, "j")
	if m.selected != 0 {
		t.Fatal("navigation should be ignored while too small")
	}
	if cmd := press(m, "q"); cmd != nil || m.quitting {
		t.Fatal("q should be ignored while too small")
	}
	pressMsg(m, tea.WindowSizeMsg{Width: 50, Height: 10})
	if m.tooSmall() {
		t.Fatal("50x10 should not be too small")
	}
	got = m.render()
	if strings.Contains(got, "Terminal too small") {
		t.Fatal("resize did not clear too-small view")
	}
	pressMsg(m, tea.WindowSizeMsg{Width: 49, Height: 10})
	if !m.tooSmall() {
		t.Fatal("49x10 should be too small")
	}
	pressMsg(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if m.tooSmall() {
		t.Fatal("80x24 should not be too small")
	}
	lines = strings.Split(m.render(), "\n")
	if len(lines) != 24 {
		t.Fatalf("render lines = %d, want 24", len(lines))
	}
	for i, line := range lines {
		if w := displayWidth(line); w != 80 {
			t.Fatalf("line %d width = %d, want 80: %q", i, w, line)
		}
	}

	// ctrl+c quits from anywhere and cancels root context.
	press(m, "ctrl+c")
	if !m.quitting || m.ctx.Err() == nil {
		t.Fatalf("ctrl+c did not quit/cancel: quitting=%v ctx=%v", m.quitting, m.ctx.Err())
	}
}

func TestQuitKeysByContext(t *testing.T) {
	t.Parallel()

	t.Run("q list quits", func(t *testing.T) {
		m := newTestModel(t, Deps{})
		loadModel(t, m, sampleLinks(), sampleTags())
		cmd := press(m, "q")
		if cmd == nil || !m.quitting || m.ctx.Err() == nil {
			t.Fatalf("q list: cmd=%v quitting=%v ctx=%v", cmd, m.quitting, m.ctx.Err())
		}
	})
	t.Run("q detail quits", func(t *testing.T) {
		m := newTestModel(t, Deps{})
		loadModel(t, m, sampleLinks(), sampleTags())
		press(m, "enter")
		cmd := press(m, "q")
		if cmd == nil || !m.quitting {
			t.Fatal("q detail did not quit")
		}
	})
	t.Run("q confirm cancels", func(t *testing.T) {
		m := newTestModel(t, Deps{})
		loadModel(t, m, sampleLinks(), sampleTags())
		press(m, "d")
		if m.overlay != overlayConfirmDelete {
			t.Fatal("delete confirm not open")
		}
		press(m, "q")
		if m.overlay != overlayNone || m.quitting {
			t.Fatalf("q confirm overlay=%v quitting=%v", m.overlay, m.quitting)
		}
	})
	t.Run("q form types", func(t *testing.T) {
		m := newTestModel(t, Deps{})
		loadModel(t, m, sampleLinks(), sampleTags())
		press(m, "a")
		press(m, "q")
		if m.quitting || m.form == nil || m.form.inputs[0].Value() != "q" {
			t.Fatalf("q form quitting=%v value=%q", m.quitting, m.form.inputs[0].Value())
		}
		press(m, "?")
		if m.overlay != overlayForm || m.form.inputs[0].Value() != "q?" {
			t.Fatalf("? typed in form wrong: overlay=%v value=%q", m.overlay, m.form.inputs[0].Value())
		}
	})
	t.Run("q sync finished closes", func(t *testing.T) {
		m := newTestModel(t, Deps{})
		loadModel(t, m, sampleLinks(), sampleTags())
		m.openSyncModal()
		press(m, "q")
		if m.overlay != overlayNone {
			t.Fatalf("q sync did not close: %v", m.overlay)
		}
	})
	t.Run("ctrl+c form cancels and quits", func(t *testing.T) {
		m := newTestModel(t, Deps{})
		loadModel(t, m, sampleLinks(), sampleTags())
		press(m, "a")
		cmd := press(m, "ctrl+c")
		if cmd == nil || !m.quitting || m.ctx.Err() == nil {
			t.Fatal("ctrl+c form did not quit")
		}
	})
}

func TestToastExpiryAndErrorBannerPersistence(t *testing.T) {
	t.Parallel()

	m := newTestModel(t, Deps{})
	loadModel(t, m, sampleLinks(), sampleTags())

	cmd := m.showToast("first toast")
	if cmd == nil || m.toast != "first toast" || m.toastReqID == 0 {
		t.Fatalf("showToast state: cmd=%v toast=%q id=%d", cmd, m.toast, m.toastReqID)
	}
	firstID := m.toastReqID
	m.showToastWithHint("second", "hint")
	secondID := m.toastReqID
	if secondID == firstID {
		t.Fatal("toast request ID not advanced")
	}
	pressMsg(m, toastExpiredMsg{reqID: firstID})
	if m.toast != "second" || m.toastHint != "hint" {
		t.Fatalf("stale toast expiry cleared newer toast: %q %q", m.toast, m.toastHint)
	}
	pressMsg(m, toastExpiredMsg{reqID: secondID})
	if m.toast != "" || m.toastHint != "" {
		t.Fatalf("matching expiry did not clear: %q %q", m.toast, m.toastHint)
	}
	m.showToastWith("warn", "", true)
	if !m.toastWarn {
		t.Fatal("warning toast flag not set")
	}
	got := m.render()
	if !strings.Contains(got, "warn") {
		t.Fatalf("toast not rendered:\n%s", got)
	}

	m.setErrorBanner("open", "Failed to open link: nope")
	pressMsg(m, tea.KeyPressMsg{Code: tea.KeyEnter}) // unrelated key keeps banner
	if m.errorBanner == "" {
		t.Fatal("banner dismissed by unrelated key")
	}
	press(m, "esc")
	if m.errorBanner != "" {
		t.Fatal("esc did not dismiss error banner")
	}
}

func TestListColumnsBalanceWideLayouts(t *testing.T) {
	t.Parallel()

	prevAlias := 0
	prevTags := 0
	for _, w := range []int{80, 100, 120, 160, 210} {
		cols := computeListColumns(w)
		if !cols.showURL || !cols.showTags {
			t.Fatalf("width %d: expected URL and TAGS columns: %+v", w, cols)
		}
		if cols.aliasW < 18 || cols.tagsW < 20 {
			t.Fatalf("width %d: columns below minimums: %+v", w, cols)
		}
		if cols.aliasW < prevAlias || cols.tagsW < prevTags {
			t.Fatalf("width %d: columns shrank: alias=%d tags=%d", w, cols.aliasW, cols.tagsW)
		}
		prevAlias, prevTags = cols.aliasW, cols.tagsW
		total := 2 + cols.aliasW + 1 + cols.urlW + 1 + cols.tagsW + 1 + cols.visitsW
		if total != w {
			t.Fatalf("width %d: total column width = %d: %+v", w, total, cols)
		}
		dataW := w - 2 - cols.visitsW - 3
		if cols.urlW > dataW/2+1 {
			t.Fatalf("width %d: URL column too wide (%d of %d): %+v", w, cols.urlW, dataW, cols)
		}
	}
}

func TestNarrowWideLayoutAndUnicode(t *testing.T) {
	t.Parallel()

	links := sampleLinks()
	links = append(links, makeLink(5, strings.Repeat("longalias", 5), "https://example.com/"+strings.Repeat("path/", 20), "tag-1,tag-2", 42))

	for _, size := range []struct{ w, h int }{{120, 40}, {80, 24}, {60, 20}, {50, 10}} {
		m := newTestModel(t, Deps{InitialWidth: size.w, InitialHeight: size.h})
		loadModel(t, m, links, sampleTags())
		m.selected = 4
		got := m.render()
		lines := strings.Split(got, "\n")
		if len(lines) != size.h {
			t.Fatalf("%dx%d lines = %d", size.w, size.h, len(lines))
		}
		for i, line := range lines {
			if w := displayWidth(line); w != size.w {
				t.Fatalf("%dx%d line %d width = %d: %q", size.w, size.h, i, w, line)
			}
		}
		if size.w >= 80 {
			if !strings.Contains(lines[2], "TAGS") {
				t.Fatalf("%dx%d should show TAGS header: %q", size.w, size.h, lines[2])
			}
		} else {
			if strings.Contains(lines[2], "TAGS") {
				t.Fatalf("%dx%d should hide TAGS header: %q", size.w, size.h, lines[2])
			}
		}
		if size.w >= 60 {
			if !strings.Contains(lines[2], "URL") {
				t.Fatalf("%dx%d should show URL header: %q", size.w, size.h, lines[2])
			}
		} else if strings.Contains(lines[2], "URL") {
			t.Fatalf("%dx%d should hide URL header: %q", size.w, size.h, lines[2])
		}
		if size.w >= 80 {
			// The unicode row is rendered without wrapping and is truncated safely.
			for _, line := range lines[2 : 2+len(links)] {
				if strings.Contains(line, "\n") {
					t.Fatal("row wrapped")
				}
			}
		}
	}
}

func TestTUIDoesNotImportCLI(t *testing.T) {
	t.Parallel()

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		content, err := os.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(content), "internal/cli") {
			t.Errorf("%s imports internal/cli", entry.Name())
		}
	}
}

func TestRunTTYGuardAndCleanup(t *testing.T) {
	t.Parallel()

	closeCalls := 0
	deps := Deps{
		Store: newFakeStore(),
		IsTTY: func() bool { return false },
		Close: func() error { closeCalls++; return nil },
	}
	err := Run(context.Background(), deps)
	if err == nil || !strings.Contains(err.Error(), "requires an interactive terminal") {
		t.Fatalf("Run non-TTY error = %v", err)
	}
	if closeCalls != 1 {
		t.Fatalf("close calls on TTY rejection = %d, want 1", closeCalls)
	}

	// A cancelled context exits the program promptly and still closes deps.
	closeCalls = 0
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	deps = Deps{
		Store:         newFakeStore(),
		Input:         strings.NewReader(""),
		Output:        &bytes.Buffer{},
		InitialWidth:  80,
		InitialHeight: 24,
		NoColor:       true,
		Close:         func() error { closeCalls++; return nil },
	}
	done := make(chan error, 1)
	go func() { done <- Run(ctx, deps) }()
	select {
	case err := <-done:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error after cancellation = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after context cancellation")
	}
	if closeCalls != 1 {
		t.Fatalf("close calls = %d, want 1", closeCalls)
	}
}

func TestDefaultModelHasStoreTagsAndErrors(t *testing.T) {
	t.Parallel()

	st := newFakeStore()
	m := newTestModel(t, Deps{Store: st})
	loadModel(t, m, sampleLinks(), sampleTags())
	// Verify fake filter semantics used by tests match store expectations.
	st.mu.Lock()
	st.tagsSet = false
	st.mu.Unlock()
	cmd := m.loadTagsCmd()
	msg := runFirst(t, cmd).(tagsLoadedMsg)
	if msg.err != nil || len(msg.tags) == 0 {
		t.Fatalf("derived tags = %+v err=%v", msg.tags, msg.err)
	}
	pressMsg(m, msg)
	if len(m.tags) == 0 {
		t.Fatal("derived tags not stored")
	}

	// Configured errors are returned from list and tags commands.
	st.setError("list", errs.ErrNotFound)
	msgLinks := runFirst(t, m.loadLinksCmd("", 0)).(linksLoadedMsg)
	if !errors.Is(msgLinks.err, errs.ErrNotFound) {
		t.Fatalf("list error = %v", msgLinks.err)
	}
	st.setError("tags", errors.New("tags boom"))
	msgTags := runFirst(t, m.loadTagsCmd()).(tagsLoadedMsg)
	if msgTags.err == nil {
		t.Fatal("expected tags error")
	}
	_ = store.Filter{}
}

func TestUnicodeTruncationAndWrapping(t *testing.T) {
	t.Parallel()

	if got := truncateDisplay("日本語日本語", 7); displayWidth(got) > 7 || !strings.HasSuffix(got, "...") {
		t.Fatalf("truncateDisplay wide = %q (width %d)", got, displayWidth(got))
	}
	if got := truncateDisplay("🚀🚀🚀🚀", 5); displayWidth(got) > 5 {
		t.Fatalf("truncateDisplay emoji = %q (width %d)", got, displayWidth(got))
	}
	for _, w := range []int{50, 60, 80, 120} {
		line := listRowLine(w, makeLink(9, "日本語alias", "https://example.com/日本語/🚀/"+strings.Repeat("x", 80), "dev,日本語,🚀", 123), true)
		if got := displayWidth(line); got != w {
			t.Fatalf("listRowLine width %d = %d: %q", w, got, line)
		}
	}

	m := newTestModel(t, Deps{InitialWidth: 50, InitialHeight: 12})
	loadModel(t, m, []model.Link{
		makeLink(1, "wide", "https://example.com/日本語/🚀/"+strings.Repeat("path/", 12), "日本語,🚀,dev", 9),
	}, sampleTags())
	press(m, "enter")
	lines := strings.Split(m.render(), "\n")
	if len(lines) != 12 {
		t.Fatalf("detail lines = %d", len(lines))
	}
	for i, line := range lines {
		if w := displayWidth(line); w != 50 {
			t.Fatalf("detail line %d width = %d: %q", i, w, line)
		}
	}
	if got := m.render(); !strings.Contains(got, "日本語") {
		t.Fatalf("detail lost unicode content:\n%s", got)
	}
}

func TestColorModeRendersExactWidths(t *testing.T) {
	t.Parallel()

	m := newTestModel(t, Deps{InitialWidth: 80, InitialHeight: 24})
	m.theme = newTheme(false)
	loadModel(t, m, sampleLinks(), sampleTags())

	check := func(name string) {
		t.Helper()
		got := m.render()
		if !strings.Contains(got, "\x1b[") {
			t.Fatalf("%s: color mode view has no ANSI styling", name)
		}
		lines := strings.Split(got, "\n")
		if len(lines) != 24 {
			t.Fatalf("%s: lines = %d, want 24", name, len(lines))
		}
		for i, line := range lines {
			if w := displayWidth(line); w != 80 {
				t.Fatalf("%s: line %d width = %d, want 80: %q", name, i, w, line)
			}
		}
	}

	check("list")
	press(m, "enter")
	check("detail")
	press(m, "esc")
	press(m, "a")
	check("add form")
	press(m, "esc")
	press(m, "d")
	check("delete confirm")
	press(m, "esc")
	press(m, "f")
	check("tag picker")
	press(m, "esc")
	press(m, "/")
	check("search")
	press(m, "esc")
	press(m, "S")
	check("sync")
	press(m, "esc")
	press(m, "P")
	check("purge")
	press(m, "esc")
	press(m, "b")
	check("backup")
	press(m, "esc")
	press(m, "x")
	check("export")
	press(m, "esc")
	press(m, "i")
	check("import")
	press(m, "esc")
	press(m, "?")
	check("help")
}

func TestNoColorValue(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"", false},
		{"0", true},
		{"1", true},
		{" true ", true},
	} {
		if got := noColorValue(tc.value); got != tc.want {
			t.Errorf("noColorValue(%q) = %v, want %v", tc.value, got, tc.want)
		}
	}
}
