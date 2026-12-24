package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/errtext"
)

// View implements tea.Model.
func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "bmark-tui"
	return v
}

func (m *Model) render() string {
	if m.tooSmall() {
		return m.renderTooSmall()
	}
	width := m.bodyWidth()
	height := m.height
	if height < 1 {
		height = 1
	}

	bodyHeight := m.bodyHeight()
	header := m.headerLines()
	body := fitLines(m.bodyLines(width, bodyHeight), bodyHeight)
	status := m.footerStatusLines()
	hint := "? all keys"
	if hints := footerHintsFor(m.footerActions()...); hints != "" {
		hint += " | " + hints
	}

	out := make([]string, 0, height)
	out = append(out, header...)
	out = append(out, body...)
	out = append(out, status...)
	out = append(out, hint)
	if len(out) > height {
		out = out[:height]
	}
	for len(out) < height {
		out = append(out, "")
	}

	for i := range out {
		line := truncateDisplay(out[i], width)
		out[i] = padRight(line, width)
	}

	if !m.theme.plain {
		if len(out) > 0 {
			out[0] = m.theme.title.Render(out[0])
		}
		out[len(out)-1] = m.theme.footer.Render(out[len(out)-1])
		start := 2 + bodyHeight
		end := len(out) - 1
		if m.errorBanner != "" {
			errLines := len(errtext.Lines(m.errorBanner))
			for i := start; i < start+errLines && i < end; i++ {
				out[i] = m.theme.err.Render(out[i])
			}
			start += errLines
		}
		if m.toast != "" {
			toastLines := len(errtext.Lines(m.toast))
			style := m.theme.successText
			if m.toastWarn {
				style = m.theme.warningText
			}
			for i := start; i < start+toastLines && i < end; i++ {
				out[i] = style(out[i])
			}
			start += toastLines
		}
		if m.toastHint != "" {
			hintLines := len(errtext.Lines(m.toastHint))
			for i := start; i < start+hintLines && i < end; i++ {
				out[i] = m.theme.mutedText(out[i])
			}
		}
	}

	return strings.Join(out, "\n")
}

func fitLines(lines []string, height int) []string {
	if height < 0 {
		height = 0
	}
	if len(lines) > height {
		return lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}

func (m *Model) renderTooSmall() string {
	width := m.width
	height := m.height
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	msg := "Terminal too small (need at least 50x10)"
	lines := make([]string, height)
	mid := height / 2
	pad := (width - displayWidth(msg)) / 2
	if pad < 0 {
		pad = 0
	}
	lines[mid] = truncateDisplay(strings.Repeat(" ", pad)+msg, width)
	for i := range lines {
		lines[i] = padRight(lines[i], width)
	}
	return strings.Join(lines, "\n")
}

func (m *Model) bodyLines(width, height int) []string {
	switch m.overlay {
	case overlayHelp:
		return m.helpBody(width, height)
	case overlayForm:
		return m.formLines(width)
	case overlayConfirmDelete:
		return m.confirmDeleteLines(width)
	case overlayFilterInput:
		return m.listBody(width, height)
	case overlayTagPicker:
		return m.tagPickerLines(width, height)
	case overlaySync:
		return m.syncBodyLines(width, height)
	case overlayPurge:
		return m.purgeBodyLines(width, height)
	case overlayBackup:
		return m.backupBodyLines(width, height)
	case overlayExport:
		return m.exportBodyLines(width, height)
	case overlayImport:
		return m.importBodyLines(width, height)
	default:
		if m.screen == screenDetail {
			return m.detailBody(width)
		}
		return m.listBody(width, height)
	}
}

func splitLines(value string) []string {
	if value == "" {
		return nil
	}
	return strings.Split(value, "\n")
}

func (m *Model) helpBody(width, height int) []string {
	m.helpViewport.SetWidth(width)
	m.helpViewport.SetHeight(height)
	m.helpViewport.SetContent(m.helpContent(width))
	return splitLines(m.helpViewport.View())
}

func (m *Model) confirmDeleteLines(width int) []string {
	confirm := m.confirm
	if confirm == nil {
		return nil
	}
	lines := []string{
		m.theme.title.Render("Delete bookmark"),
		"",
		"Alias: " + confirm.alias,
		"URL:",
	}
	urlWidth := width - 4
	if urlWidth < 10 {
		urlWidth = 10
	}
	for _, line := range wrapDisplay(confirm.url, urlWidth) {
		lines = append(lines, "  "+line)
	}
	lines = append(lines, "")
	if confirm.force {
		lines = append(lines,
			m.theme.warningText("Mode: FORCE delete (hard delete now; cannot sync/restore)"),
			"WARNING: this cannot be undone or restored.",
		)
	} else {
		lines = append(lines,
			"Mode: soft delete (tombstone; syncs deletion)",
			"Soft-deleted links can be recreated with add (resets visits).",
		)
	}
	lines = append(lines, "", "Press f to toggle force delete")
	if confirm.deleting {
		lines = append(lines, "", m.spinner.View()+" Deleting...")
	} else {
		lines = append(lines, "Press enter/y to confirm, n/esc/q to cancel")
	}
	return lines
}

func (m *Model) tagPickerLines(width, height int) []string {
	picker := m.tagPicker
	if picker == nil {
		return nil
	}
	lines := []string{m.theme.title.Render("Tag filter")}
	total := len(m.tags) + 1
	visible := height - 3
	if visible < 1 {
		visible = 1
	}
	offset := 0
	if picker.index >= visible {
		offset = picker.index - visible + 1
	}
	for i := offset; i < total && len(lines) < height-1; i++ {
		marker := "  "
		if i == picker.index {
			marker = "> "
		}
		var text string
		if i == 0 {
			text = "All tags"
		} else {
			tag := m.tags[i-1]
			text = tag.Tag + " (" + itoa(tag.Count) + ")"
		}
		line := marker + truncateDisplay(text, width-2)
		if i == picker.index {
			line = m.theme.selectedRow(padRight(line, width))
		}
		lines = append(lines, line)
	}
	lines = append(lines, "Press enter to apply, esc to cancel")
	return lines
}

func (m *Model) syncBodyLines(width, height int) []string {
	state := m.syncModal
	if state == nil {
		return nil
	}
	header := m.syncModalHeaderLines()
	progressHeight := height - len(header) - 2
	if progressHeight < 1 {
		progressHeight = 1
	}
	state.viewport.SetWidth(width)
	state.viewport.SetHeight(progressHeight)
	hint := "Press enter to run, d to toggle dry-run, esc to close"
	switch {
	case state.running:
		hint = "Press esc to cancel"
	case state.finished:
		hint = "Press esc/q to close"
	case state.configStatus == configLoading || state.configStatus == configNotConfigured || state.configStatus == configError:
		hint = "Press esc to close"
	}
	lines := append([]string{}, header...)
	lines = append(lines, splitLines(state.viewport.View())...)
	lines = append(lines, "", hint)
	return lines
}

func (m *Model) purgeBodyLines(width, height int) []string {
	state := m.purgeModal
	if state == nil {
		return nil
	}
	header := m.purgeModalHeaderLines()
	progressHeight := height - len(header) - 2
	if progressHeight < 1 {
		progressHeight = 1
	}
	state.viewport.SetWidth(width)
	state.viewport.SetHeight(progressHeight)
	hint := "Press enter/y to run, d to toggle dry-run, esc to cancel/close"
	switch {
	case state.running:
		hint = "Press esc to cancel"
	case state.finished:
		hint = "Press esc/q to close"
	case state.configStatus == configLoading || state.configStatus == configError:
		hint = "Press esc to close"
	}
	lines := append([]string{}, header...)
	lines = append(lines, splitLines(state.viewport.View())...)
	lines = append(lines, "", hint)
	return lines
}

func (m *Model) backupBodyLines(width, _ int) []string {
	state := m.backupModal
	if state == nil {
		return nil
	}
	lines := []string{
		m.theme.title.Render("Backup"),
		"",
		"Directory:",
		"  " + truncateDisplay(m.renderInput(state.input), width-2),
		"",
	}
	if state.running {
		lines = append(lines, m.spinner.View()+" Creating backup...")
		lines = append(lines, "", "Press esc to cancel")
	} else {
		if state.result != "" {
			style := m.theme.errorText
			if state.resultOK {
				style = m.theme.successText
			}
			for _, line := range errtext.Lines(state.result) {
				lines = append(lines, style(line))
			}
		}
		lines = append(lines, "", "Press enter to create backup, esc to close")
	}
	return lines
}

func (m *Model) exportBodyLines(width, _ int) []string {
	state := m.exportModal
	if state == nil {
		return nil
	}
	lines := []string{
		m.theme.title.Render("Export links"),
		"",
		"File path:",
		"  " + truncateDisplay(m.renderInput(state.input), width-2),
		"",
	}
	if state.running {
		lines = append(lines, m.spinner.View()+" Exporting...")
		lines = append(lines, "", "Press esc to cancel")
	} else {
		if state.result != "" {
			style := m.theme.errorText
			if state.resultOK {
				style = m.theme.successText
			}
			for _, line := range errtext.Lines(state.result) {
				lines = append(lines, style(line))
			}
		}
		lines = append(lines, "", "Press enter to export, esc to close")
	}
	return lines
}

func (m *Model) importBodyLines(width, _ int) []string {
	state := m.importModal
	if state == nil {
		return nil
	}
	switch state.step {
	case importStepInput:
		lines := []string{
			m.theme.title.Render("Import links"),
			"",
			"Path:",
			"  " + truncateDisplay(m.renderInput(state.input), width-2),
			"",
		}
		if state.errorText != "" {
			lines = append(lines, m.theme.errorText("Error: "+state.errorText), "")
		}
		if state.busy {
			lines = append(lines, m.spinner.View()+" Loading preview...")
			lines = append(lines, "", "Press esc to cancel")
		} else {
			lines = append(lines, "Press enter to load preview, esc to cancel")
		}
		return lines
	case importStepPreview:
		lines := []string{
			m.theme.title.Render("Import preview"),
			"Mode: " + state.mode + " (press m to toggle)",
		}
		if state.summary != "" {
			lines = append(lines, state.summary)
		}
		if state.errorText != "" {
			lines = append(lines, m.theme.errorText("Error: "+state.errorText))
		}
		lines = append(lines, "")
		lines = append(lines, splitLines(state.viewport.View())...)
		if state.busy {
			lines = append(lines, m.spinner.View()+" Working...")
			lines = append(lines, "", "Press esc to cancel")
		} else {
			lines = append(lines, "", "Press enter to import, m to toggle mode, esc to cancel, j/k/pgup/pgdn to scroll")
		}
		return lines
	case importStepResult:
		summary := state.summary
		if state.resultOK {
			summary = m.theme.successText(summary)
		}
		lines := []string{
			m.theme.title.Render("Import result"),
			"",
			summary,
		}
		if state.errorText != "" {
			lines = append(lines, m.theme.errorText("Error: "+state.errorText))
		}
		lines = append(lines, "", "Press esc/q to close")
		return lines
	default:
		return nil
	}
}
