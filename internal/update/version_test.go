package update

import "testing"

func TestParseVersion(t *testing.T) {
	tests := []struct {
		input string
		ok    bool
		want  Semver
	}{
		{"v0.2.0", true, Semver{Major: 0, Minor: 2, Patch: 0}},
		{"0.2.0", true, Semver{Major: 0, Minor: 2, Patch: 0}},
		{"V1.2.3+build.7", true, Semver{Major: 1, Minor: 2, Patch: 3}},
		{"v0.3.0-rc.1", true, Semver{Major: 0, Minor: 3, Patch: 0, Pre: []string{"rc", "1"}}},
		{"v0.1.1-0.20261224120000-abcdef123456", true, Semver{Major: 0, Minor: 1, Patch: 1, Pre: []string{"0", "20261224120000-abcdef123456"}}},
		{"dev", false, Semver{}},
		{"v1.2", false, Semver{}},
		{"v1.2.3-", false, Semver{}},
		{"v1.2.3-rc..1", false, Semver{}},
		{"v1.2.x", false, Semver{}},
		{"v01.2.3", false, Semver{}},
		{"v1.02.3", false, Semver{}},
		{"v1.2.03", false, Semver{}},
		{"v1.2.3-01", false, Semver{}},
		{"v1.2.3-rc.01", false, Semver{}},
		{"v1.2.3-", false, Semver{}},
		{"v1.2.3+", false, Semver{}},
		{"v1.2.3+bad_meta", false, Semver{}},
		{"v1.2.3-01a", true, Semver{Major: 1, Minor: 2, Patch: 3, Pre: []string{"01a"}}},
		{"v1.2.3+001", true, Semver{Major: 1, Minor: 2, Patch: 3}},
		{"v1.2.3-alpha-1.0", true, Semver{Major: 1, Minor: 2, Patch: 3, Pre: []string{"alpha-1", "0"}}},
		{"", false, Semver{}},
	}
	for _, tt := range tests {
		got, ok := ParseVersion(tt.input)
		if ok != tt.ok {
			t.Errorf("ParseVersion(%q) ok = %v, want %v", tt.input, ok, tt.ok)
			continue
		}
		if !ok {
			continue
		}
		if got.Major != tt.want.Major || got.Minor != tt.want.Minor || got.Patch != tt.want.Patch || len(got.Pre) != len(tt.want.Pre) {
			t.Errorf("ParseVersion(%q) = %+v, want %+v", tt.input, got, tt.want)
			continue
		}
		for i := range got.Pre {
			if got.Pre[i] != tt.want.Pre[i] {
				t.Errorf("ParseVersion(%q) pre = %v, want %v", tt.input, got.Pre, tt.want.Pre)
			}
		}
	}
}

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"v0.2.0", "v0.3.0", -1},
		{"v0.3.0", "v0.2.0", 1},
		{"v0.2.0", "v0.2.0", 0},
		{"v0.2.0", "0.2.0", 0},
		{"v0.3.0-rc.1", "v0.3.0", -1},
		{"v0.3.0", "v0.3.0-rc.1", 1},
		{"v0.3.0-rc.1", "v0.3.0-rc.2", -1},
		{"v0.3.0-rc.2", "v0.3.0-rc.10", -1},
		{"v0.3.0-1", "v0.3.0-alpha", -1},
		{"v0.3.0-alpha", "v0.3.0-alpha.1", -1},
		{"v1.0.0", "v0.9.9", 1},
	}
	for _, tt := range tests {
		a, ok := ParseVersion(tt.a)
		if !ok {
			t.Fatalf("ParseVersion(%q) failed", tt.a)
		}
		b, ok := ParseVersion(tt.b)
		if !ok {
			t.Fatalf("ParseVersion(%q) failed", tt.b)
		}
		if got := CompareVersions(a, b); got != tt.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestExtractAndDisplayVersion(t *testing.T) {
	tests := []struct {
		input   string
		extract string
		display string
	}{
		{"v0.2.0", "v0.2.0", "v0.2.0"},
		{"0.2.0", "0.2.0", "v0.2.0"},
		{"bmark-tui v0.2.0 (commit abc1234, built 2026-12-24T00:00:00Z)", "v0.2.0", "v0.2.0"},
		{"bmark-tui 0.2.0", "0.2.0", "v0.2.0"},
		{"bmark-tui dev (commit abc1234)", "dev", "dev"},
		{"bmark-tui", "dev", "dev"},
		{"", "", "dev"},
	}
	for _, tt := range tests {
		if got := ExtractVersion(tt.input); got != tt.extract {
			t.Errorf("ExtractVersion(%q) = %q, want %q", tt.input, got, tt.extract)
		}
		if got := DisplayVersion(tt.input); got != tt.display {
			t.Errorf("DisplayVersion(%q) = %q, want %q", tt.input, got, tt.display)
		}
	}
	if got := ArchiveVersion("v0.2.0"); got != "0.2.0" {
		t.Fatalf("ArchiveVersion(v0.2.0) = %q", got)
	}
	if got := ArchiveVersion("0.2.0"); got != "0.2.0" {
		t.Fatalf("ArchiveVersion(0.2.0) = %q", got)
	}
}
