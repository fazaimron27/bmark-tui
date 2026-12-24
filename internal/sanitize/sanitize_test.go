package sanitize

import (
	"strings"
	"testing"
)

func TestLine(t *testing.T) {
	t.Parallel()

	got := Line("alias\x1b[31m\r\nnext\x00\tend\x7f\u0085")
	for _, bad := range []string{"\x1b", "\r", "\n", "\x00", "\t", "\x7f", "\u0085"} {
		if strings.Contains(got, bad) {
			t.Fatalf("Line() = %q still contains control %q", got, bad)
		}
	}
	if !strings.Contains(got, "?[31m") {
		t.Fatalf("Line() = %q, want ESC replaced with '?'", got)
	}
	if clean := "plain 日本語 🚀"; Line(clean) != clean {
		t.Fatalf("Line() altered safe text: %q", Line(clean))
	}
}

func TestTextPreservesNewlines(t *testing.T) {
	t.Parallel()

	got := Text("line1\nline2\x1b[2J\r\nline3")
	if !strings.Contains(got, "line1\nline2") {
		t.Fatalf("Text() = %q, want newline preserved", got)
	}
	if strings.Contains(got, "\x1b") || strings.Contains(got, "\r") {
		t.Fatalf("Text() = %q still contains control characters", got)
	}
}
