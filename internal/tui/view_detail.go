package tui

import (
	"strings"

	"github.com/fazaimron27/bmark-tui/internal/sanitize"
	"github.com/fazaimron27/bmark-tui/internal/store"
)

func (m *Model) detailBody(width int) []string {
	link := m.currentLink()
	if link == nil {
		return []string{"No bookmark selected."}
	}
	innerW := width - 4
	if innerW < 10 {
		innerW = 10
	}
	lines := make([]string, 0, 10)

	alias := truncateDisplay(sanitize.Line(link.ShortAlias), innerW)
	tags := sanitize.Line(link.Tags)
	if tags == "" {
		tags = "—"
	}
	aliasW := displayWidth(alias)
	tagsW := displayWidth(tags)
	if aliasW+2+tagsW <= innerW {
		heading := "  " + m.theme.headerText(alias) + strings.Repeat(" ", innerW-aliasW-tagsW) + m.theme.accentText(tags)
		lines = append(lines, heading)
	} else {
		lines = append(lines, "  "+m.theme.headerText(alias))
		lines = append(lines, "  "+m.theme.accentText(truncateDisplay(tags, innerW-2)))
	}

	urlWidth := width - 4
	if urlWidth < 10 {
		urlWidth = 10
	}
	for _, line := range wrapDisplay(sanitize.Line(link.OriginalURL), urlWidth) {
		lines = append(lines, "  "+line)
	}

	ruleW := innerW - 2
	if ruleW < 1 {
		ruleW = 1
	}
	lines = append(lines, "  "+m.theme.borderText(strings.Repeat("─", ruleW)))
	lines = append(lines,
		"  "+m.theme.mutedText("Visits:")+"    "+itoa(link.VisitCount),
		"  "+m.theme.mutedText("Inserted:")+"  "+store.FormatTime(link.InsertedAt),
		"  "+m.theme.mutedText("Updated:")+"   "+store.FormatTime(link.UpdatedAt),
	)
	return lines
}
