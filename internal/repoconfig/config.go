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
	extra    map[string]json.RawMessage
}

type knownRecentRepoFields struct {
	Path     string    `json:"path"`
	OpenedAt time.Time `json:"openedAt"`
}

func (r *RecentRepo) UnmarshalJSON(data []byte) error {
	var known knownRecentRepoFields
	if err := json.Unmarshal(data, &known); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for name := range fields {
		if strings.EqualFold(name, "path") || strings.EqualFold(name, "openedAt") {
			delete(fields, name)
		}
	}
	r.Path = known.Path
	r.OpenedAt = known.OpenedAt
	r.extra = fields
	return nil
}

func (r RecentRepo) MarshalJSON() ([]byte, error) {
	fields := make(map[string]json.RawMessage, len(r.extra)+2)
	for name, value := range r.extra {
		if strings.EqualFold(name, "path") || strings.EqualFold(name, "openedAt") {
			continue
		}
		fields[name] = value
	}
	pathJSON, err := json.Marshal(r.Path)
	if err != nil {
		return nil, err
	}
	openedAtJSON, err := json.Marshal(r.OpenedAt)
	if err != nil {
		return nil, err
	}
	fields["path"] = pathJSON
	fields["openedAt"] = openedAtJSON
	return json.Marshal(fields)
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

func rejectConfigSymlink(filename string) error {
	info, err := os.Lstat(filename)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return errors.New("Loom config path must not be a symbolic link")
	}
	return nil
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

// Load reads config.json without taking the writer lock. Writers publish via
// same-directory atomic replacement, so a reader sees a complete old or new
// file and does not block behind a slow writer.
func Load() (*Config, error) {
	return loadUnlocked()
}

func loadUnlocked() (*Config, error) {
	p, err := path()
	if err != nil {
		return nil, err
	}
	if err := rejectConfigSymlink(p); err != nil {
		return nil, err
	}
	data, err := readConfigFile(p)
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
// The lock coordinates cooperating Loom versions on local filesystems and has
// no timeout. Older versions and network/sync filesystems may not honor the
// same lock or rename semantics.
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
	mode := os.FileMode(0o600)
	if info, statErr := os.Lstat(p); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("Loom config path must not be a symbolic link")
		}
		mode = info.Mode().Perm() & 0o600
	} else if !os.IsNotExist(statErr) {
		return statErr
	}
	if err := rejectConfigSymlink(p); err != nil {
		return err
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
	if err := rejectConfigSymlink(p); err != nil {
		return err
	}
	return replaceConfigFile(tmpPath, p)
}

// TouchRecent reloads the current config under the cross-process lock, then
// moves repoPath to the front of the recent list without replacing settings.
func TouchRecent(repoPath string) error {
	return Update(func(cfg *Config) error {
		filtered := cfg.Recent[:0]
		updated := RecentRepo{Path: repoPath, OpenedAt: time.Now()}
		for _, repo := range cfg.Recent {
			if repo.Path == repoPath {
				if updated.extra == nil {
					updated.extra = repo.extra
				}
				continue
			}
			filtered = append(filtered, repo)
		}
		cfg.Recent = append([]RecentRepo{updated}, filtered...)
		return nil
	})
}
