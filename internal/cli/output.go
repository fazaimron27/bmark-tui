package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/mattn/go-runewidth"

	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/purge"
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

func renderLinks(out io.Writer, links []model.Link) {
	if len(links) == 0 {
		_, _ = fmt.Fprintln(out, "No bookmarks saved yet")
		return
	}

	aliasWidth := displayWidth("ALIAS")
	urlWidth := displayWidth("URL")
	tagsWidth := displayWidth("TAGS")
	visitsWidth := displayWidth("VISITS")

	for _, link := range links {
		aliasWidth = max(aliasWidth, displayWidth(link.ShortAlias))
		urlWidth = max(urlWidth, displayWidth(displayURL(link.OriginalURL)))
		tagsWidth = max(tagsWidth, displayWidth(tagList(link)))
		visitsWidth = max(visitsWidth, displayWidth(strconv.Itoa(link.VisitCount)))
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
	for _, link := range links {
		_, _ = fmt.Fprintf(out, "| %s | %s | %s | %s |\n",
			padRight(link.ShortAlias, aliasWidth),
			padRight(displayURL(link.OriginalURL), urlWidth),
			padRight(tagList(link), tagsWidth),
			padLeft(strconv.Itoa(link.VisitCount), visitsWidth),
		)
	}
}

func renderTags(out io.Writer, tags []store.TagCount) {
	if len(tags) == 0 {
		_, _ = fmt.Fprintln(out, "No tags yet")
		return
	}

	tagWidth := displayWidth("TAG")
	countWidth := displayWidth("COUNT")
	for _, tag := range tags {
		tagWidth = max(tagWidth, displayWidth(tag.Tag))
		countWidth = max(countWidth, displayWidth(strconv.Itoa(tag.Count)))
	}

	_, _ = fmt.Fprintf(out, "| %s | %s |\n",
		padRight("TAG", tagWidth),
		padLeft("COUNT", countWidth),
	)
	_, _ = fmt.Fprintf(out, "|-%s-|-%s-|\n",
		strings.Repeat("-", tagWidth),
		strings.Repeat("-", countWidth),
	)
	for _, tag := range tags {
		_, _ = fmt.Fprintf(out, "| %s | %s |\n",
			padRight(tag.Tag, tagWidth),
			padLeft(strconv.Itoa(tag.Count), countWidth),
		)
	}
}

func renderSyncResult(out io.Writer, result sync.Result) {
	prefix := "Sync completed"
	if result.DryRun {
		prefix = "Dry run sync completed"
	}
	_, _ = fmt.Fprintf(out, "%s: pulled=%d, pushed=%d, unchanged=%d\n",
		prefix, result.Pulled, result.Pushed, result.Unchanged)
}

func renderPurgeResult(out io.Writer, result purge.Result) {
	prefix := "Purge completed"
	if result.DryRun {
		prefix = "Dry run purge completed"
	}
	remote := fmt.Sprintf("remote=%d", result.Remote)
	if !result.RemoteSynced {
		remote = "remote=skipped (not configured)"
	}
	_, _ = fmt.Fprintf(out, "%s: local=%d, %s\n", prefix, result.Local, remote)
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
