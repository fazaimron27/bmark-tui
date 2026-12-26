package cli

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/fazaimron27/bmark-tui/internal/sanitize"
)

// errInvalidCommand marks usage/shape/validation errors that have already had
// their user-facing message printed and should map to exit status 1.
var errInvalidCommand = errors.New("invalid_command")

type parsedOptions struct {
	values     map[string]any
	present    map[string]bool
	positional []string
	invalid    bool
}

func (p parsedOptions) stringValue(key string) string {
	value, _ := p.values[key].(string)
	return value
}

func (p parsedOptions) boolValue(key string) bool {
	value, _ := p.values[key].(bool)
	return value
}

func (p parsedOptions) intValue(key string) int {
	value, _ := p.values[key].(int)
	return value
}

// parseOptions parses args for command name with Elixir OptionParser semantics
// for the spec-defined strict switches and short aliases. Unknown switches,
// missing values, and malformed integers mark the result invalid.
func parseOptions(name string, args []string) parsedOptions {
	result := parsedOptions{
		values:  make(map[string]any),
		present: make(map[string]bool),
	}

	longFlags := make(map[string]FlagSpec)
	shortFlags := make(map[byte]FlagSpec)
	for _, flag := range FlagsFor(name) {
		longFlags[flag.Long] = flag
		if flag.Short != "" && len(flag.Short) == 1 {
			shortFlags[flag.Short[0]] = flag
		}
	}

	assign := func(flag FlagSpec, value any) {
		result.values[flag.Key] = value
		result.present[flag.Key] = true
	}

	fail := func() parsedOptions {
		result.invalid = true
		return result
	}

	endOfFlags := false
	for i := 0; i < len(args); i++ {
		arg := args[i]

		if endOfFlags {
			result.positional = append(result.positional, arg)
			continue
		}
		if arg == "--" {
			endOfFlags = true
			continue
		}

		switch {
		case strings.HasPrefix(arg, "--"):
			body := arg[2:]
			namePart, valuePart, hasValue := strings.Cut(body, "=")

			// Elixir's OptionParser supports --no-<flag> negation for strict
			// boolean switches.
			if !hasValue && strings.HasPrefix(namePart, "no-") {
				base := strings.TrimPrefix(namePart, "no-")
				if flag, ok := longFlags[base]; ok && flag.Type == FlagBoolean {
					assign(flag, false)
					continue
				}
				return fail()
			}

			flag, ok := longFlags[namePart]
			if !ok || namePart == "" {
				return fail()
			}

			switch flag.Type {
			case FlagBoolean:
				if hasValue {
					parsed, ok := parseStrictBool(valuePart)
					if !ok {
						return fail()
					}
					assign(flag, parsed)
				} else {
					assign(flag, true)
				}

			case FlagString:
				if hasValue {
					assign(flag, valuePart)
					continue
				}
				if i+1 >= len(args) || !canConsumeValue(args[i+1]) {
					return fail()
				}
				i++
				assign(flag, args[i])

			case FlagInteger:
				var raw string
				if hasValue {
					raw = valuePart
				} else {
					if i+1 >= len(args) || !canConsumeValue(args[i+1]) {
						return fail()
					}
					i++
					raw = args[i]
				}
				parsed, err := strconv.Atoi(raw)
				if err != nil {
					return fail()
				}
				assign(flag, parsed)
			}

		case strings.HasPrefix(arg, "-") && arg != "-":
			body := arg[1:]
			for j := 0; j < len(body); j++ {
				flag, ok := shortFlags[body[j]]
				if !ok {
					return fail()
				}
				rest := body[j+1:]

				switch flag.Type {
				case FlagBoolean:
					if strings.HasPrefix(rest, "=") {
						parsed, ok := parseStrictBool(rest[1:])
						if !ok {
							return fail()
						}
						assign(flag, parsed)
						j = len(body)
						continue
					}
					assign(flag, true)

				case FlagString:
					if rest != "" {
						value := strings.TrimPrefix(rest, "=")
						assign(flag, value)
						j = len(body)
						continue
					}
					if i+1 >= len(args) || !canConsumeValue(args[i+1]) {
						return fail()
					}
					i++
					assign(flag, args[i])
					j = len(body)

				case FlagInteger:
					var raw string
					if rest != "" {
						if strings.HasPrefix(rest, "=") {
							raw = rest[1:]
						} else {
							// Elixir OptionParser accepts attached integer short
							// values like -t2 but rejects -t-1 / -t+2.
							if rest[0] < '0' || rest[0] > '9' {
								return fail()
							}
							raw = rest
						}
					} else {
						if i+1 >= len(args) || !canConsumeValue(args[i+1]) {
							return fail()
						}
						i++
						raw = args[i]
					}
					parsed, err := strconv.Atoi(raw)
					if err != nil {
						return fail()
					}
					assign(flag, parsed)
					j = len(body)
				}
			}

		default:
			result.positional = append(result.positional, arg)
		}
	}

	return result
}

func parseStrictBool(value string) (bool, bool) {
	switch value {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}

func canConsumeValue(next string) bool {
	if next == "" || !strings.HasPrefix(next, "-") || next == "-" {
		return true
	}
	// Elixir's OptionParser accepts a dash-prefixed value when it looks like a
	// negative number (e.g. --top -1 or --prefix -1x); other dash-prefixed
	// tokens are parsed as flags instead.
	if len(next) > 1 && next[1] >= '0' && next[1] <= '9' {
		return true
	}
	return false
}

type addOptions struct {
	shortAlias  string
	originalURL string
	tags        string
}

func parseAdd(args []string, out io.Writer) (addOptions, error) {
	opts := parseOptions("add", args)
	if opts.invalid {
		_, _ = fmt.Fprintln(out, "Invalid add options")
		writeHelp(out)
		return addOptions{}, errInvalidCommand
	}
	if len(opts.positional) != 2 {
		_, _ = fmt.Fprintln(out, "Usage: bmark-tui add <short_alias> <original_url> [--tags <comma_separated_tags>]")
		return addOptions{}, errInvalidCommand
	}
	return addOptions{
		shortAlias:  opts.positional[0],
		originalURL: opts.positional[1],
		tags:        opts.stringValue("tags"),
	}, nil
}

type editOptions struct {
	shortAlias string
	url        *string
	tags       *string
	rename     *string
}

func parseEdit(args []string, out io.Writer) (editOptions, error) {
	opts := parseOptions("edit", args)
	if opts.invalid {
		_, _ = fmt.Fprintln(out, "Invalid edit options")
		writeHelp(out)
		return editOptions{}, errInvalidCommand
	}
	if len(opts.positional) != 1 {
		_, _ = fmt.Fprintln(out, "Usage: bmark-tui edit <short_alias> [--url <original_url>] [--tags <comma_separated_tags>] [--rename <new_alias>]")
		return editOptions{}, errInvalidCommand
	}
	if len(opts.present) == 0 {
		_, _ = fmt.Fprintln(out, "edit requires at least one option: --url, --tags, or --rename")
		return editOptions{}, errInvalidCommand
	}

	urlValue := opts.stringValue("url")
	tagsValue := opts.stringValue("tags")
	renameValue := opts.stringValue("rename")

	if opts.present["url"] && strings.TrimSpace(urlValue) == "" {
		_, _ = fmt.Fprintln(out, "--url cannot be empty")
		return editOptions{}, errInvalidCommand
	}
	if opts.present["tags"] && strings.TrimSpace(tagsValue) == "" {
		_, _ = fmt.Fprintln(out, "--tags cannot be empty")
		return editOptions{}, errInvalidCommand
	}
	if opts.present["rename"] && strings.TrimSpace(renameValue) == "" {
		_, _ = fmt.Fprintln(out, "--rename cannot be empty")
		return editOptions{}, errInvalidCommand
	}

	result := editOptions{shortAlias: opts.positional[0]}
	if opts.present["url"] {
		result.url = &urlValue
	}
	if opts.present["tags"] {
		result.tags = &tagsValue
	}
	if opts.present["rename"] {
		result.rename = &renameValue
	}
	return result, nil
}

type getOptions struct {
	shortAlias string
	json       bool
	copy       bool
}

func parseGet(args []string, out io.Writer) (getOptions, error) {
	opts := parseOptions("get", args)
	if opts.invalid {
		_, _ = fmt.Fprintln(out, "Invalid get options")
		writeHelp(out)
		return getOptions{}, errInvalidCommand
	}
	if len(opts.positional) != 1 {
		_, _ = fmt.Fprintln(out, "Usage: bmark-tui get <short_alias> [--json] [--copy]")
		return getOptions{}, errInvalidCommand
	}
	return getOptions{
		shortAlias: opts.positional[0],
		json:       opts.boolValue("json"),
		copy:       opts.boolValue("copy"),
	}, nil
}

type openOptions struct {
	alias      string
	hasSearch  bool
	searchText string
	incognito  bool
}

func parseOpen(args []string, out io.Writer) (openOptions, error) {
	opts := parseOptions("open", args)
	if opts.invalid {
		_, _ = fmt.Fprintln(out, "Invalid open options")
		writeHelp(out)
		return openOptions{}, errInvalidCommand
	}

	hasSearch := opts.present["search"]
	searchText := opts.stringValue("search")
	const usage = "Usage: bmark-tui open [--incognito] <short_alias> | --search <text>"

	if hasSearch && strings.TrimSpace(searchText) == "" {
		_, _ = fmt.Fprintln(out, "--search cannot be empty")
		return openOptions{}, errInvalidCommand
	}
	if hasSearch && len(opts.positional) != 0 {
		_, _ = fmt.Fprintln(out, usage)
		return openOptions{}, errInvalidCommand
	}
	if hasSearch {
		return openOptions{
			hasSearch:  true,
			searchText: searchText,
			incognito:  opts.boolValue("incognito"),
		}, nil
	}
	if len(opts.positional) != 1 {
		_, _ = fmt.Fprintln(out, usage)
		return openOptions{}, errInvalidCommand
	}
	return openOptions{
		alias:     opts.positional[0],
		incognito: opts.boolValue("incognito"),
	}, nil
}

type rmOptions struct {
	shortAlias string
	force      bool
}

func parseRm(args []string, out io.Writer) (rmOptions, error) {
	opts := parseOptions("rm", args)
	if opts.invalid {
		_, _ = fmt.Fprintln(out, "Invalid rm options")
		writeHelp(out)
		return rmOptions{}, errInvalidCommand
	}
	if len(opts.positional) != 1 {
		_, _ = fmt.Fprintln(out, "Usage: bmark-tui rm [--force] <short_alias>")
		return rmOptions{}, errInvalidCommand
	}
	return rmOptions{shortAlias: opts.positional[0], force: opts.boolValue("force")}, nil
}

type listOptions struct {
	prefix    string
	top       int
	hasTop    bool
	tag       string
	hasTag    bool
	search    string
	hasSearch bool
	sort      string
	hasSort   bool
	json      bool
}

func parseList(args []string, out io.Writer) (listOptions, error) {
	opts := parseOptions("list", args)
	if opts.invalid {
		_, _ = fmt.Fprintln(out, "Invalid list options")
		writeHelp(out)
		return listOptions{}, errInvalidCommand
	}
	if len(opts.positional) != 0 {
		_, _ = fmt.Fprintf(out, "Unexpected list arguments: %s\n", sanitize.Line(strings.Join(opts.positional, " ")))
		writeHelp(out)
		return listOptions{}, errInvalidCommand
	}

	if opts.present["top"] {
		top := opts.intValue("top")
		if top <= 0 {
			_, _ = fmt.Fprintln(out, "--top must be a positive integer")
			return listOptions{}, errInvalidCommand
		}
	}
	if opts.present["tag"] && strings.TrimSpace(opts.stringValue("tag")) == "" {
		_, _ = fmt.Fprintln(out, "--tag cannot be empty")
		return listOptions{}, errInvalidCommand
	}
	if opts.present["search"] && strings.TrimSpace(opts.stringValue("search")) == "" {
		_, _ = fmt.Fprintln(out, "--search cannot be empty")
		return listOptions{}, errInvalidCommand
	}
	if opts.present["sort"] && !containsString(SortValues(), opts.stringValue("sort")) {
		_, _ = fmt.Fprintf(out, "--sort must be one of: %s\n", strings.Join(SortValues(), ", "))
		return listOptions{}, errInvalidCommand
	}

	return listOptions{
		prefix:    opts.stringValue("prefix"),
		top:       opts.intValue("top"),
		hasTop:    opts.present["top"],
		tag:       opts.stringValue("tag"),
		hasTag:    opts.present["tag"],
		search:    opts.stringValue("search"),
		hasSearch: opts.present["search"],
		sort:      opts.stringValue("sort"),
		hasSort:   opts.present["sort"],
		json:      opts.boolValue("json"),
	}, nil
}

type tagsOptions struct {
	json bool
}

func parseTags(args []string, out io.Writer) (tagsOptions, error) {
	opts := parseOptions("tags", args)
	if opts.invalid {
		_, _ = fmt.Fprintln(out, "Invalid tags options")
		writeHelp(out)
		return tagsOptions{}, errInvalidCommand
	}
	if len(opts.positional) != 0 {
		_, _ = fmt.Fprintln(out, "Usage: bmark-tui tags [--json]")
		writeHelp(out)
		return tagsOptions{}, errInvalidCommand
	}
	return tagsOptions{json: opts.boolValue("json")}, nil
}

func parseExport(args []string, out io.Writer) (string, error) {
	opts := parseOptions("export", args)
	if opts.invalid {
		// Deviation from Elixir (which treats stray flags as the path): reject
		// unknown flags as an invalid command; use `--` to pass a path starting
		// with '-'.
		_, _ = fmt.Fprintln(out, "Invalid export options")
		writeHelp(out)
		return "", errInvalidCommand
	}
	if len(opts.positional) != 1 {
		_, _ = fmt.Fprintln(out, "Usage: bmark-tui export <file_path>")
		return "", errInvalidCommand
	}
	return opts.positional[0], nil
}

type importOptions struct {
	filePath string
	mode     string
	dryRun   bool
}

func parseImport(args []string, out io.Writer) (importOptions, error) {
	opts := parseOptions("import", args)
	if opts.invalid {
		_, _ = fmt.Fprintln(out, "Invalid import options")
		writeHelp(out)
		return importOptions{}, errInvalidCommand
	}
	if len(opts.positional) != 1 {
		_, _ = fmt.Fprintln(out, "Usage: bmark-tui import <file_path> [--mode <skip|upsert>]")
		return importOptions{}, errInvalidCommand
	}
	mode := "skip"
	if opts.present["mode"] {
		mode = opts.stringValue("mode")
	}
	if !containsString(ModeValues(), mode) {
		_, _ = fmt.Fprintln(out, "--mode must be either 'skip' or 'upsert'")
		return importOptions{}, errInvalidCommand
	}
	return importOptions{
		filePath: opts.positional[0],
		mode:     mode,
		dryRun:   opts.boolValue("dry_run"),
	}, nil
}

type backupOptions struct {
	dir    string
	hasDir bool
}

func parseBackup(args []string, out io.Writer) (backupOptions, error) {
	opts := parseOptions("backup", args)
	if opts.invalid {
		_, _ = fmt.Fprintln(out, "Invalid backup options")
		writeHelp(out)
		return backupOptions{}, errInvalidCommand
	}
	if len(opts.positional) != 0 {
		_, _ = fmt.Fprintln(out, "Usage: bmark-tui backup [--dir <directory>]")
		return backupOptions{}, errInvalidCommand
	}
	if !opts.present["dir"] {
		return backupOptions{}, nil
	}
	dir := opts.stringValue("dir")
	if strings.TrimSpace(dir) == "" {
		_, _ = fmt.Fprintln(out, "--dir cannot be empty")
		return backupOptions{}, errInvalidCommand
	}
	return backupOptions{dir: dir, hasDir: true}, nil
}

type dryRunOptions struct {
	dryRun bool
}

func parseSync(args []string, out io.Writer) (dryRunOptions, error) {
	return parseDryRunCommand("sync", "Usage: bmark-tui sync [--dry-run]", args, out)
}

func parsePurge(args []string, out io.Writer) (dryRunOptions, error) {
	return parseDryRunCommand("purge", "Usage: bmark-tui purge [--dry-run]", args, out)
}

func parseDryRunCommand(name, usage string, args []string, out io.Writer) (dryRunOptions, error) {
	opts := parseOptions(name, args)
	if opts.invalid {
		_, _ = fmt.Fprintf(out, "Invalid %s options\n", name)
		writeHelp(out)
		return dryRunOptions{}, errInvalidCommand
	}
	if len(opts.positional) != 0 {
		_, _ = fmt.Fprintln(out, usage)
		return dryRunOptions{}, errInvalidCommand
	}
	return dryRunOptions{dryRun: opts.boolValue("dry_run")}, nil
}

func parseCompletion(args []string, out io.Writer) error {
	if len(args) == 1 && args[0] == "fish" {
		return nil
	}
	_, _ = fmt.Fprintln(out, "Usage: bmark-tui completion fish")
	return errInvalidCommand
}

type upgradeOptions struct {
	check bool
}

func parseUpgrade(args []string, out io.Writer) (upgradeOptions, error) {
	opts := parseOptions("upgrade", args)
	if opts.invalid {
		_, _ = fmt.Fprintln(out, "Invalid upgrade options")
		writeHelp(out)
		return upgradeOptions{}, errInvalidCommand
	}
	if len(opts.positional) != 0 {
		_, _ = fmt.Fprintln(out, "Usage: bmark-tui upgrade [--check]")
		return upgradeOptions{}, errInvalidCommand
	}
	return upgradeOptions{check: opts.boolValue("check")}, nil
}

func parseTui(args []string, out io.Writer) error {
	opts := parseOptions("tui", args)
	if opts.invalid {
		_, _ = fmt.Fprintln(out, "Invalid tui options")
		writeHelp(out)
		return errInvalidCommand
	}
	if len(opts.positional) != 0 {
		_, _ = fmt.Fprintln(out, "Usage: bmark-tui tui")
		return errInvalidCommand
	}
	return nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
