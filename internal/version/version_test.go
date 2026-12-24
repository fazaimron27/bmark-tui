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
