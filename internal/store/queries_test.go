package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
)

func mustParseTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := ParseTime(value)
	if err != nil {
		t.Fatalf("ParseTime(%q) error = %v", value, err)
	}
	return parsed
}

func stringPtr(value string) *string {
	return &value
}

func seedSyncLink(
	t *testing.T,
	st *Store,
	alias, url, tags string,
	visits int,
	inserted, updated string,
	deleted *string,
) model.Link {
	t.Helper()
	var deletedAt *time.Time
	if deleted != nil {
		parsed := mustParseTime(t, *deleted)
		deletedAt = &parsed
	}
	link, err := st.UpsertSyncedLink(context.Background(), SyncedLink{
		ShortAlias:  alias,
		OriginalURL: url,
		Tags:        tags,
		VisitCount:  visits,
		InsertedAt:  mustParseTime(t, inserted),
		UpdatedAt:   mustParseTime(t, updated),
		DeletedAt:   deletedAt,
	})
	if err != nil {
		t.Fatalf("UpsertSyncedLink(%s) error = %v", alias, err)
	}
	return link
}

func linkAliases(links []model.Link) []string {
	aliases := make([]string, len(links))
	for i, link := range links {
		aliases[i] = link.ShortAlias
	}
	return aliases
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func seedQueryFixture(t *testing.T, st *Store) {
	t.Helper()
	seedSyncLink(t, st, "ecto", "https://hexdocs.pm/ecto", "db,elixir", 2, "2026-01-03T00:00:00", "2026-01-05T00:00:00", nil)
	seedSyncLink(t, st, "ecto-sql", "https://hexdocs.pm/ecto_sql", "database,sql", 5, "2026-01-01T00:00:00", "2026-01-06T00:00:00", nil)
	seedSyncLink(t, st, "hn", "https://news.ycombinator.com", "", 1, "2026-01-02T00:00:00", "2026-01-04T00:00:00", nil)
	seedSyncLink(t, st, "100%done", "https://example.com/100", "misc", 0, "2026-01-04T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "100_done", "https://example.com/100_done", "misc", 0, "2026-01-05T00:00:00", "2026-01-02T00:00:00", nil)
	seedSyncLink(t, st, "100xdone", "https://example.com/100x", "misc", 0, "2026-01-06T00:00:00", "2026-01-03T00:00:00", nil)
	seedSyncLink(t, st, "a_b", "https://example.com/underscore", "under_score", 0, "2026-01-07T00:00:00", "2026-01-07T00:00:00", nil)
	seedSyncLink(t, st, "axb", "https://example.com/x", "underxscore", 0, "2026-01-08T00:00:00", "2026-01-08T00:00:00", nil)
	seedSyncLink(t, st, "other", "https://example.com/other", "elixir2", 0, "2026-01-09T00:00:00", "2026-01-09T00:00:00", nil)
	seedSyncLink(t, st, "gone", "https://gone.example", "elixir", 99, "2026-02-01T00:00:00", "2026-02-01T00:00:00", stringPtr("2026-02-01T00:00:00"))
}

func TestListLinksDefaultAndTombstoneExclusion(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	seedQueryFixture(t, st)
	ctx := context.Background()

	links, err := st.ListLinks(ctx, Filter{})
	if err != nil {
		t.Fatalf("ListLinks() error = %v", err)
	}
	want := []string{"100%done", "100_done", "100xdone", "a_b", "axb", "ecto", "ecto-sql", "hn", "other"}
	if got := linkAliases(links); !equalStrings(got, want) {
		t.Fatalf("ListLinks() aliases = %v, want %v", got, want)
	}
}

func TestListLinksPrefixTagSearchAndCombinations(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	seedQueryFixture(t, st)
	ctx := context.Background()

	tests := []struct {
		name   string
		filter Filter
		want   []string
	}{
		{name: "prefix case insensitive", filter: Filter{Prefix: "EC"}, want: []string{"ecto", "ecto-sql"}},
		{name: "prefix escapes percent", filter: Filter{Prefix: "100%"}, want: []string{"100%done"}},
		{name: "prefix escapes underscore", filter: Filter{Prefix: "100_"}, want: []string{"100_done"}},
		{name: "tag exact case insensitive", filter: Filter{Tag: "ELIXIR"}, want: []string{"ecto"}},
		{name: "tag escapes underscore", filter: Filter{Tag: "under_score"}, want: []string{"a_b"}},
		{name: "tag delimiter avoids partial", filter: Filter{Tag: "elixir2"}, want: []string{"other"}},
		{name: "search url case insensitive", filter: Filter{Search: "HEXDOCS"}, want: []string{"ecto", "ecto-sql"}},
		{name: "search alias", filter: Filter{Search: "HN"}, want: []string{"hn"}},
		{name: "search tags", filter: Filter{Search: "database"}, want: []string{"ecto-sql"}},
		{name: "search escapes percent", filter: Filter{Search: "%"}, want: []string{"100%done"}},
		{name: "search escapes underscore", filter: Filter{Search: "_"}, want: []string{"100_done", "a_b", "ecto-sql"}},
		{name: "combined prefix and tag", filter: Filter{Prefix: "ecto", Tag: "sql"}, want: []string{"ecto-sql"}},
		{
			name:   "combined prefix tag search",
			filter: Filter{Prefix: "ecto", Tag: "elixir", Search: "hexdocs"},
			want:   []string{"ecto"},
		},
		{name: "combined no match", filter: Filter{Prefix: "ecto", Tag: "misc"}, want: []string{}},
		{name: "empty result non-nil", filter: Filter{Search: "no-such-match"}, want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			links, err := st.ListLinks(ctx, tt.filter)
			if err != nil {
				t.Fatalf("ListLinks(%+v) error = %v", tt.filter, err)
			}
			if links == nil {
				t.Fatalf("ListLinks(%+v) returned nil slice", tt.filter)
			}
			if got := linkAliases(links); !equalStrings(got, tt.want) {
				t.Fatalf("ListLinks(%+v) aliases = %v, want %v", tt.filter, got, tt.want)
			}
		})
	}
}

func TestListLinksSortingAndTop(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	seedQueryFixture(t, st)
	ctx := context.Background()

	tests := []struct {
		name   string
		filter Filter
		want   []string
	}{
		{
			name:   "top overrides sort",
			filter: Filter{Top: 2, Sort: "alias"},
			want:   []string{"ecto-sql", "ecto"},
		},
		{
			name:   "top one",
			filter: Filter{Top: 1, Sort: "created"},
			want:   []string{"ecto-sql"},
		},
		{
			name:   "visits",
			filter: Filter{Sort: "visits"},
			want:   []string{"ecto-sql", "ecto", "hn", "100%done", "100_done", "100xdone", "a_b", "axb", "other"},
		},
		{
			name:   "recent",
			filter: Filter{Sort: "recent"},
			want:   []string{"other", "axb", "a_b", "ecto-sql", "ecto", "hn", "100xdone", "100_done", "100%done"},
		},
		{
			name:   "created",
			filter: Filter{Sort: "created"},
			want:   []string{"other", "axb", "a_b", "100xdone", "100_done", "100%done", "ecto", "hn", "ecto-sql"},
		},
		{
			name:   "unknown sort defaults to alias",
			filter: Filter{Sort: "bogus"},
			want:   []string{"100%done", "100_done", "100xdone", "a_b", "axb", "ecto", "ecto-sql", "hn", "other"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			links, err := st.ListLinks(ctx, tt.filter)
			if err != nil {
				t.Fatalf("ListLinks(%+v) error = %v", tt.filter, err)
			}
			if got := linkAliases(links); !equalStrings(got, tt.want) {
				t.Fatalf("ListLinks(%+v) aliases = %v, want %v", tt.filter, got, tt.want)
			}
		})
	}
}

func TestMatchScore(t *testing.T) {
	t.Parallel()

	link := model.Link{
		ShortAlias:  "x",
		OriginalURL: "https://example.com",
		Tags:        "",
	}
	tests := []struct {
		name   string
		link   model.Link
		needle string
		want   int
	}{
		{name: "exact alias", link: model.Link{ShortAlias: "Go"}, needle: "go", want: 0},
		{name: "alias prefix", link: model.Link{ShortAlias: "golang"}, needle: "go", want: 1},
		{name: "alias contains", link: model.Link{ShortAlias: "django"}, needle: "go", want: 2},
		{name: "tags contains", link: model.Link{ShortAlias: "x", Tags: "GO,dev"}, needle: "go", want: 3},
		{name: "url contains", link: model.Link{ShortAlias: "x", OriginalURL: "https://go.dev"}, needle: "go", want: 4},
		{name: "no match", link: link, needle: "go", want: 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := matchScore(tt.link, tt.needle); got != tt.want {
				t.Fatalf("matchScore(%+v, %q) = %d, want %d", tt.link, tt.needle, got, tt.want)
			}
		})
	}
}

func TestFindRankedLinks(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	seedSyncLink(t, st, "go", "https://example.com/a", "", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "golang", "https://example.com/b", "", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "go-heavy", "https://example.com/e", "", 5, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "django", "https://example.com/c", "", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "tagmatch", "https://example.com/d", "go", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "urlmatch", "https://go.dev", "", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)

	ranked, err := st.FindRankedLinks(ctx, "GO")
	if err != nil {
		t.Fatalf("FindRankedLinks() error = %v", err)
	}
	want := []string{"go", "go-heavy", "golang", "django", "tagmatch", "urlmatch"}
	if got := linkAliases(ranked); !equalStrings(got, want) {
		t.Fatalf("FindRankedLinks() = %v, want %v", got, want)
	}

	trimmed, err := st.FindRankedLinks(ctx, "  go  ")
	if err != nil {
		t.Fatalf("FindRankedLinks(trimmed) error = %v", err)
	}
	if got := linkAliases(trimmed); !equalStrings(got, want) {
		t.Fatalf("FindRankedLinks(trimmed) = %v, want %v", got, want)
	}

	for _, blank := range []string{"", "   ", "\t\n"} {
		links, err := st.FindRankedLinks(ctx, blank)
		if err != nil {
			t.Fatalf("FindRankedLinks(%q) error = %v", blank, err)
		}
		if len(links) != 0 || links == nil {
			t.Fatalf("FindRankedLinks(%q) = %#v, want empty non-nil slice", blank, links)
		}
	}

	best, err := st.FindBestLink(ctx, "go")
	if err != nil {
		t.Fatalf("FindBestLink() error = %v", err)
	}
	if best.ShortAlias != "go" {
		t.Fatalf("FindBestLink() = %q, want go", best.ShortAlias)
	}
	if _, err := st.FindBestLink(ctx, "   "); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("FindBestLink(blank) error = %v, want ErrNotFound", err)
	}
	if _, err := st.FindBestLink(ctx, "nothing-matches"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("FindBestLink(no match) error = %v, want ErrNotFound", err)
	}
}

func TestFindRankedLinksTieBreakers(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	seedSyncLink(t, st, "go-b", "https://example.com/1", "", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "GO-A", "https://example.com/2", "", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "go-c", "https://example.com/3", "", 2, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)

	ranked, err := st.FindRankedLinks(ctx, "go")
	if err != nil {
		t.Fatalf("FindRankedLinks() error = %v", err)
	}
	want := []string{"go-c", "GO-A", "go-b"}
	if got := linkAliases(ranked); !equalStrings(got, want) {
		t.Fatalf("FindRankedLinks() = %v, want %v", got, want)
	}
}

func TestListTags(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()

	empty, err := st.ListTags(ctx)
	if err != nil {
		t.Fatalf("ListTags(empty) error = %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("ListTags(empty) = %#v, want empty non-nil slice", empty)
	}

	seedSyncLink(t, st, "a", "https://a.example", "elixir,db", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "b", "https://b.example", "elixir,go", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "c", "https://c.example", "elixir,go", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "d", "https://d.example", "ELIXIR,Elixir", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "gone", "https://gone.example", "gone,elixir", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", stringPtr("2026-01-02T00:00:00"))

	tags, err := st.ListTags(ctx)
	if err != nil {
		t.Fatalf("ListTags() error = %v", err)
	}
	want := []TagCount{
		{Tag: "elixir", Count: 5},
		{Tag: "go", Count: 2},
		{Tag: "db", Count: 1},
	}
	if len(tags) != len(want) {
		t.Fatalf("ListTags() = %+v, want %+v", tags, want)
	}
	for i := range want {
		if tags[i] != want[i] {
			t.Fatalf("ListTags()[%d] = %+v, want %+v", i, tags[i], want[i])
		}
	}
}

func TestListLinksUntaggedAndCountViews(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()

	empty, err := st.CountViews(ctx)
	if err != nil {
		t.Fatalf("CountViews(empty) error = %v", err)
	}
	if empty != (ViewCounts{}) {
		t.Fatalf("CountViews(empty) = %+v, want zero", empty)
	}
	untagged, err := st.ListLinks(ctx, Filter{Untagged: true})
	if err != nil {
		t.Fatalf("ListLinks(untagged empty) error = %v", err)
	}
	if untagged == nil || len(untagged) != 0 {
		t.Fatalf("ListLinks(untagged empty) = %#v, want empty non-nil", untagged)
	}

	seedSyncLink(t, st, "tagged", "https://tagged.example", "dev,go", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "plain", "https://plain.example", "", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "spaces", "https://spaces.example", "   ", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "gone", "https://gone.example", "", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", stringPtr("2026-01-02T00:00:00"))

	counts, err := st.CountViews(ctx)
	if err != nil {
		t.Fatalf("CountViews() error = %v", err)
	}
	if want := (ViewCounts{Total: 3, Untagged: 2}); counts != want {
		t.Fatalf("CountViews() = %+v, want %+v", counts, want)
	}

	links, err := st.ListLinks(ctx, Filter{Untagged: true})
	if err != nil {
		t.Fatalf("ListLinks(untagged) error = %v", err)
	}
	if got, want := linkAliases(links), []string{"plain", "spaces"}; !equalStrings(got, want) {
		t.Fatalf("ListLinks(untagged) = %v, want %v", got, want)
	}

	// Untagged combines with other filters as AND.
	links, err = st.ListLinks(ctx, Filter{Untagged: true, Prefix: "pl"})
	if err != nil {
		t.Fatalf("ListLinks(untagged+prefix) error = %v", err)
	}
	if got, want := linkAliases(links), []string{"plain"}; !equalStrings(got, want) {
		t.Fatalf("ListLinks(untagged+prefix) = %v, want %v", got, want)
	}
}

func TestListLinksTagAndUntaggedMatchSplitSemantics(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	now := "2026-01-01T00:00:00"
	insertRaw := func(alias, tags string) {
		t.Helper()
		if _, err := st.conn().ExecContext(
			ctx,
			`INSERT INTO "links" ("short_alias", "original_url", "tags", "visit_count", "inserted_at", "updated_at") VALUES (?, 'https://example.com', ?, 0, ?, ?)`,
			alias, tags, now, now,
		); err != nil {
			t.Fatalf("insert raw %s: %v", alias, err)
		}
	}
	insertRaw("spaced", "dev, go")
	insertRaw("mixed", " Mix , , DEV ")
	insertRaw("empties", ",, ,")
	insertRaw("blank", "   ")

	for _, tc := range []struct {
		name   string
		filter Filter
		want   []string
	}{
		{name: "tag trims stored whitespace", filter: Filter{Tag: "go"}, want: []string{"spaced"}},
		{name: "tag case insensitive and trims filter", filter: Filter{Tag: " dev "}, want: []string{"mixed", "spaced"}},
		{name: "untagged ignores empty segments", filter: Filter{Untagged: true}, want: []string{"blank", "empties"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			links, err := st.ListLinks(ctx, tc.filter)
			if err != nil {
				t.Fatalf("ListLinks(%+v) error = %v", tc.filter, err)
			}
			if got := linkAliases(links); !equalStrings(got, tc.want) {
				t.Fatalf("ListLinks(%+v) = %v, want %v", tc.filter, got, tc.want)
			}
		})
	}

	counts, err := st.CountViews(ctx)
	if err != nil {
		t.Fatalf("CountViews() error = %v", err)
	}
	if want := (ViewCounts{Total: 4, Untagged: 2}); counts != want {
		t.Fatalf("CountViews() = %+v, want %+v", counts, want)
	}
	tags, err := st.ListTags(ctx)
	if err != nil {
		t.Fatalf("ListTags() error = %v", err)
	}
	wantTags := []TagCount{
		{Tag: "dev", Count: 2},
		{Tag: "go", Count: 1},
		{Tag: "mix", Count: 1},
	}
	if len(tags) != len(wantTags) {
		t.Fatalf("ListTags() = %+v, want %+v", tags, wantTags)
	}
	for i := range wantTags {
		if tags[i] != wantTags[i] {
			t.Fatalf("ListTags()[%d] = %+v, want %+v", i, tags[i], wantTags[i])
		}
	}
}
