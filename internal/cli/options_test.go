package cli

import (
	"reflect"
	"testing"
)

func TestParseOptionsQuirks(t *testing.T) {
	t.Run("long value forms", func(t *testing.T) {
		got := parseOptions("add", []string{"gh", "https://github.com", "--tags", "a,b"})
		if got.invalid {
			t.Fatal("parseOptions invalid, want valid")
		}
		if got.stringValue("tags") != "a,b" {
			t.Fatalf("tags = %q, want a,b", got.stringValue("tags"))
		}
		if !reflect.DeepEqual(got.positional, []string{"gh", "https://github.com"}) {
			t.Fatalf("positional = %#v", got.positional)
		}

		got = parseOptions("add", []string{"--tags=elixir,db", "gh", "https://github.com"})
		if got.invalid || got.stringValue("tags") != "elixir,db" {
			t.Fatalf("parseOptions = %#v", got)
		}
	})

	t.Run("short value forms", func(t *testing.T) {
		for _, args := range [][]string{
			{"gh", "https://github.com", "-T", "a,b"},
			{"gh", "https://github.com", "-T=a,b"},
			{"gh", "https://github.com", "-Ta,b"},
		} {
			got := parseOptions("add", args)
			if got.invalid {
				t.Fatalf("parseOptions(%v) invalid, want valid", args)
			}
			if got.stringValue("tags") != "a,b" {
				t.Fatalf("parseOptions(%v) tags = %q, want a,b", args, got.stringValue("tags"))
			}
		}
	})

	t.Run("short integer forms", func(t *testing.T) {
		for _, args := range [][]string{{"-t2"}, {"-t", "2"}, {"-t=2"}, {"-jt2"}} {
			got := parseOptions("list", args)
			if got.invalid {
				t.Fatalf("parseOptions(%v) invalid, want valid", args)
			}
			if got.intValue("top") != 2 || !got.present["top"] {
				t.Fatalf("parseOptions(%v) top = %v present=%v", args, got.values["top"], got.present["top"])
			}
		}
		if got := parseOptions("list", []string{"-jt2"}); !got.boolValue("json") {
			t.Fatal("-jt2 json = false, want true")
		}
		for _, args := range [][]string{{"-t-1"}, {"-t+2"}} {
			if got := parseOptions("list", args); !got.invalid {
				t.Fatalf("parseOptions(%v) valid, want invalid", args)
			}
		}
	})

	t.Run("negative integers parsed then validated", func(t *testing.T) {
		for _, args := range [][]string{{"--top", "-1"}, {"--top=-1"}, {"-t", "-1"}} {
			got := parseOptions("list", args)
			if got.invalid {
				t.Fatalf("parseOptions(%v) invalid, want parsed negative", args)
			}
			if got.intValue("top") != -1 {
				t.Fatalf("parseOptions(%v) top = %d, want -1", args, got.intValue("top"))
			}
		}
		for _, args := range [][]string{{"--top", "abc"}, {"--top"}, {"--top", "-x"}} {
			if got := parseOptions("list", args); !got.invalid {
				t.Fatalf("parseOptions(%v) valid, want invalid", args)
			}
		}
	})

	t.Run("boolean forms", func(t *testing.T) {
		got := parseOptions("get", []string{"gh", "--json=false", "-c"})
		if got.invalid {
			t.Fatal("parseOptions invalid")
		}
		if got.boolValue("json") {
			t.Fatal("json = true, want false")
		}
		if !got.present["json"] || !got.boolValue("copy") {
			t.Fatalf("present=%v values=%v", got.present, got.values)
		}

		got = parseOptions("list", []string{"--no-json"})
		if got.invalid || got.boolValue("json") || !got.present["json"] {
			t.Fatalf("--no-json = %#v", got)
		}

		got = parseOptions("open", []string{"-i=false", "gh"})
		if got.invalid || got.boolValue("incognito") {
			t.Fatalf("-i=false = %#v", got)
		}

		got = parseOptions("get", []string{"gh", "-jc"})
		if got.invalid || !got.boolValue("json") || !got.boolValue("copy") {
			t.Fatalf("-jc = %#v", got)
		}
		got = parseOptions("get", []string{"gh", "-cj"})
		if got.invalid || !got.boolValue("json") || !got.boolValue("copy") {
			t.Fatalf("-cj = %#v", got)
		}
	})

	t.Run("flags after positionals and terminator", func(t *testing.T) {
		got := parseOptions("get", []string{"gh", "--json"})
		if got.invalid || !got.boolValue("json") || !reflect.DeepEqual(got.positional, []string{"gh"}) {
			t.Fatalf("parseOptions = %#v", got)
		}

		got = parseOptions("list", []string{"--", "--json"})
		if got.invalid || got.boolValue("json") || !reflect.DeepEqual(got.positional, []string{"--json"}) {
			t.Fatalf("terminator = %#v", got)
		}
	})

	t.Run("repeated flags last wins", func(t *testing.T) {
		got := parseOptions("list", []string{"--tag", "a", "--tag", "b"})
		if got.stringValue("tag") != "b" {
			t.Fatalf("tag = %q, want b", got.stringValue("tag"))
		}
		got = parseOptions("list", []string{"--top", "1", "--top", "2"})
		if got.intValue("top") != 2 {
			t.Fatalf("top = %d, want 2", got.intValue("top"))
		}
		got = parseOptions("get", []string{"gh", "--json", "--json=false"})
		if got.boolValue("json") {
			t.Fatal("json = true, want last value false")
		}
	})

	t.Run("dash-prefixed values", func(t *testing.T) {
		got := parseOptions("list", []string{"--prefix", "-1"})
		if got.invalid || got.stringValue("prefix") != "-1" {
			t.Fatalf("--prefix -1 = %#v", got)
		}
		got = parseOptions("list", []string{"--prefix", "-1x"})
		if got.invalid || got.stringValue("prefix") != "-1x" {
			t.Fatalf("--prefix -1x = %#v", got)
		}
		if got := parseOptions("add", []string{"gh", "https://github.com", "--tags", "-foo"}); !got.invalid {
			t.Fatalf("--tags -foo = %#v, want invalid", got)
		}
	})

	t.Run("unknown flags and missing values invalid", func(t *testing.T) {
		for _, tc := range []struct {
			command string
			args    []string
		}{
			{"add", []string{"--bogus"}},
			{"add", []string{"gh", "https://github.com", "--tags"}},
			{"list", []string{"--no-bogus"}},
			{"list", []string{"--no-json=true"}},
			{"get", []string{"gh", "-x"}},
			{"open", []string{"gh", "-ij"}},
		} {
			if got := parseOptions(tc.command, tc.args); !got.invalid {
				t.Fatalf("parseOptions(%s, %v) = %#v, want invalid", tc.command, tc.args, got)
			}
		}
	})
}

func TestValidationMessagesAndHelp(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		withHelp bool
		want     string
	}{
		{
			name:     "add invalid flags",
			args:     []string{"add", "--bad", "1"},
			withHelp: true,
			want:     "Invalid add options\n",
		},
		{
			name: "add usage",
			args: []string{"add", "only-one"},
			want: "Usage: bmark-tui add <short_alias> <original_url> [--tags <comma_separated_tags>]\n",
		},
		{
			name:     "edit invalid flags",
			args:     []string{"edit", "--bad"},
			withHelp: true,
			want:     "Invalid edit options\n",
		},
		{
			name: "edit usage",
			args: []string{"edit"},
			want: "Usage: bmark-tui edit <short_alias> [--url <original_url>] [--tags <comma_separated_tags>] [--rename <new_alias>]\n",
		},
		{
			name: "edit requires option",
			args: []string{"edit", "gh"},
			want: "edit requires at least one option: --url, --tags, or --rename\n",
		},
		{
			name: "edit empty url",
			args: []string{"edit", "gh", "--url", "  "},
			want: "--url cannot be empty\n",
		},
		{
			name: "edit empty tags",
			args: []string{"edit", "gh", "--tags", ""},
			want: "--tags cannot be empty\n",
		},
		{
			name: "edit empty rename",
			args: []string{"edit", "gh", "--rename", " "},
			want: "--rename cannot be empty\n",
		},
		{
			name:     "get invalid flags",
			args:     []string{"get", "--bad", "gh"},
			withHelp: true,
			want:     "Invalid get options\n",
		},
		{
			name: "get usage",
			args: []string{"get"},
			want: "Usage: bmark-tui get <short_alias> [--json] [--copy]\n",
		},
		{
			name:     "open invalid flags",
			args:     []string{"open", "--bad"},
			withHelp: true,
			want:     "Invalid open options\n",
		},
		{
			name: "open empty search",
			args: []string{"open", "--search", "   "},
			want: "--search cannot be empty\n",
		},
		{
			name: "open search plus positional",
			args: []string{"open", "gh", "--search", "ecto"},
			want: "Usage: bmark-tui open [--incognito] <short_alias> | --search <text>\n",
		},
		{
			name: "open missing positional",
			args: []string{"open", "--incognito"},
			want: "Usage: bmark-tui open [--incognito] <short_alias> | --search <text>\n",
		},
		{
			name:     "rm invalid flags",
			args:     []string{"rm", "--bad"},
			withHelp: true,
			want:     "Invalid rm options\n",
		},
		{
			name: "rm usage",
			args: []string{"rm"},
			want: "Usage: bmark-tui rm [--force] <short_alias>\n",
		},
		{
			name:     "list invalid flags",
			args:     []string{"list", "--bad"},
			withHelp: true,
			want:     "Invalid list options\n",
		},
		{
			name:     "list unexpected args",
			args:     []string{"list", "--json", "extra", "more"},
			withHelp: true,
			want:     "Unexpected list arguments: extra more\n",
		},
		{
			name: "list top zero",
			args: []string{"list", "--top", "0"},
			want: "--top must be a positive integer\n",
		},
		{
			name: "list top negative",
			args: []string{"list", "--top", "-1"},
			want: "--top must be a positive integer\n",
		},
		{
			name: "list top non-integer",
			args: []string{"list", "--top", "abc"},
			// Matches Elixir OptionParser: a non-integer is an invalid option.
			withHelp: true,
			want:     "Invalid list options\n",
		},
		{
			name: "list empty tag",
			args: []string{"list", "--tag", "   "},
			want: "--tag cannot be empty\n",
		},
		{
			name: "list empty search",
			args: []string{"list", "--search", " "},
			want: "--search cannot be empty\n",
		},
		{
			name: "list invalid sort",
			args: []string{"list", "--sort", "bogus"},
			want: "--sort must be one of: alias, visits, recent, created\n",
		},
		{
			name:     "tags invalid flags",
			args:     []string{"tags", "--bad"},
			withHelp: true,
			want:     "Invalid tags options\n",
		},
		{
			name:     "tags positional",
			args:     []string{"tags", "extra"},
			withHelp: true,
			want:     "Usage: bmark-tui tags [--json]\n",
		},
		{
			name:     "export stray flag",
			args:     []string{"export", "--bad"},
			withHelp: true,
			want:     "Invalid export options\n",
		},
		{
			name: "export usage",
			args: []string{"export"},
			want: "Usage: bmark-tui export <file_path>\n",
		},
		{
			name:     "import invalid flags",
			args:     []string{"import", "--bad"},
			withHelp: true,
			want:     "Invalid import options\n",
		},
		{
			name: "import usage",
			args: []string{"import"},
			want: "Usage: bmark-tui import <file_path> [--mode <skip|upsert>]\n",
		},
		{
			name: "import invalid mode",
			args: []string{"import", "links.json", "--mode", "replace"},
			want: "--mode must be either 'skip' or 'upsert'\n",
		},
		{
			name:     "backup invalid flags",
			args:     []string{"backup", "--bad"},
			withHelp: true,
			want:     "Invalid backup options\n",
		},
		{
			name: "backup positional",
			args: []string{"backup", "extra"},
			want: "Usage: bmark-tui backup [--dir <directory>]\n",
		},
		{
			name: "backup empty dir",
			args: []string{"backup", "--dir", "  "},
			want: "--dir cannot be empty\n",
		},
		{
			name:     "sync invalid flags",
			args:     []string{"sync", "--bad"},
			withHelp: true,
			want:     "Invalid sync options\n",
		},
		{
			name: "sync positional",
			args: []string{"sync", "extra"},
			want: "Usage: bmark-tui sync [--dry-run]\n",
		},
		{
			name:     "purge invalid flags",
			args:     []string{"purge", "--bad"},
			withHelp: true,
			want:     "Invalid purge options\n",
		},
		{
			name: "purge positional",
			args: []string{"purge", "extra"},
			want: "Usage: bmark-tui purge [--dry-run]\n",
		},
		{
			name: "completion unsupported shell",
			args: []string{"completion", "bash"},
			want: "Usage: bmark-tui completion fish\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCLIHarness(t)
			result := h.run(tt.args...)
			if result.Code != 1 {
				t.Fatalf("Execute(%v) = %d, want 1", tt.args, result.Code)
			}
			want := tt.want
			if tt.withHelp {
				want += HelpText()
			}
			if result.Stdout != want {
				t.Fatalf("stdout = %q, want %q", result.Stdout, want)
			}
			if result.Stderr != "" {
				t.Fatalf("stderr = %q, want empty", result.Stderr)
			}
			if h.dbExists() {
				t.Fatalf("validation failure created database file")
			}
		})
	}
}
