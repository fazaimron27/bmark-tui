// Package sanitize removes terminal control characters from untrusted text
// before it is rendered. Stored and remote data is never modified; callers
// sanitize only at display boundaries so bookmark content cannot emit ANSI
// escape sequences or forge extra terminal lines.
package sanitize

import (
	"strings"
	"unicode"
)

// Line sanitizes a single-line display value. Control characters (including
// ESC, CR, LF, and tabs) are replaced so they cannot alter terminal state or
// inject additional rows.
func Line(value string) string {
	return sanitize(value, false)
}

// Text sanitizes multi-line display prose. Newlines are preserved as line
// separators; all other control characters are replaced.
func Text(value string) string {
	return sanitize(value, true)
}

func sanitize(value string, keepNewlines bool) string {
	clean := true
	for _, r := range value {
		if !isUnsafe(r, keepNewlines) {
			continue
		}
		clean = false
		break
	}
	if clean {
		return value
	}

	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		if !isUnsafe(r, keepNewlines) {
			b.WriteRune(r)
			continue
		}
		switch r {
		case '\t', '\r', '\n':
			b.WriteByte(' ')
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}

func isUnsafe(r rune, keepNewlines bool) bool {
	if r == '\n' && keepNewlines {
		return false
	}
	return unicode.IsControl(r)
}
