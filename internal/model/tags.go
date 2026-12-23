package model

import "strings"

// Split splits a comma-delimited tag string into trimmed, non-empty tags.
// A blank string yields an empty slice.
func Split(value string) []string {
	tags := make([]string, 0)
	for _, part := range strings.Split(value, ",") {
		tag := strings.TrimSpace(part)
		if tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}

// Normalize canonicalizes a tag string by splitting, lowercasing, deduplicating
// while preserving first-occurrence order, and rejoining with commas.
func Normalize(value string) string {
	tags := Split(value)
	seen := make(map[string]struct{}, len(tags))
	normalized := make([]string, 0, len(tags))
	for _, tag := range tags {
		lower := strings.ToLower(tag)
		if _, ok := seen[lower]; ok {
			continue
		}
		seen[lower] = struct{}{}
		normalized = append(normalized, lower)
	}
	return strings.Join(normalized, ",")
}

// NormalizePtr normalizes an optional tag value, preserving nil as "no change".
func NormalizePtr(value *string) *string {
	if value == nil {
		return nil
	}
	normalized := Normalize(*value)
	return &normalized
}

// Valid reports whether tag matches the allowed charset
// ^[a-z0-9][a-z0-9_-]*$ case-insensitively.
func Valid(tag string) bool {
	if tag == "" {
		return false
	}
	for i := 0; i < len(tag); i++ {
		c := tag[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if i == 0 {
			if !isAlnum {
				return false
			}
			continue
		}
		if !isAlnum && c != '_' && c != '-' {
			return false
		}
	}
	return true
}
