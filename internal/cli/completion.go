package cli

import (
	"fmt"
	"strings"
)

// FishScript returns the fish completion script generated from the spec. It
// emits both the legacy `mix bmark` wrapper surface and the direct `bmark`
// surface, matching the Elixir reference (with the added `tui` command).
func FishScript() string {
	parts := []string{
		predicateFns("mix", []string{"mix", "bmark"}, 2, 3),
		predicateFns("direct", []string{"bmark"}, 1, 2),
		aliasesHelperFn(),
		completeBlock("mix", "mix"),
		completeBlock("bmark", "direct"),
	}
	return strings.Join(parts, "\n")
}

func predicateFns(prefix string, leading []string, mixWord, cmdIndex int) string {
	var b strings.Builder

	b.WriteString("function __fish_bmark_" + prefix + "_is_subcommand\n")
	b.WriteString("    set -l words (commandline -opc)\n\n")
	fmt.Fprintf(&b, "    if test (count $words) -lt %d\n        return 1\n    end\n", cmdIndex)
	writeLeadingChecks(&b, leading)
	fmt.Fprintf(&b, "\n    contains -- \"$words[%d]\" $argv\nend\n", cmdIndex)

	b.WriteString("\nfunction __fish_bmark_" + prefix + "_needs_subcommand\n")
	b.WriteString("    set -l words (commandline -opc)\n\n")
	fmt.Fprintf(&b, "    if test (count $words) -lt %d\n        return 1\n    end\n", mixWord)
	writeLeadingChecks(&b, leading)
	fmt.Fprintf(&b, "\n    if test (count $words) -eq %d\n        return 0\n    end\n", mixWord)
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
	return `function __fish_bmark_aliases
    set -l lines

    if functions -q bmark
        set lines (bmark list 2>/dev/null)
    else
        set lines (mix bmark list 2>/dev/null)
    end

    printf '%s\n' $lines \
    | string match -r '^\| [^|]+ \|' \
    | string replace -r '^\| ([^|]+) \|.*' '$1' \
    | string trim \
    | string match -v 'ALIAS'
end
`
}

func completeBlock(command, prefix string) string {
	needs := "__fish_bmark_" + prefix + "_needs_subcommand"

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
	predicate := "__fish_bmark_" + prefix + "_is_subcommand " + strings.Join(words, " ")
	var b strings.Builder
	b.WriteString("\n")
	fmt.Fprintf(&b, "complete -c %s -n '%s' -f\n", command, predicate)
	fmt.Fprintf(&b, "complete -c %s -n '%s' -a '(__fish_bmark_aliases)' -d 'Saved alias'\n", command, predicate)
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
	return "__fish_bmark_" + prefix + "_is_subcommand " + strings.Join(words, " ")
}
