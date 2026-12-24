package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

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
	header := m.renderHeaderLines()
	body := fitLines(m.bodyLines(width, bodyHeight), bodyHeight)
	status := m.renderStatusLine(width)
	footer := m.renderFooterLine(width)

	out := make([]string, 0, height)
	out = append(out, header...)
	out = append(out, body...)
	out = append(out, status, footer)
	if len(out) > height {
		out = out[:height]
	}
	for len(out) < height {
		out = append(out, "")
	}

	for i := range out {
		if displayWidth(out[i]) > width {
			out[i] = lipgloss.NewStyle().MaxWidth(width).Render(out[i])
		}
		out[i] = padRight(out[i], width)
	}

	return strings.Join(out, "\n")
}

func (m *Model) headerParts() (left, meta, filters string) {
	left = m.versionLabel() + " · " + m.viewName()
	meta = m.linkCountLabel() + " · sort: " + m.filter.Sort
	if m.anyLoading() {
		meta += " · " + m.spinner.View() + " loading"
	}
	var chips []string
	if search := m.filterChipValue("search"); search != "" {
		chips = append(chips, "search: "+search)
	}
	if prefix := m.filterChipValue("prefix"); prefix != "" {
		chips = append(chips, "prefix: "+prefix)
	}
	if m.filter.Tag != "" {
		chips = append(chips, "tag: "+m.filter.Tag)
	}
	filters = strings.Join(chips, " · ")
	return left, meta, filters
}

func (m *Model) headerHasDivider() bool {
	return m.height >= 12
}

func alignHeaderLine(left, meta string, width int) string {
	leftW := displayWidth(left)
	metaW := displayWidth(meta)
	if leftW+1+metaW <= width {
		return left + strings.Repeat(" ", width-leftW-metaW) + meta
	}
	return left + " · " + meta
}

func (m *Model) headerLines() []string {
	left, meta, filters := m.headerParts()
	lines := []string{alignHeaderLine(left, meta, m.bodyWidth())}
	if filters != "" {
		lines = append(lines, "filters: "+filters)
	}
	if m.headerHasDivider() {
		lines = append(lines, strings.Repeat("─", m.bodyWidth()))
	}
	return lines
}

func (m *Model) renderHeaderLines() []string {
	width := m.bodyWidth()
	left, meta, filters := m.headerParts()
	lines := make([]string, 0, 3)
	if displayWidth(left)+1+displayWidth(meta) <= width {
		gap := width - displayWidth(left) - displayWidth(meta)
		lines = append(lines, m.theme.titleText(left)+strings.Repeat(" ", gap)+m.theme.mutedText(meta))
	} else {
		line := truncateDisplay(left+" · "+meta, width)
		lines = append(lines, m.theme.headerText(line))
	}
	if filters != "" {
		label := "filters: "
		if displayWidth(label)+displayWidth(filters) <= width {
			lines = append(lines, m.theme.mutedText(label)+m.theme.accentText(filters))
		} else {
			lines = append(lines, m.theme.accentText(truncateDisplay(label+filters, width)))
		}
	}
	if m.headerHasDivider() {
		lines = append(lines, m.theme.borderText(strings.Repeat("─", width)))
	}
	return lines
}

func (m *Model) renderStatusLine(width int) string {
	if m.errorBanner != "" {
		text := strings.Join(errtext.Lines(m.errorBanner), " ")
		if text != "" {
			text = "Error: " + text
		}
		return m.theme.errorText(truncateDisplay(text, width))
	}
	if m.toast != "" {
		prefix := "✓ "
		if m.toastWarn {
			prefix = "! "
		}
		text := truncateDisplay(prefix+m.toast, width)
		if m.toastWarn {
			return m.theme.warningText(text)
		}
		return m.theme.successText(text)
	}
	return ""
}

func (m *Model) renderFooterLine(width int) string {
	if m.toastHint != "" {
		return m.theme.mutedText(truncateDisplay(m.toastHint, width))
	}
	parts := footerHintPartsFor(m.footerActions()...)
	help := footerHint{Key: "?", Label: "all keys"}
	helpWidth := displayWidth(help.Key) + 1 + displayWidth(help.Label)

	chosen := make([]footerHint, 0, len(parts)+1)
	used := 0
	for _, part := range parts {
		partWidth := displayWidth(part.Key) + 1 + displayWidth(part.Label)
		sep := 0
		if len(chosen) > 0 {
			sep = 3 // " · "
		}
		if used+sep+partWidth+3+helpWidth <= width {
			chosen = append(chosen, part)
			used += sep + partWidth
		} else {
			break
		}
	}
	sep := 0
	if len(chosen) > 0 {
		sep = 3
	}
	if used+sep+helpWidth > width {
		help.Label = "help"
		helpWidth = displayWidth(help.Key) + 1 + displayWidth(help.Label)
	}
	if used+sep+helpWidth <= width || len(chosen) == 0 {
		chosen = append(chosen, help)
	}
	return m.renderHintParts(chosen)
}

func (m *Model) renderHintParts(parts []footerHint) string {
	var b strings.Builder
	for i, part := range parts {
		if i > 0 {
			b.WriteString(m.theme.mutedText(" · "))
		}
		b.WriteString(m.theme.keyText(part.Key))
		b.WriteString(" ")
		b.WriteString(m.theme.mutedText(part.Label))
	}
	return b.String()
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

func modalCardWidth(maxWidth int) int {
	if maxWidth <= 0 {
		return 1
	}
	w := maxWidth - 4
	if w > 74 {
		w = 74
	}
	if w < 24 {
		w = maxWidth
	}
	if w > maxWidth {
		w = maxWidth
	}
	return w
}

func (m *Model) renderCard(width, height int, title string, content []string) []string {
	cardW := modalCardWidth(width)
	innerW := cardW - 4
	if innerW < 10 || height < 3 {
		return m.renderCardFallback(width, content)
	}

	trimmed := make([]string, 0, len(content))
	for _, line := range content {
		if displayWidth(line) > innerW {
			line = lipgloss.NewStyle().MaxWidth(innerW).Render(line)
		}
		trimmed = append(trimmed, line)
	}
	body := make([]string, 0, len(trimmed)+2)
	body = append(body, "")
	body = append(body, trimmed...)
	body = append(body, "")
	if len(body)+2 > height {
		return m.renderCardFallback(width, content)
	}

	titleMax := cardW - 6
	if titleMax < 1 {
		titleMax = 1
	}
	title = truncateDisplay(title, titleMax)
	left := "─ " + title + " "
	dashes := cardW - 2 - displayWidth(left)
	if dashes < 0 {
		dashes = 0
	}
	top := "╭" + left + strings.Repeat("─", dashes) + "╮"
	bottom := "╰" + strings.Repeat("─", cardW-2) + "╯"

	cardLines := make([]string, 0, len(body)+2)
	cardLines = append(cardLines, m.theme.titleText(top))
	for _, line := range body {
		cardLines = append(cardLines, "│ "+padRight(line, innerW)+" │")
	}
	cardLines = append(cardLines, m.theme.borderText(bottom))

	padLeft := (width - cardW) / 2
	if padLeft < 0 {
		padLeft = 0
	}
	prefix := strings.Repeat(" ", padLeft)
	for i := range cardLines {
		cardLines[i] = prefix + cardLines[i]
	}
	if topPad := (height - len(cardLines)) / 2; topPad > 0 {
		blanks := make([]string, topPad)
		cardLines = append(blanks, cardLines...)
	}
	return cardLines
}

func (m *Model) renderCardFallback(width int, content []string) []string {
	lines := make([]string, 0, len(content))
	for _, line := range content {
		line = "  " + line
		if displayWidth(line) > width {
			line = lipgloss.NewStyle().MaxWidth(width).Render(line)
		}
		lines = append(lines, line)
	}
	return lines
}

func (m *Model) bodyLines(width, height int) []string {
	switch m.overlay {
	case overlayHelp:
		return m.helpBody(width, height)
	case overlayForm:
		return m.formLines(width, height)
	case overlayConfirmDelete:
		return m.confirmDeleteLines(width, height)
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

func cardInnerWidth(width int) int {
	inner := modalCardWidth(width) - 4
	if inner < 10 {
		inner = width - 4
	}
	if inner < 4 {
		inner = 4
	}
	return inner
}

func (m *Model) confirmDeleteLines(width, height int) []string {
	confirm := m.confirm
	if confirm == nil {
		return nil
	}
	innerW := cardInnerWidth(width)
	lines := []string{
		"Alias: " + confirm.alias,
		"URL:",
	}
	urlWidth := innerW - 2
	if urlWidth < 10 {
		urlWidth = 10
	}
	for _, line := range wrapDisplay(confirm.url, urlWidth) {
		lines = append(lines, "  "+line)
	}
	lines = append(lines, "")
	if confirm.force {
		lines = append(lines,
			m.theme.warningText(truncateDisplay("Mode: FORCE delete (hard delete now; cannot sync/restore)", innerW)),
			m.theme.warningText(truncateDisplay("WARNING: this cannot be undone or restored.", innerW)),
		)
	} else {
		lines = append(lines,
			truncateDisplay("Mode: soft delete (tombstone; syncs deletion)", innerW),
			truncateDisplay("Soft-deleted links can be recreated with add (resets visits).", innerW),
		)
	}
	lines = append(lines, truncateDisplay("Press f to toggle force delete", innerW))
	if confirm.deleting {
		lines = append(lines, "", m.spinner.View()+" Deleting...")
	} else {
		lines = append(lines, "Press enter/y to confirm, n/esc/q to cancel")
	}
	return m.renderCard(width, height, "Delete bookmark", lines)
}

func (m *Model) tagPickerLines(width, height int) []string {
	picker := m.tagPicker
	if picker == nil {
		return nil
	}
	innerW := cardInnerWidth(width)
	content := make([]string, 0, len(m.tags)+1)
	total := len(m.tags) + 1
	visible := height - 4
	if visible < 1 {
		visible = 1
	}
	offset := 0
	if picker.index >= visible {
		offset = picker.index - visible + 1
	}
	for i := offset; i < total && len(content) < visible; i++ {
		marker := "  "
		if i == picker.index {
			marker = "> "
		}
		left := "All tags"
		right := ""
		if i > 0 {
			tag := m.tags[i-1]
			left = tag.Tag
			right = "(" + itoa(tag.Count) + ")"
		}
		rightW := displayWidth(right)
		leftW := innerW - 2 - rightW
		if right != "" {
			leftW--
		}
		if leftW < 1 {
			leftW = 1
		}
		line := marker + padRight(truncateDisplay(left, leftW), leftW)
		if right != "" {
			line += " " + right
		}
		line = padRight(truncateDisplay(line, innerW), innerW)
		if i == picker.index {
			line = m.theme.selectedRow(line)
		}
		content = append(content, line)
	}
	return m.renderCard(width, height, "Tag filter", content)
}

func (m *Model) syncBodyLines(width, height int) []string {
	state := m.syncModal
	if state == nil {
		return nil
	}
	header := m.syncModalHeaderLines()
	progressHeight := height - len(header)
	if progressHeight < 1 {
		progressHeight = 1
	}
	state.viewport.SetWidth(width)
	state.viewport.SetHeight(progressHeight)
	lines := append([]string{}, header...)
	lines = append(lines, splitLines(state.viewport.View())...)
	return lines
}

func (m *Model) purgeBodyLines(width, height int) []string {
	state := m.purgeModal
	if state == nil {
		return nil
	}
	header := m.purgeModalHeaderLines()
	progressHeight := height - len(header)
	if progressHeight < 1 {
		progressHeight = 1
	}
	state.viewport.SetWidth(width)
	state.viewport.SetHeight(progressHeight)
	lines := append([]string{}, header...)
	lines = append(lines, splitLines(state.viewport.View())...)
	return lines
}

func (m *Model) cardInputLine(rendered string, innerW int) string {
	line := "  " + rendered
	if displayWidth(line) > innerW {
		line = lipgloss.NewStyle().MaxWidth(innerW).Render(line)
	}
	return line
}

func (m *Model) backupBodyLines(width, height int) []string {
	state := m.backupModal
	if state == nil {
		return nil
	}
	innerW := cardInnerWidth(width)
	lines := []string{
		"Directory:",
		m.cardInputLine(m.renderInput(state.input), innerW),
	}
	if state.running {
		lines = append(lines, "", m.spinner.View()+" Creating backup...")
	} else if state.result != "" {
		lines = append(lines, "")
		style := m.theme.errorText
		if state.resultOK {
			style = m.theme.successText
		}
		for _, raw := range errtext.Lines(state.result) {
			for _, line := range wrapWords(raw, innerW) {
				lines = append(lines, style(line))
			}
		}
	}
	return m.renderCard(width, height, "Backup", lines)
}

func (m *Model) exportBodyLines(width, height int) []string {
	state := m.exportModal
	if state == nil {
		return nil
	}
	innerW := cardInnerWidth(width)
	lines := []string{
		"File path:",
		m.cardInputLine(m.renderInput(state.input), innerW),
	}
	if state.running {
		lines = append(lines, "", m.spinner.View()+" Exporting...")
	} else if state.result != "" {
		lines = append(lines, "")
		style := m.theme.errorText
		if state.resultOK {
			style = m.theme.successText
		}
		for _, raw := range errtext.Lines(state.result) {
			for _, line := range wrapWords(raw, innerW) {
				lines = append(lines, style(line))
			}
		}
	}
	return m.renderCard(width, height, "Export links", lines)
}

func (m *Model) importBodyLines(width, height int) []string {
	state := m.importModal
	if state == nil {
		return nil
	}
	innerW := cardInnerWidth(width)
	switch state.step {
	case importStepInput:
		lines := []string{
			"Path:",
			m.cardInputLine(m.renderInput(state.input), innerW),
		}
		if state.errorText != "" {
			lines = append(lines, "")
			for _, line := range wrapWords("Error: "+state.errorText, innerW) {
				lines = append(lines, m.theme.errorText(line))
			}
		}
		if state.busy {
			lines = append(lines, "", m.spinner.View()+" Loading preview...")
		}
		return m.renderCard(width, height, "Import links", lines)
	case importStepPreview:
		lines := []string{
			m.theme.headerText("Import preview"),
			m.theme.mutedText("Mode: ") + m.theme.accentText(state.mode) + m.theme.mutedText(" (m toggles)"),
		}
		if state.summary != "" {
			lines = append(lines, m.theme.mutedText(state.summary))
		}
		if state.errorText != "" {
			for _, line := range wrapWords("Error: "+state.errorText, width) {
				lines = append(lines, m.theme.errorText(line))
			}
		}
		lines = append(lines, "")
		headerLen := len(lines)
		reserve := 0
		if state.busy {
			reserve = 1
		}
		viewportHeight := height - headerLen - reserve
		if viewportHeight < 1 {
			viewportHeight = 1
		}
		state.viewport.SetWidth(width)
		state.viewport.SetHeight(viewportHeight)
		state.viewport.SetContent(strings.Join(m.importPreviewContent(width), "\n"))
		lines = append(lines, splitLines(state.viewport.View())...)
		if state.busy {
			lines = append(lines, m.spinner.View()+" Working...")
		}
		return lines
	case importStepResult:
		style := m.theme.errorText
		if state.resultOK {
			style = m.theme.successText
		}
		lines := []string{}
		if state.summary != "" {
			for _, raw := range errtext.Lines(state.summary) {
				for _, line := range wrapWords(raw, innerW) {
					lines = append(lines, style(line))
				}
			}
		}
		if state.errorText != "" {
			lines = append(lines, "")
			for _, line := range wrapWords("Error: "+state.errorText, innerW) {
				lines = append(lines, m.theme.errorText(line))
			}
		}
		return m.renderCard(width, height, "Import result", lines)
	default:
		return nil
	}
}
