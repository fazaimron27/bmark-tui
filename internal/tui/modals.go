package tui

import (
	"errors"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/errtext"
)

type confirmState struct {
	alias        string
	url          string
	force        bool
	deleting     bool
	reqID        uint64
	returnScreen screen
}

func (m *Model) openDeleteConfirm() {
	link := m.currentLink()
	if link == nil {
		return
	}
	m.confirm = &confirmState{
		alias:        link.ShortAlias,
		url:          link.OriginalURL,
		returnScreen: m.screen,
	}
	m.overlay = overlayConfirmDelete
}

func (m *Model) updateConfirmDelete(msg tea.Msg) tea.Cmd {
	confirm := m.confirm
	if confirm == nil {
		return nil
	}
	if confirm.deleting {
		return nil
	}
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch {
	case matchAction(keyMsg, actionConfirmForce):
		confirm.force = !confirm.force
		return nil
	case matchAction(keyMsg, actionConfirmNo):
		m.closeConfirmDelete()
		return nil
	case matchAction(keyMsg, actionConfirmYes):
		confirm.deleting = true
		confirm.reqID = m.nextReqID()
		return tea.Batch(
			deleteLinkCmd(m.ctx, m.deps.Store, confirm.reqID, confirm.alias, confirm.force),
			m.spinner.Tick,
		)
	default:
		return nil
	}
}

func (m *Model) closeConfirmDelete() {
	m.confirm = nil
	m.overlay = overlayNone
}

func (m *Model) handleDeleteResult(msg deleteResultMsg) tea.Cmd {
	confirm := m.confirm
	if confirm == nil || m.overlay != overlayConfirmDelete || msg.reqID != confirm.reqID || !confirm.deleting {
		return nil
	}
	wasDetail := confirm.returnScreen == screenDetail || m.screen == screenDetail
	m.confirm = nil
	m.overlay = overlayNone

	if msg.err == nil {
		m.clearErrorBanner()
		toast := errtext.RemoveSuccess(msg.alias, msg.force)
		hint := ""
		if !msg.force {
			hint = errtext.RestoreHint(msg.link, m.deps.GOOS)
		}
		toastCmd := m.showToastWithHint(toast, hint)
		if wasDetail {
			m.screen = screenList
		}
		// Keeping the same index after the row disappears selects the next
		// row when available, otherwise clamps to the last row.
		return tea.Batch(toastCmd, m.refreshAllCmd("", m.selected))
	}

	if errors.Is(msg.err, errs.ErrNotFound) {
		m.setErrorBanner("delete", errtext.NotFound(msg.alias))
		if wasDetail {
			m.screen = screenList
		}
		return m.refreshAllCmd("", m.selected)
	}

	m.setErrorBanner("delete", errtext.RemoveError(msg.err))
	return nil
}

// --- filter input (search / prefix) ---

type filterInputState struct {
	kind       string // "search" or "prefix"
	input      textinput.Model
	previous   string
	debounceID uint64
}

func (m *Model) openFilterInput(kind string) {
	value := m.filter.Search
	if kind == "prefix" {
		value = m.filter.Prefix
	}
	ti := newFormInput("", formInputWidth(m.bodyWidth()))
	ti.SetValue(value)
	ti.Focus()
	m.filterInput = &filterInputState{
		kind:     kind,
		input:    ti,
		previous: value,
	}
	m.overlay = overlayFilterInput
}

func (m *Model) closeFilterInput() {
	m.filterInput = nil
	m.overlay = overlayNone
}

func (m *Model) applyFilterInputValue() bool {
	if m.filterInput == nil {
		return false
	}
	value := m.filterInput.input.Value()
	if m.filterInput.kind == "search" {
		if m.filter.Search == value {
			return false
		}
		m.filter.Search = value
		return true
	}
	if m.filter.Prefix == value {
		return false
	}
	m.filter.Prefix = value
	return true
}

func (m *Model) scheduleFilterDebounce() tea.Cmd {
	if m.filterInput == nil {
		return nil
	}
	id := m.nextReqID()
	m.filterInput.debounceID = id
	return debounceCmd(id)
}

func (m *Model) updateFilterInput(msg tea.Msg) tea.Cmd {
	state := m.filterInput
	if state == nil {
		return nil
	}

	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case isKey(keyMsg, "esc"):
			// Esc cancels the edit and restores the value from when the input
			// was opened, consistently for both search and prefix filters.
			changed := false
			if state.kind == "search" {
				changed = m.filter.Search != state.previous
				m.filter.Search = state.previous
			} else {
				changed = m.filter.Prefix != state.previous
				m.filter.Prefix = state.previous
			}
			m.closeFilterInput()
			if changed {
				return m.reloadLinksPreservingSelection()
			}
			return nil
		case isKey(keyMsg, "enter"):
			changed := m.applyFilterInputValue()
			m.closeFilterInput()
			if changed {
				return m.reloadLinksPreservingSelection()
			}
			return nil
		case isKey(keyMsg, "ctrl+u"):
			state.input.SetValue("")
			return tea.Batch(m.scheduleFilterDebounce(), m.spinner.Tick)
		}
	}

	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		before := state.input.Value()
		var cmd tea.Cmd
		state.input, cmd = state.input.Update(msg)
		if state.input.Value() != before {
			return tea.Batch(cmd, m.scheduleFilterDebounce(), m.spinner.Tick)
		}
		return cmd
	default:
		return nil
	}
}

func (m *Model) handleSearchDebounce(msg searchDebounceMsg) tea.Cmd {
	if m.filterInput == nil || m.overlay != overlayFilterInput || msg.reqID != m.filterInput.debounceID {
		return nil
	}
	if !m.applyFilterInputValue() {
		return nil
	}
	return m.reloadLinksPreservingSelection()
}

func (m *Model) filterChipValue(kind string) string {
	if m.filterInput != nil && m.overlay == overlayFilterInput && m.filterInput.kind == kind {
		return m.filterInput.input.Value()
	}
	if kind == "search" {
		return m.filter.Search
	}
	return m.filter.Prefix
}

// --- tag picker ---

type tagPickerState struct {
	index int
}

func (m *Model) openTagPicker() {
	index := 0
	if m.filter.Untagged {
		index = 1
	} else if m.filter.Tag != "" {
		for i, tag := range m.tags {
			if strings.EqualFold(tag.Tag, m.filter.Tag) {
				index = i + 2
				break
			}
		}
	}
	m.tagPicker = &tagPickerState{index: index}
	m.overlay = overlayTagPicker
}

func (m *Model) closeTagPicker() {
	m.tagPicker = nil
	m.overlay = overlayNone
}

func (m *Model) moveTagPicker(delta int) {
	if m.tagPicker == nil {
		return
	}
	maxIndex := len(m.tags) + 1
	next := m.tagPicker.index + delta
	if next < 0 {
		next = 0
	}
	if next > maxIndex {
		next = maxIndex
	}
	m.tagPicker.index = next
}

func (m *Model) tagPickerEntry(index int) viewEntry {
	switch index {
	case 0:
		return viewEntry{kind: viewAll, label: "All", count: m.viewCounts.Total}
	case 1:
		return viewEntry{kind: viewUntagged, label: "Untagged", count: m.viewCounts.Untagged}
	default:
		tagIndex := index - 2
		if tagIndex < 0 || tagIndex >= len(m.tags) {
			return viewEntry{kind: viewAll, label: "All", count: m.viewCounts.Total}
		}
		tag := m.tags[tagIndex]
		return viewEntry{kind: viewTag, tag: tag.Tag, label: tag.Tag, count: tag.Count}
	}
}

func (m *Model) updateTagPicker(msg tea.Msg) tea.Cmd {
	if m.tagPicker == nil {
		return nil
	}
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch {
	case matchAction(keyMsg, actionPickerUp) || matchAction(keyMsg, actionUp):
		m.moveTagPicker(-1)
		return nil
	case matchAction(keyMsg, actionPickerDown) || matchAction(keyMsg, actionDown):
		m.moveTagPicker(1)
		return nil
	case matchAction(keyMsg, actionPickerPgUp):
		m.moveTagPicker(-5)
		return nil
	case matchAction(keyMsg, actionPickerPgDown):
		m.moveTagPicker(5)
		return nil
	case matchAction(keyMsg, actionPickerSelect):
		entry := m.tagPickerEntry(m.tagPicker.index)
		m.closeTagPicker()
		return m.applyView(entry)
	case matchAction(keyMsg, actionPickerClose), isKey(keyMsg, "q"):
		m.closeTagPicker()
		return nil
	default:
		return nil
	}
}

// --- help overlay ---

func (m *Model) openHelp() {
	m.helpReturnOverlay = m.overlay
	m.overlay = overlayHelp
	m.syncHelpViewport()
	m.helpViewport.SetYOffset(0)
}

func (m *Model) closeHelp() {
	m.overlay = m.helpReturnOverlay
	m.helpReturnOverlay = overlayNone
}

func (m *Model) toggleHelp() {
	if m.overlay == overlayHelp {
		m.closeHelp()
		return
	}
	m.openHelp()
}

func (m *Model) helpContextGroup() string {
	switch m.helpReturnOverlay {
	case overlayForm:
		return groupForms
	case overlayConfirmDelete, overlayTagPicker:
		return groupModals
	case overlaySync, overlayPurge, overlayUpgrade:
		return groupSync
	case overlayImport:
		return groupImport
	case overlayBackup, overlayExport:
		return groupTransfer
	default:
		if m.screen == screenDetail {
			return groupDetail
		}
		return groupList
	}
}

func (m *Model) helpGroupOrder() []string {
	base := []string{groupGlobal, groupList, groupDetail, groupForms, groupModals, groupSync, groupImport, groupTransfer}
	current := m.helpContextGroup()
	if current == groupGlobal {
		return base
	}
	order := []string{groupGlobal, current}
	for _, group := range base {
		if group != groupGlobal && group != current {
			order = append(order, group)
		}
	}
	return order
}

func (m *Model) helpContent(width int) string {
	order := m.helpGroupOrder()
	keyWidth := 0
	for _, binding := range keyBindings {
		if w := displayWidth(strings.Join(binding.Keys, "/")); w > keyWidth {
			keyWidth = w
		}
	}
	helpWidth := width - 2 - keyWidth - 2
	if helpWidth < 10 {
		helpWidth = 10
	}
	var lines []string
	for _, group := range order {
		lines = append(lines, m.theme.headerText(group))
		for _, binding := range keyBindings {
			if binding.Group != group {
				continue
			}
			keys := padRight(truncateDisplay(strings.Join(binding.Keys, "/"), keyWidth), keyWidth)
			keys = m.theme.keyText(keys)
			desc := wrapWords(binding.Help, helpWidth)
			for i, part := range desc {
				var line string
				if i == 0 {
					line = "  " + keys + "  " + part
				} else {
					line = strings.Repeat(" ", 2+keyWidth+2) + part
				}
				lines = append(lines, truncateDisplay(line, width))
			}
		}
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func (m *Model) syncHelpViewport() {
	width := m.bodyWidth()
	height := m.bodyHeight()
	m.helpViewport.SetWidth(width)
	m.helpViewport.SetHeight(height)
	m.helpViewport.SetContent(m.helpContent(width))
}

func (m *Model) updateHelp(msg tea.Msg) tea.Cmd {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch {
	case matchAction(keyMsg, actionHelp), isKey(keyMsg, "esc"), isKey(keyMsg, "q"):
		m.closeHelp()
		return nil
	case isKey(keyMsg, "g"), isKey(keyMsg, "home"):
		m.helpViewport.SetYOffset(0)
		return nil
	case isKey(keyMsg, "G"), isKey(keyMsg, "end"):
		m.helpViewport.GotoBottom()
		return nil
	default:
		var cmd tea.Cmd
		m.helpViewport, cmd = m.helpViewport.Update(msg)
		return cmd
	}
}

func newViewport(width, height int) viewport.Model {
	return viewport.New(viewport.WithWidth(width), viewport.WithHeight(height))
}
