package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/fazaimron27/bmark-tui/internal/store"
)

// FishScript returns the fish completion script generated from the spec for
// the direct `bmark-tui` command surface.
func FishScript() string {
	parts := []string{
		predicateFns("direct", []string{"bmark-tui"}, 1, 2),
		aliasesHelperFn(),
		completeBlock("bmark-tui", "direct"),
	}
	return strings.Join(parts, "\n")
}

func predicateFns(prefix string, leading []string, commandWord, cmdIndex int) string {
	var b strings.Builder

	b.WriteString("function __fish_bmark_tui_" + prefix + "_is_subcommand\n")
	b.WriteString("    set -l words (commandline -opc)\n\n")
	fmt.Fprintf(&b, "    if test (count $words) -lt %d\n        return 1\n    end\n", cmdIndex)
	writeLeadingChecks(&b, leading)
	fmt.Fprintf(&b, "\n    contains -- \"$words[%d]\" $argv\nend\n", cmdIndex)

	b.WriteString("\nfunction __fish_bmark_tui_" + prefix + "_needs_subcommand\n")
	b.WriteString("    set -l words (commandline -opc)\n\n")
	fmt.Fprintf(&b, "    if test (count $words) -lt %d\n        return 1\n    end\n", commandWord)
	writeLeadingChecks(&b, leading)
	fmt.Fprintf(&b, "\n    if test (count $words) -eq %d\n        return 0\n    end\n", commandWord)
	fmt.Fprintf(&b, "\n    set -l commands %s\n", strings.Join(AllCommandWords(), " "))
	fmt.Fprintf(&b, "\n    if contains -- \"$words[%d]\" $commands\n        return 1\n    end\n", cmdIndex)
	b.WriteString("\n    return 0\nend\n")

	return b.String()
}

func writeLeadingChecks(b *strings.Builder, leading []string) {
	for i, word := range leading {
		fmt.Fprintf(b, "\n    if test \"$words[%d]\" != %q\n        return 1\n    end\n", i+1, word)
	}
}

func aliasesHelperFn() string {
	// Ask the binary for aliases through a read-only, non-migrating helper
	// instead of running `list`, which would create or migrate the database
	// as a side effect of shell completion.
	return `function __fish_bmark_tui_aliases
    bmark-tui __complete-aliases 2>/dev/null
end
`
}

// writeCompletionAliases prints saved aliases for fish completion without
// opening the database for writing or creating/migrating it. Errors are
// intentionally silent: completion must never disrupt the shell.
func writeCompletionAliases(ctx context.Context, dbPath string, out io.Writer) error {
	aliases, err := store.ListAliasesReadOnly(ctx, dbPath)
	if err != nil {
		return nil
	}
	for _, alias := range aliases {
		_, _ = fmt.Fprintln(out, alias)
	}
	return nil
}

func completeBlock(command, prefix string) string {
	needs := "__fish_bmark_tui_" + prefix + "_needs_subcommand"

	var b strings.Builder
	fmt.Fprintf(&b, "complete -c %s -n '%s' -f\n", command, needs)

	for _, c := range Commands {
		fmt.Fprintf(&b, "complete -c %s -n '%s' -a '%s' -d '%s'\n", command, needs, c.Name, c.Desc)
	}

	b.WriteString("\n")
	for _, c := range Commands {
		for _, alias := range c.Aliases {
			fmt.Fprintf(&b, "complete -c %s -n '%s' -a '%s' -d 'Alias for %s'\n", command, needs, alias, c.Name)
		}
	}

	for _, c := range Commands {
		if len(c.Flags) == 0 {
			continue
		}
		b.WriteString("\n")
		predicate := isSubcommandPredicate(prefix, c)
		for _, flag := range c.Flags {
			fmt.Fprintf(&b, "complete -c %s -n '%s'%s\n", command, predicate, flagOptions(flag))
		}
	}

	if saved := savedAliasCompletions(command, prefix); saved != "" {
		b.WriteString(saved)
	}
	if subvalues := subvalueCompletions(command, prefix); subvalues != "" {
		b.WriteString(subvalues)
	}

	return b.String()
}

func flagOptions(flag FlagSpec) string {
	var b strings.Builder
	b.WriteString(" -l ")
	b.WriteString(flag.Long)
	if flag.Short != "" {
		b.WriteString(" -s ")
		b.WriteString(flag.Short)
	}
	if flag.Type != FlagBoolean {
		b.WriteString(" -r")
	}
	if len(flag.Values) > 0 {
		b.WriteString(" -a '")
		b.WriteString(strings.Join(flag.Values, " "))
		b.WriteString("'")
	}
	b.WriteString(" -d '")
	b.WriteString(flag.Desc)
	b.WriteString("'")
	return b.String()
}

func savedAliasCompletions(command, prefix string) string {
	var words []string
	for _, c := range Commands {
		if c.Complete != "alias" {
			continue
		}
		words = append(words, c.Name)
		words = append(words, c.Aliases...)
	}
	if len(words) == 0 {
		return ""
	}
	predicate := "__fish_bmark_tui_" + prefix + "_is_subcommand " + strings.Join(words, " ")
	var b strings.Builder
	b.WriteString("\n")
	fmt.Fprintf(&b, "complete -c %s -n '%s' -f\n", command, predicate)
	fmt.Fprintf(&b, "complete -c %s -n '%s' -a '(__fish_bmark_tui_aliases)' -d 'Saved alias'\n", command, predicate)
	return b.String()
}

func subvalueCompletions(command, prefix string) string {
	var b strings.Builder
	for _, c := range Commands {
		if len(c.Subvalues) == 0 {
			continue
		}
		b.WriteString("\n")
		predicate := isSubcommandPredicate(prefix, c)
		for _, subvalue := range c.Subvalues {
			fmt.Fprintf(&b, "complete -c %s -n '%s' -a '%s' -d '%s'\n", command, predicate, subvalue.Value, subvalue.Desc)
		}
	}
	return b.String()
}

func isSubcommandPredicate(prefix string, command CommandSpec) string {
	words := append([]string{command.Name}, command.Aliases...)
	return "__fish_bmark_tui_" + prefix + "_is_subcommand " + strings.Join(words, " ")
}
