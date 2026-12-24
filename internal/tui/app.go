package tui

import (
	"context"
	"strings"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/errtext"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/store"
)

type screen int

const (
	screenList screen = iota
	screenDetail
)

type overlay int

const (
	overlayNone overlay = iota
	overlayHelp
	overlayForm
	overlayConfirmDelete
	overlayFilterInput
	overlayTagPicker
	overlaySync
	overlayPurge
	overlayBackup
	overlayExport
	overlayImport
	overlayUpgrade
)

// Model is the Bubble Tea application model.
type Model struct {
	ctx    context.Context
	cancel context.CancelFunc
	deps   Deps
	theme  theme

	width  int
	height int

	screen            screen
	overlay           overlay
	helpReturnOverlay overlay
	helpViewport      viewport.Model

	links       []model.Link
	tags        []store.TagCount
	viewCounts  store.ViewCounts
	viewFocus   bool
	viewOffset  int
	selected    int
	listOffset  int
	filter      store.Filter
	loadingList bool
	loadingTags bool
	listLoaded  bool
	linksReqID  uint64
	tagsReqID   uint64
	reqSeq      uint64

	pendingSelectAlias string
	pendingSelectIndex int

	// pendingRestartVersion is the release version installed in place during
	// this TUI session. The running process still executes the old binary, so
	// subsequent update checks compare against the version now on disk.
	pendingRestartVersion string

	errorBanner string
	bannerKind  string
	toast       string
	toastHint   string
	toastReqID  uint64
	toastWarn   bool

	spinner spinner.Model

	form         *formState
	confirm      *confirmState
	filterInput  *filterInputState
	tagPicker    *tagPickerState
	syncModal    *syncModalState
	purgeModal   *purgeModalState
	backupModal  *backupModalState
	exportModal  *exportModalState
	importModal  *importModalState
	upgradeModal *upgradeModalState

	opening   bool
	openReqID uint64
	copying   bool
	copyReqID uint64

	quitting bool
}

func newModel(ctx context.Context, deps Deps) *Model {
	if ctx == nil {
		ctx = context.Background()
	}
	rootCtx, cancel := context.WithCancel(ctx)
	deps = deps.withDefaults()

	width := deps.InitialWidth
	if width <= 0 {
		width = 80
	}
	height := deps.InitialHeight
	if height <= 0 {
		height = 24
	}

	m := &Model{
		ctx:          rootCtx,
		cancel:       cancel,
		deps:         deps,
		theme:        newTheme(deps.NoColor),
		width:        width,
		height:       height,
		filter:       store.Filter{Sort: "alias"},
		spinner:      spinner.New(spinner.WithSpinner(spinner.Line)),
		helpViewport: newViewport(width, 10),
	}
	return m
}

// Init starts the initial async links/tags load.
func (m *Model) Init() tea.Cmd {
	if m.deps.Store == nil {
		return nil
	}
	return m.refreshAllCmd("", 0)
}

// Update implements tea.Model; all state transitions happen here.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.update(msg)
	return m, cmd
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		if !m.viewsSidebarVisible() {
			m.viewFocus = false
		}
		m.resizeViewports()
		return nil
	case spinnerTickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		if m.anyLoading() {
			return cmd
		}
		return nil
	case linksLoadedMsg:
		return m.handleLinksLoaded(msg)
	case tagsLoadedMsg:
		return m.handleTagsLoaded(msg)
	case saveResultMsg:
		return m.handleSaveResult(msg)
	case deleteResultMsg:
		return m.handleDeleteResult(msg)
	case openFinishedMsg:
		return m.handleOpenFinished(msg)
	case copyFinishedMsg:
		return m.handleCopyFinished(msg)
	case syncProgressMsg:
		return m.handleSyncProgress(msg)
	case syncDoneMsg:
		return m.handleSyncDone(msg)
	case purgeProgressMsg:
		return m.handlePurgeProgress(msg)
	case purgeDoneMsg:
		return m.handlePurgeDone(msg)
	case importPreviewMsg:
		return m.handleImportPreview(msg)
	case importDoneMsg:
		return m.handleImportDone(msg)
	case exportDoneMsg:
		return m.handleExportDone(msg)
	case toastExpiredMsg:
		if msg.reqID == m.toastReqID {
			m.toast = ""
			m.toastHint = ""
			m.toastWarn = false
		}
		return nil
	case searchDebounceMsg:
		return m.handleSearchDebounce(msg)
	case configResolvedMsg:
		m.handleConfigResolved(msg)
		return nil
	case tombstonesLoadedMsg:
		m.handleTombstonesLoaded(msg)
		return nil
	case upgradeCheckedMsg:
		return m.handleUpgradeChecked(msg)
	case upgradeProgressMsg:
		return m.handleUpgradeProgress(msg)
	case upgradeDoneMsg:
		return m.handleUpgradeDone(msg)
	}

	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		if isKey(keyMsg, "ctrl+c") {
			m.quit()
			return tea.Quit
		}
		if m.tooSmall() {
			return nil
		}
		if isKey(keyMsg, "?") && !m.inTextInput() {
			m.toggleHelp()
			return nil
		}
		return m.routeKey(keyMsg)
	}

	if _, ok := msg.(tea.PasteMsg); ok {
		return m.routePaste(msg)
	}
	return nil
}

func (m *Model) routePaste(msg tea.Msg) tea.Cmd {
	switch m.overlay {
	case overlayForm:
		return m.updateForm(msg)
	case overlayFilterInput:
		return m.updateFilterInput(msg)
	case overlayBackup:
		return m.updateBackupModal(msg)
	case overlayExport:
		return m.updateExportModal(msg)
	case overlayImport:
		return m.updateImportModal(msg)
	case overlayUpgrade:
		return m.updateUpgradeModal(msg)
	default:
		return nil
	}
}

func (m *Model) routeKey(msg tea.KeyPressMsg) tea.Cmd {
	switch m.overlay {
	case overlayHelp:
		return m.updateHelp(msg)
	case overlayForm:
		return m.updateForm(msg)
	case overlayConfirmDelete:
		return m.updateConfirmDelete(msg)
	case overlayFilterInput:
		return m.updateFilterInput(msg)
	case overlayTagPicker:
		return m.updateTagPicker(msg)
	case overlaySync:
		return m.updateSyncModal(msg)
	case overlayPurge:
		return m.updatePurgeModal(msg)
	case overlayBackup:
		return m.updateBackupModal(msg)
	case overlayExport:
		return m.updateExportModal(msg)
	case overlayImport:
		return m.updateImportModal(msg)
	case overlayUpgrade:
		return m.updateUpgradeModal(msg)
	default:
		return m.updateMain(msg)
	}
}

func (m *Model) inTextInput() bool {
	switch m.overlay {
	case overlayForm, overlayFilterInput, overlayBackup, overlayExport:
		return true
	case overlayImport:
		return m.importModal != nil && m.importModal.step == importStepInput
	default:
		return false
	}
}

func (m *Model) tooSmall() bool {
	return m.width < 50 || m.height < 10
}

func (m *Model) quit() {
	m.quitting = true
	if m.cancel != nil {
		m.cancel()
	}
}

func (m *Model) updateMain(msg tea.KeyPressMsg) tea.Cmd {
	if m.screen == screenDetail {
		return m.updateDetail(msg)
	}
	return m.updateList(msg)
}

func (m *Model) updateList(msg tea.KeyPressMsg) tea.Cmd {
	if m.viewsSidebarVisible() && m.viewFocus {
		return m.updateViewsSidebar(msg)
	}
	switch {
	case isKey(msg, "q"):
		m.quit()
		return tea.Quit
	case matchAction(msg, actionBack):
		if m.errorBanner != "" {
			m.clearErrorBanner()
			return nil
		}
		if m.clearFilters() {
			return m.reloadLinksPreservingSelection()
		}
		return nil
	case matchAction(msg, actionUp):
		m.moveSelection(-1)
		return nil
	case matchAction(msg, actionDown):
		m.moveSelection(1)
		return nil
	case matchAction(msg, actionFirst):
		m.moveSelectionTo(0)
		return nil
	case matchAction(msg, actionLast):
		m.moveSelectionTo(len(m.links) - 1)
		return nil
	case matchAction(msg, actionOpenDetail):
		if m.currentLink() != nil {
			m.viewFocus = false
			m.screen = screenDetail
		}
		return nil
	case matchAction(msg, actionOpen):
		return m.startOpen(false)
	case matchAction(msg, actionOpenIncognito):
		return m.startOpen(true)
	case matchAction(msg, actionCopy):
		return m.startCopy()
	case matchAction(msg, actionAdd):
		m.openAddForm()
		return nil
	case matchAction(msg, actionEdit):
		m.openEditForm()
		return nil
	case matchAction(msg, actionDelete):
		m.openDeleteConfirm()
		return nil
	case matchAction(msg, actionSearch):
		m.openFilterInput("search")
		return nil
	case matchAction(msg, actionPrefix):
		m.openFilterInput("prefix")
		return nil
	case matchAction(msg, actionFocusViews):
		if m.viewsSidebarVisible() {
			m.focusViewsSidebar()
		}
		return nil
	case matchAction(msg, actionTag):
		if m.viewsSidebarVisible() {
			m.focusViewsSidebar()
			return nil
		}
		m.openTagPicker()
		return nil
	case matchAction(msg, actionSort):
		m.cycleSort()
		return m.reloadLinksPreservingSelection()
	case matchAction(msg, actionClearFilters):
		if m.clearFilters() {
			return m.reloadLinksPreservingSelection()
		}
		return nil
	case matchAction(msg, actionRefresh):
		return m.refreshPreservingSelectionCmd()
	case matchAction(msg, actionSync):
		return m.openSyncModal()
	case matchAction(msg, actionPurge):
		return m.openPurgeModal()
	case matchAction(msg, actionBackup):
		m.openBackupModal()
		return nil
	case matchAction(msg, actionExport):
		m.openExportModal()
		return nil
	case matchAction(msg, actionImport):
		m.openImportModal()
		return nil
	case matchAction(msg, actionUpgrade):
		return m.openUpgradeModal()
	default:
		return nil
	}
}

func (m *Model) updateDetail(msg tea.KeyPressMsg) tea.Cmd {
	switch {
	case isKey(msg, "q"):
		m.quit()
		return tea.Quit
	case matchAction(msg, actionDetailBack):
		if isKey(msg, "esc") && m.errorBanner != "" {
			m.clearErrorBanner()
			return nil
		}
		m.screen = screenList
		return nil
	case matchAction(msg, actionUp):
		m.moveSelection(-1)
		return nil
	case matchAction(msg, actionDown):
		m.moveSelection(1)
		return nil
	case matchAction(msg, actionOpen):
		return m.startOpen(false)
	case matchAction(msg, actionOpenIncognito):
		return m.startOpen(true)
	case matchAction(msg, actionCopy):
		return m.startCopy()
	case matchAction(msg, actionEdit):
		m.openEditForm()
		return nil
	case matchAction(msg, actionDelete):
		m.openDeleteConfirm()
		return nil
	case matchAction(msg, actionUpgrade):
		return m.openUpgradeModal()
	default:
		return nil
	}
}

func (m *Model) currentLink() *model.Link {
	if m.selected < 0 || m.selected >= len(m.links) {
		return nil
	}
	return &m.links[m.selected]
}

func (m *Model) moveSelection(delta int) {
	if len(m.links) == 0 {
		m.selected = 0
		return
	}
	m.moveSelectionTo(m.selected + delta)
}

func (m *Model) moveSelectionTo(index int) {
	if len(m.links) == 0 {
		m.selected = 0
		return
	}
	if index < 0 {
		index = 0
	}
	if index >= len(m.links) {
		index = len(m.links) - 1
	}
	m.selected = index
}

func (m *Model) cycleSort() {
	switch m.filter.Sort {
	case "alias":
		m.filter.Sort = "visits"
	case "visits":
		m.filter.Sort = "recent"
	case "recent":
		m.filter.Sort = "created"
	default:
		m.filter.Sort = "alias"
	}
}

func (m *Model) hasActiveFilters() bool {
	return m.filter.Search != "" || m.filter.Prefix != "" || m.filter.Tag != "" || m.filter.Untagged
}

func (m *Model) clearFilters() bool {
	if !m.hasActiveFilters() {
		return false
	}
	m.filter.Search = ""
	m.filter.Prefix = ""
	m.filter.Tag = ""
	m.filter.Untagged = false
	if m.filterInput != nil {
		m.filterInput.input.SetValue("")
	}
	return true
}

func (m *Model) reloadLinksPreservingSelection() tea.Cmd {
	alias := ""
	if link := m.currentLink(); link != nil {
		alias = link.ShortAlias
	}
	return tea.Batch(m.loadLinksCmd(alias, m.selected), m.spinner.Tick)
}

func (m *Model) handleLinksLoaded(msg linksLoadedMsg) tea.Cmd {
	if msg.reqID != m.linksReqID {
		return nil
	}
	m.loadingList = false
	if msg.err != nil {
		m.setErrorBanner("list", errtext.ListError(msg.err))
		return nil
	}
	m.listLoaded = true
	links := msg.links
	if links == nil {
		links = []model.Link{}
	}
	m.links = links

	found := false
	if m.pendingSelectAlias != "" {
		for i, link := range m.links {
			if link.ShortAlias == m.pendingSelectAlias {
				m.selected = i
				found = true
				break
			}
		}
	}
	if !found {
		index := m.pendingSelectIndex
		if len(m.links) == 0 {
			index = 0
		} else if index < 0 {
			index = 0
		} else if index >= len(m.links) {
			index = len(m.links) - 1
		}
		m.selected = index
	}
	m.pendingSelectAlias = ""
	if m.screen == screenDetail && len(m.links) == 0 {
		m.screen = screenList
	}
	if m.bannerKind == "list" {
		m.clearErrorBanner()
	}
	return nil
}

func (m *Model) handleTagsLoaded(msg tagsLoadedMsg) tea.Cmd {
	if msg.reqID != m.tagsReqID {
		return nil
	}
	m.loadingTags = false
	if msg.err != nil {
		m.setErrorBanner("tags", errtext.TagsError(msg.err))
		return nil
	}
	m.tags = msg.tags
	m.viewCounts = msg.counts
	if m.bannerKind == "tags" {
		m.clearErrorBanner()
	}
	return nil
}

func (m *Model) startOpen(incognito bool) tea.Cmd {
	link := m.currentLink()
	if link == nil || m.opening {
		return nil
	}
	m.opening = true
	m.openReqID = m.nextReqID()
	reqID := m.openReqID
	selected := *link
	return tea.Batch(
		openLinkCmd(m.ctx, m.deps, reqID, selected, incognito),
		m.spinner.Tick,
	)
}

func (m *Model) handleOpenFinished(msg openFinishedMsg) tea.Cmd {
	if !m.opening || msg.reqID != m.openReqID {
		return nil
	}
	m.opening = false
	if msg.err != nil {
		m.clearToast()
		m.setErrorBanner("open", errtext.OpenError(msg.err))
		return nil
	}
	m.clearErrorBanner()
	if msg.incrementErr != nil {
		toastCmd := m.showToastWith(errtext.VisitIncrementWarning(msg.incrementErr), "", true)
		return tea.Batch(toastCmd, m.reloadLinksPreservingSelection())
	}
	if msg.incremented {
		m.replaceLinkInMemory(msg.updated, msg.link.ShortAlias)
	}
	toastCmd := m.showToast(errtext.OpenSuccess(msg.link.ShortAlias, msg.link.OriginalURL))
	return tea.Batch(toastCmd, m.reloadLinksPreservingSelection())
}

func (m *Model) startCopy() tea.Cmd {
	link := m.currentLink()
	if link == nil || m.copying {
		return nil
	}
	m.copying = true
	m.copyReqID = m.nextReqID()
	return tea.Batch(
		copyLinkCmd(m.ctx, m.deps.Clipboard, m.copyReqID, link.OriginalURL),
		m.spinner.Tick,
	)
}

func (m *Model) handleCopyFinished(msg copyFinishedMsg) tea.Cmd {
	if !m.copying || msg.reqID != m.copyReqID {
		return nil
	}
	m.copying = false
	if msg.err != nil {
		m.clearToast()
		m.setErrorBanner("copy", errtext.CopyError(msg.err))
		return nil
	}
	m.clearErrorBanner()
	return m.showToast(errtext.CopySuccess)
}

func (m *Model) setErrorBanner(kind, text string) {
	m.errorBanner = text
	m.bannerKind = kind
}

func (m *Model) clearErrorBanner() {
	m.errorBanner = ""
	m.bannerKind = ""
}

func (m *Model) clearToast() {
	m.toast = ""
	m.toastHint = ""
	m.toastWarn = false
	m.toastReqID = 0
}

func (m *Model) showToast(text string) tea.Cmd {
	return m.showToastWith(text, "", false)
}

func (m *Model) showToastWithHint(text, hint string) tea.Cmd {
	return m.showToastWith(text, hint, false)
}

func (m *Model) showToastWith(text, hint string, warning bool) tea.Cmd {
	m.toast = text
	m.toastHint = hint
	m.toastWarn = warning
	m.toastReqID = m.nextReqID()
	return toastExpireCmd(m.toastReqID)
}

func (m *Model) nextReqID() uint64 {
	m.reqSeq++
	return m.reqSeq
}

func (m *Model) anyLoading() bool {
	return m.loadingList || m.loadingTags || m.opening || m.copying ||
		(m.form != nil && m.form.submitting) ||
		(m.confirm != nil && m.confirm.deleting) ||
		(m.syncModal != nil && m.syncModal.running) ||
		(m.purgeModal != nil && m.purgeModal.running) ||
		(m.backupModal != nil && m.backupModal.running) ||
		(m.exportModal != nil && m.exportModal.running) ||
		(m.importModal != nil && m.importModal.busy) ||
		(m.upgradeModal != nil && (m.upgradeModal.checking || m.upgradeModal.running))
}

func (m *Model) resizeViewports() {
	if m.helpViewport.Width() != 0 {
		m.syncHelpViewport()
	}
	m.resizeFormInputs()
	m.resizeTransferInputs()
	if m.filterInput != nil {
		m.filterInput.input.SetWidth(formInputWidth(m.bodyWidth()))
	}
	if m.syncModal != nil {
		m.syncModal.viewport.SetWidth(m.bodyWidth())
		m.syncModal.viewport.SetHeight(m.modalProgressHeight())
	}
	if m.purgeModal != nil {
		m.purgeModal.viewport.SetWidth(m.bodyWidth())
		m.purgeModal.viewport.SetHeight(m.modalProgressHeight())
	}
}

func (m *Model) bodyWidth() int {
	if m.width < 1 {
		return 1
	}
	return m.width
}

func (m *Model) bodyHeight() int {
	h := m.height - len(m.headerLines()) - 2
	if h < 1 {
		h = 1
	}
	return h
}

func (m *Model) updateCheckVersion() string {
	if version := strings.TrimSpace(m.pendingRestartVersion); version != "" {
		return version
	}
	return m.deps.Version
}

func (m *Model) versionLabel() string {
	version := strings.TrimSpace(m.deps.Version)
	if version == "" {
		return "bmark-tui"
	}
	if strings.HasPrefix(version, "bmark-tui ") || version == "bmark-tui" {
		return version
	}
	return "bmark-tui " + version
}

func (m *Model) viewName() string {
	switch m.overlay {
	case overlayHelp:
		return "Help"
	case overlayForm:
		if m.form != nil && m.form.kind == formEdit {
			return "Edit bookmark"
		}
		return "Add bookmark"
	case overlayConfirmDelete:
		return "Delete bookmark"
	case overlayFilterInput:
		if m.filterInput != nil && m.filterInput.kind == "prefix" {
			return "Prefix filter"
		}
		return "Search"
	case overlayTagPicker:
		return "Views"
	case overlaySync:
		return "Sync"
	case overlayPurge:
		return "Purge"
	case overlayBackup:
		return "Backup"
	case overlayExport:
		return "Export"
	case overlayImport:
		return "Import"
	case overlayUpgrade:
		return "Upgrade"
	default:
		if m.screen == screenDetail {
			return "Detail"
		}
		return "List"
	}
}

func (m *Model) linkCountLabel() string {
	count := len(m.links)
	if count == 1 {
		return "1 link"
	}
	return itoa(count) + " links"
}

func (m *Model) footerActions() []string {
	switch m.overlay {
	case overlayHelp:
		return nil
	case overlayForm:
		return []string{actionFormNext, actionFormSubmit, actionFormCancel}
	case overlayConfirmDelete:
		return []string{actionConfirmYes, actionConfirmForce, actionConfirmNo}
	case overlayFilterInput:
		return []string{actionBack}
	case overlayTagPicker:
		return []string{actionPickerSelect, actionPickerClose}
	case overlaySync, overlayPurge:
		return []string{actionDryRun, actionRun, actionCancelClose}
	case overlayBackup, overlayExport:
		return []string{actionTransferRun, actionTransferClose}
	case overlayImport:
		return []string{actionImportMode, actionImportConfirm, actionBack}
	case overlayUpgrade:
		if m.upgradeModal != nil && (m.upgradeModal.checking || m.upgradeModal.running) {
			return []string{actionCancelClose}
		}
		if m.upgradeModal != nil && m.upgradeModal.canUpgrade() {
			return []string{actionRun, actionCancelClose}
		}
		return []string{actionCancelClose}
	default:
		if m.screen == screenDetail {
			return []string{actionQuit, actionDetailBack, actionOpen, actionCopy, actionEdit, actionDelete}
		}
		if m.viewsSidebarVisible() && m.viewFocus {
			return []string{actionUp, actionDown, actionPickerSelect, actionFocusList, actionQuit}
		}
		return []string{actionQuit, actionOpenDetail, actionAdd, actionEdit, actionDelete, actionSearch, actionSync}
	}
}
