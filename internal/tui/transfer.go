package tui

import (
	"context"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/backup"
	"github.com/fazaimron27/bmark-tui/internal/errtext"
	"github.com/fazaimron27/bmark-tui/internal/model"
)

// --- backup modal ---

type backupModalState struct {
	input    textinput.Model
	running  bool
	reqID    uint64
	result   string
	resultOK bool
	cancel   context.CancelFunc
}

func (m *Model) openBackupModal() {
	dir := strings.TrimSpace(m.deps.DefaultBackupDir)
	if dir == "" {
		dir = backup.DefaultBackupDir
	}
	ti := newFormInput("backups", formInputWidth(m.bodyWidth()))
	ti.SetValue(dir)
	ti.Focus()
	m.backupModal = &backupModalState{input: ti}
	m.overlay = overlayBackup
}

func (m *Model) closeBackupModal() {
	if m.backupModal != nil && m.backupModal.cancel != nil {
		m.backupModal.cancel()
	}
	m.backupModal = nil
	m.overlay = overlayNone
}

func (m *Model) updateBackupModal(msg tea.Msg) tea.Cmd {
	state := m.backupModal
	if state == nil {
		return nil
	}
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		if matchAction(keyMsg, actionTransferClose) {
			m.closeBackupModal()
			return nil
		}
		if state.running {
			return nil
		}
		if matchAction(keyMsg, actionTransferRun) {
			dir := strings.TrimSpace(state.input.Value())
			if dir == "" {
				dir = backup.DefaultBackupDir
			}
			path := m.deps.Backup.BuildBackupFilePath(dir, m.deps.Now())
			state.running = true
			state.reqID = m.nextReqID()
			state.result = ""
			state.resultOK = false
			runCtx, cancel := context.WithCancel(m.ctx)
			state.cancel = cancel
			return tea.Batch(
				exportFileCmd(runCtx, m.deps.Backup, state.reqID, exportBackup, path),
				m.spinner.Tick,
			)
		}
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		var cmd tea.Cmd
		state.input, cmd = state.input.Update(msg)
		return cmd
	default:
		return nil
	}
}

func (m *Model) handleExportDone(msg exportDoneMsg) tea.Cmd {
	switch msg.kind {
	case exportBackup:
		state := m.backupModal
		if state == nil || m.overlay != overlayBackup || msg.reqID != state.reqID || !state.running {
			return nil
		}
		state.running = false
		if state.cancel != nil {
			state.cancel()
			state.cancel = nil
		}
		if msg.err != nil {
			state.result = errtext.BackupError(msg.err)
			state.resultOK = false
		} else {
			state.result = errtext.BackupSuccess(msg.count, msg.path)
			state.resultOK = true
			m.clearErrorBanner()
		}
	case exportFile:
		state := m.exportModal
		if state == nil || m.overlay != overlayExport || msg.reqID != state.reqID || !state.running {
			return nil
		}
		state.running = false
		if state.cancel != nil {
			state.cancel()
			state.cancel = nil
		}
		if msg.err != nil {
			state.result = errtext.ExportError(msg.err)
			state.resultOK = false
		} else {
			state.result = errtext.ExportSuccess(msg.count, msg.path)
			state.resultOK = true
			m.clearErrorBanner()
		}
	}
	return nil
}

// --- export modal ---

type exportModalState struct {
	input    textinput.Model
	running  bool
	reqID    uint64
	result   string
	resultOK bool
	cancel   context.CancelFunc
}

func (m *Model) openExportModal() {
	ti := newFormInput("path/to/export.json", formInputWidth(m.bodyWidth()))
	ti.Focus()
	m.exportModal = &exportModalState{input: ti}
	m.overlay = overlayExport
}

func (m *Model) closeExportModal() {
	if m.exportModal != nil && m.exportModal.cancel != nil {
		m.exportModal.cancel()
	}
	m.exportModal = nil
	m.overlay = overlayNone
}

func (m *Model) updateExportModal(msg tea.Msg) tea.Cmd {
	state := m.exportModal
	if state == nil {
		return nil
	}
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		if matchAction(keyMsg, actionTransferClose) {
			m.closeExportModal()
			return nil
		}
		if state.running {
			return nil
		}
		if matchAction(keyMsg, actionTransferRun) {
			path := strings.TrimSpace(state.input.Value())
			if path == "" {
				state.result = "file path cannot be empty"
				state.resultOK = false
				return nil
			}
			state.running = true
			state.reqID = m.nextReqID()
			state.result = ""
			state.resultOK = false
			runCtx, cancel := context.WithCancel(m.ctx)
			state.cancel = cancel
			return tea.Batch(
				exportFileCmd(runCtx, m.deps.Backup, state.reqID, exportFile, path),
				m.spinner.Tick,
			)
		}
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		var cmd tea.Cmd
		state.input, cmd = state.input.Update(msg)
		return cmd
	default:
		return nil
	}
}

// --- import wizard ---

type importStep int

const (
	importStepInput importStep = iota
	importStepPreview
	importStepResult
)

type importModalState struct {
	step      importStep
	input     textinput.Model
	path      string
	mode      string
	busy      bool
	reqID     uint64
	preview   backup.ImportResult
	summary   string
	errorText string
	resultOK  bool
	viewport  viewport.Model
	cancel    context.CancelFunc
}

func (m *Model) openImportModal() {
	ti := newFormInput("path/to/import.json", formInputWidth(m.bodyWidth()))
	ti.Focus()
	m.importModal = &importModalState{
		step:     importStepInput,
		input:    ti,
		mode:     "skip",
		viewport: newViewport(m.bodyWidth(), m.importViewportHeight()),
	}
	m.overlay = overlayImport
}

func (m *Model) closeImportModal() {
	if m.importModal != nil && m.importModal.cancel != nil {
		m.importModal.cancel()
	}
	m.importModal = nil
	m.overlay = overlayNone
}

func (m *Model) importViewportHeight() int {
	h := m.bodyHeight() - 8
	if h < 3 {
		h = 3
	}
	return h
}

func (m *Model) syncImportViewport() {
	state := m.importModal
	if state == nil {
		return
	}
	width := m.bodyWidth()
	height := m.importViewportHeight()
	state.viewport.SetWidth(width)
	state.viewport.SetHeight(height)
	state.viewport.SetContent(strings.Join(m.importPreviewContent(width), "\n"))
}

func (m *Model) updateImportModal(msg tea.Msg) tea.Cmd {
	state := m.importModal
	if state == nil {
		return nil
	}
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if ok && matchAction(keyMsg, actionBack) {
		m.closeImportModal()
		return nil
	}
	if state.busy {
		return nil
	}

	switch state.step {
	case importStepInput:
		if ok && matchAction(keyMsg, actionImportConfirm) {
			path := strings.TrimSpace(state.input.Value())
			if path == "" {
				state.errorText = "file path cannot be empty"
				state.resultOK = false
				return nil
			}
			state.path = path
			return m.startImportPreview()
		}
		switch msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg:
			var cmd tea.Cmd
			state.input, cmd = state.input.Update(msg)
			return cmd
		default:
			return nil
		}
	case importStepPreview:
		if ok {
			switch {
			case matchAction(keyMsg, actionImportMode):
				if state.mode == "skip" {
					state.mode = "upsert"
				} else {
					state.mode = "skip"
				}
				return m.startImportPreview()
			case matchAction(keyMsg, actionImportConfirm):
				return m.startImportReal()
			case isKey(keyMsg, "q"):
				m.closeImportModal()
				return nil
			}
			var cmd tea.Cmd
			state.viewport, cmd = state.viewport.Update(msg)
			return cmd
		}
		return nil
	case importStepResult:
		if ok {
			if isKey(keyMsg, "q") {
				m.closeImportModal()
				return nil
			}
			var cmd tea.Cmd
			state.viewport, cmd = state.viewport.Update(msg)
			return cmd
		}
		return nil
	}
	return nil
}

func (m *Model) startImportPreview() tea.Cmd {
	state := m.importModal
	if state == nil || state.busy {
		return nil
	}
	state.busy = true
	state.reqID = m.nextReqID()
	state.errorText = ""
	runCtx, cancel := context.WithCancel(m.ctx)
	state.cancel = cancel
	return tea.Batch(
		importPreviewCmd(runCtx, m.deps.Backup, state.reqID, state.path, state.mode),
		m.spinner.Tick,
	)
}

func (m *Model) startImportReal() tea.Cmd {
	state := m.importModal
	if state == nil || state.busy {
		return nil
	}
	state.busy = true
	state.reqID = m.nextReqID()
	state.errorText = ""
	runCtx, cancel := context.WithCancel(m.ctx)
	state.cancel = cancel
	return tea.Batch(
		importRealCmd(runCtx, m.deps.Backup, state.reqID, state.path, state.mode),
		m.spinner.Tick,
	)
}

func (m *Model) handleImportPreview(msg importPreviewMsg) tea.Cmd {
	state := m.importModal
	if state == nil || m.overlay != overlayImport || msg.reqID != state.reqID || !state.busy {
		return nil
	}
	state.busy = false
	if state.cancel != nil {
		state.cancel()
		state.cancel = nil
	}
	if msg.err != nil {
		state.errorText = errtext.ImportError(msg.err)
		state.resultOK = false
		return nil
	}
	state.step = importStepPreview
	state.preview = msg.result
	state.summary = errtext.ImportSummary(true, msg.result)
	state.errorText = ""
	state.resultOK = true
	state.viewport.SetYOffset(0)
	m.syncImportViewport()
	return nil
}

func (m *Model) handleImportDone(msg importDoneMsg) tea.Cmd {
	state := m.importModal
	if state == nil || m.overlay != overlayImport || msg.reqID != state.reqID || !state.busy {
		return nil
	}
	state.busy = false
	if state.cancel != nil {
		state.cancel()
		state.cancel = nil
	}
	if msg.err != nil {
		state.errorText = errtext.ImportError(msg.err)
		state.resultOK = false
		return nil
	}
	state.step = importStepResult
	state.preview = msg.result
	state.summary = errtext.ImportSummary(false, msg.result)
	state.errorText = ""
	state.resultOK = true
	m.clearErrorBanner()
	return m.refreshPreservingSelectionCmd()
}

func (m *Model) importPreviewContent(width int) []string {
	state := m.importModal
	if state == nil {
		return nil
	}
	rows := make([]model.Link, 0, len(state.preview.Preview))
	for _, row := range state.preview.Preview {
		rows = append(rows, model.Link{
			ShortAlias:  row.ShortAlias,
			OriginalURL: row.OriginalURL,
			Tags:        row.Tags,
			VisitCount:  row.VisitCount,
		})
	}
	if len(rows) == 0 {
		return []string{"(no rows)"}
	}
	return linkTableLines(width, rows, -1)
}

func (m *Model) resizeTransferInputs() {
	width := formInputWidth(m.bodyWidth())
	if m.backupModal != nil {
		m.backupModal.input.SetWidth(width)
	}
	if m.exportModal != nil {
		m.exportModal.input.SetWidth(width)
	}
	if m.importModal != nil {
		m.importModal.input.SetWidth(width)
		m.syncImportViewport()
	}
}
