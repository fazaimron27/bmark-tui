package tui

import (
	"strconv"

	"github.com/fazaimron27/bmark-tui/internal/model"
)

type listColumns struct {
	aliasW   int
	urlW     int
	tagsW    int
	visitsW  int
	showURL  bool
	showTags bool
}

func computeListColumns(width int) listColumns {
	if width < 1 {
		width = 1
	}
	avail := width - 2 // selection marker "> " / "  "
	if avail < 4 {
		avail = 4
	}
	cols := listColumns{visitsW: 6}
	switch {
	case width >= 80:
		cols.showURL = true
		cols.showTags = true
		cols.aliasW = 18
		cols.tagsW = 20
		cols.urlW = avail - cols.aliasW - cols.tagsW - cols.visitsW - 3
		if cols.urlW < 10 {
			cols.showTags = false
			cols.urlW = avail - cols.aliasW - cols.visitsW - 2
		}
	case width >= 60:
		cols.showURL = true
		cols.aliasW = 18
		cols.urlW = avail - cols.aliasW - cols.visitsW - 2
	default:
		cols.aliasW = avail - cols.visitsW - 1
	}
	if cols.aliasW < 4 {
		cols.aliasW = 4
	}
	if cols.urlW < 0 {
		cols.urlW = 0
	}
	return cols
}

func listHeaderLine(width int) string {
	cols := computeListColumns(width)
	line := "  " + padRight("ALIAS", cols.aliasW)
	if cols.showURL {
		line += " " + padRight("URL", cols.urlW)
	}
	if cols.showTags {
		line += " " + padRight("TAGS", cols.tagsW)
	}
	line += " " + padRight("VISITS", cols.visitsW)
	return padRight(truncateDisplay(line, width), width)
}

func listRowLine(width int, link model.Link, selected bool) string {
	cols := computeListColumns(width)
	marker := "  "
	if selected {
		marker = "> "
	}
	line := marker + padRight(truncateDisplay(link.ShortAlias, cols.aliasW), cols.aliasW)
	if cols.showURL {
		line += " " + padRight(truncateDisplay(link.OriginalURL, cols.urlW), cols.urlW)
	}
	if cols.showTags {
		tags := link.Tags
		if tags == "" {
			tags = "-"
		}
		line += " " + padRight(truncateDisplay(tags, cols.tagsW), cols.tagsW)
	}
	line += " " + padLeft(strconv.Itoa(link.VisitCount), cols.visitsW)
	return padRight(truncateDisplay(line, width), width)
}

// linkTableLines renders the shared list/preview table without selection
// styling. selected < 0 renders no selected row.
func linkTableLines(width int, links []model.Link, selected int) []string {
	lines := make([]string, 0, len(links)+1)
	lines = append(lines, listHeaderLine(width))
	for i, link := range links {
		lines = append(lines, listRowLine(width, link, i == selected))
	}
	return lines
}

func (m *Model) listEmptyLines() []string {
	if !m.listLoaded && m.loadingList {
		return []string{"Loading..."}
	}
	if m.hasActiveFilters() {
		return []string{
			"No bookmarks match your filters",
			"Press c to clear filters",
		}
	}
	return []string{
		"No bookmarks saved yet",
		"Press a to add a bookmark",
	}
}

func (m *Model) listTableBody(width, height int) []string {
	if height < 1 {
		height = 1
	}
	lines := []string{listHeaderLine(width)}
	if len(m.links) == 0 {
		lines = append(lines, m.listEmptyLines()...)
		return lines
	}
	visible := height - 1
	if visible < 1 {
		visible = 1
	}
	if m.selected < m.listOffset {
		m.listOffset = m.selected
	}
	if m.selected >= m.listOffset+visible {
		m.listOffset = m.selected - visible + 1
	}
	maxOffset := len(m.links) - visible
	if maxOffset < 0 {
		maxOffset = 0
	}
	if m.listOffset > maxOffset {
		m.listOffset = maxOffset
	}
	if m.listOffset < 0 {
		m.listOffset = 0
	}
	end := m.listOffset + visible
	if end > len(m.links) {
		end = len(m.links)
	}
	for i := m.listOffset; i < end; i++ {
		line := listRowLine(width, m.links[i], i == m.selected)
		if i == m.selected {
			line = m.theme.selectedRow(line)
		}
		lines = append(lines, line)
	}
	return lines
}

func (m *Model) listBody(width, height int) []string {
	if m.overlay == overlayFilterInput && m.filterInput != nil {
		label := "Search: "
		if m.filterInput.kind == "prefix" {
			label = "Prefix: "
		}
		prompt := label + m.renderInput(m.filterInput.input)
		prompt = truncateDisplay(prompt, width)
		tableHeight := height - 1
		if tableHeight < 1 {
			tableHeight = 1
		}
		lines := []string{m.theme.accentText(prompt)}
		lines = append(lines, m.listTableBody(width, tableHeight)...)
		return lines
	}
	return m.listTableBody(width, height)
}
