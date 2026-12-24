package tui

import (
	"charm.land/bubbles/v2/spinner"

	"github.com/fazaimron27/bmark-tui/internal/backup"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/purge"
	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/sync"
	"github.com/fazaimron27/bmark-tui/internal/turso"
	"github.com/fazaimron27/bmark-tui/internal/update"
)

// Async messages all carry a request/run ID so late results from superseded
// actions or closed modals are ignored by Update.

type linksLoadedMsg struct {
	reqID uint64
	links []model.Link
	err   error
}

type tagsLoadedMsg struct {
	reqID  uint64
	tags   []store.TagCount
	counts store.ViewCounts
	err    error
}

type searchDebounceMsg struct {
	reqID uint64
}

type saveResultMsg struct {
	reqID    uint64
	oldAlias string
	link     model.Link
	err      error
}

type deleteResultMsg struct {
	reqID uint64
	link  *model.Link
	force bool
	alias string
	err   error
}

type openFinishedMsg struct {
	reqID        uint64
	link         model.Link
	incognito    bool
	updated      model.Link
	incremented  bool
	incrementErr error
	err          error
}

type copyFinishedMsg struct {
	reqID uint64
	err   error
}

type syncProgressMsg struct {
	runID uint64
	line  string
}

type syncDoneMsg struct {
	runID  uint64
	result sync.Result
	err    error
}

type purgeProgressMsg struct {
	runID uint64
	line  string
}

type purgeDoneMsg struct {
	runID  uint64
	result purge.Result
	err    error
}

type importPreviewMsg struct {
	reqID  uint64
	result backup.ImportResult
	err    error
}

type importDoneMsg struct {
	reqID  uint64
	result backup.ImportResult
	err    error
}

type exportKind int

const (
	exportBackup exportKind = iota
	exportFile
)

type exportDoneMsg struct {
	reqID uint64
	count int
	path  string
	kind  exportKind
	err   error
}

type upgradeCheckedMsg struct {
	reqID  uint64
	result update.CheckResult
	err    error
}

type upgradeProgressMsg struct {
	runID uint64
	line  string
}

type upgradeDoneMsg struct {
	runID  uint64
	result update.Result
	err    error
}

type toastExpiredMsg struct {
	reqID uint64
}

type configResolvedMsg struct {
	reqID uint64
	cfg   turso.Config
	err   error
}

type tombstonesLoadedMsg struct {
	reqID uint64
	count int
	err   error
}

type spinnerTickMsg = spinner.TickMsg
