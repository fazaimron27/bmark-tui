package model

import (
	"errors"
	"testing"
)

func TestValidateLinkErrorsMatchElixir(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		shortAlias  string
		originalURL string
		tags        string
		want        string
	}{
		{
			name:        "all missing",
			shortAlias:  "",
			originalURL: "",
			tags:        "",
			want:        "short_alias can't be blank; original_url can't be blank",
		},
		{
			name:        "whitespace alias treated as blank",
			shortAlias:  "   ",
			originalURL: "https://example.com",
			tags:        "",
			want:        "short_alias can't be blank",
		},
		{
			name:        "whitespace url treated as blank",
			shortAlias:  "ok",
			originalURL: "   ",
			tags:        "",
			want:        "original_url can't be blank",
		},
		{
			name:        "alias with space",
			shortAlias:  "my alias",
			originalURL: "https://example.com",
			tags:        "",
			want:        "short_alias must not contain spaces",
		},
		{
			name:        "alias with tab",
			shortAlias:  "my\talias",
			originalURL: "https://example.com",
			tags:        "",
			want:        "short_alias must not contain spaces",
		},
		{
			name:        "non-http url",
			shortAlias:  "bad",
			originalURL: "ftp://example.com/file",
			tags:        "",
			want:        "original_url must be a valid http or https URL",
		},
		{
			name:        "missing host",
			shortAlias:  "bad",
			originalURL: "https:///path-only",
			tags:        "",
			want:        "original_url must be a valid http or https URL",
		},
		{
			name:        "port without host",
			shortAlias:  "bad",
			originalURL: "http://:80",
			tags:        "",
			want:        "original_url must be a valid http or https URL",
		},
		{
			name:        "userinfo without host",
			shortAlias:  "bad",
			originalURL: "http://user@:80",
			tags:        "",
			want:        "original_url must be a valid http or https URL",
		},
		{
			name:        "url with space",
			shortAlias:  "bad",
			originalURL: "https://exa mple.com",
			tags:        "",
			want:        "original_url must be a valid http or https URL",
		},
		{
			name:        "url with trailing newline",
			shortAlias:  "bad",
			originalURL: "https://example.com\n",
			tags:        "",
			want:        "original_url must be a valid http or https URL",
		},
		{
			name:        "url with no scheme",
			shortAlias:  "bad",
			originalURL: "example.com",
			tags:        "",
			want:        "original_url must be a valid http or https URL",
		},
		{
			name:        "invalid tag",
			shortAlias:  "bad-tags",
			originalURL: "https://example.com",
			tags:        "valid,not ok",
			want:        "tags contains invalid tag 'not ok'",
		},
		{
			name:        "multiple invalid tags joined",
			shortAlias:  "ok",
			originalURL: "https://example.com",
			tags:        "a,bad tag,worse tag",
			want:        "tags contains invalid tag 'bad tag', contains invalid tag 'worse tag'",
		},
		{
			name:        "all field errors in Elixir order",
			shortAlias:  "a b",
			originalURL: "notaurl",
			tags:        "bad tag",
			want:        "short_alias must not contain spaces; original_url must be a valid http or https URL; tags contains invalid tag 'bad tag'",
		},
		{
			name:        "invalid tags preserve source order and case",
			shortAlias:  "ok",
			originalURL: "https://example.com",
			tags:        "a,,b, A, _bad, 9bad, é",
			want:        "tags contains invalid tag '_bad', contains invalid tag 'é'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateLink(tt.shortAlias, tt.originalURL, tt.tags)
			if err == nil {
				t.Fatalf("ValidateLink(%q, %q, %q) = nil, want error", tt.shortAlias, tt.originalURL, tt.tags)
			}
			if got := err.Error(); got != tt.want {
				t.Fatalf("ValidateLink error = %q, want %q", got, tt.want)
			}
			var validationErr *ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("error type = %T, want *ValidationError", err)
			}
			if len(validationErr.Errors) == 0 {
				t.Fatalf("ValidationError.Errors is empty")
			}
		})
	}
}

func TestValidateLinkValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		shortAlias  string
		originalURL string
		tags        string
	}{
		{name: "simple", shortAlias: "gh", originalURL: "https://github.com", tags: ""},
		{name: "uppercase scheme and host", shortAlias: "ok", originalURL: "HTTP://Example.COM", tags: "Elixir,db"},
		{name: "http with port and path", shortAlias: "ok", originalURL: "http://user:pass@example.com:8080/a?b=1#c", tags: "a_b,9bad"},
		{name: "tags with empty segments", shortAlias: "ok", originalURL: "https://example.com", tags: "a,,b, ,A"},
		{name: "alias with symbols", shortAlias: "a/b:c", originalURL: "https://example.com", tags: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := ValidateLink(tt.shortAlias, tt.originalURL, tt.tags); err != nil {
				t.Fatalf("ValidateLink(%q, %q, %q) = %v, want nil", tt.shortAlias, tt.originalURL, tt.tags, err)
			}
		})
	}
}

func TestDuplicateAliasError(t *testing.T) {
	t.Parallel()

	err := DuplicateAliasError()
	if got, want := err.Error(), "short_alias has already been taken"; got != want {
		t.Fatalf("DuplicateAliasError().Error() = %q, want %q", got, want)
	}
}

func TestValidationErrorGroupsRepeatedFields(t *testing.T) {
	t.Parallel()

	err := &ValidationError{Errors: []FieldError{
		{Field: "tags", Message: "contains invalid tag 'a b'"},
		{Field: "short_alias", Message: "can't be blank"},
		{Field: "tags", Message: "contains invalid tag 'c d'"},
	}}
	want := "tags contains invalid tag 'a b', contains invalid tag 'c d'; short_alias can't be blank"
	if got := err.Error(); got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}
