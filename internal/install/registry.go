// Package install installs language servers from mason-registry recipes
// (https://github.com/mason-org/mason-registry) into Mango's own folder.
package install

import (
	"archive/zip"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// RegistryURL is the latest mason-registry release asset.
const RegistryURL = "https://github.com/mason-org/mason-registry/releases/latest/download/registry.json.zip"

const (
	registryCacheName = "registry.json.zip"
	registryMaxAge    = 24 * time.Hour
	registryTimeout   = 10 * time.Second
)

// embeddedRegistry is a snapshot used when the network and the cache fail.
//
//go:embed registry.json.zip
var embeddedRegistry []byte

// Package is one mason-registry entry (only the fields Mango uses).
type Package struct {
	Name   string            `json:"name"`
	Source Source            `json:"source"`
	Bin    map[string]string `json:"bin"`
}

// Source says where a package comes from: a package URL (purl) such as
// pkg:npm/pyright@1.1.414, plus kind-specific details.
type Source struct {
	ID            string          `json:"id"`
	ExtraPackages []string        `json:"extra_packages"`
	Asset         json.RawMessage `json:"asset"`
}

// LoadRegistry returns the registry: the cached copy if younger than a day,
// else a fresh download (which refreshes the cache), else the stale cache,
// else the embedded snapshot.
func LoadRegistry(ctx context.Context, cacheDir string, client *http.Client, url string) ([]Package, error) {
	cache := filepath.Join(cacheDir, registryCacheName)
	if st, err := os.Stat(cache); err == nil && time.Since(st.ModTime()) < registryMaxAge {
		if data, err := os.ReadFile(cache); err == nil {
			if pkgs, err := parseRegistryZip(data); err == nil {
				return pkgs, nil
			}
		}
	}
	if data, err := download(ctx, client, url); err == nil {
		if pkgs, err := parseRegistryZip(data); err == nil {
			os.MkdirAll(cacheDir, 0o755)
			os.WriteFile(cache, data, 0o644)
			return pkgs, nil
		}
	}
	if data, err := os.ReadFile(cache); err == nil {
		if pkgs, err := parseRegistryZip(data); err == nil {
			return pkgs, nil
		}
	}
	return parseRegistryZip(embeddedRegistry)
}

func download(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, registryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

func parseRegistryZip(data []byte) ([]Package, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if f.Name != "registry.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		var pkgs []Package
		if err := json.NewDecoder(rc).Decode(&pkgs); err != nil {
			return nil, err
		}
		return pkgs, nil
	}
	return nil, fmt.Errorf("registry.json not found in archive")
}

// Find returns the package with the given name.
func Find(pkgs []Package, name string) (Package, bool) {
	for _, p := range pkgs {
		if p.Name == name {
			return p, true
		}
	}
	return Package{}, false
}
