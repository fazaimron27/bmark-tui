package tui

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/errtext"
	"github.com/fazaimron27/bmark-tui/internal/sanitize"
	"github.com/fazaimron27/bmark-tui/internal/turso"
)

const maxProgressLines = 1000

type configStatus int

const (
	configLoading configStatus = iota
	configConfigured
	configNotConfigured
	configError
)

type syncModalState struct {
	dryRun     bool
	running    bool
	cancelling bool
	finished   bool
	resultOK   bool
	runID      uint64
	runCtx     context.Context
	cancel     context.CancelFunc
	progressCh chan string
	doneCh     chan syncDoneMsg
	lines      []string
	viewport   viewport.Model

	configReqID  uint64
	configStatus configStatus
	configHost   string
	configErr    error
	configCfg    turso.Config
}

func (m *Model) openSyncModal() tea.Cmd {
	state := &syncModalState{
		configStatus: configLoading,
		viewport:     newViewport(m.bodyWidth(), m.modalProgressHeight()),
	}
	state.configReqID = m.nextReqID()
	m.syncModal = state
	m.overlay = overlaySync
	return resolveTursoCmd(m.deps.ResolveTurso, state.configReqID)
}

func (m *Model) closeSyncModal() {
	if m.syncModal != nil && m.syncModal.cancel != nil {
		m.syncModal.cancel()
	}
	m.syncModal = nil
	m.overlay = overlayNone
}

func (m *Model) modalProgressHeight() int {
	h := m.bodyHeight() - 5
	if h < 1 {
		h = 1
	}
	return h
}

func remoteHost(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err == nil && parsed.Host != "" {
		return parsed.Host
	}
	return rawURL
}

func (m *Model) handleConfigResolved(msg configResolvedMsg) {
	apply := func(status *configStatus, host *string, cfgErr *error, cfg *turso.Config) {
		switch {
		case msg.err == nil:
			*status = configConfigured
			*host = remoteHost(msg.cfg.URL)
			*cfg = msg.cfg
		case errors.Is(msg.err, errs.ErrNotConfigured):
			*status = configNotConfigured
			*host = ""
			*cfgErr = msg.err
		default:
			*status = configError
			*host = ""
			*cfgErr = msg.err
		}
	}
	if m.syncModal != nil && msg.reqID == m.syncModal.configReqID {
		apply(&m.syncModal.configStatus, &m.syncModal.configHost, &m.syncModal.configErr, &m.syncModal.configCfg)
	}
	if m.purgeModal != nil && msg.reqID == m.purgeModal.configReqID {
		apply(&m.purgeModal.configStatus, &m.purgeModal.configHost, &m.purgeModal.configErr, &m.purgeModal.configCfg)
	}
}

func (m *Model) updateSyncModal(msg tea.Msg) tea.Cmd {
	state := m.syncModal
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
		m.closeSyncModal()
		return nil
	case matchAction(keyMsg, actionDryRun):
		state.dryRun = !state.dryRun
		return nil
	case matchAction(keyMsg, actionRun):
		if state.configStatus != configConfigured {
			return nil
		}
		return m.startSyncRun()
	default:
		var cmd tea.Cmd
		state.viewport, cmd = state.viewport.Update(msg)
		return cmd
	}
}

func (m *Model) startSyncRun() tea.Cmd {
	state := m.syncModal
	if state == nil || state.running {
		return nil
	}
	runID := m.nextReqID()
	runCtx, cancel := context.WithCancel(m.ctx)
	progressCh := make(chan string, 64)
	doneCh := make(chan syncDoneMsg, 1)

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
		startSyncRunCmd(runCtx, m.deps, runID, state.dryRun, progressCh, doneCh),
		m.spinner.Tick,
	)
}

func (s *syncModalState) appendLine(line string) {
	s.lines = append(s.lines, errtext.Lines(line)...)
	if len(s.lines) > maxProgressLines {
		s.lines = s.lines[len(s.lines)-maxProgressLines:]
	}
}

func (m *Model) handleSyncProgress(msg syncProgressMsg) tea.Cmd {
	state := m.syncModal
	if state == nil || !state.running || msg.runID != state.runID {
		return nil
	}
	state.appendLine(msg.line)
	state.viewport.SetContent(strings.Join(state.lines, "\n"))
	state.viewport.GotoBottom()
	return waitSyncMsg(state.runCtx, state.runID, state.progressCh, state.doneCh)
}

func (m *Model) handleSyncDone(msg syncDoneMsg) tea.Cmd {
	state := m.syncModal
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
		state.appendLine(errtext.OperationError("sync", msg.err))
		state.viewport.SetContent(strings.Join(state.lines, "\n"))
		state.viewport.GotoBottom()
		return nil
	}

	state.resultOK = true
	state.appendLine(errtext.SyncResult(msg.result))
	state.viewport.SetContent(strings.Join(state.lines, "\n"))
	state.viewport.GotoBottom()
	return m.refreshPreservingSelectionCmd()
}

func (m *Model) syncModalHeaderLines() []string {
	state := m.syncModal
	if state == nil {
		return nil
	}
	lines := make([]string, 0, 5)
	switch state.configStatus {
	case configLoading:
		lines = append(lines, m.theme.mutedText("Remote: checking configuration..."))
	case configConfigured:
		lines = append(lines, m.theme.mutedText("Remote: configured ("+sanitize.Line(state.configHost)+")"))
	case configNotConfigured:
		for _, line := range errtext.Lines(turso.SetupMessage()) {
			lines = append(lines, m.theme.warningText(line))
		}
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
