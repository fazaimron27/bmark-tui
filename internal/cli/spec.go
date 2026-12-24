// Package cli implements the bmark-tui command-line interface.
package cli

// FlagType is the value shape of a CLI flag, mirroring Elixir OptionParser's
// strict switch types.
type FlagType string

// FlagString, FlagBoolean, and FlagInteger are the supported strict switch
// types.
const (
	FlagString  FlagType = "string"
	FlagBoolean FlagType = "boolean"
	FlagInteger FlagType = "integer"
)

// Subvalue is a fixed positional completion with its description.
type Subvalue struct {
	Value string
	Desc  string
}

// FlagSpec describes one command flag.
type FlagSpec struct {
	// Key is the stable option key, mirroring Bmark.CLI.Spec (e.g. "dry_run").
	Key    string
	Long   string
	Short  string
	Type   FlagType
	Desc   string
	Values []string
}

// CommandSpec describes one CLI subcommand. It is the single source of truth
// for Cobra registration, option validation, help text, and fish completion.
type CommandSpec struct {
	Name      string
	Aliases   []string
	Desc      string
	Usage     []string
	Complete  string // "alias", "file", or "none"
	Subvalues []Subvalue
	Flags     []FlagSpec
}

// Commands is the ordered command surface. It mirrors Bmark.CLI.Spec with the
// Go-only upgrade and tui commands appended.
var Commands = []CommandSpec{
	{
		Name:     "add",
		Aliases:  []string{"a"},
		Desc:     "Add a bookmark",
		Usage:    []string{"add <short_alias> <original_url> [--tags <comma_separated_tags>]"},
		Complete: "none",
		Flags: []FlagSpec{
			{Key: "tags", Long: "tags", Short: "T", Type: FlagString, Desc: "Comma-separated tags"},
		},
	},
	{
		Name:    "edit",
		Aliases: []string{"e"},
		Desc:    "Edit a bookmark",
		Usage: []string{
			"edit <short_alias> [--url <original_url>] [--tags <comma_separated_tags>] [--rename <new_alias>]",
		},
		Complete: "alias",
		Flags: []FlagSpec{
			{Key: "url", Long: "url", Short: "u", Type: FlagString, Desc: "New URL"},
			{Key: "tags", Long: "tags", Short: "T", Type: FlagString, Desc: "Comma-separated tags"},
			{Key: "rename", Long: "rename", Short: "r", Type: FlagString, Desc: "New alias"},
		},
	},
	{
		Name:     "get",
		Aliases:  []string{"g"},
		Desc:     "Print bookmark URL",
		Usage:    []string{"get <short_alias> [--json] [--copy]"},
		Complete: "alias",
		Flags: []FlagSpec{
			{Key: "json", Long: "json", Short: "j", Type: FlagBoolean, Desc: "Output as JSON"},
			{Key: "copy", Long: "copy", Short: "c", Type: FlagBoolean, Desc: "Copy URL to clipboard"},
		},
	},
	{
		Name:    "open",
		Aliases: []string{"o"},
		Desc:    "Open bookmark in browser",
		Usage: []string{
			"open [--incognito] <short_alias>",
			"open [--incognito] --search <text>",
		},
		Complete: "alias",
		Flags: []FlagSpec{
			{Key: "incognito", Long: "incognito", Short: "i", Type: FlagBoolean, Desc: "Open in incognito mode"},
			{Key: "search", Long: "search", Short: "s", Type: FlagString, Desc: "Search text"},
		},
	},
	{
		Name:     "rm",
		Aliases:  []string{"r", "del", "delete"},
		Desc:     "Remove a bookmark",
		Usage:    []string{"rm [--force] <short_alias>"},
		Complete: "alias",
		Flags: []FlagSpec{
			{Key: "force", Long: "force", Short: "f", Type: FlagBoolean, Desc: "Hard-delete locally (no tombstone; remote copy can reappear on sync)"},
		},
	},
	{
		Name:    "list",
		Aliases: []string{"ls"},
		Desc:    "List bookmarks",
		Usage: []string{
			"list [--prefix <alias_prefix>] [--tag <tag>] [--search <text>] [--top <count>] [--sort <field>] [--json]",
		},
		Complete: "none",
		Flags: []FlagSpec{
			{Key: "prefix", Long: "prefix", Short: "p", Type: FlagString, Desc: "Alias prefix filter"},
			{Key: "top", Long: "top", Short: "t", Type: FlagInteger, Desc: "Show top N by visits"},
			{Key: "tag", Long: "tag", Short: "T", Type: FlagString, Desc: "Filter by tag"},
			{Key: "search", Long: "search", Short: "s", Type: FlagString, Desc: "Search alias, URL, tags"},
			{Key: "sort", Long: "sort", Short: "S", Type: FlagString, Desc: "Sort by field", Values: []string{"alias", "visits", "recent", "created"}},
			{Key: "json", Long: "json", Short: "j", Type: FlagBoolean, Desc: "Output as JSON"},
		},
	},
	{
		Name:     "tags",
		Aliases:  []string{"tg"},
		Desc:     "List all tags with counts",
		Usage:    []string{"tags [--json]"},
		Complete: "none",
		Flags: []FlagSpec{
			{Key: "json", Long: "json", Short: "j", Type: FlagBoolean, Desc: "Output as JSON"},
		},
	},
	{
		Name:     "export",
		Aliases:  []string{"ex"},
		Desc:     "Export bookmarks to JSON",
		Usage:    []string{"export <file_path>"},
		Complete: "file",
	},
	{
		Name:     "import",
		Aliases:  []string{"im"},
		Desc:     "Import bookmarks from JSON",
		Usage:    []string{"import <file_path> [--mode <skip|upsert>] [--dry-run]"},
		Complete: "file",
		Flags: []FlagSpec{
			{Key: "mode", Long: "mode", Short: "m", Type: FlagString, Desc: "Import mode", Values: []string{"skip", "upsert"}},
			{Key: "dry_run", Long: "dry-run", Short: "n", Type: FlagBoolean, Desc: "Preview only, do not write"},
		},
	},
	{
		Name:     "backup",
		Aliases:  []string{"bk"},
		Desc:     "Create timestamped backup",
		Usage:    []string{"backup [--dir <directory>]"},
		Complete: "none",
		Flags: []FlagSpec{
			{Key: "dir", Long: "dir", Short: "d", Type: FlagString, Desc: "Backup directory"},
		},
	},
	{
		Name:     "sync",
		Aliases:  []string{"sy"},
		Desc:     "Sync bookmarks with Turso cloud",
		Usage:    []string{"sync [--dry-run]"},
		Complete: "none",
		Flags: []FlagSpec{
			{Key: "dry_run", Long: "dry-run", Short: "n", Type: FlagBoolean, Desc: "Preview only, do not write"},
		},
	},
	{
		Name:     "purge",
		Aliases:  []string{"pu"},
		Desc:     "Delete tombstones forever (local + remote)",
		Usage:    []string{"purge [--dry-run]"},
		Complete: "none",
		Flags: []FlagSpec{
			{Key: "dry_run", Long: "dry-run", Short: "n", Type: FlagBoolean, Desc: "Preview only, do not write"},
		},
	},
	{
		Name:     "upgrade",
		Desc:     "Check for updates and upgrade bmark-tui",
		Usage:    []string{"upgrade [--check]"},
		Complete: "none",
		Flags: []FlagSpec{
			{Key: "check", Long: "check", Type: FlagBoolean, Desc: "Check for updates without installing"},
		},
	},
	{
		Name:     "help",
		Desc:     "Show help",
		Usage:    []string{"help"},
		Complete: "none",
	},
	{
		Name:      "completion",
		Aliases:   []string{"c"},
		Desc:      "Generate shell completion script",
		Usage:     []string{"completion fish"},
		Complete:  "none",
		Subvalues: []Subvalue{{Value: "fish", Desc: "Generate fish completions"}},
	},
	{
		Name:     "tui",
		Desc:     "Launch interactive terminal UI",
		Usage:    []string{"tui"},
		Complete: "none",
	},
}

// CommandByName returns the spec for canonical name, or nil when unknown.
func CommandByName(name string) *CommandSpec {
	for i := range Commands {
		if Commands[i].Name == name {
			return &Commands[i]
		}
	}
	return nil
}

// CommandNames returns canonical command names in spec order.
func CommandNames() []string {
	names := make([]string, 0, len(Commands))
	for _, c := range Commands {
		names = append(names, c.Name)
	}
	return names
}

// AllCommandWords returns canonical names followed by every alias, matching
// Bmark.CLI.Spec.all_command_words/0 (used by fish completion).
func AllCommandWords() []string {
	words := make([]string, 0, len(Commands)+16)
	words = append(words, CommandNames()...)
	for _, c := range Commands {
		words = append(words, c.Aliases...)
	}
	return words
}

// AliasMap maps each short alias to its canonical command name.
func AliasMap() map[string]string {
	aliases := make(map[string]string)
	for _, c := range Commands {
		for _, a := range c.Aliases {
			aliases[a] = c.Name
		}
	}
	return aliases
}

// UsageLines returns every usage suffix in help order.
func UsageLines() []string {
	var lines []string
	for _, c := range Commands {
		lines = append(lines, c.Usage...)
	}
	return lines
}

// AliasesLine returns the help Aliases summary line, omitting commands without
// aliases and joining multi-alias commands with "|".
func AliasesLine() string {
	var parts []string
	for _, c := range Commands {
		if len(c.Aliases) == 0 {
			continue
		}
		parts = append(parts, joinStrings(c.Aliases, "|")+" => "+c.Name)
	}
	return joinStrings(parts, ", ")
}

// FlagsFor returns the flags of canonical command name.
func FlagsFor(name string) []FlagSpec {
	if c := CommandByName(name); c != nil {
		return c.Flags
	}
	return nil
}

// FlagValues returns the allowed enum values for key under command name.
func FlagValues(name, key string) []string {
	for _, f := range FlagsFor(name) {
		if f.Key == key {
			return f.Values
		}
	}
	return nil
}

// SortValues returns the allowed values for list --sort.
func SortValues() []string { return FlagValues("list", "sort") }

// ModeValues returns the allowed values for import --mode.
func ModeValues() []string { return FlagValues("import", "mode") }

func joinStrings(items []string, sep string) string {
	if len(items) == 0 {
		return ""
	}
	total := len(sep) * (len(items) - 1)
	for _, item := range items {
		total += len(item)
	}
	out := make([]byte, 0, total)
	for i, item := range items {
		if i > 0 {
			out = append(out, sep...)
		}
		out = append(out, item...)
	}
	return string(out)
}
