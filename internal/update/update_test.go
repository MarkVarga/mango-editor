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
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareSemVerAndIsNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v0.14.1", "v0.14.2", -1},
		{"v0.14.2", "v0.14.1", 1},
		{"v0.14.2", "0.14.2", 0},
		{"v0.14.9", "v0.15.0", -1},
		{"v1.0.0-rc1", "v1.0.0", -1},
		{"v1.0.0", "v1.0.0-rc1", 1},
	}
	for _, tc := range cases {
		if got := CompareSemVer(tc.a, tc.b); got != tc.want {
			t.Fatalf("CompareSemVer(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
	if !IsNewer("v0.14.2", "v0.14.1") || IsNewer("v0.14.1", "v0.14.1") || IsNewer("v0.14.0", "v0.14.1") {
		t.Fatal("unexpected IsNewer results")
	}
}

func makeTarGz(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{
		Name:     name,
		Mode:     0o755,
		Size:     int64(len(data)),
		Typeflag: tar.TypeReg,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeZip(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256Hex(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func TestFetchLatestAndApplyUpdateTarGzZipAndChecksumGuard(t *testing.T) {
	newBinUnix := []byte("#!/bin/sh\necho new-unix-v0.14.2\n")
	newBinWin := []byte("MZ-new-win-v0.14.2")
	unixArchive := makeTarGz(t, "mango-v0.14.2-linux-amd64/mg", newBinUnix)
	winArchive := makeZip(t, "mango-v0.14.2-windows-amd64/mg.exe", newBinWin)

	checksums := fmt.Sprintf("%s  mango-v0.14.2-linux-amd64.tar.gz\n%s  mango-v0.14.2-windows-amd64.zip\n",
		sha256Hex(unixArchive), sha256Hex(winArchive))
	badChecksums := "0000000000000000000000000000000000000000000000000000000000000000  mango-v0.14.2-linux-amd64.tar.gz\n"

	useBadCS := false
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			_ = json.NewEncoder(w).Encode(ReleaseInfo{
				TagName: "v0.14.2",
				Name:    "Mango Editor v0.14.2",
				Body:    "## Highlights\n- Self-updater & release notes modal!",
				Assets: []Asset{
					{Name: "mango-v0.14.2-linux-amd64.tar.gz", DownloadURL: srv.URL + "/unix.tar.gz"},
					{Name: "mango-v0.14.2-windows-amd64.zip", DownloadURL: srv.URL + "/win.zip"},
					{Name: "checksums.txt", DownloadURL: srv.URL + "/checksums.txt"},
				},
			})
		case "/unix.tar.gz":
			_, _ = w.Write(unixArchive)
		case "/win.zip":
			_, _ = w.Write(winArchive)
		case "/checksums.txt":
			if useBadCS {
				_, _ = w.Write([]byte(badChecksums))
			} else {
				_, _ = w.Write([]byte(checksums))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	rel, err := FetchLatest(context.Background(), srv.URL+"/latest")
	if err != nil {
		t.Fatalf("FetchLatest: %v", err)
	}
	if rel.TagName != "v0.14.2" || !strings.Contains(rel.Body, "Self-updater") {
		t.Fatalf("unexpected release: %+v", rel)
	}

	// 1) Unix tar.gz update succeeds and atomically replaces executable.
	dir := t.TempDir()
	unixExe := filepath.Join(dir, "mg")
	if err := os.WriteFile(unixExe, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ApplyUpdateForPlatform(context.Background(), rel, unixExe, "linux", "amd64"); err != nil {
		t.Fatalf("ApplyUpdateForPlatform(unix): %v", err)
	}
	got, _ := os.ReadFile(unixExe)
	if !bytes.Equal(got, newBinUnix) {
		t.Fatalf("unix binary = %q, want %q", got, newBinUnix)
	}

	// 2) Windows zip update swaps via .old cleanly.
	winExe := filepath.Join(dir, "mg.exe")
	if err := os.WriteFile(winExe, []byte("old-win"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ApplyUpdateForPlatform(context.Background(), rel, winExe, "windows", "amd64"); err != nil {
		t.Fatalf("ApplyUpdateForPlatform(windows): %v", err)
	}
	gotWin, _ := os.ReadFile(winExe)
	if !bytes.Equal(gotWin, newBinWin) {
		t.Fatalf("win binary = %q, want %q", gotWin, newBinWin)
	}

	// 3) Checksum mismatch MUST reject the update and leave executable untouched!
	useBadCS = true
	if err := os.WriteFile(unixExe, []byte("safe-original"), 0o755); err != nil {
		t.Fatal(err)
	}
	err = ApplyUpdateForPlatform(context.Background(), rel, unixExe, "linux", "amd64")
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected SHA-256 mismatch error, got %v", err)
	}
	stillOrig, _ := os.ReadFile(unixExe)
	if string(stillOrig) != "safe-original" {
		t.Fatalf("executable modified despite checksum mismatch: %q", stillOrig)
	}
}
