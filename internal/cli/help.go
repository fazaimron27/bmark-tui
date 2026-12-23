package cli

import (
	"io"
	"strings"
)

// HelpText returns the bmark usage/help text generated from the spec.
func HelpText() string {
	var b strings.Builder
	b.WriteString("bmark - local bookmark manager\n")
	b.WriteString("\n")
	b.WriteString("Usage:\n")
	for _, usage := range UsageLines() {
		b.WriteString("  bmark ")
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
