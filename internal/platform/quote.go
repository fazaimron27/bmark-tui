package platform

import "strings"

// QuoteArg quotes one argument for copy-pasteable use in the shell for goos.
//
// POSIX shells (and Unix-like systems) use single quotes with the standard
// '\” escape for embedded single quotes. Windows uses double quotes with
// backslash escaping for embedded double quotes and trailing backslashes.
// Arguments are always quoted so whitespace and shell metacharacters are safe.
func QuoteArg(arg, goos string) string {
	if goos == "windows" {
		return quoteWindows(arg)
	}
	return quotePOSIX(arg)
}

// QuoteArgs quotes each argument and joins them with single spaces.
func QuoteArgs(args []string, goos string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = QuoteArg(arg, goos)
	}
	return strings.Join(quoted, " ")
}

func quotePOSIX(arg string) string {
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

func quoteWindows(arg string) string {
	var b strings.Builder
	b.Grow(len(arg) + 2)
	b.WriteByte('"')

	backslashes := 0
	for _, r := range arg {
		switch r {
		case '\\':
			backslashes++
		case '"':
			b.WriteString(strings.Repeat(`\`, backslashes*2+1))
			b.WriteRune(r)
			backslashes = 0
		default:
			if backslashes > 0 {
				b.WriteString(strings.Repeat(`\`, backslashes))
				backslashes = 0
			}
			b.WriteRune(r)
		}
	}
	if backslashes > 0 {
		b.WriteString(strings.Repeat(`\`, backslashes*2))
	}
	b.WriteByte('"')
	return b.String()
}
