package platform

import (
	"reflect"
	"testing"
)

func TestQuoteArgPOSIX(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		arg  string
		want string
	}{
		{name: "simple", arg: "gh", want: "'gh'"},
		{name: "empty", arg: "", want: "''"},
		{name: "spaces and shell chars", arg: "a b $HOME; rm -rf /", want: "'a b $HOME; rm -rf /'"},
		{name: "single quote", arg: "o'brien", want: `'o'\''brien'`},
		{name: "url with query", arg: "https://example.com/?a=1&b=2", want: "'https://example.com/?a=1&b=2'"},
		{name: "multiple quotes", arg: "'a''b'", want: `''\''a'\'''\''b'\'''`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := QuoteArg(tt.arg, "linux"); got != tt.want {
				t.Fatalf("QuoteArg(%q, linux) = %q, want %q", tt.arg, got, tt.want)
			}
			if got := QuoteArg(tt.arg, "darwin"); got != tt.want {
				t.Fatalf("QuoteArg(%q, darwin) = %q, want %q", tt.arg, got, tt.want)
			}
			if got := QuoteArg(tt.arg, ""); got != tt.want {
				t.Fatalf("QuoteArg(%q, empty) = %q, want %q", tt.arg, got, tt.want)
			}
		})
	}
}

func TestQuoteArgWindows(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		arg  string
		want string
	}{
		{name: "simple", arg: "gh", want: `"gh"`},
		{name: "empty", arg: "", want: `""`},
		{name: "spaces and ampersand", arg: "https://example.com/?a=1&b=2", want: `"https://example.com/?a=1&b=2"`},
		{name: "embedded quote", arg: `a"b`, want: `"a\"b"`},
		{name: "backslash before quote", arg: `a\"b`, want: `"a\\\"b"`},
		{name: "internal backslashes", arg: `C:\Users\bmark-tui`, want: `"C:\Users\bmark-tui"`},
		{name: "trailing backslash", arg: `C:\Users\bmark-tui\`, want: `"C:\Users\bmark-tui\\"`},
		{name: "trailing double backslash", arg: `a\\`, want: `"a\\\\"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := QuoteArg(tt.arg, "windows"); got != tt.want {
				t.Fatalf("QuoteArg(%q, windows) = %q, want %q", tt.arg, got, tt.want)
			}
		})
	}
}

func TestQuoteArgs(t *testing.T) {
	t.Parallel()

	got := QuoteArgs([]string{"add", "o'brien", "https://example.com/?a=1&b=2"}, "linux")
	want := `'add' 'o'\''brien' 'https://example.com/?a=1&b=2'`
	if got != want {
		t.Fatalf("QuoteArgs() = %q, want %q", got, want)
	}

	if got := QuoteArgs(nil, "linux"); got != "" {
		t.Fatalf("QuoteArgs(nil) = %q, want empty", got)
	}

	got = QuoteArgs([]string{"tmp", "https://example.com"}, "windows")
	want = `"tmp" "https://example.com"`
	if got != want {
		t.Fatalf("QuoteArgs(windows) = %q, want %q", got, want)
	}
	if got := QuoteArgs([]string{"a", "b"}, "windows"); !reflect.DeepEqual(got, `"a" "b"`) {
		t.Fatalf("QuoteArgs(windows) = %q", got)
	}
}
