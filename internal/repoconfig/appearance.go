package repoconfig

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Appearance stores native app preferences separately from the recent list,
// which may be updated by repository operations while these preferences save.
type Appearance struct {
	Theme             string `json:"theme"`
	Density           string `json:"density"`
	PreviewCacheBytes int64  `json:"preview_cache_bytes,omitempty"`
}

func LoadAppearance() (Appearance, error) {
	base, err := dir()
	if err != nil {
		return Appearance{}, err
	}
	data, err := os.ReadFile(filepath.Join(base, "appearance.json"))
	if errors.Is(err, os.ErrNotExist) {
		return Appearance{}, nil
	}
	if err != nil {
		return Appearance{}, err
	}
	var appearance Appearance
	if err := json.Unmarshal(data, &appearance); err != nil {
		return Appearance{}, err
	}
	return appearance, nil
}

func (appearance Appearance) Save() error {
	base, err := dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(base, "appearance-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(appearance)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(base, "appearance.json"))
}
