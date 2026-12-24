package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

type testRelease struct {
	TagName    string
	HTMLURL    string
	Draft      bool
	Prerelease bool
	Assets     []testAsset
}

type testAsset struct {
	Name string
	Data []byte
}

func newReleaseServer(t *testing.T, release testRelease, downloadCalls *int64) *httptest.Server {
	t.Helper()
	files := make(map[string][]byte)
	var assets []assetInfo
	for _, asset := range release.Assets {
		if asset.Data != nil {
			files[asset.Name] = asset.Data
		}
		assets = append(assets, assetInfo{Name: asset.Name})
	}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/"+repoOwner+"/"+repoName+"/releases/latest":
			payload := releaseInfo{
				TagName:    release.TagName,
				HTMLURL:    release.HTMLURL,
				Draft:      release.Draft,
				Prerelease: release.Prerelease,
				Assets:     make([]assetInfo, len(assets)),
			}
			for i, asset := range assets {
				payload.Assets[i] = asset
				payload.Assets[i].BrowserDownloadURL = srv.URL + "/download/" + asset.Name
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(payload)
		case strings.HasPrefix(r.URL.Path, "/download/"):
			if downloadCalls != nil {
				atomic.AddInt64(downloadCalls, 1)
			}
			name := strings.TrimPrefix(r.URL.Path, "/download/")
			data, ok := files[name]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(data)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newTestClient(srv *httptest.Server, goos, goarch, executable string) *Client {
	return &Client{
		HTTPClient: srv.Client(),
		APIBaseURL: srv.URL,
		GOOS:       goos,
		GOARCH:     goarch,
		Executable: executable,
	}
}

func makeTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		hdr := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func checksumFile(name string, data []byte) []byte {
	sum := sha256.Sum256(data)
	return []byte(hex.EncodeToString(sum[:]) + "  " + name + "\n")
}

func writeFakeExecutable(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "bmark-tui")
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertNoUpgradeTemps(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".bmark-tui-upgrade-") {
			t.Fatalf("leftover temp file: %s", entry.Name())
		}
	}
}

func TestCheck(t *testing.T) {
	tests := []struct {
		name            string
		tag             string
		current         string
		wantCurrent     string
		wantLatest      string
		wantAvailable   bool
		wantUpToDate    bool
		wantDevelopment bool
	}{
		{
			name:          "update available from release display version",
			tag:           "v0.3.0",
			current:       "bmark-tui v0.2.0 (commit abc1234, built 2026-12-24T00:00:00Z)",
			wantCurrent:   "v0.2.0",
			wantLatest:    "v0.3.0",
			wantAvailable: true,
		},
		{
			name:         "up to date",
			tag:          "v0.3.0",
			current:      "0.3.0",
			wantCurrent:  "v0.3.0",
			wantLatest:   "v0.3.0",
			wantUpToDate: true,
		},
		{
			name:         "current newer than latest is not a downgrade",
			tag:          "v0.3.0",
			current:      "v0.4.0",
			wantCurrent:  "v0.4.0",
			wantLatest:   "v0.3.0",
			wantUpToDate: true,
		},
		{
			name:            "development build",
			tag:             "v0.3.0",
			current:         "bmark-tui dev (commit abc1234)",
			wantCurrent:     "dev",
			wantLatest:      "v0.3.0",
			wantDevelopment: true,
		},
		{
			name:          "prerelease older than release",
			tag:           "v0.3.0",
			current:       "v0.3.0-rc.1",
			wantCurrent:   "v0.3.0-rc.1",
			wantLatest:    "v0.3.0",
			wantAvailable: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var downloads int64
			srv := newReleaseServer(t, testRelease{
				TagName: tt.tag,
				HTMLURL: "https://github.com/fazaimron27/bmark-tui/releases/tag/" + tt.tag,
			}, &downloads)
			client := newTestClient(srv, "linux", "amd64", "")
			got, err := client.Check(context.Background(), tt.current)
			if err != nil {
				t.Fatalf("Check() error = %v", err)
			}
			if got.Current != tt.wantCurrent || got.Latest != tt.wantLatest {
				t.Fatalf("Check() = %+v, want current=%q latest=%q", got, tt.wantCurrent, tt.wantLatest)
			}
			if got.UpdateAvailable != tt.wantAvailable || got.UpToDate != tt.wantUpToDate || got.Development != tt.wantDevelopment {
				t.Fatalf("Check() flags = %+v, want available=%v upToDate=%v development=%v",
					got, tt.wantAvailable, tt.wantUpToDate, tt.wantDevelopment)
			}
			if got.ReleaseURL == "" {
				t.Fatal("Check() release URL is empty")
			}
			if downloads != 0 {
				t.Fatalf("Check() downloaded %d files, want 0", downloads)
			}
		})
	}
}

func TestCheckErrors(t *testing.T) {
	t.Run("rate limit", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
		}))
		defer srv.Close()
		client := newTestClient(srv, "linux", "amd64", "")
		_, err := client.Check(context.Background(), "v0.2.0")
		if err == nil || !strings.Contains(err.Error(), "rate limit") {
			t.Fatalf("Check() error = %v, want rate limit", err)
		}
	})

	t.Run("no releases", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		}))
		defer srv.Close()
		client := newTestClient(srv, "linux", "amd64", "")
		_, err := client.Check(context.Background(), "v0.2.0")
		if err == nil || !strings.Contains(err.Error(), "no published releases") {
			t.Fatalf("Check() error = %v, want no published releases", err)
		}
	})

	t.Run("http error with message", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"boom"}`))
		}))
		defer srv.Close()
		client := newTestClient(srv, "linux", "amd64", "")
		_, err := client.Check(context.Background(), "v0.2.0")
		if err == nil || !strings.Contains(err.Error(), "HTTP 500: boom") {
			t.Fatalf("Check() error = %v, want HTTP 500: boom", err)
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{`))
		}))
		defer srv.Close()
		client := newTestClient(srv, "linux", "amd64", "")
		_, err := client.Check(context.Background(), "v0.2.0")
		if err == nil || !strings.Contains(err.Error(), "invalid release response") {
			t.Fatalf("Check() error = %v, want invalid release response", err)
		}
	})

	t.Run("draft or prerelease", func(t *testing.T) {
		srv := newReleaseServer(t, testRelease{TagName: "v0.3.0", Prerelease: true}, nil)
		client := newTestClient(srv, "linux", "amd64", "")
		_, err := client.Check(context.Background(), "v0.2.0")
		if err == nil || !strings.Contains(err.Error(), "draft or prerelease") {
			t.Fatalf("Check() error = %v, want draft or prerelease", err)
		}
	})

	t.Run("invalid tag", func(t *testing.T) {
		srv := newReleaseServer(t, testRelease{TagName: "not-a-version"}, nil)
		client := newTestClient(srv, "linux", "amd64", "")
		_, err := client.Check(context.Background(), "v0.2.0")
		if err == nil || !strings.Contains(err.Error(), "invalid version tag") {
			t.Fatalf("Check() error = %v, want invalid version tag", err)
		}
	})
}

func TestUpgradeLinuxTarGz(t *testing.T) {
	const assetName = "bmark-tui_0.3.0_linux_amd64.tar.gz"
	archive := makeTarGz(t, map[string]string{
		"bmark-tui": "#!/bin/sh\necho new\n",
		"README.md": "docs",
	})
	var downloads int64
	srv := newReleaseServer(t, testRelease{
		TagName: "v0.3.0",
		HTMLURL: "https://github.com/fazaimron27/bmark-tui/releases/tag/v0.3.0",
		Assets: []testAsset{
			{Name: "checksums.txt", Data: checksumFile(assetName, archive)},
			{Name: assetName, Data: archive},
		},
	}, &downloads)

	exe := writeFakeExecutable(t, "old binary")
	client := newTestClient(srv, "linux", "amd64", exe)
	var progress []string
	result, err := client.Upgrade(context.Background(), "v0.2.0", func(line string) {
		progress = append(progress, line)
	})
	if err != nil {
		t.Fatalf("Upgrade() error = %v", err)
	}
	if !result.Updated || result.UpToDate || result.Development {
		t.Fatalf("Upgrade() result = %+v", result)
	}
	if result.Current != "v0.2.0" || result.Latest != "v0.3.0" || result.InstallPath != exe || result.RestartRequired {
		t.Fatalf("Upgrade() result = %+v", result)
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "#!/bin/sh\necho new\n" {
		t.Fatalf("replaced binary = %q", got)
	}
	info, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("replaced binary mode = %v, want executable", info.Mode())
	}
	if downloads != 2 {
		t.Fatalf("downloads = %d, want 2 (checksums + archive)", downloads)
	}
	joined := strings.Join(progress, "\n")
	for _, want := range []string{
		"Checking for updates...",
		"Downloading checksums.txt...",
		"Downloading " + assetName + "...",
		"Verifying checksum...",
		"Installing to " + exe + "...",
		"Updated bmark-tui v0.2.0 -> v0.3.0",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("progress missing %q:\n%s", want, joined)
		}
	}
	assertNoUpgradeTemps(t, filepath.Dir(exe))
}

func TestUpgradeWindowsZip(t *testing.T) {
	const assetName = "bmark-tui_0.3.0_windows_amd64.zip"
	archive := makeZip(t, map[string]string{
		"bmark-tui.exe": "new windows binary",
	})
	srv := newReleaseServer(t, testRelease{
		TagName: "v0.3.0",
		Assets: []testAsset{
			{Name: "checksums.txt", Data: checksumFile(assetName, archive)},
			{Name: assetName, Data: archive},
		},
	}, nil)

	exe := writeFakeExecutable(t, "old windows binary")
	client := newTestClient(srv, "windows", "amd64", exe)
	result, err := client.Upgrade(context.Background(), "v0.2.0", nil)
	if err != nil {
		t.Fatalf("Upgrade() error = %v", err)
	}
	if !result.Updated || !result.RestartRequired {
		t.Fatalf("Upgrade() result = %+v, want updated with restart required", result)
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new windows binary" {
		t.Fatalf("replaced binary = %q", got)
	}
	assertNoUpgradeTemps(t, filepath.Dir(exe))
}

func TestUpgradeChecksumMismatchLeavesBinary(t *testing.T) {
	const assetName = "bmark-tui_0.3.0_linux_amd64.tar.gz"
	archive := makeTarGz(t, map[string]string{"bmark-tui": "new binary"})
	badChecksum := []byte(strings.Repeat("0", 64) + "  " + assetName + "\n")
	srv := newReleaseServer(t, testRelease{
		TagName: "v0.3.0",
		Assets: []testAsset{
			{Name: "checksums.txt", Data: badChecksum},
			{Name: assetName, Data: archive},
		},
	}, nil)

	exe := writeFakeExecutable(t, "old binary")
	client := newTestClient(srv, "linux", "amd64", exe)
	_, err := client.Upgrade(context.Background(), "v0.2.0", nil)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("Upgrade() error = %v, want checksum mismatch", err)
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "old binary" {
		t.Fatalf("binary changed after checksum mismatch: %q", got)
	}
	assertNoUpgradeTemps(t, filepath.Dir(exe))
}

func TestUpgradeErrorCases(t *testing.T) {
	const assetName = "bmark-tui_0.3.0_linux_amd64.tar.gz"
	validArchive := makeTarGz(t, map[string]string{"bmark-tui": "new binary"})
	validChecksum := checksumFile(assetName, validArchive)

	tests := []struct {
		name          string
		release       testRelease
		current       string
		wantErr       string
		wantUpToDate  bool
		wantDev       bool
		wantDownloads int64
	}{
		{
			name:          "up to date skips downloads",
			release:       testRelease{TagName: "v0.2.0"},
			current:       "v0.2.0",
			wantUpToDate:  true,
			wantDownloads: 0,
		},
		{
			name:          "development build skips downloads",
			release:       testRelease{TagName: "v0.3.0"},
			current:       "dev",
			wantDev:       true,
			wantDownloads: 0,
		},
		{
			name: "missing archive asset",
			release: testRelease{TagName: "v0.3.0", Assets: []testAsset{
				{Name: "checksums.txt", Data: validChecksum},
			}},
			current: "v0.2.0",
			wantErr: "does not include " + assetName,
		},
		{
			name: "missing checksums asset",
			release: testRelease{TagName: "v0.3.0", Assets: []testAsset{
				{Name: assetName, Data: validArchive},
			}},
			current: "v0.2.0",
			wantErr: "missing checksums.txt",
		},
		{
			name: "checksum entry missing",
			release: testRelease{TagName: "v0.3.0", Assets: []testAsset{
				{Name: "checksums.txt", Data: []byte(strings.Repeat("a", 64) + "  other.tar.gz\n")},
				{Name: assetName, Data: validArchive},
			}},
			current: "v0.2.0",
			wantErr: "checksums.txt does not include " + assetName,
		},
		{
			name: "checksums download failure",
			release: testRelease{TagName: "v0.3.0", Assets: []testAsset{
				{Name: assetName, Data: validArchive},
				{Name: "checksums.txt", Data: nil},
			}},
			current: "v0.2.0",
			wantErr: "failed to download checksums.txt",
		},
		{
			name: "archive download failure",
			release: testRelease{TagName: "v0.3.0", Assets: []testAsset{
				{Name: "checksums.txt", Data: validChecksum},
				{Name: assetName, Data: nil},
			}},
			current: "v0.2.0",
			wantErr: "failed to download " + assetName,
		},
		{
			name: "archive missing binary",
			release: testRelease{TagName: "v0.3.0", Assets: []testAsset{
				{Name: "checksums.txt", Data: checksumFile(assetName, makeTarGz(t, map[string]string{"README.md": "docs"}))},
				{Name: assetName, Data: makeTarGz(t, map[string]string{"README.md": "docs"})},
			}},
			current: "v0.2.0",
			wantErr: "does not contain bmark-tui",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var downloads int64
			srv := newReleaseServer(t, tt.release, &downloads)
			exe := writeFakeExecutable(t, "old binary")
			client := newTestClient(srv, "linux", "amd64", exe)
			result, err := client.Upgrade(context.Background(), tt.current, nil)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Upgrade() error = %v, want contains %q", err, tt.wantErr)
				}
				got, readErr := os.ReadFile(exe)
				if readErr != nil {
					t.Fatal(readErr)
				}
				if string(got) != "old binary" {
					t.Fatalf("binary changed on error: %q", got)
				}
				assertNoUpgradeTemps(t, filepath.Dir(exe))
				return
			}
			if err != nil {
				t.Fatalf("Upgrade() error = %v", err)
			}
			if result.UpToDate != tt.wantUpToDate || result.Development != tt.wantDev || result.Updated {
				t.Fatalf("Upgrade() result = %+v", result)
			}
			if downloads != tt.wantDownloads {
				t.Fatalf("downloads = %d, want %d", downloads, tt.wantDownloads)
			}
			got, readErr := os.ReadFile(exe)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(got) != "old binary" {
				t.Fatalf("binary changed when no update was installed: %q", got)
			}
		})
	}
}

func TestUpgradeCanceledBeforeInstall(t *testing.T) {
	const assetName = "bmark-tui_0.3.0_linux_amd64.tar.gz"
	archive := makeTarGz(t, map[string]string{"bmark-tui": "new binary"})
	srv := newReleaseServer(t, testRelease{
		TagName: "v0.3.0",
		Assets: []testAsset{
			{Name: "checksums.txt", Data: checksumFile(assetName, archive)},
			{Name: assetName, Data: archive},
		},
	}, nil)
	exe := writeFakeExecutable(t, "old binary")
	client := newTestClient(srv, "linux", "amd64", exe)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.Upgrade(ctx, "v0.2.0", nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Upgrade() error = %v, want context.Canceled", err)
	}
	got, readErr := os.ReadFile(exe)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != "old binary" {
		t.Fatalf("binary changed after cancellation: %q", got)
	}
}
