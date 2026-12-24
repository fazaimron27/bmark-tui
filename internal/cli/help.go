package cli

import (
	"io"
	"strings"
)

// HelpText returns the bmark-tui usage/help text generated from the spec.
func HelpText() string {
	var b strings.Builder
	b.WriteString("bmark-tui - local bookmark manager\n")
	b.WriteString("\n")
	b.WriteString("Usage:\n")
	for _, usage := range UsageLines() {
		b.WriteString("  bmark-tui ")
		b.WriteString(usage)
		b.WriteByte('\n')
	}
	b.WriteString("\n")
	b.WriteString("Aliases:\n")
	b.WriteString("  ")
	b.WriteString(AliasesLine())
	b.WriteByte('\n')
	return b.String()
}

func writeHelp(out io.Writer) {
	_, _ = io.WriteString(out, HelpText())
}
