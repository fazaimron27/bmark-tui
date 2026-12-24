// Package model contains the domain types and validation rules for bmark-tui.
//
// Compatibility invariants: tags are stored as a single comma-delimited string,
// timestamps are naive UTC values truncated to seconds, and soft-deleted rows
// carry a non-nil DeletedAt.
package model

import "time"

// Link mirrors the local SQLite links table.
type Link struct {
	ID          int64
	ShortAlias  string
	OriginalURL string
	Tags        string
	VisitCount  int
	InsertedAt  time.Time
	UpdatedAt   time.Time
	DeletedAt   *time.Time
}

// TagsList returns the link's tags as a slice for display and JSON output.
func (l Link) TagsList() []string {
	return Split(l.Tags)
}
