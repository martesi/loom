// Package repoconfig manages Loom's global (not per-repo) configuration:
// the recent-repos list and app-wide settings such as language. It lives
// outside any repo, in the OS-standard app-config location.
package repoconfig

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type RecentRepo struct {
	Path     string    `json:"path"`
	OpenedAt time.Time `json:"openedAt"`
}

type Config struct {
	Language string       `json:"language"`
	Recent   []RecentRepo `json:"recent"`
	extra    map[string]json.RawMessage
}

type knownConfigFields struct {
	Language string       `json:"language"`
	Recent   []RecentRepo `json:"recent"`
}

func (c *Config) UnmarshalJSON(data []byte) error {
	var known knownConfigFields
	if err := json.Unmarshal(data, &known); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for name := range fields {
		if strings.EqualFold(name, "language") || strings.EqualFold(name, "recent") {
			delete(fields, name)
		}
	}
	c.Language = known.Language
	c.Recent = known.Recent
	c.extra = fields
	return nil
}

func (c Config) MarshalJSON() ([]byte, error) {
	fields := make(map[string]json.RawMessage, len(c.extra)+2)
	for name, value := range c.extra {
		if strings.EqualFold(name, "language") || strings.EqualFold(name, "recent") {
			continue
		}
		fields[name] = value
	}
	language, err := json.Marshal(c.Language)
	if err != nil {
		return nil, err
	}
	recent, err := json.Marshal(c.Recent)
	if err != nil {
		return nil, err
	}
	fields["language"] = language
	fields["recent"] = recent
	return json.Marshal(fields)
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

func acquireConfigLock() (func() error, error) {
	d, err := dir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(d, 0o755); err != nil {
		return nil, err
	}
	lockFile, err := os.OpenFile(filepath.Join(d, "config.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	unlock, err := lockConfigFile(lockFile)
	if err != nil {
		_ = lockFile.Close()
		return nil, err
	}
	return func() error {
		return errors.Join(unlock(), lockFile.Close())
	}, nil
}

func Load() (*Config, error) {
	release, err := acquireConfigLock()
	if err != nil {
		return nil, err
	}
	cfg, loadErr := loadUnlocked()
	releaseErr := release()
	if loadErr != nil || releaseErr != nil {
		return nil, errors.Join(loadErr, releaseErr)
	}
	return cfg, nil
}

func loadUnlocked() (*Config, error) {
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

// Update reloads the latest config while holding the per-user OS file lock,
// then applies a small in-memory mutation and atomically replaces config.json.
// The callback runs under the lock. It must not call repoconfig, wait for other
// locks, or perform external I/O. Lock order is repository work, then config
// lock; no repository or UI lock may be acquired from the callback.
//
// The lock coordinates cooperating Loom versions on local filesystems. Older
// versions and network/sync filesystems may not honor the same lock semantics.
func Update(mutate func(*Config) error) (result error) {
	if mutate == nil {
		return errors.New("config update callback is nil")
	}
	release, err := acquireConfigLock()
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, release()) }()

	cfg, err := loadUnlocked()
	if err != nil {
		return err
	}
	if err := mutate(cfg); err != nil {
		return err
	}
	return saveUnlocked(cfg)
}

func saveUnlocked(c *Config) error {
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
	return replaceConfigFile(tmpPath, p)
}

// TouchRecent reloads the current config under the cross-process lock, then
// moves repoPath to the front of the recent list without replacing settings.
func TouchRecent(repoPath string) error {
	return Update(func(cfg *Config) error {
		filtered := cfg.Recent[:0]
		for _, repo := range cfg.Recent {
			if repo.Path != repoPath {
				filtered = append(filtered, repo)
			}
		}
		cfg.Recent = append([]RecentRepo{{Path: repoPath, OpenedAt: time.Now()}}, filtered...)
		return nil
	})
}
