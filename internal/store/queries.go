package store

import (
	"context"
	"sort"
	"strings"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
)

// Filter selects and orders live links. Empty fields apply no filter.
type Filter struct {
	Prefix string
	Tag    string
	// Untagged, when true, matches only live links whose tags field is empty.
	// It is mutually exclusive with Tag in the TUI but combines as AND here.
	Untagged bool
	Search   string
	// Top, when positive, returns at most Top links ordered by visit_count desc
	// then alias asc, overriding Sort.
	Top int
	// Sort is "alias" (default), "visits", "recent", or "created".
	Sort string
}

// ListLinks returns live links matching filter, excluding tombstones.
func (s *Store) ListLinks(ctx context.Context, filter Filter) ([]model.Link, error) {
	var query strings.Builder
	query.WriteString(`SELECT ` + linkColumns + ` FROM "links" WHERE "deleted_at" IS NULL`)

	args := make([]any, 0, 5)
	if filter.Prefix != "" {
		query.WriteString(` AND "short_alias" LIKE ? ESCAPE '\'`)
		args = append(args, escapeLike(filter.Prefix)+"%")
	}
	if filter.Tag != "" {
		query.WriteString(` AND (',' || lower("tags") || ',') LIKE ? ESCAPE '\'`)
		args = append(args, "%,"+escapeLike(strings.ToLower(filter.Tag))+",%")
	}
	if filter.Untagged {
		query.WriteString(` AND ("tags" IS NULL OR trim("tags") = '')`)
	}
	if filter.Search != "" {
		pattern := "%" + escapeLike(strings.ToLower(filter.Search)) + "%"
		query.WriteString(
			` AND (lower("short_alias") LIKE ? ESCAPE '\' OR lower("original_url") LIKE ? ESCAPE '\' OR lower("tags") LIKE ? ESCAPE '\')`,
		)
		args = append(args, pattern, pattern, pattern)
	}

	if filter.Top > 0 {
		query.WriteString(` ORDER BY "visit_count" DESC, "short_alias" ASC LIMIT ?`)
		args = append(args, filter.Top)
	} else {
		switch filter.Sort {
		case "visits":
			query.WriteString(` ORDER BY "visit_count" DESC, "short_alias" ASC`)
		case "recent":
			query.WriteString(` ORDER BY "updated_at" DESC, "short_alias" ASC`)
		case "created":
			query.WriteString(` ORDER BY "inserted_at" DESC, "short_alias" ASC`)
		default:
			query.WriteString(` ORDER BY "short_alias" ASC`)
		}
	}

	rows, err := s.conn().QueryContext(ctx, query.String(), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	links := make([]model.Link, 0)
	for rows.Next() {
		link, err := scanLink(rows)
		if err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return links, nil
}

func escapeLike(value string) string {
	var escaped strings.Builder
	escaped.Grow(len(value))
	for _, r := range value {
		switch r {
		case '\\', '%', '_':
			escaped.WriteByte('\\')
		}
		escaped.WriteRune(r)
	}
	return escaped.String()
}

// FindRankedLinks returns links matching searchText ordered by match quality
// (exact alias, alias prefix, alias substring, tags substring, URL substring),
// then visit_count descending, then lowercased alias ascending. Blank input
// returns an empty slice.
func (s *Store) FindRankedLinks(ctx context.Context, searchText string) ([]model.Link, error) {
	searchText = strings.TrimSpace(searchText)
	if searchText == "" {
		return []model.Link{}, nil
	}

	links, err := s.ListLinks(ctx, Filter{Search: searchText})
	if err != nil {
		return nil, err
	}

	needle := strings.ToLower(searchText)
	sort.SliceStable(links, func(i, j int) bool {
		left, right := links[i], links[j]
		leftScore := matchScore(left, needle)
		rightScore := matchScore(right, needle)
		if leftScore != rightScore {
			return leftScore < rightScore
		}
		if left.VisitCount != right.VisitCount {
			return left.VisitCount > right.VisitCount
		}
		return strings.ToLower(left.ShortAlias) < strings.ToLower(right.ShortAlias)
	})
	return links, nil
}

func matchScore(link model.Link, needle string) int {
	aliasText := strings.ToLower(link.ShortAlias)
	urlText := strings.ToLower(link.OriginalURL)
	tagsText := strings.ToLower(link.Tags)

	switch {
	case aliasText == needle:
		return 0
	case strings.HasPrefix(aliasText, needle):
		return 1
	case strings.Contains(aliasText, needle):
		return 2
	case strings.Contains(tagsText, needle):
		return 3
	case strings.Contains(urlText, needle):
		return 4
	default:
		return 5
	}
}

// FindBestLink returns the highest-ranked link for searchText, or
// (nil, errs.ErrNotFound) when nothing matches.
func (s *Store) FindBestLink(ctx context.Context, searchText string) (*model.Link, error) {
	links, err := s.FindRankedLinks(ctx, searchText)
	if err != nil {
		return nil, err
	}
	if len(links) == 0 {
		return nil, errs.ErrNotFound
	}
	best := links[0]
	return &best, nil
}

// TagCount pairs a tag with the number of live links carrying it.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// ViewCounts holds the sidebar counts that cannot be derived from TagCount:
// all live links and live links without any tags.
type ViewCounts struct {
	Total    int
	Untagged int
}

// CountViews returns live-link totals used by the TUI's All and Untagged views.
func (s *Store) CountViews(ctx context.Context) (ViewCounts, error) {
	var counts ViewCounts
	if err := s.conn().QueryRowContext(
		ctx,
		`SELECT COUNT(*), COALESCE(SUM(CASE WHEN "tags" IS NULL OR trim("tags") = '' THEN 1 ELSE 0 END), 0) FROM "links" WHERE "deleted_at" IS NULL`,
	).Scan(&counts.Total, &counts.Untagged); err != nil {
		return ViewCounts{}, err
	}
	return counts, nil
}

// ListTags aggregates tags across live links, lowercased and ordered by count
// descending then tag ascending.
func (s *Store) ListTags(ctx context.Context) ([]TagCount, error) {
	rows, err := s.conn().QueryContext(
		ctx,
		`SELECT "tags" FROM "links" WHERE "deleted_at" IS NULL`,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	counts := make(map[string]int)
	for rows.Next() {
		var tags string
		if err := rows.Scan(&tags); err != nil {
			return nil, err
		}
		for _, tag := range model.Split(tags) {
			counts[strings.ToLower(tag)]++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	result := make([]TagCount, 0, len(counts))
	for tag, count := range counts {
		result = append(result, TagCount{Tag: tag, Count: count})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Count != result[j].Count {
			return result[i].Count > result[j].Count
		}
		return result[i].Tag < result[j].Tag
	})
	return result, nil
}
