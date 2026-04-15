// Package config handles rogare project configuration.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// BuildTarget determines which contracts are active and whether observation
// probes are injected.
type BuildTarget string

const (
	Development BuildTarget = "development"
	Test        BuildTarget = "test"
	CI          BuildTarget = "ci"
	Production  BuildTarget = "production"
)

// Config holds project-level rogare settings, loaded from .rogare.json at the
// project root.
type Config struct {
	// BuildTarget controls contract stripping and probe injection.
	BuildTarget BuildTarget `json:"build_target"`

	// ConfidenceThreshold is the minimum confidence for proposed invariants.
	// Default: 0.99.
	ConfidenceThreshold float64 `json:"confidence_threshold"`

	// LogDir is where observation logs are written.
	// Default: ~/.observe/logs/
	LogDir string `json:"log_dir"`

	// CacheDir is where rewritten source is stored.
	// Default: ~/.cache/rogare/
	CacheDir string `json:"cache_dir"`
}

// DefaultConfig returns a Config with default values.
func DefaultConfig() Config {
	home, _ := os.UserHomeDir()
	return Config{
		BuildTarget:         Development,
		ConfidenceThreshold: 0.99,
		LogDir:              filepath.Join(home, ".observe", "logs"),
		CacheDir:            filepath.Join(home, ".cache", "rogare"),
	}
}

// Load reads .rogare.json from dir, falling back to defaults for missing fields.
// If the file does not exist, the default config is returned.
func Load(dir string) (Config, error) {
	cfg := DefaultConfig()

	path := filepath.Join(dir, ".rogare.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}

	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}

	// Re-apply defaults for zero values.
	if cfg.ConfidenceThreshold == 0 {
		cfg.ConfidenceThreshold = 0.99
	}
	if cfg.LogDir == "" {
		home, _ := os.UserHomeDir()
		cfg.LogDir = filepath.Join(home, ".observe", "logs")
	}
	if cfg.CacheDir == "" {
		home, _ := os.UserHomeDir()
		cfg.CacheDir = filepath.Join(home, ".cache", "rogare")
	}

	return cfg, nil
}
