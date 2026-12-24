package tui

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/mattn/go-runewidth"
)

// theme holds Lip Gloss v2 styles. In plain/no-color mode styles render text
// unchanged so snapshots and dumb terminals stay ANSI-free.
type theme struct {
	plain bool

	title    lipgloss.Style
	header   lipgloss.Style
	selected lipgloss.Style
	muted    lipgloss.Style
	accent   lipgloss.Style
	success  lipgloss.Style
	warning  lipgloss.Style
	err      lipgloss.Style
	footer   lipgloss.Style
	modal    lipgloss.Style
	key      lipgloss.Style
	border   lipgloss.Style
}

func newTheme(noColor bool) theme {
	if noColor {
		return theme{plain: true}
	}
	return theme{
		title:    lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Cyan),
		header:   lipgloss.NewStyle().Bold(true),
		selected: lipgloss.NewStyle().Reverse(true).Bold(true),
		muted:    lipgloss.NewStyle().Faint(true),
		accent:   lipgloss.NewStyle().Foreground(lipgloss.Cyan),
		success:  lipgloss.NewStyle().Foreground(lipgloss.Green),
		warning:  lipgloss.NewStyle().Foreground(lipgloss.Yellow),
		err:      lipgloss.NewStyle().Foreground(lipgloss.Red).Bold(true),
		footer:   lipgloss.NewStyle().Faint(true),
		modal:    lipgloss.NewStyle().Bold(true),
		key:      lipgloss.NewStyle().Foreground(lipgloss.Cyan).Bold(true),
		border:   lipgloss.NewStyle().Faint(true),
	}
}

func (t theme) render(style lipgloss.Style, text string) string {
	if t.plain || text == "" {
		return text
	}
	return style.Render(text)
}

func (t theme) selectedRow(text string) string {
	if t.plain {
		return text
	}
	return t.selected.Render(text)
}

func (t theme) errorText(text string) string {
	return t.render(t.err, text)
}

func (t theme) mutedText(text string) string {
	return t.render(t.muted, text)
}

func (t theme) successText(text string) string {
	return t.render(t.success, text)
}

func (t theme) warningText(text string) string {
	return t.render(t.warning, text)
}

func (t theme) accentText(text string) string {
	return t.render(t.accent, text)
}

func (t theme) keyText(text string) string {
	return t.render(t.key, text)
}

func (t theme) borderText(text string) string {
	return t.render(t.border, text)
}

func (t theme) headerText(text string) string {
	return t.render(t.header, text)
}

func (t theme) titleText(text string) string {
	return t.render(t.title, text)
}

func itoa(value int) string {
	return strconv.Itoa(value)
}

// displayWidth returns terminal cell width for a string, ignoring ANSI
// escape sequences.
func displayWidth(value string) int {
	return lipgloss.Width(value)
}

// truncateDisplay truncates value to maxWidth cells using an ASCII ellipsis.
func truncateDisplay(value string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if displayWidth(value) <= maxWidth {
		return value
	}
	if maxWidth <= 3 {
		return runewidth.Truncate(value, maxWidth, "")
	}
	return runewidth.Truncate(value, maxWidth, "...")
}

func padRight(value string, width int) string {
	padding := width - displayWidth(value)
	if padding <= 0 {
		return value
	}
	return value + strings.Repeat(" ", padding)
}

func padLeft(value string, width int) string {
	padding := width - displayWidth(value)
	if padding <= 0 {
		return value
	}
	return strings.Repeat(" ", padding) + value
}

// wrapWords wraps value at word boundaries, falling back to rune splitting for
// words longer than maxWidth. It is used for prose (help text, banners).
func wrapWords(value string, maxWidth int) []string {
	if maxWidth <= 0 {
		return []string{value}
	}
	if value == "" {
		return []string{""}
	}
	var lines []string
	for _, paragraph := range strings.Split(value, "\n") {
		if strings.TrimSpace(paragraph) == "" {
			lines = append(lines, "")
			continue
		}
		words := strings.Fields(paragraph)
		current := ""
		for _, word := range words {
			if current == "" {
				if displayWidth(word) > maxWidth {
					parts := wrapDisplay(word, maxWidth)
					lines = append(lines, parts[:len(parts)-1]...)
					current = parts[len(parts)-1]
				} else {
					current = word
				}
				continue
			}
			if displayWidth(current)+1+displayWidth(word) <= maxWidth {
				current += " " + word
				continue
			}
			lines = append(lines, current)
			if displayWidth(word) > maxWidth {
				parts := wrapDisplay(word, maxWidth)
				lines = append(lines, parts[:len(parts)-1]...)
				current = parts[len(parts)-1]
			} else {
				current = word
			}
		}
		if current != "" {
			lines = append(lines, current)
		}
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

// wrapDisplay wraps value at maxWidth cells, splitting long unbroken tokens
// (such as URLs) across lines.
func wrapDisplay(value string, maxWidth int) []string {
	if maxWidth <= 0 {
		return []string{value}
	}
	if value == "" {
		return []string{""}
	}
	var lines []string
	for _, paragraph := range strings.Split(value, "\n") {
		if paragraph == "" {
			lines = append(lines, "")
			continue
		}
		var current strings.Builder
		currentWidth := 0
		for _, r := range paragraph {
			rw := runewidth.RuneWidth(r)
			if rw < 0 {
				rw = 0
			}
			if currentWidth+rw > maxWidth && current.Len() > 0 {
				lines = append(lines, current.String())
				current.Reset()
				currentWidth = 0
			}
			current.WriteRune(r)
			currentWidth += rw
		}
		lines = append(lines, current.String())
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}
