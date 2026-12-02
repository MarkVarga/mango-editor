package install

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func zipRegistry(t *testing.T, json string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("registry.json")
	w.Write([]byte(json))
	zw.Close()
	return buf.Bytes()
}

const tinyRegistry = `[{"name":"tiny","source":{"id":"pkg:npm/tiny@1.0.0"},"bin":{"tiny":"npm:tiny"}}]`

func TestEmbeddedRegistryHasPackages(t *testing.T) {
	pkgs, err := parseRegistryZip(embeddedRegistry)
	if err != nil || len(pkgs) < 300 {
		t.Fatalf("embedded: %d packages, err %v", len(pkgs), err)
	}
}

func TestRegistryDownloadsAndCaches(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write(zipRegistry(t, tinyRegistry))
	}))
	defer srv.Close()
	dir := t.TempDir()
	for i := 0; i < 2; i++ {
		pkgs, err := LoadRegistry(context.Background(), dir, srv.Client(), srv.URL)
		if err != nil || len(pkgs) != 1 || pkgs[0].Name != "tiny" {
			t.Fatalf("load %d: %v %v", i, pkgs, err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("server hit %d times, want 1 (second load from cache)", hits.Load())
	}
}

func TestRegistryRefreshesStaleCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(zipRegistry(t, tinyRegistry))
	}))
	defer srv.Close()
	dir := t.TempDir()
	cache := filepath.Join(dir, registryCacheName)
	os.WriteFile(cache, zipRegistry(t, `[]`), 0o644)
	old := time.Now().Add(-25 * time.Hour)
	os.Chtimes(cache, old, old)
	pkgs, err := LoadRegistry(context.Background(), dir, srv.Client(), srv.URL)
	if err != nil || len(pkgs) != 1 {
		t.Fatalf("stale cache not refreshed: %v %v", pkgs, err)
	}
}

func TestRegistryFallsBackToEmbedded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer srv.Close()
	pkgs, err := LoadRegistry(context.Background(), t.TempDir(), srv.Client(), srv.URL)
	if err != nil || len(pkgs) < 300 {
		t.Fatalf("fallback: %d packages, err %v", len(pkgs), err)
	}
}

func TestRegistryUsesStaleCacheWhenOffline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer srv.Close()
	dir := t.TempDir()
	cache := filepath.Join(dir, registryCacheName)
	os.WriteFile(cache, zipRegistry(t, tinyRegistry), 0o644)
	old := time.Now().Add(-48 * time.Hour)
	os.Chtimes(cache, old, old)
	pkgs, err := LoadRegistry(context.Background(), dir, srv.Client(), srv.URL)
	if err != nil || len(pkgs) != 1 || !strings.Contains(pkgs[0].Name, "tiny") {
		t.Fatalf("stale cache not used offline: %v %v", pkgs, err)
	}
}
