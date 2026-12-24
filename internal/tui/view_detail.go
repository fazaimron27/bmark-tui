package tui

import (
	"github.com/fazaimron27/bmark-tui/internal/store"
)

func (m *Model) detailBody(width int) []string {
	link := m.currentLink()
	if link == nil {
		return []string{"No bookmark selected."}
	}
	urlWidth := width - 4
	if urlWidth < 10 {
		urlWidth = 10
	}
	lines := []string{
		m.theme.title.Render("Bookmark detail"),
		"",
		"Alias: " + link.ShortAlias,
		"URL:",
	}
	for _, line := range wrapDisplay(link.OriginalURL, urlWidth) {
		lines = append(lines, "  "+line)
	}
	tags := link.Tags
	if tags == "" {
		tags = "-"
	}
	lines = append(lines,
		"Tags: "+tags,
		"Visits: "+itoa(link.VisitCount),
		"Inserted: "+store.FormatTime(link.InsertedAt),
		"Updated: "+store.FormatTime(link.UpdatedAt),
		"",
		"Press e to edit, d to delete, o to open, y to copy.",
		"Press esc/h/left/backspace to return to the list.",
	)
	return lines
}
