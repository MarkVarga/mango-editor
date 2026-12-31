// Package update implements pure-Go (CGO_ENABLED=0) release version checking,
// SHA-256 verified self-updating from GitHub Releases, and offline fallback
// release notes for Mango Editor.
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
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultLatestURL is the GitHub Releases API endpoint for Mango Editor.
	DefaultLatestURL = "https://api.github.com/repos/MarkVarga/mango-editor/releases/latest"
	// CheckInterval throttles automatic background update checks.
	CheckInterval = 24 * time.Hour
	// CheckTimeout caps the startup network check so offline launches never lag.
	CheckTimeout = 2500 * time.Millisecond
	// DownloadTimeout caps release archive downloads during self-update.
	DownloadTimeout = 60 * time.Second
)

// Asset describes one downloadable file attached to a GitHub Release.
type Asset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"browser_download_url"`
}

// ReleaseInfo describes the latest published Mango Editor release.
type ReleaseInfo struct {
	TagName string  `json:"tag_name"`
	Name    string  `json:"name"`
	Body    string  `json:"body"`
	HTMLURL string  `json:"html_url"`
	Assets  []Asset `json:"assets"`
}

// LatestAPIURL returns the release check URL, honoring MANGO_UPDATE_URL for tests.
func LatestAPIURL() string {
	if u := strings.TrimSpace(os.Getenv("MANGO_UPDATE_URL")); u != "" {
		return u
	}
	return DefaultLatestURL
}

// CompareSemVer compares two semantic versions (e.g. "v0.14.1" vs "v0.14.2").
// Returns -1 if a < b, 0 if a == b, and +1 if a > b.
func CompareSemVer(a, b string) int {
	pa, preA := parseSemVer(a)
	pb, preB := parseSemVer(b)
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	// A release without prerelease suffix is newer than one with a suffix.
	if preA == preB {
		return 0
	}
	if preA == "" {
		return 1
	}
	if preB == "" {
		return -1
	}
	return strings.Compare(preA, preB)
}

func parseSemVer(v string) ([3]int, string) {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	if idx := strings.IndexByte(v, '+'); idx >= 0 {
		v = v[:idx]
	}
	pre := ""
	if idx := strings.IndexByte(v, '-'); idx >= 0 {
		pre = v[idx+1:]
		v = v[:idx]
	}
	var out [3]int
	parts := strings.Split(v, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		n, _ := strconv.Atoi(parts[i])
		out[i] = n
	}
	return out, pre
}

// IsNewer reports whether candidate is strictly newer than current.
func IsNewer(candidate, current string) bool {
	if strings.TrimSpace(candidate) == "" || strings.TrimSpace(current) == "" {
		return false
	}
	return CompareSemVer(candidate, current) > 0
}

// FetchLatest queries the GitHub Releases API for the newest release.
func FetchLatest(ctx context.Context, apiURL string) (ReleaseInfo, error) {
	if apiURL == "" {
		apiURL = LatestAPIURL()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return ReleaseInfo{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "mango-editor-updater")

	client := &http.Client{Timeout: CheckTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return ReleaseInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ReleaseInfo{}, fmt.Errorf("release check HTTP %d", resp.StatusCode)
	}
	var info ReleaseInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&info); err != nil {
		return ReleaseInfo{}, err
	}
	if strings.TrimSpace(info.TagName) == "" {
		return ReleaseInfo{}, errors.New("empty tag_name in release response")
	}
	return info, nil
}

// ExpectedAssetName returns the GitHub Release archive filename for (version, goos, goarch).
func ExpectedAssetName(version, goos, goarch string) string {
	ext := "tar.gz"
	if goos == "windows" {
		ext = "zip"
	}
	return fmt.Sprintf("mango-%s-%s-%s.%s", version, goos, goarch, ext)
}

// ApplyUpdate downloads the matching archive for runtime.GOOS/GOARCH, verifies
// its SHA-256 against checksums.txt, extracts mg, and atomically replaces
// execPath.
func ApplyUpdate(ctx context.Context, rel ReleaseInfo, execPath string) error {
	return ApplyUpdateForPlatform(ctx, rel, execPath, runtime.GOOS, runtime.GOARCH)
}

// ApplyUpdateForPlatform performs the verified download and atomic swap for
// the given target OS/arch (parameterized for deterministic unit tests).
func ApplyUpdateForPlatform(ctx context.Context, rel ReleaseInfo, execPath, goos, goarch string) error {
	if execPath == "" {
		var err error
		execPath, err = os.Executable()
		if err != nil {
			return fmt.Errorf("locate current executable: %w", err)
		}
	}
	if resolved, err := filepath.EvalSymlinks(execPath); err == nil {
		execPath = resolved
	}

	assetName := ExpectedAssetName(rel.TagName, goos, goarch)
	var archiveURL, checksumsURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case assetName:
			archiveURL = a.DownloadURL
		case "checksums.txt":
			checksumsURL = a.DownloadURL
		}
	}
	if archiveURL == "" {
		return fmt.Errorf("no prebuilt binary %q in release %s (run: go install github.com/MarkVarga/mango-editor/cmd/mg@%s)", assetName, rel.TagName, rel.TagName)
	}

	archiveBytes, err := downloadBytes(ctx, archiveURL, 64<<20)
	if err != nil {
		return fmt.Errorf("download %s: %w", assetName, err)
	}

	if checksumsURL != "" {
		csBytes, err := downloadBytes(ctx, checksumsURL, 1<<20)
		if err != nil {
			return fmt.Errorf("download checksums.txt: %w", err)
		}
		if err := verifyChecksum(assetName, archiveBytes, string(csBytes)); err != nil {
			return err
		}
	}

	binName := "mg"
	if goos == "windows" {
		binName = "mg.exe"
	}
	var binBytes []byte
	if strings.HasSuffix(assetName, ".zip") {
		binBytes, err = extractFromZip(archiveBytes, binName)
	} else {
		binBytes, err = extractFromTarGz(archiveBytes, binName)
	}
	if err != nil {
		return fmt.Errorf("extract %s: %w", binName, err)
	}

	return replaceExecutable(execPath, binBytes, goos)
}

func downloadBytes(ctx context.Context, url string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "mango-editor-updater")
	client := &http.Client{Timeout: DownloadTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}

func verifyChecksum(assetName string, data []byte, checksumsTxt string) error {
	want := ""
	for _, line := range strings.Split(checksumsTxt, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && filepath.Base(fields[1]) == assetName {
			want = strings.ToLower(fields[0])
			break
		}
	}
	if want == "" {
		return fmt.Errorf("checksum for %s not found in checksums.txt", assetName)
	}
	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])
	if got != want {
		return fmt.Errorf("SHA-256 mismatch for %s: got %s, want %s", assetName, got, want)
	}
	return nil
}

func extractFromTarGz(archive []byte, binName string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag == tar.TypeReg && filepath.Base(hdr.Name) == binName {
			return io.ReadAll(io.LimitReader(tr, 64<<20))
		}
	}
	return nil, fmt.Errorf("%s not found in tar.gz archive", binName)
}

func extractFromZip(archive []byte, binName string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if !f.FileInfo().IsDir() && filepath.Base(f.Name) == binName {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, 64<<20))
		}
	}
	return nil, fmt.Errorf("%s not found in zip archive", binName)
}

func replaceExecutable(execPath string, binBytes []byte, goos string) error {
	dir := filepath.Dir(execPath)
	tmp, err := os.CreateTemp(dir, ".mg-update-*")
	if err != nil {
		return fmt.Errorf("write update in %s (check permissions or run go install): %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(binBytes); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return err
	}

	if goos == "windows" {
		oldPath := execPath + ".old"
		_ = os.Remove(oldPath)
		if _, statErr := os.Stat(execPath); statErr == nil {
			if err := os.Rename(execPath, oldPath); err != nil {
				return fmt.Errorf("swap Windows executable: %w", err)
			}
		}
		if err := os.Rename(tmpPath, execPath); err != nil {
			_ = os.Rename(oldPath, execPath)
			return err
		}
		cleanup = false
		return nil
	}

	if err := os.Rename(tmpPath, execPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}
