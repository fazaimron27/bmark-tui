package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/fazaimron27/bmark-tui/internal/sanitize"
)

const (
	// viewsSidebarMinWidth keeps the sidebar out of narrow terminals, where
	// the existing f tag picker overlay remains the Views fallback. At 100
	// columns the list pane still gets 80 columns for all table columns.
	viewsSidebarMinWidth  = 100
	viewsSidebarWidthCols = 17
)

type viewKind int

const (
	viewAll viewKind = iota
	viewUntagged
	viewTag
)

type viewEntry struct {
	kind  viewKind
	tag   string
	label string
	count int
}

func (m *Model) viewsSidebarVisible() bool {
	return m.screen == screenList && m.overlay == overlayNone && m.bodyWidth() >= viewsSidebarMinWidth
}

func (m *Model) viewEntries() []viewEntry {
	entries := make([]viewEntry, 0, len(m.tags)+2)
	entries = append(entries,
		viewEntry{kind: viewAll, label: "All", count: m.viewCounts.Total},
		viewEntry{kind: viewUntagged, label: "Untagged", count: m.viewCounts.Untagged},
	)
	for _, tag := range m.tags {
		entries = append(entries, viewEntry{kind: viewTag, tag: tag.Tag, label: tag.Tag, count: tag.Count})
	}
	return entries
}

func (m *Model) activeViewIndex() int {
	if m.filter.Untagged {
		return 1
	}
	if m.filter.Tag != "" {
		for i, entry := range m.tags {
			if strings.EqualFold(entry.Tag, m.filter.Tag) {
				return i + 2
			}
		}
		return -1
	}
	return 0
}

func (m *Model) focusViewsSidebar() {
	m.viewFocus = true
	if m.activeViewIndex() < 0 {
		m.viewOffset = 0
	}
}

func (m *Model) applyView(entry viewEntry) tea.Cmd {
	var changed bool
	switch entry.kind {
	case viewAll:
		changed = m.filter.Tag != "" || m.filter.Untagged
		m.filter.Tag = ""
		m.filter.Untagged = false
	case viewUntagged:
		changed = m.filter.Tag != "" || !m.filter.Untagged
		m.filter.Tag = ""
		m.filter.Untagged = true
	case viewTag:
		changed = m.filter.Untagged || !strings.EqualFold(m.filter.Tag, entry.tag)
		m.filter.Tag = entry.tag
		m.filter.Untagged = false
	}
	if !changed {
		return nil
	}
	return m.reloadLinksPreservingSelection()
}

func (m *Model) setViewIndex(index int) tea.Cmd {
	entries := m.viewEntries()
	if len(entries) == 0 {
		return nil
	}
	if index < 0 {
		index = 0
	}
	if index >= len(entries) {
		index = len(entries) - 1
	}
	return m.applyView(entries[index])
}

func (m *Model) moveView(delta int) tea.Cmd {
	index := m.activeViewIndex()
	if index < 0 {
		index = 0
	}
	return m.setViewIndex(index + delta)
}

func (m *Model) updateViewsSidebar(msg tea.KeyPressMsg) tea.Cmd {
	switch {
	case isKey(msg, "q"):
		m.quit()
		return tea.Quit
	case matchAction(msg, actionFocusList),
		matchAction(msg, actionTag),
		matchAction(msg, actionPickerSelect),
		matchAction(msg, actionPickerClose):
		m.viewFocus = false
		return nil
	case matchAction(msg, actionUp):
		return m.moveView(-1)
	case matchAction(msg, actionDown):
		return m.moveView(1)
	case matchAction(msg, actionFirst):
		return m.setViewIndex(0)
	case matchAction(msg, actionLast):
		return m.setViewIndex(len(m.viewEntries()) - 1)
	case matchAction(msg, actionPickerPgUp):
		return m.moveView(-5)
	case matchAction(msg, actionPickerPgDown):
		return m.moveView(5)
	default:
		return nil
	}
}

func viewEntryLine(width int, entry viewEntry, active bool, theme theme) string {
	marker := "  "
	if active {
		marker = "> "
	}
	right := "(" + itoa(entry.count) + ")"
	leftW := width - 2 - displayWidth(right) - 1
	if leftW < 1 {
		leftW = 1
	}
	line := marker + padRight(truncateDisplay(sanitize.Line(entry.label), leftW), leftW)
	if displayWidth(line)+1+displayWidth(right) <= width {
		line += " " + right
	}
	line = padRight(truncateDisplay(line, width), width)
	if active {
		return theme.selectedRow(line)
	}
	return line
}

func (m *Model) renderViewsSidebar(width, height int) []string {
	if height < 1 {
		height = 1
	}
	entries := m.viewEntries()
	active := m.activeViewIndex()
	if active < 0 {
		active = 0
	}

	lines := make([]string, 0, height)
	heading := padRight(truncateDisplay("VIEWS", width), width)
	lines = append(lines, m.theme.mutedText(heading))
	if height >= 2 {
		lines = append(lines, m.theme.borderText(strings.Repeat("─", width)))
	}
	visible := height - len(lines)
	if visible < 1 {
		visible = 1
	}
	if active < m.viewOffset {
		m.viewOffset = active
	}
	if active >= m.viewOffset+visible {
		m.viewOffset = active - visible + 1
	}
	maxOffset := len(entries) - visible
	if maxOffset < 0 {
		maxOffset = 0
	}
	if m.viewOffset > maxOffset {
		m.viewOffset = maxOffset
	}
	if m.viewOffset < 0 {
		m.viewOffset = 0
	}
	end := m.viewOffset + visible
	if end > len(entries) {
		end = len(entries)
	}
	for i := m.viewOffset; i < end && len(lines) < height; i++ {
		lines = append(lines, viewEntryLine(width, entries[i], i == active, m.theme))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}

func joinViewsSidebar(sidebar, content []string, sidebarW, width int) []string {
	lineCount := len(sidebar)
	if len(content) > lineCount {
		lineCount = len(content)
	}
	lines := make([]string, lineCount)
	for i := 0; i < lineCount; i++ {
		left := ""
		if i < len(sidebar) {
			left = sidebar[i]
		}
		right := ""
		if i < len(content) {
			right = content[i]
		}
		line := padRight(left, sidebarW) + " │ " + right
		if displayWidth(line) > width {
			line = lipgloss.NewStyle().MaxWidth(width).Render(line)
		}
		lines[i] = line
	}
	return lines
}
