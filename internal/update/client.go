package update

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	repoOwner              = "fazaimron27"
	repoName               = "bmark-tui"
	defaultAPIBaseURL      = "https://api.github.com"
	userAgent              = "bmark-tui-updater"
	maxReleaseBody         = 2 << 20
	maxChecksumsSize       = 1 << 20
	maxArchiveSize         = 256 << 20
	maxDecompressedSize    = 256 << 20
	maxBinarySize          = 256 << 20
	apiRequestTimeout      = 30 * time.Second
	defaultDownloadTimeout = 10 * time.Minute
)

// Service is the update-check and self-upgrade surface shared by the CLI and
// the TUI. Tests inject fakes; production uses Client.
type Service interface {
	Check(ctx context.Context, currentVersion string) (CheckResult, error)
	Upgrade(ctx context.Context, currentVersion string, onProgress func(string)) (Result, error)
}

// CheckResult describes the result of comparing the running build with the
// latest published GitHub release.
type CheckResult struct {
	Current         string
	Latest          string
	UpdateAvailable bool
	UpToDate        bool
	NewerThanLatest bool
	Development     bool
	ReleaseURL      string
	Notes           string

	release releaseInfo
}

// Result describes the outcome of an upgrade attempt.
type Result struct {
	Current         string
	Latest          string
	ReleaseURL      string
	Notes           string
	Development     bool
	UpToDate        bool
	NewerThanLatest bool
	Updated         bool
	InstallPath     string
	// RestartRequired is true on platforms where the running executable cannot
	// be replaced in place (Windows) and a restart is required to run the new
	// binary.
	RestartRequired bool
}

type releaseInfo struct {
	TagName    string      `json:"tag_name"`
	Name       string      `json:"name"`
	HTMLURL    string      `json:"html_url"`
	Body       string      `json:"body"`
	Draft      bool        `json:"draft"`
	Prerelease bool        `json:"prerelease"`
	Assets     []assetInfo `json:"assets"`
}

type assetInfo struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

// Client checks GitHub Releases and replaces the running executable after
// verifying the release checksum. The zero value is usable; NewClient sets
// production defaults.
type Client struct {
	HTTPClient *http.Client
	APIBaseURL string
	GOOS       string
	GOARCH     string
	// Executable overrides the path to replace. Production leaves it empty so
	// os.Executable is used. Tests set it to a temporary file.
	Executable string
}

// NewClient returns a Client configured for the public GitHub release feed
// and the current platform.
func NewClient() *Client {
	return &Client{
		HTTPClient: &http.Client{Timeout: defaultDownloadTimeout},
		APIBaseURL: defaultAPIBaseURL,
		GOOS:       runtime.GOOS,
		GOARCH:     runtime.GOARCH,
	}
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: defaultDownloadTimeout}
}

func (c *Client) apiBaseURL() string {
	if c != nil && strings.TrimSpace(c.APIBaseURL) != "" {
		return strings.TrimRight(c.APIBaseURL, "/")
	}
	return defaultAPIBaseURL
}

func (c *Client) goos() string {
	if c != nil && strings.TrimSpace(c.GOOS) != "" {
		return c.GOOS
	}
	return runtime.GOOS
}

func (c *Client) goarch() string {
	if c != nil && strings.TrimSpace(c.GOARCH) != "" {
		return c.GOARCH
	}
	return runtime.GOARCH
}

// Check fetches the latest published (non-draft, non-prerelease) release and
// compares it with currentVersion. Development builds are reported as such
// and are never considered upgradable, which prevents accidental downgrades.
func (c *Client) Check(ctx context.Context, currentVersion string) (CheckResult, error) {
	rel, err := c.fetchLatestRelease(ctx)
	if err != nil {
		return CheckResult{}, err
	}
	latestRaw := strings.TrimSpace(rel.TagName)
	latest, ok := ParseVersion(latestRaw)
	if !ok {
		return CheckResult{}, fmt.Errorf("latest release has an invalid version tag %q", latestRaw)
	}
	currentRaw := ExtractVersion(currentVersion)
	current, currentOK := ParseVersion(currentRaw)

	result := CheckResult{
		Current:    DisplayVersion(currentRaw),
		Latest:     DisplayVersion(latestRaw),
		ReleaseURL: rel.HTMLURL,
		Notes:      rel.Body,
		release:    rel,
	}
	if !currentOK {
		result.Development = true
		return result, nil
	}
	switch CompareVersions(current, latest) {
	case -1:
		result.UpdateAvailable = true
	case 1:
		result.UpToDate = true
		result.NewerThanLatest = true
	default:
		result.UpToDate = true
	}
	return result, nil
}

// Upgrade checks for a newer release, downloads its archive and checksum,
// verifies the SHA-256 digest, and atomically replaces the running executable.
// It never downgrades or replaces the binary when verification fails.
func (c *Client) Upgrade(ctx context.Context, currentVersion string, onProgress func(string)) (Result, error) {
	progress := func(line string) {
		if onProgress != nil {
			onProgress(line)
		}
	}

	progress("Checking for updates...")
	check, err := c.Check(ctx, currentVersion)
	if err != nil {
		return Result{}, err
	}
	result := Result{
		Current:         check.Current,
		Latest:          check.Latest,
		ReleaseURL:      check.ReleaseURL,
		Notes:           check.Notes,
		Development:     check.Development,
		NewerThanLatest: check.NewerThanLatest,
	}
	if check.Development {
		return result, nil
	}
	if !check.UpdateAvailable {
		result.UpToDate = true
		return result, nil
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	goos, goarch := c.goos(), c.goarch()
	assetName := archiveAssetName(check.release.TagName, goos, goarch)
	asset, ok := findAsset(check.release.Assets, assetName)
	if !ok {
		return result, fmt.Errorf("release %s does not include %s for %s/%s", check.Latest, assetName, goos, goarch)
	}
	checksums, ok := findAsset(check.release.Assets, "checksums.txt")
	if !ok {
		return result, fmt.Errorf("release %s is missing checksums.txt", check.Latest)
	}

	progress("Downloading checksums.txt...")
	checksumBody, err := c.downloadBytes(ctx, checksums.BrowserDownloadURL, maxChecksumsSize)
	if err != nil {
		return result, fmt.Errorf("failed to download checksums.txt: %w", err)
	}
	expectedHash, ok := parseChecksums(bytes.NewReader(checksumBody), assetName)
	if !ok {
		return result, fmt.Errorf("checksums.txt does not include %s", assetName)
	}

	progress("Downloading " + assetName + "...")
	archivePath, actualHash, err := c.downloadArchive(ctx, asset.BrowserDownloadURL)
	if err != nil {
		return result, fmt.Errorf("failed to download %s: %w", assetName, err)
	}
	defer func() { _ = os.Remove(archivePath) }()

	progress("Verifying checksum...")
	if !strings.EqualFold(actualHash, expectedHash) {
		return result, fmt.Errorf("checksum mismatch for %s", assetName)
	}
	exePath, err := c.executablePath()
	if err != nil {
		return result, fmt.Errorf("could not locate current executable: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	progress("Installing to " + exePath + "...")
	if err := installArchiveBinaryForGOOS(ctx, goos, exePath, archivePath, assetName); err != nil {
		return result, err
	}

	result.Updated = true
	result.InstallPath = exePath
	result.RestartRequired = goos == "windows"
	progress("Updated bmark-tui " + check.Current + " -> " + check.Latest)
	return result, nil
}

func (c *Client) fetchLatestRelease(ctx context.Context) (releaseInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, apiRequestTimeout)
	defer cancel()

	endpoint := c.apiBaseURL() + "/repos/" + repoOwner + "/" + repoName + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return releaseInfo{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return releaseInfo{}, fmt.Errorf("could not reach GitHub: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return releaseInfo{}, githubAPIError(resp, body)
	}

	var rel releaseInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReleaseBody)).Decode(&rel); err != nil {
		return releaseInfo{}, fmt.Errorf("invalid release response: %w", err)
	}
	if rel.Draft || rel.Prerelease {
		return releaseInfo{}, errors.New("latest release is a draft or prerelease")
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return releaseInfo{}, errors.New("latest release is missing a tag name")
	}
	return rel, nil
}

func githubAPIError(resp *http.Response, body []byte) error {
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		if resp.StatusCode == http.StatusTooManyRequests || resp.Header.Get("X-RateLimit-Remaining") == "0" {
			return errors.New("GitHub API rate limit exceeded; try again later")
		}
	}
	var payload struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &payload) == nil && strings.TrimSpace(payload.Message) != "" {
		if resp.StatusCode == http.StatusNotFound {
			return errors.New("no published releases found")
		}
		return fmt.Errorf("GitHub API returned HTTP %d: %s", resp.StatusCode, payload.Message)
	}
	if resp.StatusCode == http.StatusNotFound {
		return errors.New("no published releases found")
	}
	return fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
}

func (c *Client) get(ctx context.Context, rawURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func (c *Client) downloadBytes(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	resp, err := c.get(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	var buf bytes.Buffer
	n, err := io.Copy(&buf, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if n > limit {
		return nil, fmt.Errorf("download exceeds %d bytes", limit)
	}
	return buf.Bytes(), nil
}

func (c *Client) downloadArchive(ctx context.Context, rawURL string) (string, string, error) {
	resp, err := c.get(ctx, rawURL)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = resp.Body.Close() }()

	f, err := os.CreateTemp("", "bmark-tui-upgrade-*.archive")
	if err != nil {
		return "", "", err
	}
	tmpPath := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxArchiveSize+1))
	if err != nil {
		_ = f.Close()
		return "", "", err
	}
	if n > maxArchiveSize {
		_ = f.Close()
		return "", "", fmt.Errorf("download exceeds %d bytes", maxArchiveSize)
	}
	if err := f.Close(); err != nil {
		return "", "", err
	}
	cleanup = false
	return tmpPath, hex.EncodeToString(h.Sum(nil)), nil
}

func archiveAssetName(tag, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("bmark-tui_%s_%s_%s%s", ArchiveVersion(tag), goos, goarch, ext)
}

func findAsset(assets []assetInfo, name string) (assetInfo, bool) {
	for _, asset := range assets {
		if asset.Name == name {
			return asset, true
		}
	}
	return assetInfo{}, false
}

func parseChecksums(r io.Reader, assetName string) (string, bool) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name != assetName {
			continue
		}
		hash := strings.ToLower(fields[0])
		if len(hash) != sha256.Size*2 {
			return "", false
		}
		if _, err := hex.DecodeString(hash); err != nil {
			return "", false
		}
		return hash, true
	}
	return "", false
}

func (c *Client) executablePath() (string, error) {
	if c != nil && strings.TrimSpace(c.Executable) != "" {
		return c.Executable, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}

func installArchiveBinary(executable, archivePath, assetName string) error {
	return installArchiveBinaryForGOOS(context.Background(), runtime.GOOS, executable, archivePath, assetName)
}

func installArchiveBinaryForGOOS(ctx context.Context, goos, executable, archivePath, assetName string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Dir(executable)
	tmp, err := os.CreateTemp(dir, ".bmark-tui-upgrade-*")
	if err != nil {
		if os.IsPermission(err) {
			return fmt.Errorf("cannot write to %s: permission denied; install location may be read-only or managed by a package manager", dir)
		}
		return fmt.Errorf("cannot create temporary file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	if err := ctx.Err(); err != nil {
		return err
	}
	if err := extractBinary(archivePath, assetName, tmp); err != nil {
		return fmt.Errorf("failed to extract %s: %w", assetName, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("failed to sync new binary: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed to close new binary: %w", err)
	}
	if goos != "windows" {
		if err := os.Chmod(tmpName, 0o755); err != nil {
			return fmt.Errorf("failed to set executable permissions: %w", err)
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if goos == "windows" {
		// Files left behind by earlier upgrades may still be removable now if
		// the previous process has exited (or may remain locked by a running
		// image; failure here is harmless).
		cleanupStaleWindowsBackups(executable)
		backup := fmt.Sprintf("%s.old.%d", executable, time.Now().UnixNano())
		_ = os.Remove(backup)
		if err := os.Rename(executable, backup); err != nil {
			return fmt.Errorf("cannot replace %s: %w", executable, err)
		}
		if err := os.Rename(tmpName, executable); err != nil {
			_ = os.Rename(backup, executable)
			return fmt.Errorf("cannot replace %s: %w", executable, err)
		}
		_ = os.Remove(backup)
	} else {
		if err := os.Rename(tmpName, executable); err != nil {
			if os.IsPermission(err) {
				return fmt.Errorf("cannot replace %s: permission denied; install location may be read-only or managed by a package manager", executable)
			}
			return fmt.Errorf("cannot replace %s: %w", executable, err)
		}
	}
	cleanup = false
	return nil
}

// cleanupStaleWindowsBackups removes leftover .old.<nano> files from earlier
// Windows upgrades. Removal failures (for example a still-running old image
// holding a handle) are ignored and retried on the next upgrade.
func cleanupStaleWindowsBackups(executable string) {
	dir := filepath.Dir(executable)
	prefix := filepath.Base(executable) + ".old."
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, entry.Name()))
	}
}

func extractBinary(archivePath, assetName string, dst io.Writer) error {
	return extractBinaryWithLimit(archivePath, assetName, dst, maxDecompressedSize)
}

func extractBinaryWithLimit(archivePath, assetName string, dst io.Writer, maxDecompressed int64) error {
	isZip := strings.HasSuffix(strings.ToLower(assetName), ".zip")
	binaryName := "bmark-tui"
	if isZip {
		binaryName = "bmark-tui.exe"
	}
	if isZip {
		zr, err := zip.OpenReader(archivePath)
		if err != nil {
			return err
		}
		defer func() { _ = zr.Close() }()
		for _, f := range zr.File {
			if f.FileInfo().IsDir() || !f.Mode().IsRegular() {
				continue
			}
			if path.Base(strings.ReplaceAll(f.Name, "\\", "/")) != binaryName {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return err
			}
			n, copyErr := copyLimited(dst, rc, maxBinarySize)
			_ = rc.Close()
			if copyErr != nil {
				return copyErr
			}
			if n == 0 {
				return errors.New("binary is empty")
			}
			return nil
		}
		return fmt.Errorf("archive does not contain %s", binaryName)
	}

	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(&cappedReader{r: gz, remaining: maxDecompressed, limit: maxDecompressed})
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if path.Base(strings.ReplaceAll(hdr.Name, "\\", "/")) != binaryName {
			continue
		}
		n, err := copyLimited(dst, tr, maxBinarySize)
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("binary is empty")
		}
		return nil
	}
	return fmt.Errorf("archive does not contain %s", binaryName)
}

type cappedReader struct {
	r         io.Reader
	remaining int64
	limit     int64
}

func (c *cappedReader) Read(p []byte) (int, error) {
	if c.remaining <= 0 {
		var probe [1]byte
		n, err := c.r.Read(probe[:])
		if n > 0 {
			return 0, fmt.Errorf("archive exceeds %d bytes when decompressed", c.limit)
		}
		return 0, err
	}
	if int64(len(p)) > c.remaining {
		p = p[:c.remaining]
	}
	n, err := c.r.Read(p)
	c.remaining -= int64(n)
	return n, err
}

func copyLimited(dst io.Writer, src io.Reader, limit int64) (int64, error) {
	n, err := io.Copy(dst, io.LimitReader(src, limit+1))
	if err != nil {
		return n, err
	}
	if n > limit {
		return n, fmt.Errorf("binary exceeds %d bytes", limit)
	}
	return n, nil
}
