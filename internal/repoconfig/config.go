// Package repoconfig manages Loom's global (not per-repo) configuration:
// the recent-repos list and app-wide settings such as language. It lives
// outside any repo, in the OS-standard app-config location.
package repoconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var recentWriteMu sync.Mutex

type RecentRepo struct {
	Path     string    `json:"path"`
	OpenedAt time.Time `json:"openedAt"`
}

type Config struct {
	Language string       `json:"language"`
	Recent   []RecentRepo `json:"recent"`
}

func dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Loom"), nil
}

func path() (string, error) {
	d, err := dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "config.json"), nil
}

func Load() (*Config, error) {
	p, err := path()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return &Config{Language: "en"}, nil
	}
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) Save() error {
	d, err := dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	p, err := path()
	if err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if info, statErr := os.Stat(p); statErr == nil {
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(statErr) {
		return statErr
	}
	tmp, err := os.CreateTemp(d, ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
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
	return os.Rename(tmpPath, p)
}

// TouchRecent moves repoPath to the front of the recent list (adding it if
// absent) and persists the config.
func (c *Config) TouchRecent(repoPath string) error {
	return c.touchRecent(repoPath)
}

// TouchRecent loads, updates and atomically saves the recent list under one
// process-wide lock. Other processes may read while this happens; Save writes
// a temporary file and renames it so readers do not observe truncated JSON.
func TouchRecent(repoPath string) error {
	recentWriteMu.Lock()
	defer recentWriteMu.Unlock()
	cfg, err := Load()
	if err != nil {
		return err
	}
	return cfg.touchRecent(repoPath)
}

func (c *Config) touchRecent(repoPath string) error {
	filtered := c.Recent[:0]
	for _, r := range c.Recent {
		if r.Path != repoPath {
			filtered = append(filtered, r)
		}
	}
	c.Recent = append([]RecentRepo{{Path: repoPath, OpenedAt: time.Now()}}, filtered...)
	return c.Save()
}
