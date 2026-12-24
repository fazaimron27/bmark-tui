// Package update checks for and installs published bmark-tui releases.
package update

import (
	"strconv"
	"strings"
)

// Semver is a parsed semantic version.
type Semver struct {
	Major int
	Minor int
	Patch int
	Pre   []string
}

// ExtractVersion pulls the version token out of either a bare version
// ("v0.2.0", "dev") or the display string from internal/version
// ("bmark-tui v0.2.0 (commit abc1234, built ...)").
func ExtractVersion(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if strings.HasPrefix(value, "bmark-tui") {
		rest := strings.TrimSpace(strings.TrimPrefix(value, "bmark-tui"))
		if rest == "" {
			return "dev"
		}
		if i := strings.IndexAny(rest, " \t("); i >= 0 {
			rest = rest[:i]
		}
		value = rest
	}
	return strings.TrimSpace(value)
}

// ParseVersion parses a strict major.minor.patch semantic version with an
// optional v prefix, prerelease suffix, and ignored build metadata.
func ParseVersion(value string) (Semver, bool) {
	raw := strings.TrimSpace(value)
	if strings.HasPrefix(raw, "v") || strings.HasPrefix(raw, "V") {
		raw = raw[1:]
	}
	if raw == "" {
		return Semver{}, false
	}
	if i := strings.IndexByte(raw, '+'); i >= 0 {
		buildPart := raw[i+1:]
		raw = raw[:i]
		if !validSemverIdentifiers(buildPart, false) {
			return Semver{}, false
		}
	}
	var pre []string
	if i := strings.IndexByte(raw, '-'); i >= 0 {
		prePart := raw[i+1:]
		raw = raw[:i]
		if !validSemverIdentifiers(prePart, true) {
			return Semver{}, false
		}
		pre = strings.Split(prePart, ".")
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return Semver{}, false
	}
	nums := [3]int{}
	for i, part := range parts {
		if !isNumericIdentifier(part) {
			return Semver{}, false
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return Semver{}, false
		}
		nums[i] = n
	}
	return Semver{Major: nums[0], Minor: nums[1], Patch: nums[2], Pre: pre}, true
}

func validSemverIdentifiers(value string, rejectNumericLeadingZero bool) bool {
	if value == "" {
		return false
	}
	for _, id := range strings.Split(value, ".") {
		if id == "" {
			return false
		}
		for _, r := range id {
			if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '-' {
				continue
			}
			return false
		}
		if rejectNumericLeadingZero && isAllDigits(id) && len(id) > 1 && id[0] == '0' {
			return false
		}
	}
	return true
}

func isNumericIdentifier(value string) bool {
	return isAllDigits(value) && (len(value) == 1 || value[0] != '0')
}

func isAllDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// CompareVersions compares two parsed versions using semantic version
// precedence. It returns -1 if a < b, 0 if equal, and 1 if a > b.
func CompareVersions(a, b Semver) int {
	if a.Major != b.Major {
		return compareInt(a.Major, b.Major)
	}
	if a.Minor != b.Minor {
		return compareInt(a.Minor, b.Minor)
	}
	if a.Patch != b.Patch {
		return compareInt(a.Patch, b.Patch)
	}
	if len(a.Pre) == 0 && len(b.Pre) == 0 {
		return 0
	}
	if len(a.Pre) == 0 {
		return 1
	}
	if len(b.Pre) == 0 {
		return -1
	}
	n := len(a.Pre)
	if len(b.Pre) < n {
		n = len(b.Pre)
	}
	for i := 0; i < n; i++ {
		if cmp := comparePrereleaseID(a.Pre[i], b.Pre[i]); cmp != 0 {
			return cmp
		}
	}
	return compareInt(len(a.Pre), len(b.Pre))
}

func compareInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func comparePrereleaseID(a, b string) int {
	an, aNum := numericID(a)
	bn, bNum := numericID(b)
	switch {
	case aNum && bNum:
		return compareInt(an, bn)
	case aNum:
		return -1
	case bNum:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

func numericID(value string) (int, bool) {
	if value == "" {
		return 0, false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(value)
	return n, err == nil
}

// DisplayVersion normalizes a parsed version to a v-prefixed string, leaving
// non-semver values such as "dev" unchanged.
func DisplayVersion(value string) string {
	extracted := ExtractVersion(value)
	if _, ok := ParseVersion(extracted); ok {
		if strings.HasPrefix(extracted, "v") || strings.HasPrefix(extracted, "V") {
			return "v" + extracted[1:]
		}
		return "v" + extracted
	}
	if extracted == "" {
		return "dev"
	}
	return extracted
}

// ArchiveVersion strips a leading v from a release tag for GoReleaser asset
// names such as bmark-tui_0.2.0_linux_amd64.tar.gz.
func ArchiveVersion(tag string) string {
	tag = strings.TrimSpace(tag)
	if strings.HasPrefix(tag, "v") || strings.HasPrefix(tag, "V") {
		return tag[1:]
	}
	return tag
}
