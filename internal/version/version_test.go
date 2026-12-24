package version

import "testing"

func TestString(t *testing.T) {
	oldVersion, oldCommit, oldDate := Version, Commit, Date
	t.Cleanup(func() {
		Version, Commit, Date = oldVersion, oldCommit, oldDate
	})

	Version = "v1.2.3"
	Commit = "abc1234"
	Date = "2026-12-24T00:00:00Z"

	want := "bmark-tui v1.2.3 (commit abc1234, built 2026-12-24T00:00:00Z)"
	if got := String(); got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}

func TestFormat(t *testing.T) {
	tests := []struct {
		name    string
		version string
		commit  string
		date    string
		info    buildInfo
		want    string
	}{
		{
			name:    "ldflags metadata",
			version: "v1.2.3",
			commit:  "abc1234",
			date:    "2026-12-24T00:00:00Z",
			want:    "bmark-tui v1.2.3 (commit abc1234, built 2026-12-24T00:00:00Z)",
		},
		{
			name:    "go install tagged module",
			version: "dev",
			commit:  "none",
			date:    "unknown",
			info:    buildInfo{version: "v0.1.0"},
			want:    "bmark-tui v0.1.0",
		},
		{
			name:    "go install pseudo version with vcs metadata",
			version: "dev",
			commit:  "none",
			date:    "unknown",
			info: buildInfo{
				version: "v0.1.1-0.20261224120000-abcdef123456",
				commit:  "abcdef1234567890abcdef1234567890abcdef12",
				date:    "2026-12-24T12:00:00Z",
			},
			want: "bmark-tui v0.1.1-0.20261224120000-abcdef123456 (commit abcdef1, built 2026-12-24T12:00:00Z)",
		},
		{
			name:    "local build with vcs metadata",
			version: "dev",
			commit:  "none",
			date:    "unknown",
			info: buildInfo{
				version: "(devel)",
				commit:  "abcdef1234567890abcdef1234567890abcdef12",
				date:    "2026-12-24T12:00:00Z",
			},
			want: "bmark-tui dev (commit abcdef1, built 2026-12-24T12:00:00Z)",
		},
		{
			name:    "no metadata",
			version: "dev",
			commit:  "none",
			date:    "unknown",
			want:    "bmark-tui dev",
		},
		{
			name:    "ldflags version wins and missing fields use build info",
			version: "v1.2.3",
			commit:  "none",
			date:    "unknown",
			info: buildInfo{
				version: "v9.9.9",
				commit:  "abcdef1234567890",
				date:    "2026-01-01T00:00:00Z",
			},
			want: "bmark-tui v1.2.3 (commit abcdef1, built 2026-01-01T00:00:00Z)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := format(tt.version, tt.commit, tt.date, tt.info); got != tt.want {
				t.Fatalf("format() = %q, want %q", got, tt.want)
			}
		})
	}
}
