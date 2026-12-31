package ui

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/config"
	updater "github.com/MarkVarga/mango-editor/internal/update"
)

func TestUpdatePromptSelfUpdateAndPostUpdateReleaseNotes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("tar.gz archive test runs on Unix")
	}
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	// Build a valid tar.gz archive for runtime.GOOS/runtime.GOARCH.
	assetName := updater.ExpectedAssetName("v0.14.3", runtime.GOOS, runtime.GOARCH)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	payload := []byte("#!/bin/sh\necho v0.14.3\n")
	_ = tw.WriteHeader(&tar.Header{Name: "mango-v0.14.3/mg", Mode: 0o755, Size: int64(len(payload)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(payload)
	_ = tw.Close()
	_ = gz.Close()
	archive := buf.Bytes()
	sum := sha256.Sum256(archive)
	checksums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), assetName)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			_ = json.NewEncoder(w).Encode(updater.ReleaseInfo{
				TagName: "v0.14.3",
				Name:    "Mango Editor v0.14.3",
				Body:    "## Highlights\n- Awesome new patch feature!\n- Fixed tricky bug.",
				Assets: []updater.Asset{
					{Name: assetName, DownloadURL: srv.URL + "/archive"},
					{Name: "checksums.txt", DownloadURL: srv.URL + "/checksums.txt"},
				},
			})
		case "/archive":
			_, _ = w.Write(archive)
		case "/checksums.txt":
			_, _ = w.Write([]byte(checksums))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("MANGO_UPDATE_URL", srv.URL+"/latest")

	// 1) Launch v0.14.2 with recordState=true: first launch initializes LastSeenVersion silently (no notes modal).
	m, dir := newTestModel(t, map[string]string{"main.go": "package main\n"})
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)
	m.recordState = true
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 26})
	m = openFile(t, m, dir, "main.go")
	m.SetVersion("v0.14.2")
	if m.notesModal != nil {
		t.Fatal("first launch should record LastSeenVersion silently without opening release notes")
	}

	// 2) Run startup update check command -> opens Update Available modal!
	checkCmd := m.startupUpdateCheckCmd()
	if checkCmd == nil {
		t.Fatal("expected non-nil startupUpdateCheckCmd")
	}
	m = update(t, m, checkCmd())
	if m.updateModal == nil || m.updateModal.state != updatePrompt || m.updateModal.rel.TagName != "v0.14.3" {
		t.Fatalf("expected update prompt modal for v0.14.3, got %+v", m.updateModal)
	}
	v := viewText(m)
	if !strings.Contains(v, "Update Available") || !strings.Contains(v, "v0.14.3") {
		t.Fatalf("expected Update Available modal in view:\n%s", v)
	}

	// 3) Press 'u' to apply the update to a temp executable!
	fakeExe := filepath.Join(t.TempDir(), "mg")
	if err := os.WriteFile(fakeExe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	m.updateExecPath = fakeExe
	next, applyCmd := m.Update(key("u"))
	m = next.(Model)
	if m.updateModal == nil || m.updateModal.state != updateApplying {
		t.Fatalf("expected updateApplying state, got %+v", m.updateModal)
	}
	if applyCmd == nil {
		t.Fatal("expected applyCmd on pressing 'u'")
	}
	m = update(t, m, applyCmd())
	if m.updateModal == nil || m.updateModal.state != updateDone {
		t.Fatalf("expected updateDone state after apply, got %+v", m.updateModal)
	}
	gotBin, _ := os.ReadFile(fakeExe)
	if !bytes.Equal(gotBin, payload) {
		t.Fatalf("fake executable not updated: %q", gotBin)
	}

	// 4) Simulate restarting Mango on the newly installed v0.14.3:
	// SetVersion("v0.14.3") detects upgrade (v0.14.2 -> v0.14.3) and opens "What's New" modal with the release notes!
	m2, _ := newTestModel(t, map[string]string{"main.go": "package main\n"})
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)
	m2.recordState = true
	m2 = update(t, m2, tea.WindowSizeMsg{Width: 100, Height: 26})
	m2.SetVersion("v0.14.3")
	if m2.notesModal == nil {
		t.Fatal("expected post-update What's New release notes modal on first launch after upgrade")
	}
	nv := viewText(m2)
	if !strings.Contains(nv, "What's New in Mango Editor v0.14.3") || !strings.Contains(nv, "Awesome new patch feature!") {
		t.Fatalf("expected release notes content rendered in modal:\n%s", nv)
	}
	// Esc closes release notes modal; next launch on v0.14.3 does NOT show it again!
	m2 = press(t, m2, "esc")
	if m2.notesModal != nil {
		t.Fatal("expected Esc to close release notes modal")
	}
	m3, _ := newTestModel(t, map[string]string{"main.go": "package main\n"})
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)
	m3.recordState = true
	m3.SetVersion("v0.14.3")
	if m3.notesModal != nil {
		t.Fatal("release notes modal must only auto-open once per upgraded version")
	}
	// Verify state.json persisted LastSeenVersion = v0.14.3.
	st, err := config.LoadState()
	if err != nil || st.LastSeenVersion != "v0.14.3" {
		t.Fatalf("expected LastSeenVersion=v0.14.3, got %+v err=%v", st, err)
	}
}
