// Package store owns the SQLite database, migrations, and link queries.
package store

import (
	"database/sql"
	"fmt"
	"time"
)

const dbTimeLayout = "2006-01-02T15:04:05"

var parseLayouts = []string{
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
}

// FormatTime renders t as a UTC naive ISO-8601 timestamp truncated to seconds,
// matching Ecto's :naive_datetime storage format.
func FormatTime(t time.Time) string {
	return t.UTC().Truncate(time.Second).Format(dbTimeLayout)
}

// ParseTime parses a naive timestamp, accepting optional fractional seconds and
// a space-separated variant. The returned time is normalized to UTC.
func ParseTime(value string) (time.Time, error) {
	for _, layout := range parseLayouts {
		parsed, err := time.ParseInLocation(layout, value, time.UTC)
		if err == nil {
			return parsed.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid timestamp %q", value)
}

func parseNullableTime(value sql.NullString) (*time.Time, error) {
	if !value.Valid || value.String == "" {
		return nil, nil
	}
	parsed, err := ParseTime(value.String)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}
