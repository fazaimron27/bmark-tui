package tui

import (
	"context"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/errtext"
	"github.com/fazaimron27/bmark-tui/internal/sanitize"
	"github.com/fazaimron27/bmark-tui/internal/update"
)

type upgradeModalState struct {
	checkReqID  uint64
	checking    bool
	checkErr    error
	checkCancel context.CancelFunc
	check       update.CheckResult
	// restartPending is set when a previous in-place upgrade installed a new
	// version in this session but the process still runs the old binary.
	restartPending string

	running    bool
	cancelling bool
	finished   bool
	resultOK   bool
	cancelled  bool
	runID      uint64
	runCtx     context.Context
	cancel     context.CancelFunc
	progressCh chan string
	doneCh     chan upgradeDoneMsg
	lines      []string
	result     update.Result
	err        error
}

func (m *Model) openUpgradeModal() tea.Cmd {
	checkCtx, cancel := context.WithCancel(m.ctx)
	state := &upgradeModalState{
		checking:       true,
		checkCancel:    cancel,
		restartPending: strings.TrimSpace(m.pendingRestartVersion),
	}
	state.checkReqID = m.nextReqID()
	m.upgradeModal = state
	m.overlay = overlayUpgrade
	return tea.Batch(
		checkUpdateCmd(checkCtx, m.deps.Updater, m.updateCheckVersion(), state.checkReqID),
		m.spinner.Tick,
	)
}

func (m *Model) closeUpgradeModal() {
	if m.upgradeModal != nil {
		if m.upgradeModal.checkCancel != nil {
			m.upgradeModal.checkCancel()
		}
		if m.upgradeModal.cancel != nil {
			m.upgradeModal.cancel()
		}
	}
	m.upgradeModal = nil
	m.overlay = overlayNone
}

func (s *upgradeModalState) canUpgrade() bool {
	if s == nil || !s.check.UpdateAvailable {
		return false
	}
	return !s.finished || !s.result.Updated
}

func (m *Model) handleUpgradeChecked(msg upgradeCheckedMsg) tea.Cmd {
	state := m.upgradeModal
	if state == nil || m.overlay != overlayUpgrade || msg.reqID != state.checkReqID || !state.checking {
		return nil
	}
	state.checking = false
	if state.checkCancel != nil {
		state.checkCancel()
	}
	state.checkCancel = nil
	if msg.err != nil {
		state.checkErr = msg.err
		return nil
	}
	state.check = msg.result
	return nil
}

func (m *Model) updateUpgradeModal(msg tea.Msg) tea.Cmd {
	state := m.upgradeModal
	if state == nil {
		return nil
	}
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	if state.running {
		if matchAction(keyMsg, actionCancelClose) && !state.cancelling {
			state.cancelling = true
			if state.cancel != nil {
				state.cancel()
			}
		}
		return nil
	}
	if state.checking {
		if matchAction(keyMsg, actionCancelClose) || isKey(keyMsg, "q") {
			m.closeUpgradeModal()
		}
		return nil
	}
	if state.canUpgrade() && (matchAction(keyMsg, actionRun) || isKey(keyMsg, "y")) {
		return m.startUpgradeRun()
	}
	if matchAction(keyMsg, actionCancelClose) || isKey(keyMsg, "q") {
		m.closeUpgradeModal()
		return nil
	}
	return nil
}

func (m *Model) startUpgradeRun() tea.Cmd {
	state := m.upgradeModal
	if state == nil || state.running || !state.canUpgrade() {
		return nil
	}
	runID := m.nextReqID()
	runCtx, cancel := context.WithCancel(m.ctx)
	progressCh := make(chan string, 16)
	doneCh := make(chan upgradeDoneMsg, 1)

	state.runID = runID
	state.runCtx = runCtx
	state.cancel = cancel
	state.progressCh = progressCh
	state.doneCh = doneCh
	state.running = true
	state.cancelling = false
	state.finished = false
	state.resultOK = false
	state.cancelled = false
	state.err = nil
	state.result = update.Result{}
	state.lines = nil

	return tea.Batch(
		startUpgradeRunCmd(runCtx, m.deps.Updater, m.updateCheckVersion(), runID, progressCh, doneCh),
		m.spinner.Tick,
	)
}

func (s *upgradeModalState) appendLine(line string) {
	s.lines = append(s.lines, errtext.Lines(line)...)
	if len(s.lines) > maxProgressLines {
		s.lines = s.lines[len(s.lines)-maxProgressLines:]
	}
}

func (m *Model) handleUpgradeProgress(msg upgradeProgressMsg) tea.Cmd {
	state := m.upgradeModal
	if state == nil || m.overlay != overlayUpgrade || !state.running || msg.runID != state.runID {
		return nil
	}
	state.appendLine(msg.line)
	return waitUpgradeMsg(state.runCtx, state.runID, state.progressCh, state.doneCh)
}

func (m *Model) handleUpgradeDone(msg upgradeDoneMsg) tea.Cmd {
	state := m.upgradeModal
	if state == nil || m.overlay != overlayUpgrade || msg.runID != state.runID || !state.running {
		return nil
	}
	if state.progressCh != nil {
		for {
			select {
			case line := <-state.progressCh:
				state.appendLine(line)
			default:
				goto drained
			}
		}
	}
drained:
	state.running = false
	state.cancelling = false
	state.finished = true
	if state.cancel != nil {
		state.cancel()
	}
	state.cancel = nil
	state.runCtx = nil
	state.progressCh = nil
	state.doneCh = nil

	if msg.err != nil {
		state.resultOK = false
		if errors.Is(msg.err, context.Canceled) {
			state.cancelled = true
			return nil
		}
		state.err = msg.err
		return nil
	}
	state.resultOK = true
	state.result = msg.result
	if msg.result.Updated {
		state.check.UpdateAvailable = false
		latest := strings.TrimSpace(msg.result.Latest)
		if latest == "" {
			latest = strings.TrimSpace(state.check.Latest)
		}
		if latest != "" {
			m.pendingRestartVersion = latest
			state.restartPending = latest
		}
	}
	return nil
}

func (m *Model) upgradeBodyLines(width, height int) []string {
	state := m.upgradeModal
	if state == nil {
		return nil
	}
	innerW := cardInnerWidth(width)

	current := state.check.Current
	if state.result.Current != "" {
		current = state.result.Current
	}
	if current == "" {
		current = strings.TrimPrefix(m.versionLabel(), "bmark-tui ")
	}
	latest := state.check.Latest
	if state.result.Latest != "" {
		latest = state.result.Latest
	}
	releaseURL := state.check.ReleaseURL
	if state.result.ReleaseURL != "" {
		releaseURL = state.result.ReleaseURL
	}

	lines := []string{truncateDisplay("Current: "+sanitize.Line(current), innerW)}
	if latest != "" {
		lines = append(lines, truncateDisplay("Latest:  "+sanitize.Line(latest), innerW))
	}
	if releaseURL != "" && !state.checking && state.checkErr == nil {
		for _, line := range wrapWords("Release: "+sanitize.Line(releaseURL), innerW) {
			lines = append(lines, m.theme.mutedText(line))
		}
	}
	if state.restartPending != "" && !state.checking && state.checkErr == nil && !state.running && !state.finished {
		message := "Updated to " + sanitize.Line(state.restartPending) + " — restart bmark-tui to use it."
		for _, line := range wrapWords(message, innerW) {
			lines = append(lines, m.theme.warningText(line))
		}
	}
	if notes := strings.TrimSpace(sanitize.Text(state.check.Notes)); notes != "" && !state.checking && state.checkErr == nil && !state.running && !state.finished {
		if noteLines := releaseNoteLines(notes, innerW, 4); len(noteLines) > 0 {
			lines = append(lines, m.theme.mutedText("Notes:"))
			for _, line := range noteLines {
				lines = append(lines, m.theme.mutedText(line))
			}
		}
	}

	switch {
	case state.checking:
		lines = append(lines, "", m.theme.accentText(m.spinner.View()+" Checking for updates..."))
		lines = append(lines, m.theme.mutedText("Press esc to cancel"))
	case state.checkErr != nil:
		lines = append(lines, "")
		for _, line := range wrapWords(errtext.UpgradeCheckError(state.checkErr), innerW) {
			lines = append(lines, m.theme.errorText(line))
		}
		lines = append(lines, m.theme.mutedText("Press esc to close"))
	case state.running:
		status := "Upgrading..."
		if state.cancelling {
			status = "Cancelling..."
		}
		lines = append(lines, "", m.theme.accentText(m.spinner.View()+" "+status))
		progress := state.lines
		if len(progress) > 6 {
			progress = progress[len(progress)-6:]
		}
		for _, raw := range progress {
			for _, line := range wrapWords(raw, innerW) {
				lines = append(lines, m.theme.mutedText(line))
			}
		}
	case state.finished:
		lines = append(lines, "")
		switch {
		case state.resultOK:
			for _, raw := range errtext.Lines(errtext.UpgradeResultSummary(state.result)) {
				for _, line := range wrapWords(raw, innerW) {
					lines = append(lines, m.theme.successText(line))
				}
			}
			if state.result.Updated {
				// The TUI keeps running the old binary after an in-place
				// replacement, so a restart is needed even on Unix where the
				// CLI can exit without this hint.
				for _, line := range wrapWords(errtext.UpgradeRestartHint, innerW) {
					lines = append(lines, m.theme.warningText(line))
				}
			}
			lines = append(lines, m.theme.mutedText("Press esc to close"))
		case state.cancelled:
			lines = append(lines, m.theme.warningText("Upgrade cancelled."))
			lines = append(lines, m.theme.mutedText("Press esc to close"))
		default:
			if state.err != nil {
				for _, raw := range errtext.Lines(errtext.UpgradeError(state.err)) {
					for _, line := range wrapWords(raw, innerW) {
						lines = append(lines, m.theme.errorText(line))
					}
				}
			}
			if state.canUpgrade() {
				lines = append(lines, m.theme.mutedText("Press enter/y to retry, esc to close"))
			} else {
				lines = append(lines, m.theme.mutedText("Press esc to close"))
			}
		}
	case state.check.Development:
		lines = append(lines, "")
		for _, line := range wrapWords("Automatic update is unavailable for development builds.", innerW) {
			lines = append(lines, m.theme.warningText(line))
		}
		lines = append(lines, m.theme.mutedText("Press esc to close"))
	case state.check.UpdateAvailable:
		lines = append(lines, "")
		for _, line := range wrapWords("The release checksum is verified before replacing the binary.", innerW) {
			lines = append(lines, m.theme.mutedText(line))
		}
		lines = append(lines, "Press enter/y to update, esc to cancel")
	default:
		lines = append(lines, "")
		for _, line := range wrapWords(errtext.UpgradeCheckSummary(state.check), innerW) {
			lines = append(lines, m.theme.successText(line))
		}
		lines = append(lines, m.theme.mutedText("Press esc to close"))
	}
	return m.renderCard(width, height, "Upgrade", lines)
}

func releaseNoteLines(notes string, maxWidth, maxLines int) []string {
	if maxWidth < 1 || maxLines < 1 {
		return nil
	}
	notes = strings.ReplaceAll(notes, "\r\n", "\n")
	notes = strings.ReplaceAll(notes, "\r", "\n")
	var all []string
	for _, raw := range strings.Split(notes, "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		all = append(all, wrapWords(raw, maxWidth)...)
	}
	if len(all) > maxLines {
		all = all[:maxLines]
		all[len(all)-1] = truncateDisplay(all[len(all)-1]+" …", maxWidth)
	}
	return all
}
