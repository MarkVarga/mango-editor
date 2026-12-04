// Package config loads and persists Mango Editor user settings and MRU state
// under os.UserConfigDir()/mango (overridable via MANGO_CONFIG_DIR).
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

const (
	configFileName = "config.json"
	stateFileName  = "state.json"
)

// Config holds user-configurable editor settings.
type Config struct {
	Theme        string `json:"theme,omitempty"`
	TabWidth     int    `json:"tabWidth"`
	FormatOnSave bool   `json:"formatOnSave"`
}

// Default returns the built-in default configuration.
func Default() Config {
	return Config{
		Theme:        "mango-midnight-dusk",
		TabWidth:     4,
		FormatOnSave: false,
	}
}

// Dir returns the directory where Mango stores config.json and state.json.
// MANGO_CONFIG_DIR overrides the OS default (useful for tests and portable setups).
func Dir() (string, error) {
	if override := os.Getenv("MANGO_CONFIG_DIR"); override != "" {
		return override, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "mango"), nil
}

// Load reads config.json from Dir(), returning Default() if it does not exist.
func Load() (Config, error) {
	dir, err := Dir()
	if err != nil {
		return Default(), err
	}
	return LoadFrom(dir)
}

// LoadFrom reads config.json from dir, overlaying onto Default().
func LoadFrom(dir string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(filepath.Join(dir, configFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default(), err
	}
	cfg.normalize()
	return cfg, nil
}

func (c *Config) normalize() {
	if c.Theme == "" {
		c.Theme = Default().Theme
	}
	if c.TabWidth <= 0 {
		c.TabWidth = 4
	} else if c.TabWidth > 16 {
		c.TabWidth = 16
	}
}

// Save writes cfg atomically to Dir()/config.json.
func Save(cfg Config) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	return SaveTo(dir, cfg)
}

// SaveTo writes cfg atomically to dir/config.json.
func SaveTo(dir string, cfg Config) error {
	cfg.normalize()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(filepath.Join(dir, configFileName), data)
}

// writeFileAtomic creates dir if needed and writes data via a temp file in the
// same directory + sync + rename so concurrent instances never see partial JSON.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mango-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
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
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
