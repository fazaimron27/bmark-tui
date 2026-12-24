package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/mattn/go-runewidth"

	"github.com/fazaimron27/bmark-tui/internal/errtext"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/purge"
	"github.com/fazaimron27/bmark-tui/internal/sanitize"
	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/sync"
)

const maxURLLength = 60

type linkJSON struct {
	ShortAlias  string   `json:"short_alias"`
	OriginalURL string   `json:"original_url"`
	Tags        []string `json:"tags"`
	VisitCount  int      `json:"visit_count"`
	InsertedAt  string   `json:"inserted_at"`
	UpdatedAt   string   `json:"updated_at"`
}

func linkToJSON(link model.Link) linkJSON {
	tags := link.TagsList()
	if tags == nil {
		tags = []string{}
	}
	return linkJSON{
		ShortAlias:  link.ShortAlias,
		OriginalURL: link.OriginalURL,
		Tags:        tags,
		VisitCount:  link.VisitCount,
		InsertedAt:  store.FormatTime(link.InsertedAt),
		UpdatedAt:   store.FormatTime(link.UpdatedAt),
	}
}

func encodeJSON(value any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeJSON(out io.Writer, value any) error {
	encoded, err := encodeJSON(value)
	if err != nil {
		return err
	}
	_, err = out.Write(encoded)
	return err
}

func renderLinkJSON(out io.Writer, link model.Link) error {
	return writeJSON(out, linkToJSON(link))
}

func renderLinksJSON(out io.Writer, links []model.Link) error {
	items := make([]linkJSON, 0, len(links))
	for _, link := range links {
		items = append(items, linkToJSON(link))
	}
	return writeJSON(out, items)
}

func renderTagsJSON(out io.Writer, tags []store.TagCount) error {
	items := make([]store.TagCount, 0, len(tags))
	items = append(items, tags...)
	return writeJSON(out, items)
}

type displayLinkRow struct {
	alias  string
	url    string
	tags   string
	visits string
}

func displayLink(link model.Link) displayLinkRow {
	return displayLinkRow{
		alias:  sanitize.Line(link.ShortAlias),
		url:    displayURL(sanitize.Line(link.OriginalURL)),
		tags:   sanitize.Line(tagList(link)),
		visits: strconv.Itoa(link.VisitCount),
	}
}

func renderLinks(out io.Writer, links []model.Link) {
	if len(links) == 0 {
		_, _ = fmt.Fprintln(out, "No bookmarks saved yet")
		return
	}

	aliasWidth := displayWidth("ALIAS")
	urlWidth := displayWidth("URL")
	tagsWidth := displayWidth("TAGS")
	visitsWidth := displayWidth("VISITS")

	rows := make([]displayLinkRow, 0, len(links))
	for _, link := range links {
		row := displayLink(link)
		rows = append(rows, row)
		aliasWidth = max(aliasWidth, displayWidth(row.alias))
		urlWidth = max(urlWidth, displayWidth(row.url))
		tagsWidth = max(tagsWidth, displayWidth(row.tags))
		visitsWidth = max(visitsWidth, displayWidth(row.visits))
	}

	_, _ = fmt.Fprintf(out, "| %s | %s | %s | %s |\n",
		padRight("ALIAS", aliasWidth),
		padRight("URL", urlWidth),
		padRight("TAGS", tagsWidth),
		padLeft("VISITS", visitsWidth),
	)
	_, _ = fmt.Fprintf(out, "|-%s-|-%s-|-%s-|-%s-|\n",
		strings.Repeat("-", aliasWidth),
		strings.Repeat("-", urlWidth),
		strings.Repeat("-", tagsWidth),
		strings.Repeat("-", visitsWidth),
	)
	for _, row := range rows {
		_, _ = fmt.Fprintf(out, "| %s | %s | %s | %s |\n",
			padRight(row.alias, aliasWidth),
			padRight(row.url, urlWidth),
			padRight(row.tags, tagsWidth),
			padLeft(row.visits, visitsWidth),
		)
	}
}

func renderTags(out io.Writer, tags []store.TagCount) {
	if len(tags) == 0 {
		_, _ = fmt.Fprintln(out, "No tags yet")
		return
	}

	type displayTagRow struct {
		tag   string
		count string
	}
	rows := make([]displayTagRow, 0, len(tags))
	tagWidth := displayWidth("TAG")
	countWidth := displayWidth("COUNT")
	for _, tag := range tags {
		row := displayTagRow{tag: sanitize.Line(tag.Tag), count: strconv.Itoa(tag.Count)}
		rows = append(rows, row)
		tagWidth = max(tagWidth, displayWidth(row.tag))
		countWidth = max(countWidth, displayWidth(row.count))
	}

	_, _ = fmt.Fprintf(out, "| %s | %s |\n",
		padRight("TAG", tagWidth),
		padLeft("COUNT", countWidth),
	)
	_, _ = fmt.Fprintf(out, "|-%s-|-%s-|\n",
		strings.Repeat("-", tagWidth),
		strings.Repeat("-", countWidth),
	)
	for _, row := range rows {
		_, _ = fmt.Fprintf(out, "| %s | %s |\n",
			padRight(row.tag, tagWidth),
			padLeft(row.count, countWidth),
		)
	}
}

func renderSyncResult(out io.Writer, result sync.Result) {
	_, _ = fmt.Fprintln(out, errtext.SyncResult(result))
}

func renderPurgeResult(out io.Writer, result purge.Result) {
	_, _ = fmt.Fprintln(out, errtext.PurgeResult(result))
}

func tagList(link model.Link) string {
	tags := strings.TrimSpace(link.Tags)
	if tags == "" {
		return "-"
	}
	return tags
}

func displayURL(url string) string {
	if displayWidth(url) <= maxURLLength {
		return url
	}
	return runewidth.Truncate(url, maxURLLength-3, "") + "..."
}

func displayWidth(value string) int {
	return runewidth.StringWidth(value)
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
