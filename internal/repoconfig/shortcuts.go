package repoconfig

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// ShortcutOverrides stores device-wide bindings apart from the recent list
// and appearance settings, which can be saved independently.
type ShortcutOverrides map[string]string

func LoadShortcuts() (ShortcutOverrides, error) {
	base, err := dir()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(base, "shortcuts.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var overrides ShortcutOverrides
	err = json.Unmarshal(data, &overrides)
	return overrides, err
}

func (overrides ShortcutOverrides) Save() error {
	base, err := dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(base, "shortcuts-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(overrides)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(base, "shortcuts.json"))
}
