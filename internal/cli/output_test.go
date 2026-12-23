package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mattn/go-runewidth"

	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/store"
)

func TestRenderLinksTableAlignmentWithWideCharacters(t *testing.T) {
	t.Parallel()

	links := []model.Link{
		{
			ShortAlias:  "日本",
			OriginalURL: "https://example.com/日本語",
			Tags:        "タグ",
			VisitCount:  3,
		},
		{
			ShortAlias:  "gh",
			OriginalURL: "https://github.com",
			Tags:        "",
			VisitCount:  1,
		},
	}

	var buf bytes.Buffer
	renderLinks(&buf, links)

	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("lines = %d, want 4\n%s", len(lines), buf.String())
	}
	wantWidth := runewidth.StringWidth(lines[0])
	for i, line := range lines {
		if got := runewidth.StringWidth(line); got != wantWidth {
			t.Errorf("line %d display width = %d, want %d: %q", i, got, wantWidth, line)
		}
	}
	if !strings.Contains(buf.String(), "日本") || !strings.Contains(buf.String(), "タグ") {
		t.Fatalf("output missing wide cells:\n%s", buf.String())
	}
}

func TestDisplayURLTruncation(t *testing.T) {
	t.Parallel()

	ascii := "https://example.com/" + strings.Repeat("a", 60)
	if got, want := displayURL(ascii), ascii[:57]+"..."; got != want {
		t.Fatalf("displayURL(ascii) = %q, want %q", got, want)
	}
	if got := displayURL(strings.Repeat("a", 60)); got != strings.Repeat("a", 60) {
		t.Fatalf("displayURL(60 chars) truncated to %q", got)
	}

	// Wide characters are truncated by terminal display width rather than
	// Elixir String.length code points (recorded deviation).
	wide := strings.Repeat("界", 40)
	got := displayURL(wide)
	if !strings.HasSuffix(got, "...") {
		t.Fatalf("displayURL(wide) = %q, want ... suffix", got)
	}
	if width := runewidth.StringWidth(got); width > maxURLLength {
		t.Fatalf("displayURL(wide) display width = %d, want <= %d", width, maxURLLength)
	}
}

func TestRenderTagsTableAlignmentWithWideCharacters(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	renderTags(&buf, []store.TagCount{
		{Tag: "日本語", Count: 12},
		{Tag: "dev", Count: 1},
	})

	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("lines = %d, want 4\n%s", len(lines), buf.String())
	}
	wantWidth := runewidth.StringWidth(lines[0])
	for i, line := range lines {
		if got := runewidth.StringWidth(line); got != wantWidth {
			t.Errorf("line %d display width = %d, want %d: %q", i, got, wantWidth, line)
		}
	}
}

func TestJSONOutputDoesNotEscapeHTML(t *testing.T) {
	t.Parallel()

	link := model.Link{
		ShortAlias:  "gh",
		OriginalURL: "https://example.com/search?a=1&b=2",
		Tags:        "dev",
		VisitCount:  3,
	}

	var buf bytes.Buffer
	if err := renderLinkJSON(&buf, link); err != nil {
		t.Fatalf("renderLinkJSON() error = %v", err)
	}
	if !strings.Contains(buf.String(), `https://example.com/search?a=1&b=2`) {
		t.Fatalf("JSON escaped ampersand: %s", buf.String())
	}
	if !strings.HasSuffix(buf.String(), "\n") {
		t.Fatal("JSON output missing trailing newline")
	}

	var decoded map[string]any
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("JSON is invalid: %v", err)
	}
	tags, ok := decoded["tags"].([]any)
	if !ok || len(tags) != 1 || tags[0] != "dev" {
		t.Fatalf("tags = %#v", decoded["tags"])
	}
}
