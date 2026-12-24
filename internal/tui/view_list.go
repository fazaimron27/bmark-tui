package tui

import (
	"strconv"

	"charm.land/lipgloss/v2"

	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/sanitize"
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
		// Give alias and tags a balanced share of extra wide-terminal space
		// instead of letting the URL column absorb all of it: URL gets up to
		// half, alias gets a quarter, and tags takes the remainder.
		dataW := avail - cols.visitsW - 3
		if dataW < 10 {
			dataW = 10
		}
		cols.urlW = dataW / 2
		cols.aliasW = dataW / 4
		cols.tagsW = dataW - cols.aliasW - cols.urlW
		if cols.aliasW < 18 {
			cols.aliasW = 18
		}
		if cols.tagsW < 20 {
			cols.tagsW = 20
		}
		cols.urlW = dataW - cols.aliasW - cols.tagsW
		if cols.urlW < 10 {
			cols.showTags = false
			cols.aliasW = 18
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

func listHeaderLineWithCols(width int, cols listColumns) string {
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

func listHeaderLine(width int) string {
	return listHeaderLineWithCols(width, computeListColumns(width))
}

func listRowLineWithCols(width int, link model.Link, selected bool, cols listColumns) string {
	marker := "  "
	if selected {
		marker = "> "
	}
	alias := sanitize.Line(link.ShortAlias)
	url := sanitize.Line(link.OriginalURL)
	tags := sanitize.Line(link.Tags)
	line := marker + padRight(truncateDisplay(alias, cols.aliasW), cols.aliasW)
	if cols.showURL {
		line += " " + padRight(truncateDisplay(url, cols.urlW), cols.urlW)
	}
	if cols.showTags {
		if tags == "" {
			tags = "—"
		}
		line += " " + padRight(truncateDisplay(tags, cols.tagsW), cols.tagsW)
	}
	line += " " + padLeft(strconv.Itoa(link.VisitCount), cols.visitsW)
	return padRight(truncateDisplay(line, width), width)
}

func listRowLine(width int, link model.Link, selected bool) string {
	return listRowLineWithCols(width, link, selected, computeListColumns(width))
}

func (m *Model) listRowStyledLine(width int, link model.Link, selected bool) string {
	cols := computeListColumns(width)
	if selected {
		return m.theme.selectedRow(listRowLineWithCols(width, link, true, cols))
	}
	marker := "  "
	aliasValue := sanitize.Line(link.ShortAlias)
	urlValue := sanitize.Line(link.OriginalURL)
	tagsValue := sanitize.Line(link.Tags)
	alias := padRight(truncateDisplay(aliasValue, cols.aliasW), cols.aliasW)
	line := marker + m.theme.headerText(alias)
	if cols.showURL {
		url := padRight(truncateDisplay(urlValue, cols.urlW), cols.urlW)
		line += " " + url
	}
	if cols.showTags {
		tags := tagsValue
		if tags == "" {
			tags = "—"
		}
		tagCell := padRight(truncateDisplay(tags, cols.tagsW), cols.tagsW)
		if tagsValue == "" {
			line += " " + m.theme.mutedText(tagCell)
		} else {
			line += " " + m.theme.accentText(tagCell)
		}
	}
	visits := padLeft(strconv.Itoa(link.VisitCount), cols.visitsW)
	line += " " + m.theme.mutedText(visits)
	return padRight(line, width)
}

func (m *Model) listEmptyLines() []string {
	if !m.listLoaded && m.loadingList {
		return []string{"Loading..."}
	}
	if m.hasActiveFilters() {
		return []string{
			"",
			m.theme.headerText("No bookmarks match your filters"),
			m.theme.mutedText("Press c to clear filters"),
		}
	}
	return []string{
		"",
		m.theme.headerText("No bookmarks saved yet"),
		m.theme.mutedText("Press a to add a bookmark"),
	}
}

func (m *Model) listTableBody(width, height int) []string {
	if height < 1 {
		height = 1
	}
	lines := []string{m.theme.mutedText(listHeaderLine(width))}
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
		lines = append(lines, m.listRowStyledLine(width, m.links[i], i == m.selected))
	}
	return lines
}

func (m *Model) listBody(width, height int) []string {
	if m.overlay == overlayFilterInput && m.filterInput != nil {
		label := "Search: "
		if m.filterInput.kind == "prefix" {
			label = "Prefix: "
		}
		prompt := m.theme.accentText(label) + m.renderInput(m.filterInput.input)
		if displayWidth(prompt) > width {
			prompt = lipgloss.NewStyle().MaxWidth(width).Render(prompt)
		}
		tableHeight := height - 1
		if tableHeight < 1 {
			tableHeight = 1
		}
		lines := []string{prompt}
		lines = append(lines, m.listTableBody(width, tableHeight)...)
		return lines
	}
	if m.viewsSidebarVisible() {
		sidebarW := viewsSidebarWidthCols
		contentW := width - sidebarW - 3
		if contentW < 1 {
			contentW = 1
		}
		sidebar := m.renderViewsSidebar(sidebarW, height)
		content := m.listTableBody(contentW, height)
		return joinViewsSidebar(sidebar, content, sidebarW, width)
	}
	return m.listTableBody(width, height)
}

// importPreviewContent renders the dry-run import preview with an explicit
// action column while keeping the same column breakpoints as the main list.
func (m *Model) importPreviewContent(width int) []string {
	state := m.importModal
	if state == nil {
		return nil
	}
	if len(state.preview.Preview) == 0 {
		return []string{"(no rows)"}
	}
	actionW := 7
	cols := computeListColumns(width)
	cols.urlW -= actionW + 1
	if cols.showURL && cols.urlW < 10 {
		cols.showTags = false
	}
	if !cols.showURL {
		cols.aliasW -= actionW + 1
		if cols.aliasW < 4 {
			cols.aliasW = 4
		}
	}
	tableW := width - actionW - 1
	if tableW < 4 {
		tableW = 4
	}
	lines := make([]string, 0, len(state.preview.Preview)+1)
	actionCell := func(action string) string {
		cell := padRight(truncateDisplay(action, actionW), actionW)
		switch action {
		case "create":
			return m.theme.successText(cell)
		case "update":
			return m.theme.warningText(cell)
		case "skip":
			return m.theme.mutedText(cell)
		default:
			return m.theme.mutedText(cell)
		}
	}
	lines = append(lines, actionCell("ACTION")+" "+m.theme.mutedText(listHeaderLineWithCols(tableW, cols)))
	for _, row := range state.preview.Preview {
		link := model.Link{
			ShortAlias:  row.ShortAlias,
			OriginalURL: row.OriginalURL,
			Tags:        row.Tags,
			VisitCount:  row.VisitCount,
		}
		rowLine := listRowLineWithCols(tableW, link, false, cols)
		lines = append(lines, actionCell(row.Action)+" "+rowLine)
	}
	return lines
}
