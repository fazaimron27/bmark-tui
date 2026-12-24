// Package version exposes build metadata from -ldflags or Go build info.
package version

import (
	"fmt"
	"runtime/debug"
)

// Build metadata. Release builds override these with:
//
//	-ldflags "-X github.com/fazaimron27/bmark-tui/internal/version.Version=v0.1.0 ..."
//
// When values are left at their defaults, String falls back to the module
// version and VCS metadata embedded by the Go toolchain (for example by
// `go install`).
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

type buildInfo struct {
	version string
	commit  string
	date    string
}

// String returns a human-readable version line.
func String() string {
	return format(Version, Commit, Date, readBuildInfo())
}

func format(version, commit, date string, info buildInfo) string {
	version, commit, date = resolve(version, commit, date, info)
	line := "bmark-tui " + version
	switch {
	case hasCommit(commit) && hasDate(date):
		line += fmt.Sprintf(" (commit %s, built %s)", commit, date)
	case hasCommit(commit):
		line += fmt.Sprintf(" (commit %s)", commit)
	case hasDate(date):
		line += fmt.Sprintf(" (built %s)", date)
	}
	return line
}

func resolve(version, commit, date string, info buildInfo) (string, string, string) {
	if version == "" || version == "dev" {
		if v := usableVersion(info.version); v != "" {
			version = v
		}
	}
	if version == "" {
		version = "dev"
	}
	if !hasCommit(commit) {
		if c := shortCommit(info.commit); c != "" {
			commit = c
		}
	}
	if !hasDate(date) && info.date != "" {
		date = info.date
	}
	return version, commit, date
}

func readBuildInfo() buildInfo {
	info, ok := debug.ReadBuildInfo()
	if !ok || info == nil {
		return buildInfo{}
	}
	result := buildInfo{version: info.Main.Version}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			result.commit = setting.Value
		case "vcs.time":
			result.date = setting.Value
		}
	}
	return result
}

func usableVersion(version string) string {
	if version == "" || version == "(devel)" || version == "dev" {
		return ""
	}
	return version
}

func shortCommit(commit string) string {
	if len(commit) > 7 {
		return commit[:7]
	}
	return commit
}

func hasCommit(commit string) bool {
	return commit != "" && commit != "none" && commit != "unknown"
}

func hasDate(date string) bool {
	return date != "" && date != "unknown" && date != "none"
}
