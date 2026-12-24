package tui

import (
	"context"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/errtext"
	"github.com/fazaimron27/bmark-tui/internal/sanitize"
	"github.com/fazaimron27/bmark-tui/internal/turso"
)

type purgeModalState struct {
	dryRun     bool
	running    bool
	cancelling bool
	finished   bool
	resultOK   bool
	runID      uint64
	runCtx     context.Context
	cancel     context.CancelFunc
	progressCh chan string
	doneCh     chan purgeDoneMsg
	lines      []string
	viewport   viewport.Model

	configReqID  uint64
	configStatus configStatus
	configHost   string
	configErr    error
	configCfg    turso.Config

	tombstonesReqID  uint64
	tombstonesLoaded bool
	tombstoneCount   int
	tombstoneErr     error
}

func (m *Model) openPurgeModal() tea.Cmd {
	state := &purgeModalState{
		configStatus: configLoading,
		viewport:     newViewport(m.bodyWidth(), m.modalProgressHeight()),
	}
	state.configReqID = m.nextReqID()
	state.tombstonesReqID = m.nextReqID()
	m.purgeModal = state
	m.overlay = overlayPurge
	return tea.Batch(
		resolveTursoCmd(m.deps.ResolveTurso, state.configReqID),
		loadTombstonesCmd(m.ctx, m.deps.Store, state.tombstonesReqID),
	)
}

func (m *Model) closePurgeModal() {
	if m.purgeModal != nil && m.purgeModal.cancel != nil {
		m.purgeModal.cancel()
	}
	m.purgeModal = nil
	m.overlay = overlayNone
}

func (m *Model) loadPurgeTombstonesCmd() tea.Cmd {
	state := m.purgeModal
	if state == nil {
		return nil
	}
	state.tombstonesReqID = m.nextReqID()
	return loadTombstonesCmd(m.ctx, m.deps.Store, state.tombstonesReqID)
}

func (m *Model) handleTombstonesLoaded(msg tombstonesLoadedMsg) {
	state := m.purgeModal
	if state == nil || msg.reqID != state.tombstonesReqID {
		return
	}
	state.tombstonesLoaded = true
	if msg.err != nil {
		state.tombstoneErr = msg.err
		return
	}
	state.tombstoneErr = nil
	state.tombstoneCount = msg.count
}

func (m *Model) updatePurgeModal(msg tea.Msg) tea.Cmd {
	state := m.purgeModal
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

	switch {
	case matchAction(keyMsg, actionCancelClose), isKey(keyMsg, "q"):
		m.closePurgeModal()
		return nil
	case matchAction(keyMsg, actionDryRun):
		state.dryRun = !state.dryRun
		return nil
	case matchAction(keyMsg, actionRun), isKey(keyMsg, "y"):
		if state.configStatus == configLoading || state.configStatus == configError {
			return nil
		}
		return m.startPurgeRun()
	default:
		var cmd tea.Cmd
		state.viewport, cmd = state.viewport.Update(msg)
		return cmd
	}
}

func (m *Model) startPurgeRun() tea.Cmd {
	state := m.purgeModal
	if state == nil || state.running {
		return nil
	}
	runID := m.nextReqID()
	runCtx, cancel := context.WithCancel(m.ctx)
	progressCh := make(chan string, 64)
	doneCh := make(chan purgeDoneMsg, 1)

	state.runID = runID
	state.runCtx = runCtx
	state.cancel = cancel
	state.progressCh = progressCh
	state.doneCh = doneCh
	state.running = true
	state.cancelling = false
	state.finished = false
	state.resultOK = false
	state.lines = nil
	state.viewport.SetContent("")
	state.viewport.SetYOffset(0)

	return tea.Batch(
		startPurgeRunCmd(runCtx, m.deps, runID, state.dryRun, progressCh, doneCh),
		m.spinner.Tick,
	)
}

func (s *purgeModalState) appendLine(line string) {
	s.lines = append(s.lines, errtext.Lines(line)...)
	if len(s.lines) > maxProgressLines {
		s.lines = s.lines[len(s.lines)-maxProgressLines:]
	}
}

func (m *Model) handlePurgeProgress(msg purgeProgressMsg) tea.Cmd {
	state := m.purgeModal
	if state == nil || !state.running || msg.runID != state.runID {
		return nil
	}
	state.appendLine(msg.line)
	state.viewport.SetContent(strings.Join(state.lines, "\n"))
	state.viewport.GotoBottom()
	return waitPurgeMsg(state.runCtx, state.runID, state.progressCh, state.doneCh)
}

func (m *Model) handlePurgeDone(msg purgeDoneMsg) tea.Cmd {
	state := m.purgeModal
	if state == nil || msg.runID != state.runID || !state.running {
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
	state.viewport.SetContent(strings.Join(state.lines, "\n"))
	state.viewport.GotoBottom()

	if msg.err != nil {
		state.resultOK = false
		state.appendLine(errtext.OperationError("purge", msg.err))
		state.viewport.SetContent(strings.Join(state.lines, "\n"))
		state.viewport.GotoBottom()
		return nil
	}

	state.resultOK = true
	state.appendLine(errtext.PurgeResult(msg.result))
	state.viewport.SetContent(strings.Join(state.lines, "\n"))
	state.viewport.GotoBottom()
	return tea.Batch(
		m.refreshPreservingSelectionCmd(),
		m.loadPurgeTombstonesCmd(),
	)
}

func (m *Model) purgeModalHeaderLines() []string {
	state := m.purgeModal
	if state == nil {
		return nil
	}
	lines := []string{
		m.theme.mutedText("Permanently deletes soft-deleted tombstones locally and remotely."),
	}
	switch {
	case !state.tombstonesLoaded:
		lines = append(lines, m.theme.mutedText("Local tombstones: loading..."))
	case state.tombstoneErr != nil:
		lines = append(lines, m.theme.errorText("Local tombstones: unavailable ("+sanitize.Line(state.tombstoneErr.Error())+")"))
	default:
		lines = append(lines, m.theme.mutedText("Local tombstones: "+itoa(state.tombstoneCount)))
	}
	switch state.configStatus {
	case configLoading:
		lines = append(lines, m.theme.mutedText("Remote: checking configuration..."))
	case configConfigured:
		lines = append(lines, m.theme.mutedText("Remote: configured ("+sanitize.Line(state.configHost)+")"))
	case configNotConfigured:
		lines = append(lines, m.theme.mutedText("Remote: not configured (local-only purge)"))
	case configError:
		lines = append(lines, m.theme.errorText("Remote: configuration error: "+sanitize.Line(state.configErr.Error())))
	}
	dryLabel := "off"
	if state.dryRun {
		dryLabel = "on"
	}
	dryLine := "Dry run: " + dryLabel + " (d to toggle)"
	if state.dryRun {
		lines = append(lines, m.theme.warningText(dryLine))
	} else {
		lines = append(lines, m.theme.mutedText(dryLine))
	}
	if state.running {
		status := "Running"
		if state.cancelling {
			status = "Cancelling..."
		}
		lines = append(lines, m.theme.accentText(m.spinner.View()+" "+status))
	} else if state.finished {
		if state.resultOK {
			lines = append(lines, m.theme.successText("Completed"))
		} else {
			lines = append(lines, m.theme.errorText("Failed"))
		}
	}
	lines = append(lines, "")
	return lines
}
