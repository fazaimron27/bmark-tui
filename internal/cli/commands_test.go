package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/errtext"
	"github.com/fazaimron27/bmark-tui/internal/platform"
	"github.com/fazaimron27/bmark-tui/internal/purge"
	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/sync"
	"github.com/fazaimron27/bmark-tui/internal/turso"
)

func writeTempFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func assertResult(t *testing.T, got runResult, code int, stdout, stderr string) {
	t.Helper()
	if got.Code != code {
		t.Fatalf("exit code = %d, want %d (stdout=%q stderr=%q)", got.Code, code, got.Stdout, got.Stderr)
	}
	if got.Stdout != stdout {
		t.Fatalf("stdout = %q, want %q", got.Stdout, stdout)
	}
	if got.Stderr != stderr {
		t.Fatalf("stderr = %q, want %q", got.Stderr, stderr)
	}
}

func TestCommandAliasDispatch(t *testing.T) {
	seedLink := func(h *cliHarness) {
		h.createLink("gh", "https://github.com", "dev", 1)
	}

	tests := []struct {
		name      string
		args      func(t *testing.T) []string
		setup     func(t *testing.T, h *cliHarness)
		wantCode  int
		wantOut   string
		wantMatch string
	}{
		{
			name:    "a -> add",
			args:    func(*testing.T) []string { return []string{"a", "gh", "https://github.com"} },
			wantOut: "Saved gh -> https://github.com\n",
		},
		{
			name:    "e -> edit",
			args:    func(*testing.T) []string { return []string{"e", "gh", "--url", "https://example.org"} },
			setup:   func(_ *testing.T, h *cliHarness) { seedLink(h) },
			wantOut: "Updated gh -> gh (https://example.org)\n",
		},
		{
			name:    "g -> get",
			args:    func(*testing.T) []string { return []string{"g", "gh"} },
			setup:   func(_ *testing.T, h *cliHarness) { seedLink(h) },
			wantOut: "https://github.com\n",
		},
		{
			name:    "o -> open",
			args:    func(*testing.T) []string { return []string{"o", "gh"} },
			setup:   func(_ *testing.T, h *cliHarness) { seedLink(h) },
			wantOut: "Opened gh -> https://github.com\n",
		},
		{
			name:      "r -> rm",
			args:      func(*testing.T) []string { return []string{"r", "gh"} },
			setup:     func(_ *testing.T, h *cliHarness) { seedLink(h) },
			wantMatch: "Removed alias: gh\n",
		},
		{
			name:      "del -> rm",
			args:      func(*testing.T) []string { return []string{"del", "gh"} },
			setup:     func(_ *testing.T, h *cliHarness) { seedLink(h) },
			wantMatch: "Removed alias: gh\n",
		},
		{
			name:      "delete -> rm",
			args:      func(*testing.T) []string { return []string{"delete", "gh"} },
			setup:     func(_ *testing.T, h *cliHarness) { seedLink(h) },
			wantMatch: "Removed alias: gh\n",
		},
		{
			name:      "ls -> list",
			args:      func(*testing.T) []string { return []string{"ls"} },
			setup:     func(_ *testing.T, h *cliHarness) { seedLink(h) },
			wantMatch: "ALIAS",
		},
		{
			name:      "tg -> tags",
			args:      func(*testing.T) []string { return []string{"tg"} },
			setup:     func(_ *testing.T, h *cliHarness) { seedLink(h) },
			wantMatch: "TAG",
		},
		{
			name: "ex -> export",
			args: func(t *testing.T) []string {
				return []string{"ex", filepath.Join(t.TempDir(), "export.json")}
			},
			setup:     func(_ *testing.T, h *cliHarness) { seedLink(h) },
			wantMatch: "Exported 1 links to ",
		},
		{
			name: "im -> import",
			args: func(t *testing.T) []string {
				path := writeTempFile(t, "import.json", `[{"short_alias":"im","original_url":"https://example.com"}]`)
				return []string{"im", path}
			},
			wantOut: "Import completed: created=1, updated=0, skipped=0, failed=0\n",
		},
		{
			name: "bk -> backup",
			args: func(t *testing.T) []string {
				return []string{"bk", "--dir", filepath.Join(t.TempDir(), "backups")}
			},
			setup:     func(_ *testing.T, h *cliHarness) { seedLink(h) },
			wantMatch: "Backup saved (1 links): ",
		},
		{
			name: "sy -> sync",
			args: func(*testing.T) []string { return []string{"sy"} },
			setup: func(_ *testing.T, h *cliHarness) {
				h.syncRunner = sync.RunnerFunc(func(context.Context, sync.Options) (sync.Result, error) {
					return sync.Result{Pulled: 1}, nil
				})
			},
			wantOut: "Sync completed: pulled=1, pushed=0, unchanged=0\n",
		},
		{
			name: "pu -> purge",
			args: func(*testing.T) []string { return []string{"pu"} },
			setup: func(_ *testing.T, h *cliHarness) {
				h.purgeRunner = purge.RunnerFunc(func(context.Context, purge.Options) (purge.Result, error) {
					return purge.Result{Local: 1}, nil
				})
			},
			wantOut: "Purge completed: local=1, remote=skipped (not configured)\n",
		},
		{
			name:    "c -> completion",
			args:    func(*testing.T) []string { return []string{"c", "fish"} },
			wantOut: FishScript(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCLIHarness(t)
			if tt.setup != nil {
				tt.setup(t, h)
			}
			result := h.run(tt.args(t)...)
			if result.Code != tt.wantCode {
				t.Fatalf("exit code = %d, want %d (stdout=%q stderr=%q)", result.Code, tt.wantCode, result.Stdout, result.Stderr)
			}
			if result.Stderr != "" {
				t.Fatalf("stderr = %q, want empty", result.Stderr)
			}
			if tt.wantOut != "" && result.Stdout != tt.wantOut {
				t.Fatalf("stdout = %q, want %q", result.Stdout, tt.wantOut)
			}
			if tt.wantMatch != "" && !strings.Contains(result.Stdout, tt.wantMatch) {
				t.Fatalf("stdout = %q, want to contain %q", result.Stdout, tt.wantMatch)
			}
		})
	}
}

func TestAddCommand(t *testing.T) {
	t.Run("success and tag normalization", func(t *testing.T) {
		h := newCLIHarness(t)
		result := h.run("add", "gh", "https://github.com", "--tags", " Elixir, db,elixir ")
		assertResult(t, result, 0, "Saved gh -> https://github.com\n", "")

		link := h.getLink("gh")
		if link == nil {
			t.Fatal("link not saved")
		}
		if link.Tags != "elixir,db" {
			t.Fatalf("tags = %q, want elixir,db", link.Tags)
		}
	})

	t.Run("empty tags allowed", func(t *testing.T) {
		h := newCLIHarness(t)
		result := h.run("add", "gh", "https://github.com", "--tags", "")
		assertResult(t, result, 0, "Saved gh -> https://github.com\n", "")
		if link := h.getLink("gh"); link == nil || link.Tags != "" {
			t.Fatalf("link = %#v, want empty tags", link)
		}
	})

	t.Run("validation failures", func(t *testing.T) {
		tests := []struct {
			name string
			args []string
			want string
		}{
			{
				name: "blank alias",
				args: []string{"add", "", "https://github.com"},
				want: "Failed to save link: short_alias can't be blank\n",
			},
			{
				name: "alias with space",
				args: []string{"add", "bad alias", "https://github.com"},
				want: "Failed to save link: short_alias must not contain spaces\n",
			},
			{
				name: "blank url",
				args: []string{"add", "gh", ""},
				want: "Failed to save link: original_url can't be blank\n",
			},
			{
				name: "invalid url",
				args: []string{"add", "gh", "ftp://example.com"},
				want: "Failed to save link: original_url must be a valid http or https URL\n",
			},
			{
				name: "invalid tag",
				args: []string{"add", "gh", "https://github.com", "--tags", "bad tag"},
				want: "Failed to save link: tags contains invalid tag 'bad tag'\n",
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				h := newCLIHarness(t)
				result := h.run(tt.args...)
				assertResult(t, result, 1, tt.want, "")
			})
		}
	})

	t.Run("duplicate live alias", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("gh", "https://github.com", "", 0)
		result := h.run("add", "gh", "https://example.org")
		assertResult(t, result, 1, "Failed to save link: short_alias has already been taken\n", "")
	})

	t.Run("tombstoned alias resurrects", func(t *testing.T) {
		h := newCLIHarness(t)
		original := h.createLink("gh", "https://old.example", "old", 4)
		if result := h.run("rm", "gh"); result.Code != 0 {
			t.Fatalf("rm = %#v", result)
		}
		h.advance(time.Minute)
		result := h.run("add", "gh", "https://new.example", "--tags", "New")
		assertResult(t, result, 0, "Saved gh -> https://new.example\n", "")

		link := h.getLink("gh")
		if link == nil {
			t.Fatal("resurrected link missing")
		}
		if link.ID != original.ID {
			t.Fatalf("resurrected ID = %d, want %d", link.ID, original.ID)
		}
		if !link.InsertedAt.Equal(original.InsertedAt) {
			t.Fatalf("resurrected InsertedAt = %v, want %v", link.InsertedAt, original.InsertedAt)
		}
		if !link.UpdatedAt.After(original.UpdatedAt) {
			t.Fatalf("resurrected UpdatedAt = %v, want after %v", link.UpdatedAt, original.UpdatedAt)
		}
		if link.DeletedAt != nil {
			t.Fatalf("resurrected DeletedAt = %v, want nil", link.DeletedAt)
		}
		if link.OriginalURL != "https://new.example" || link.Tags != "new" || link.VisitCount != 0 {
			t.Fatalf("resurrected link = %#v", link)
		}
	})
}

func TestEditCommand(t *testing.T) {
	t.Run("partial updates and rename", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("ecto", "https://hexdocs.pm/ecto", "db", 2)

		result := h.run("edit", "ecto", "--url", "https://hexdocs.pm/ecto_sql")
		assertResult(t, result, 0, "Updated ecto -> ecto (https://hexdocs.pm/ecto_sql)\n", "")
		link := h.getLink("ecto")
		if link == nil || link.OriginalURL != "https://hexdocs.pm/ecto_sql" || link.Tags != "db" || link.VisitCount != 2 {
			t.Fatalf("after url edit link = %#v", link)
		}

		result = h.run("edit", "ecto", "--tags", "Elixir, sql")
		assertResult(t, result, 0, "Updated ecto -> ecto (https://hexdocs.pm/ecto_sql)\n", "")
		link = h.getLink("ecto")
		if link == nil || link.Tags != "elixir,sql" {
			t.Fatalf("after tags edit link = %#v", link)
		}

		result = h.run("edit", "ecto", "--rename", "ecto-sql")
		assertResult(t, result, 0, "Updated ecto -> ecto-sql (https://hexdocs.pm/ecto_sql)\n", "")
		if h.getLink("ecto") != nil {
			t.Fatal("old alias still exists after rename")
		}
		if h.getLink("ecto-sql") == nil {
			t.Fatal("renamed alias missing")
		}
	})

	t.Run("combined flags and flags before positional", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("gh", "https://github.com", "dev", 0)
		result := h.run("edit", "--url", "https://example.org", "--tags", "A,b", "--rename", "gh2", "gh")
		assertResult(t, result, 0, "Updated gh -> gh2 (https://example.org)\n", "")
		link := h.getLink("gh2")
		if link == nil || link.Tags != "a,b" || link.OriginalURL != "https://example.org" {
			t.Fatalf("updated link = %#v", link)
		}
	})

	t.Run("rename to same alias allowed", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("gh", "https://github.com", "", 0)
		result := h.run("edit", "gh", "--rename", "gh")
		assertResult(t, result, 0, "Updated gh -> gh (https://github.com)\n", "")
	})

	t.Run("not found including tombstone", func(t *testing.T) {
		h := newCLIHarness(t)
		result := h.run("edit", "missing", "--url", "https://example.com")
		assertResult(t, result, 1, "No link found for alias: missing\n", "")

		h.createLink("gh", "https://github.com", "", 0)
		if result := h.run("rm", "gh"); result.Code != 0 {
			t.Fatalf("rm = %#v", result)
		}
		result = h.run("edit", "gh", "--url", "https://example.com")
		assertResult(t, result, 1, "No link found for alias: gh\n", "")
	})

	t.Run("validation errors", func(t *testing.T) {
		tests := []struct {
			name  string
			setup func(*cliHarness)
			args  []string
			want  string
		}{
			{
				name:  "invalid url",
				setup: func(h *cliHarness) { h.createLink("gh", "https://github.com", "", 0) },
				args:  []string{"edit", "gh", "--url", "not-a-url"},
				want:  "Failed to update link: original_url must be a valid http or https URL\n",
			},
			{
				name:  "invalid tag",
				setup: func(h *cliHarness) { h.createLink("gh", "https://github.com", "", 0) },
				args:  []string{"edit", "gh", "--tags", "bad tag"},
				want:  "Failed to update link: tags contains invalid tag 'bad tag'\n",
			},
			{
				name: "rename collision",
				setup: func(h *cliHarness) {
					h.createLink("a", "https://a.example", "", 0)
					h.createLink("b", "https://b.example", "", 0)
				},
				args: []string{"edit", "a", "--rename", "b"},
				want: "Failed to update link: short_alias has already been taken\n",
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				h := newCLIHarness(t)
				tt.setup(h)
				result := h.run(tt.args...)
				assertResult(t, result, 1, tt.want, "")
			})
		}
	})
}

func TestGetCommand(t *testing.T) {
	t.Run("plain URL does not increment visits", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("gh", "https://github.com", "dev", 2)
		result := h.run("get", "gh")
		assertResult(t, result, 0, "https://github.com\n", "")
		if link := h.getLink("gh"); link == nil || link.VisitCount != 2 {
			t.Fatalf("link = %#v, want visit count 2", link)
		}
	})

	t.Run("json object", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("gh", "https://github.com", "dev,code", 2)
		result := h.run("get", "gh", "--json")
		if result.Code != 0 || result.Stderr != "" {
			t.Fatalf("result = %#v", result)
		}

		var decoded map[string]any
		if err := json.Unmarshal([]byte(result.Stdout), &decoded); err != nil {
			t.Fatalf("invalid JSON: %v\n%s", err, result.Stdout)
		}
		if decoded["short_alias"] != "gh" || decoded["original_url"] != "https://github.com" {
			t.Fatalf("decoded = %#v", decoded)
		}
		tags, ok := decoded["tags"].([]any)
		if !ok || len(tags) != 2 || tags[0] != "dev" || tags[1] != "code" {
			t.Fatalf("tags = %#v, want [dev code]", decoded["tags"])
		}
		if decoded["visit_count"] != float64(2) {
			t.Fatalf("visit_count = %#v, want 2", decoded["visit_count"])
		}
	})

	t.Run("copy success and failure", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("gh", "https://github.com", "", 0)

		result := h.run("get", "gh", "--copy")
		assertResult(t, result, 0, "https://github.com\nCopied to clipboard\n", "")
		if len(h.clipboard.Calls) != 1 || h.clipboard.Calls[0].Text != "https://github.com" {
			t.Fatalf("clipboard calls = %#v", h.clipboard.Calls)
		}

		h.clipboard.Err = errors.New("clipboard broke")
		result = h.run("get", "gh", "--copy")
		assertResult(t, result, 1, "https://github.com\nFailed to copy to clipboard: clipboard broke\n", "")
	})

	t.Run("json plus copy keeps stdout pure JSON", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("gh", "https://github.com", "dev", 0)

		result := h.run("get", "gh", "--json", "--copy")
		assertResult(t, result, 0, result.Stdout, "Copied to clipboard\n")
		var decoded map[string]any
		if err := json.Unmarshal([]byte(result.Stdout), &decoded); err != nil {
			t.Fatalf("stdout is not pure JSON: %v\n%q", err, result.Stdout)
		}
		if decoded["short_alias"] != "gh" {
			t.Fatalf("decoded = %#v", decoded)
		}
		if len(h.clipboard.Calls) != 1 || h.clipboard.Calls[0].Text != "https://github.com" {
			t.Fatalf("clipboard calls = %#v", h.clipboard.Calls)
		}

		h.clipboard.Err = errors.New("clipboard broke")
		result = h.run("get", "gh", "--json", "--copy")
		assertResult(t, result, 1, result.Stdout, "Failed to copy to clipboard: clipboard broke\n")
		if err := json.Unmarshal([]byte(result.Stdout), &decoded); err != nil {
			t.Fatalf("stdout is not pure JSON on copy failure: %v\n%q", err, result.Stdout)
		}
	})

	t.Run("short flags combined", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("gh", "https://github.com", "", 0)
		result := h.run("get", "gh", "-jc")
		if result.Code != 0 || result.Stderr != "Copied to clipboard\n" {
			t.Fatalf("result = %#v", result)
		}
		var decoded map[string]any
		if err := json.Unmarshal([]byte(result.Stdout), &decoded); err != nil {
			t.Fatalf("stdout is not JSON: %v", err)
		}
	})

	t.Run("missing alias", func(t *testing.T) {
		h := newCLIHarness(t)
		result := h.run("get", "missing")
		assertResult(t, result, 1, "No link found for alias: missing\n", "")
	})
}

func TestOpenCommand(t *testing.T) {
	t.Run("alias success increments visits", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("hex", "https://hex.pm", "", 0)
		result := h.run("open", "hex")
		assertResult(t, result, 0, "Opened hex -> https://hex.pm\n", "")
		if len(h.opener.Calls) != 1 || h.opener.Calls[0].URL != "https://hex.pm" || h.opener.Calls[0].Incognito {
			t.Fatalf("opener calls = %#v", h.opener.Calls)
		}
		if link := h.getLink("hex"); link == nil || link.VisitCount != 1 {
			t.Fatalf("link = %#v, want visit count 1", link)
		}
	})

	t.Run("incognito long and short flags", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("hex", "https://hex.pm", "", 0)

		result := h.run("open", "--incognito", "hex")
		assertResult(t, result, 0, "Opened hex -> https://hex.pm\n", "")
		result = h.run("open", "-i", "hex")
		assertResult(t, result, 0, "Opened hex -> https://hex.pm\n", "")
		result = h.run("open", "hex", "--incognito")
		assertResult(t, result, 0, "Opened hex -> https://hex.pm\n", "")

		if len(h.opener.Calls) != 3 {
			t.Fatalf("opener calls = %#v", h.opener.Calls)
		}
		for i, call := range h.opener.Calls {
			if !call.Incognito {
				t.Errorf("call %d incognito = false, want true", i)
			}
		}
	})

	t.Run("search single match", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("ecto", "https://hexdocs.pm/ecto", "", 0)
		result := h.run("open", "--search", "  ecto  ", "--incognito")
		assertResult(t, result, 0, "Opened ecto -> https://hexdocs.pm/ecto\n", "")
		if len(h.opener.Calls) != 1 || !h.opener.Calls[0].Incognito {
			t.Fatalf("opener calls = %#v", h.opener.Calls)
		}
		if link := h.getLink("ecto"); link == nil || link.VisitCount != 1 {
			t.Fatalf("link = %#v, want visit count 1", link)
		}
	})

	t.Run("multiple matches select", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("hex", "https://hex.pm", "", 0)
		h.createLink("hexdocs", "https://hexdocs.pm", "", 0)

		result := h.runWithStdin("2\n", "open", "--search", "hex")
		want := "Multiple matches found for 'hex':\n" +
			"  1) hex -> https://hex.pm\n" +
			"  2) hexdocs -> https://hexdocs.pm\n" +
			"Select a number (1-2) or 'q' to cancel: " +
			"Opened hexdocs -> https://hexdocs.pm\n"
		assertResult(t, result, 0, want, "")
		if len(h.opener.Calls) != 1 || h.opener.Calls[0].URL != "https://hexdocs.pm" {
			t.Fatalf("opener calls = %#v", h.opener.Calls)
		}
		if link := h.getLink("hex"); link == nil || link.VisitCount != 0 {
			t.Fatalf("unselected hex = %#v, want visit count 0", link)
		}
		if link := h.getLink("hexdocs"); link == nil || link.VisitCount != 1 {
			t.Fatalf("selected hexdocs = %#v, want visit count 1", link)
		}
	})

	t.Run("multiple matches cancel and EOF", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			stdin string
		}{
			{name: "q", stdin: "q\n"},
			{name: "uppercase trimmed q", stdin: "  Q  \n"},
			{name: "EOF", stdin: ""},
		} {
			t.Run(tc.name, func(t *testing.T) {
				h := newCLIHarness(t)
				h.createLink("hex", "https://hex.pm", "", 0)
				h.createLink("hexdocs", "https://hexdocs.pm", "", 0)

				result := h.runWithStdin(tc.stdin, "open", "--search", "hex")
				want := "Multiple matches found for 'hex':\n" +
					"  1) hex -> https://hex.pm\n" +
					"  2) hexdocs -> https://hexdocs.pm\n" +
					"Select a number (1-2) or 'q' to cancel: " +
					"Selection cancelled\n"
				assertResult(t, result, 1, want, "")
				if len(h.opener.Calls) != 0 {
					t.Fatalf("opener calls = %#v, want none", h.opener.Calls)
				}
				for _, alias := range []string{"hex", "hexdocs"} {
					if link := h.getLink(alias); link == nil || link.VisitCount != 0 {
						t.Fatalf("%s = %#v, want visit count 0", alias, link)
					}
				}
			})
		}
	})

	t.Run("invalid selection", func(t *testing.T) {
		for _, stdin := range []string{"99\n", "abc\n", "0\n", "1 extra\n"} {
			t.Run(strings.TrimSpace(stdin), func(t *testing.T) {
				h := newCLIHarness(t)
				h.createLink("hex", "https://hex.pm", "", 0)
				h.createLink("hexdocs", "https://hexdocs.pm", "", 0)

				result := h.runWithStdin(stdin, "open", "--search", "hex")
				want := "Multiple matches found for 'hex':\n" +
					"  1) hex -> https://hex.pm\n" +
					"  2) hexdocs -> https://hexdocs.pm\n" +
					"Select a number (1-2) or 'q' to cancel: " +
					"Invalid selection\n"
				assertResult(t, result, 1, want, "")
				if len(h.opener.Calls) != 0 {
					t.Fatalf("opener calls = %#v, want none", h.opener.Calls)
				}
			})
		}
	})

	t.Run("opener failure does not increment visits", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("docs", "https://elixir-lang.org", "", 0)
		h.opener.Err = errors.New("denied")

		result := h.run("open", "docs")
		assertResult(t, result, 1, "Failed to open link: denied\n", "")
		if link := h.getLink("docs"); link == nil || link.VisitCount != 0 {
			t.Fatalf("link = %#v, want visit count 0", link)
		}
	})

	t.Run("missing alias and search", func(t *testing.T) {
		h := newCLIHarness(t)
		result := h.run("open", "missing")
		assertResult(t, result, 1, "No link found for alias or search: missing\n", "")

		result = h.run("open", "--search", "missing")
		assertResult(t, result, 1, "No link found for alias or search: missing\n", "")
	})
}

func TestRmCommand(t *testing.T) {
	t.Run("soft delete with tags and restore hint", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("tmp", "https://example.com/path?a=1&b=2", "a,b", 0)

		result := h.run("rm", "tmp")
		want := "Removed alias: tmp\n" +
			"Restore with: bmark-tui add 'tmp' 'https://example.com/path?a=1&b=2' --tags 'a,b'\n"
		assertResult(t, result, 0, want, "")
		if h.countTombstones() != 1 {
			t.Fatalf("tombstones = %d, want 1", h.countTombstones())
		}
		if h.getLink("tmp") != nil {
			t.Fatal("live link still exists after soft delete")
		}
	})

	t.Run("soft delete without tags omits tags flag", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("tmp", "https://example.com", "", 0)

		result := h.run("rm", "tmp")
		want := "Removed alias: tmp\n" +
			"Restore with: bmark-tui add 'tmp' 'https://example.com'\n"
		assertResult(t, result, 0, want, "")
		if strings.Contains(result.Stdout, "--tags") {
			t.Fatalf("stdout = %q, must not contain --tags", result.Stdout)
		}
	})

	t.Run("restore hint shell quotes alias url and tags", func(t *testing.T) {
		h := newCLIHarness(t)
		alias := "o'brien"
		url := "https://example.com/?q='x'"
		h.createLink(alias, url, "dev", 0)

		result := h.run("rm", alias)
		want := "Removed alias: " + alias + "\n" +
			"Restore with: bmark-tui add " +
			platform.QuoteArg(alias, "linux") + " " +
			platform.QuoteArg(url, "linux") + " --tags " +
			platform.QuoteArg("dev", "linux") + "\n"
		assertResult(t, result, 0, want, "")
		if !strings.Contains(result.Stdout, `'o'\''brien'`) {
			t.Fatalf("stdout = %q, want POSIX escaped alias", result.Stdout)
		}

		hWindows := newCLIHarness(t)
		hWindows.goos = "windows"
		hWindows.createLink("tmp", "https://example.com/?a=1&b=2", "dev", 0)
		result = hWindows.run("rm", "tmp")
		want = "Removed alias: tmp\n" +
			"Restore with: bmark-tui add " +
			platform.QuoteArg("tmp", "windows") + " " +
			platform.QuoteArg("https://example.com/?a=1&b=2", "windows") + " --tags " +
			platform.QuoteArg("dev", "windows") + "\n"
		assertResult(t, result, 0, want, "")
		if !strings.Contains(result.Stdout, `"https://example.com/?a=1&b=2"`) {
			t.Fatalf("stdout = %q, want Windows quoting", result.Stdout)
		}
	})

	t.Run("force delete live leaves no tombstone", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("tmp", "https://example.com", "dev", 0)

		result := h.run("rm", "--force", "tmp")
		want := "Force-removed alias: tmp\n" +
			errtext.ForceDeleteWarning + "\n" +
			"Restore with: bmark-tui add 'tmp' 'https://example.com' --tags 'dev'\n"
		assertResult(t, result, 0, want, "")
		if h.countTombstones() != 0 {
			t.Fatalf("tombstones = %d, want 0", h.countTombstones())
		}
	})

	t.Run("force delete tombstone prints generic restore hint", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("tmp", "https://example.com", "", 0)
		if result := h.run("rm", "tmp"); result.Code != 0 {
			t.Fatalf("soft rm = %#v", result)
		}

		result := h.run("rm", "--force", "tmp")
		want := "Force-removed alias: tmp\n" +
			errtext.ForceDeleteWarning + "\n" +
			"Restore with: bmark-tui add <short_alias> <original_url>\n"
		assertResult(t, result, 0, want, "")
		if h.countTombstones() != 0 {
			t.Fatalf("tombstones = %d, want 0", h.countTombstones())
		}
	})

	t.Run("missing alias and repeated soft delete", func(t *testing.T) {
		h := newCLIHarness(t)
		result := h.run("rm", "missing")
		assertResult(t, result, 1, "No link found for alias: missing\n", "")

		result = h.run("rm", "--force", "missing")
		assertResult(t, result, 1, "No link found for alias: missing\n", "")

		h.createLink("tmp", "https://example.com", "", 0)
		if result := h.run("rm", "tmp"); result.Code != 0 {
			t.Fatalf("first rm = %#v", result)
		}
		result = h.run("rm", "tmp")
		assertResult(t, result, 1, "No link found for alias: tmp\n", "")
	})
}

func TestListCommand(t *testing.T) {
	seedListData := func(h *cliHarness) {
		h.createLink("alpha", "https://a.example", "dev", 2)
		h.advance(time.Minute)
		h.createLink("beta", "https://b.example", "news", 1)
		h.advance(time.Minute)
		h.createLink("gamma", "https://g.example", "dev,code", 3)
	}

	t.Run("empty outputs", func(t *testing.T) {
		h := newCLIHarness(t)
		result := h.run("list")
		assertResult(t, result, 0, "No bookmarks saved yet\n", "")
		result = h.run("list", "--json")
		assertResult(t, result, 0, "[]\n", "")
	})

	t.Run("filters and sorts", func(t *testing.T) {
		tests := []struct {
			name       string
			args       []string
			want       []string
			notPresent []string
		}{
			{name: "default alias order", args: []string{"list"}, want: []string{"alpha", "beta", "gamma"}},
			{name: "prefix", args: []string{"list", "--prefix", "al"}, want: []string{"alpha"}, notPresent: []string{"beta", "gamma"}},
			{name: "tag", args: []string{"list", "--tag", "dev"}, want: []string{"alpha", "gamma"}, notPresent: []string{"beta"}},
			{name: "search", args: []string{"list", "--search", "b.example"}, want: []string{"beta"}, notPresent: []string{"alpha", "gamma"}},
			{name: "top by visits", args: []string{"list", "--top", "2"}, want: []string{"gamma", "alpha"}, notPresent: []string{"beta"}},
			{name: "sort visits", args: []string{"list", "--sort", "visits"}, want: []string{"gamma", "alpha", "beta"}},
			{name: "sort recent", args: []string{"list", "--sort", "recent"}, want: []string{"gamma", "beta", "alpha"}},
			{name: "sort created", args: []string{"list", "--sort", "created"}, want: []string{"gamma", "beta", "alpha"}},
			{name: "top overrides sort", args: []string{"list", "--sort", "alias", "--top", "1"}, want: []string{"gamma"}, notPresent: []string{"alpha", "beta"}},
			{name: "short flags", args: []string{"list", "-p", "al", "-T", "dev", "-s", "a.example", "-t", "1", "-S", "alias"}, want: []string{"alpha"}, notPresent: []string{"beta", "gamma"}},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				h := newCLIHarness(t)
				seedListData(h)
				result := h.run(tt.args...)
				if result.Code != 0 || result.Stderr != "" {
					t.Fatalf("result = %#v", result)
				}

				// Check ordering among data rows (skip header and separator).
				lines := strings.Split(strings.TrimSpace(result.Stdout), "\n")
				if len(lines) < 2 {
					t.Fatalf("unexpected output: %q", result.Stdout)
				}
				dataLines := lines[2:]
				if len(dataLines) != len(tt.want) {
					t.Fatalf("data rows = %d (%q), want %d", len(dataLines), dataLines, len(tt.want))
				}
				lastIndex := -1
				for _, alias := range tt.want {
					found := -1
					for i, line := range dataLines {
						if strings.HasPrefix(line, "| "+alias+" ") {
							found = i
							break
						}
					}
					if found == -1 {
						t.Fatalf("alias %q not found in %q", alias, dataLines)
					}
					if found <= lastIndex {
						t.Fatalf("alias %q out of order in %q", alias, dataLines)
					}
					lastIndex = found
				}
				for _, alias := range tt.notPresent {
					for _, line := range dataLines {
						if strings.HasPrefix(line, "| "+alias+" ") {
							t.Fatalf("alias %q unexpectedly present in %q", alias, dataLines)
						}
					}
				}
			})
		}
	})

	t.Run("json honors filters", func(t *testing.T) {
		h := newCLIHarness(t)
		seedListData(h)
		result := h.run("list", "--tag", "news", "--json")
		if result.Code != 0 || result.Stderr != "" {
			t.Fatalf("result = %#v", result)
		}
		var decoded []map[string]any
		if err := json.Unmarshal([]byte(result.Stdout), &decoded); err != nil {
			t.Fatalf("invalid JSON: %v\n%s", err, result.Stdout)
		}
		if len(decoded) != 1 || decoded[0]["short_alias"] != "beta" {
			t.Fatalf("decoded = %#v, want only beta", decoded)
		}
	})

	t.Run("long URL truncation", func(t *testing.T) {
		h := newCLIHarness(t)
		longURL := "https://example.com/" + strings.Repeat("a", 60)
		h.createLink("long", longURL, "", 0)

		result := h.run("list")
		if result.Code != 0 {
			t.Fatalf("result = %#v", result)
		}
		truncated := longURL[:57] + "..."
		if !strings.Contains(result.Stdout, truncated) {
			t.Fatalf("stdout = %q, want truncated URL %q", result.Stdout, truncated)
		}
		if strings.Contains(result.Stdout, longURL) {
			t.Fatalf("stdout = %q, must not contain full URL", result.Stdout)
		}
	})

	t.Run("short json flag", func(t *testing.T) {
		h := newCLIHarness(t)
		seedListData(h)
		result := h.run("list", "-j")
		if result.Code != 0 {
			t.Fatalf("result = %#v", result)
		}
		var decoded []map[string]any
		if err := json.Unmarshal([]byte(result.Stdout), &decoded); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		if len(decoded) != 3 {
			t.Fatalf("decoded length = %d, want 3", len(decoded))
		}
	})
}

func TestTagsCommand(t *testing.T) {
	t.Run("empty outputs", func(t *testing.T) {
		h := newCLIHarness(t)
		result := h.run("tags")
		assertResult(t, result, 0, "No tags yet\n", "")
		result = h.run("tags", "--json")
		assertResult(t, result, 0, "[]\n", "")
	})

	t.Run("table and json ordering", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("gh", "https://github.com", "dev,code", 0)
		h.createLink("hn", "https://news.ycombinator.com", "news", 0)
		h.createLink("elx", "https://elixir-lang.org", "dev", 0)

		result := h.run("tags")
		want := "| TAG  | COUNT |\n" +
			"|------|-------|\n" +
			"| dev  |     2 |\n" +
			"| code |     1 |\n" +
			"| news |     1 |\n"
		assertResult(t, result, 0, want, "")

		result = h.run("tags", "-j")
		if result.Code != 0 || result.Stderr != "" {
			t.Fatalf("result = %#v", result)
		}
		var decoded []struct {
			Tag   string `json:"tag"`
			Count int    `json:"count"`
		}
		if err := json.Unmarshal([]byte(result.Stdout), &decoded); err != nil {
			t.Fatalf("invalid JSON: %v\n%s", err, result.Stdout)
		}
		if len(decoded) != 3 || decoded[0].Tag != "dev" || decoded[0].Count != 2 {
			t.Fatalf("decoded = %#v", decoded)
		}
	})
}

func TestExportCommand(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("gh", "https://github.com", "dev,code", 3)
		path := filepath.Join(t.TempDir(), "nested", "export.json")

		result := h.run("export", path)
		assertResult(t, result, 0, "Exported 1 links to "+path+"\n", "")

		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read export: %v", err)
		}
		var decoded struct {
			FormatVersion int `json:"format_version"`
			Links         []struct {
				ShortAlias  string `json:"short_alias"`
				OriginalURL string `json:"original_url"`
				VisitCount  int    `json:"visit_count"`
				Tags        string `json:"tags"`
			} `json:"links"`
		}
		if err := json.Unmarshal(content, &decoded); err != nil {
			t.Fatalf("invalid export JSON: %v\n%s", err, content)
		}
		if decoded.FormatVersion != 1 || len(decoded.Links) != 1 {
			t.Fatalf("decoded = %#v", decoded)
		}
		link := decoded.Links[0]
		if link.ShortAlias != "gh" || link.OriginalURL != "https://github.com" || link.VisitCount != 3 || link.Tags != "dev,code" {
			t.Fatalf("exported link = %#v", link)
		}
	})

	t.Run("error", func(t *testing.T) {
		h := newCLIHarness(t)
		result := h.run("export", t.TempDir())
		if result.Code != 1 {
			t.Fatalf("exit code = %d, want 1", result.Code)
		}
		if !strings.HasPrefix(result.Stdout, "Failed to export links: ") {
			t.Fatalf("stdout = %q, want export error", result.Stdout)
		}
		if result.Stderr != "" {
			t.Fatalf("stderr = %q, want empty", result.Stderr)
		}
	})

	t.Run("double dash allows flag-like path", func(t *testing.T) {
		h := newCLIHarness(t)
		t.Chdir(t.TempDir())
		result := h.run("export", "--", "--export.json")
		assertResult(t, result, 0, "Exported 0 links to --export.json\n", "")
		if _, err := os.Stat("--export.json"); err != nil {
			t.Fatalf("export file not created: %v", err)
		}
	})
}

func TestImportCommand(t *testing.T) {
	t.Run("success object format", func(t *testing.T) {
		h := newCLIHarness(t)
		path := writeTempFile(t, "import.json", `{"links":[{"short_alias":"hex","original_url":"https://hex.pm","tags":"Elixir, Package","visit_count":3}]}`)

		result := h.run("import", path)
		assertResult(t, result, 0, "Import completed: created=1, updated=0, skipped=0, failed=0\n", "")

		link := h.getLink("hex")
		if link == nil {
			t.Fatal("imported link missing")
		}
		if link.OriginalURL != "https://hex.pm" || link.Tags != "elixir,package" || link.VisitCount != 3 {
			t.Fatalf("imported link = %#v", link)
		}
	})

	t.Run("skip and upsert modes", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("hex", "https://old.example", "old", 1)
		path := writeTempFile(t, "import.json", `[{"short_alias":"hex","original_url":"https://hex.pm","tags":"elixir","visit_count":9}]`)

		result := h.run("import", path)
		assertResult(t, result, 0, "Import completed: created=0, updated=0, skipped=1, failed=0\n", "")
		if link := h.getLink("hex"); link == nil || link.OriginalURL != "https://old.example" {
			t.Fatalf("skip mode changed link: %#v", link)
		}

		result = h.run("import", path, "-m", "upsert")
		assertResult(t, result, 0, "Import completed: created=0, updated=1, skipped=0, failed=0\n", "")
		link := h.getLink("hex")
		if link == nil || link.OriginalURL != "https://hex.pm" || link.Tags != "elixir" || link.VisitCount != 9 {
			t.Fatalf("upsert link = %#v", link)
		}
	})

	t.Run("dry run preview and duplicate counts", func(t *testing.T) {
		h := newCLIHarness(t)
		path := writeTempFile(t, "import.json", `[{"short_alias":"preview","original_url":"https://preview.example","tags":"draft","visit_count":2}]`)

		result := h.run("import", path, "--dry-run")
		if result.Code != 0 || result.Stderr != "" {
			t.Fatalf("result = %#v", result)
		}
		if !strings.HasPrefix(result.Stdout, "Preview:\n") {
			t.Fatalf("stdout = %q, want Preview prefix", result.Stdout)
		}
		if strings.Contains(result.Stdout, "ACTION") {
			t.Fatalf("stdout = %q, preview table must not display an action column", result.Stdout)
		}
		for _, want := range []string{"ALIAS", "URL", "TAGS", "VISITS", "preview", "https://preview.example", "draft"} {
			if !strings.Contains(result.Stdout, want) {
				t.Fatalf("stdout = %q, want %q", result.Stdout, want)
			}
		}
		if !strings.HasSuffix(result.Stdout, "Dry run import completed: created=1, updated=0, skipped=0, failed=0\n") {
			t.Fatalf("stdout = %q, want dry run summary", result.Stdout)
		}
		if h.getLink("preview") != nil {
			t.Fatal("dry run persisted link")
		}

		dupPath := writeTempFile(t, "dup.json", `[
			{"short_alias":"dup","original_url":"https://one.example"},
			{"short_alias":"dup","original_url":"https://two.example"}
		]`)
		h2 := newCLIHarness(t)
		result = h2.run("import", dupPath, "--dry-run")
		if result.Code != 0 || !strings.HasSuffix(result.Stdout, "Dry run import completed: created=1, updated=0, skipped=1, failed=0\n") {
			t.Fatalf("dup dry-run = %#v", result)
		}
		result = h2.run("import", dupPath, "--dry-run", "--mode", "upsert")
		if result.Code != 0 || !strings.HasSuffix(result.Stdout, "Dry run import completed: created=1, updated=1, skipped=0, failed=0\n") {
			t.Fatalf("dup dry-run upsert = %#v", result)
		}
		if h2.getLink("dup") != nil {
			t.Fatal("dry run persisted dup")
		}
	})

	t.Run("errors", func(t *testing.T) {
		h := newCLIHarness(t)

		result := h.run("import", filepath.Join(t.TempDir(), "missing.json"))
		assertResult(t, result, 1, "Import file not found\n", "")

		result = h.run("import", writeTempFile(t, "bad.json", "not json"))
		assertResult(t, result, 1, "Import file is not valid JSON\n", "")

		result = h.run("import", writeTempFile(t, "format.json", `{"not_links": []}`))
		assertResult(t, result, 1, "Import JSON must be an array of links or an object with a 'links' array\n", "")

		result = h.run("import", t.TempDir())
		assertResult(t, result, 1, "Failed to import links: invalid_file\n", "")
	})
}

func TestBackupCommand(t *testing.T) {
	t.Run("success uses injected clock", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("gh", "https://github.com", "dev", 0)
		h.createLink("hn", "https://news.ycombinator.com", "news", 0)
		dir := filepath.Join(t.TempDir(), "backups")

		result := h.run("backup", "--dir", dir)
		wantPath := filepath.Join(dir, "bmark-tui-backup-20260711-212740.json")
		assertResult(t, result, 0, "Backup saved (2 links): "+wantPath+"\n", "")

		content, err := os.ReadFile(wantPath)
		if err != nil {
			t.Fatalf("read backup: %v", err)
		}
		var decoded struct {
			Links []map[string]any `json:"links"`
		}
		if err := json.Unmarshal(content, &decoded); err != nil {
			t.Fatalf("invalid backup JSON: %v\n%s", err, content)
		}
		if len(decoded.Links) != 2 {
			t.Fatalf("backup links = %d, want 2", len(decoded.Links))
		}
	})

	t.Run("error", func(t *testing.T) {
		h := newCLIHarness(t)
		blocker := writeTempFile(t, "blocker", "x")
		result := h.run("backup", "--dir", blocker)
		if result.Code != 1 {
			t.Fatalf("exit code = %d, want 1", result.Code)
		}
		if !strings.HasPrefix(result.Stdout, "Failed to create backup: ") {
			t.Fatalf("stdout = %q, want backup error", result.Stdout)
		}
		if result.Stderr != "" {
			t.Fatalf("stderr = %q, want empty", result.Stderr)
		}
	})
}

func TestSyncCommand(t *testing.T) {
	t.Run("progress and summary", func(t *testing.T) {
		h := newCLIHarness(t)
		var got sync.Options
		h.syncRunner = sync.RunnerFunc(func(_ context.Context, opts sync.Options) (sync.Result, error) {
			got = opts
			opts.OnProgress("Connecting to remote...")
			opts.OnProgress("Fetching remote links...")
			opts.OnProgress("Merging 6 links...")
			opts.OnProgress("Pushing 1 links to remote...")
			opts.OnProgress("Pulling 2 links from remote...")
			return sync.Result{Pulled: 2, Pushed: 1, Unchanged: 3, DryRun: opts.DryRun}, nil
		})

		result := h.run("sync")
		progress := "Connecting to remote...\nFetching remote links...\nMerging 6 links...\nPushing 1 links to remote...\nPulling 2 links from remote...\n"
		want := progress + "Sync completed: pulled=2, pushed=1, unchanged=3\n"
		assertResult(t, result, 0, want, "")
		if got.DryRun {
			t.Fatal("DryRun = true, want false")
		}
		if got.OpenStore == nil {
			t.Fatal("OpenStore = nil")
		}
		if got.Config.DBPath != h.dbPath {
			t.Fatalf("Config.DBPath = %q, want %q", got.Config.DBPath, h.dbPath)
		}
		if h.dbExists() {
			t.Fatal("sync opened the database before the runner needed it")
		}
		st, err := got.OpenStore()
		if err != nil {
			t.Fatalf("OpenStore() error = %v", err)
		}
		_ = st.Close()
		if !h.dbExists() {
			t.Fatal("OpenStore() did not create the database")
		}

		result = h.run("sync", "--dry-run")
		want = progress + "Dry run sync completed: pulled=2, pushed=1, unchanged=3\n"
		assertResult(t, result, 0, want, "")
		if !got.DryRun {
			t.Fatal("DryRun = false, want true")
		}
	})

	t.Run("short dry-run flag", func(t *testing.T) {
		h := newCLIHarness(t)
		h.syncRunner = sync.RunnerFunc(func(_ context.Context, opts sync.Options) (sync.Result, error) {
			if !opts.DryRun {
				t.Error("opts.DryRun = false, want true")
			}
			return sync.Result{DryRun: opts.DryRun}, nil
		})
		result := h.run("sync", "-n")
		assertResult(t, result, 0, "Dry run sync completed: pulled=0, pushed=0, unchanged=0\n", "")
	})

	t.Run("error mapping", func(t *testing.T) {
		tests := []struct {
			name string
			err  error
			want string
		}{
			{
				name: "not configured",
				err:  errs.ErrNotConfigured,
				want: turso.SetupMessage() + "\n",
			},
			{
				name: "remote encrypted",
				err:  errs.ErrRemoteEncrypted,
				want: "The remote database is encrypted. Set BMARK_TUI_SYNC_KEY to your passphrase.\n",
			},
			{
				name: "decryption failed",
				err:  errs.ErrDecryptionFailed,
				want: "Decryption failed — wrong BMARK_TUI_SYNC_KEY for this remote database.\n",
			},
			{
				name: "http 401",
				err:  &turso.HTTPError{Status: 401, Body: []byte(`{"error":"no"}`)},
				want: turso.AuthErrorMessage() + "\n",
			},
			{
				name: "http 403",
				err:  &turso.HTTPError{Status: 403},
				want: turso.AuthErrorMessage() + "\n",
			},
			{
				name: "http other json detail",
				err:  &turso.HTTPError{Status: 500, Body: []byte(`{"error":"boom"}`)},
				want: "Failed to sync: remote returned HTTP 500. boom\n",
			},
			{
				name: "http other raw detail",
				err:  &turso.HTTPError{Status: 502, Body: []byte("bad gateway")},
				want: "Failed to sync: remote returned HTTP 502. bad gateway\n",
			},
			{
				name: "http other empty detail",
				err:  &turso.HTTPError{Status: 503},
				want: "Failed to sync: remote returned HTTP 503. See the remote's response for details.\n",
			},
			{
				name: "transport",
				err:  &turso.TransportError{Err: errors.New("dial failed")},
				want: "Failed to sync: could not reach the remote. Check TURSO_DATABASE_URL and your connection.\n",
			},
			{
				name: "generic",
				err:  errors.New("kaboom"),
				want: "Failed to sync: kaboom\n",
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				h := newCLIHarness(t)
				h.syncRunner = sync.RunnerFunc(func(_ context.Context, opts sync.Options) (sync.Result, error) {
					opts.OnProgress("Connecting to remote...")
					return sync.Result{}, tt.err
				})
				result := h.run("sync")
				assertResult(t, result, 1, "Connecting to remote...\n"+tt.want, "")
			})
		}
	})

	t.Run("open store failure reports once", func(t *testing.T) {
		h := newCLIHarness(t)
		h.dbPath = t.TempDir()
		h.syncRunner = sync.RunnerFunc(func(_ context.Context, opts sync.Options) (sync.Result, error) {
			opts.OnProgress("Connecting to remote...")
			_, err := opts.OpenStore()
			return sync.Result{}, err
		})
		result := h.run("sync")
		if result.Code != 1 {
			t.Fatalf("exit code = %d, want 1 (stdout=%q stderr=%q)", result.Code, result.Stdout, result.Stderr)
		}
		if strings.Count(result.Stdout, "Failed to open database:") != 1 {
			t.Fatalf("stdout should report database open failure once: %q", result.Stdout)
		}
		if strings.Contains(result.Stdout, "Failed to sync:") {
			t.Fatalf("stdout duplicated the sync failure: %q", result.Stdout)
		}
	})

	t.Run("default runner is not configured", func(t *testing.T) {
		h := newCLIHarness(t)
		result := h.run("sync")
		assertResult(t, result, 1, turso.SetupMessage()+"\n", "")
		if h.dbExists() {
			t.Fatal("sync not-configured created a database file")
		}
	})
}

func TestPurgeCommand(t *testing.T) {
	t.Run("remote synced summary", func(t *testing.T) {
		h := newCLIHarness(t)
		var got purge.Options
		h.purgeRunner = purge.RunnerFunc(func(_ context.Context, opts purge.Options) (purge.Result, error) {
			got = opts
			opts.OnProgress("Connecting to remote...")
			opts.OnProgress("Purging local tombstones...")
			return purge.Result{Local: 2, Remote: 3, RemoteSynced: true, DryRun: opts.DryRun}, nil
		})

		result := h.run("purge")
		want := "Connecting to remote...\nPurging local tombstones...\nPurge completed: local=2, remote=3\n"
		assertResult(t, result, 0, want, "")
		if got.DryRun {
			t.Fatal("DryRun = true, want false")
		}
		if got.Store == nil || got.Config.DBPath != h.dbPath {
			t.Fatalf("opts = %#v", got)
		}

		result = h.run("purge", "-n")
		want = "Connecting to remote...\nPurging local tombstones...\nDry run purge completed: local=2, remote=3\n"
		assertResult(t, result, 0, want, "")
		if !got.DryRun {
			t.Fatal("DryRun = false, want true")
		}
	})

	t.Run("remote skipped summary", func(t *testing.T) {
		h := newCLIHarness(t)
		h.purgeRunner = purge.RunnerFunc(func(_ context.Context, opts purge.Options) (purge.Result, error) {
			opts.OnProgress("Purging local tombstones...")
			return purge.Result{Local: 1, RemoteSynced: false, DryRun: opts.DryRun}, nil
		})
		result := h.run("purge")
		assertResult(t, result, 0, "Purging local tombstones...\nPurge completed: local=1, remote=skipped (not configured)\n", "")
	})

	t.Run("default runner local only", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("a", "https://a.example", "", 0)
		h.createLink("b", "https://b.example", "", 0)
		for _, alias := range []string{"a", "b"} {
			if result := h.run("rm", alias); result.Code != 0 {
				t.Fatalf("rm %s = %#v", alias, result)
			}
		}

		result := h.run("purge", "--dry-run")
		assertResult(t, result, 0,
			"Purging local tombstones...\nDry run purge completed: local=2, remote=skipped (not configured)\n", "")
		if got := h.countTombstones(); got != 2 {
			t.Fatalf("tombstones after dry run = %d, want 2", got)
		}

		result = h.run("purge")
		assertResult(t, result, 0,
			"Purging local tombstones...\nPurge completed: local=2, remote=skipped (not configured)\n", "")
		if got := h.countTombstones(); got != 0 {
			t.Fatalf("tombstones after purge = %d, want 0", got)
		}
	})

	t.Run("error mapping", func(t *testing.T) {
		tests := []struct {
			name string
			err  error
			want string
		}{
			{
				name: "not configured",
				err:  errs.ErrNotConfigured,
				want: turso.SetupMessage() + "\n",
			},
			{
				name: "remote encrypted",
				err:  errs.ErrRemoteEncrypted,
				want: "The remote database is encrypted. Set BMARK_TUI_SYNC_KEY to your passphrase.\n",
			},
			{
				name: "decryption failed",
				err:  errs.ErrDecryptionFailed,
				want: "Decryption failed — wrong BMARK_TUI_SYNC_KEY for this remote database.\n",
			},
			{
				name: "http 401",
				err:  &turso.HTTPError{Status: 401},
				want: turso.AuthErrorMessage() + "\n",
			},
			{
				name: "http other",
				err:  &turso.HTTPError{Status: 500, Body: []byte(`{"error":"boom"}`)},
				want: "Failed to purge: remote returned HTTP 500. boom\n",
			},
			{
				name: "transport",
				err:  &turso.TransportError{Err: errors.New("dial failed")},
				want: "Failed to purge: could not reach the remote. Check TURSO_DATABASE_URL and your connection.\n",
			},
			{
				name: "generic",
				err:  errors.New("kaboom"),
				want: "Failed to purge: kaboom\n",
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				h := newCLIHarness(t)
				h.purgeRunner = purge.RunnerFunc(func(_ context.Context, opts purge.Options) (purge.Result, error) {
					opts.OnProgress("Purging local tombstones...")
					return purge.Result{}, tt.err
				})
				result := h.run("purge")
				assertResult(t, result, 1, "Purging local tombstones...\n"+tt.want, "")
			})
		}
	})
}

func TestCompletionCommandDoesNotOpenStore(t *testing.T) {
	h := newCLIHarness(t)
	result := h.run("completion", "fish")
	assertResult(t, result, 0, FishScript(), "")
	if h.dbExists() {
		t.Fatal("completion fish created a database file")
	}

	result = h.run("completion", "bash")
	assertResult(t, result, 1, "Usage: bmark-tui completion fish\n", "")
	if h.dbExists() {
		t.Fatal("completion bash created a database file")
	}
}

func TestCompletionAliasesDoesNotCreateOrMigrateStore(t *testing.T) {
	type snapshotEntry struct {
		mode os.FileMode
		data string
	}
	snapshotDir := func(t *testing.T, dir string) map[string]snapshotEntry {
		t.Helper()
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read dir %s: %v", dir, err)
		}
		out := make(map[string]snapshotEntry, len(entries))
		for _, entry := range entries {
			info, err := entry.Info()
			if err != nil {
				t.Fatalf("stat %s: %v", entry.Name(), err)
			}
			data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				t.Fatalf("read %s: %v", entry.Name(), err)
			}
			out[entry.Name()] = snapshotEntry{mode: info.Mode(), data: string(data)}
		}
		return out
	}
	assertSameSnapshot := func(t *testing.T, before, after map[string]snapshotEntry) {
		t.Helper()
		if len(before) != len(after) {
			t.Fatalf("database directory entries changed: before=%v after=%v", before, after)
		}
		for name, want := range before {
			got, ok := after[name]
			if !ok {
				t.Fatalf("database directory lost %s", name)
			}
			if got != want {
				t.Fatalf("database file %s changed during completion", name)
			}
		}
	}

	t.Run("missing database stays missing", func(t *testing.T) {
		h := newCLIHarness(t)
		result := h.run("__complete-aliases")
		assertResult(t, result, 0, "", "")
		if h.dbExists() {
			t.Fatal("completion aliases created a database file")
		}
		if _, err := os.Stat(filepath.Dir(h.dbPath)); !os.IsNotExist(err) {
			t.Fatalf("completion aliases created database directory (err=%v)", err)
		}
	})

	t.Run("existing database lists live aliases without modifying files", func(t *testing.T) {
		h := newCLIHarness(t)
		h.createLink("zeta", "https://zeta.example", "", 0)
		h.createLink("alpha", "https://alpha.example", "", 0)
		st := h.openStore()
		if _, err := st.DeleteSoftByAlias(context.Background(), "zeta"); err != nil {
			t.Fatalf("soft delete: %v", err)
		}
		if err := st.Close(); err != nil {
			t.Fatalf("close store: %v", err)
		}

		dir := filepath.Dir(h.dbPath)
		before := snapshotDir(t, dir)
		result := h.run("__complete-aliases")
		assertResult(t, result, 0, "alpha\n", "")
		after := snapshotDir(t, dir)
		assertSameSnapshot(t, before, after)
	})

	t.Run("active WAL database lists aliases without creating sidecars", func(t *testing.T) {
		h := newCLIHarness(t)
		st := h.openStore()
		defer func() { _ = st.Close() }()
		for _, alias := range []string{"beta", "alpha"} {
			if _, err := st.CreateLink(context.Background(), store.CreateParams{
				ShortAlias:  alias,
				OriginalURL: "https://" + alias + ".example",
			}); err != nil {
				t.Fatalf("create %s: %v", alias, err)
			}
		}

		dir := filepath.Dir(h.dbPath)
		before := snapshotDir(t, dir)
		result := h.run("__complete-aliases")
		assertResult(t, result, 0, "alpha\nbeta\n", "")
		after := snapshotDir(t, dir)
		assertSameSnapshot(t, before, after)
	})

	t.Run("fish script avoids list side effect", func(t *testing.T) {
		script := FishScript()
		if strings.Contains(script, "bmark-tui list") {
			t.Fatal("fish completion still invokes list (would open/migrate the database)")
		}
		if !strings.Contains(script, "bmark-tui __complete-aliases") {
			t.Fatalf("fish completion lost read-only alias helper:\n%s", script)
		}
	})
}

func TestPurgeDefaultRunnerSeam(t *testing.T) {
	h := newCLIHarness(t)
	st, err := store.Open(h.dbPath, store.WithNow(h.clock.Now))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	link, err := st.CreateLink(context.Background(), store.CreateParams{
		ShortAlias:  "gh",
		OriginalURL: "https://github.com",
	})
	if err != nil {
		t.Fatalf("create link: %v", err)
	}
	if _, err := st.DeleteSoftByAlias(context.Background(), link.ShortAlias); err != nil {
		t.Fatalf("soft delete: %v", err)
	}

	var progress []string
	result, err := purge.Run(context.Background(), purge.Options{
		Store:      st,
		DryRun:     true,
		OnProgress: func(line string) { progress = append(progress, line) },
	})
	if err != nil {
		t.Fatalf("purge.Run() error = %v", err)
	}
	if len(progress) != 1 || progress[0] != "Purging local tombstones..." {
		t.Fatalf("progress = %#v", progress)
	}
	if !result.DryRun || result.Local != 1 || result.RemoteSynced {
		t.Fatalf("result = %#v", result)
	}
}
