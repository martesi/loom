package service

import (
	"database/sql"
	"math"
	"strconv"
	"strings"

	"loom/internal/store"
)

const (
	canvasLayoutWidthSetting            = "canvas_layout_width"
	canvasGroupSpacingSetting           = "canvas_group_spacing"
	canvasViewLayoutWidthSetting        = "canvas_view_layout_width"
	canvasProjectionGroupSpacingSetting = "canvas_projection_group_spacing"

	// CanvasLegacyGroupSpacingSetting and CanvasLegacyViewLayoutWidthSetting
	// preserve a pre-projection value while Settings changes its future default.
	CanvasLegacyGroupSpacingSetting    = "canvas_legacy_group_spacing"
	CanvasLegacyViewLayoutWidthSetting = "canvas_legacy_view_layout_width"
)

// SettingsService is a thin key/value wrapper over the repo-scoped settings
// table, used by panel visibility/dock-side (Stage 7) and the Settings
// screen (Stage 11). Layout mode does NOT go through here — it keeps using
type SettingsService struct{}

// Get returns the value stored under key, or "" if it has never been set
// (see store.GetSetting) — an unset setting is not an error, just an
// unconfigured default.
func (s *SettingsService) Get(repoPath, key string) (string, error) {
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		return "", err
	}
	defer repo.Close()

	value, err := repo.GetSetting(key)
	if key == importModeSetting && value == importLink {
		// Existing linked assets are untouched; new picker imports default to Copy.
		value = importCopy
	}
	return value, err
}

// Set upserts key's value. When a legacy projection setting is changed before
// its projection has been committed, preserve the old value in the same
// transaction so the pending setting cannot change the active projection.
func (s *SettingsService) Set(repoPath, key, value string) error {
	if key == importModeSetting {
		mode, err := parseImportMode(value)
		if err != nil {
			return err
		}
		value = mode
	}

	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		return err
	}
	defer repo.Close()

	tx, err := repo.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := preserveLegacyCanvasProjectionTx(tx, key); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		INSERT INTO settings (scope, key, value) VALUES ('repo', ?, ?)
		ON CONFLICT(scope, key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
		return err
	}
	return tx.Commit()
}

func preserveLegacyCanvasProjectionTx(tx *sql.Tx, key string) error {
	configuredKey, projectionKey, baselineKey := "", "", ""
	validProjection := func(string) bool { return false }
	switch key {
	case canvasGroupSpacingSetting:
		configuredKey, projectionKey, baselineKey = key, canvasProjectionGroupSpacingSetting, CanvasLegacyGroupSpacingSetting
		validProjection = validLegacyGroupSpacing
	case canvasLayoutWidthSetting:
		configuredKey, projectionKey, baselineKey = key, canvasViewLayoutWidthSetting, CanvasLegacyViewLayoutWidthSetting
		validProjection = validLegacyViewWidth
	default:
		return nil
	}

	// Start the write transaction before reading the values used to create the
	// baseline. SQLite then serializes competing Settings saves around this
	// first-write-wins snapshot.
	if _, err := tx.Exec(`UPDATE settings SET value = value WHERE scope = 'repo' AND key = ?`, configuredKey); err != nil {
		return err
	}
	projection, projectionExists, err := settingValueTx(tx, projectionKey)
	if err != nil {
		return err
	}
	if projectionExists && validProjection(projection) {
		return nil
	}
	baseline, baselineExists, err := settingValueTx(tx, baselineKey)
	if err != nil {
		return err
	}
	if baselineExists && baseline != "" {
		return nil
	}
	configured, _, err := settingValueTx(tx, configuredKey)
	if err != nil {
		return err
	}
	if configuredKey == canvasGroupSpacingSetting {
		if !validLegacyGroupSpacing(configured) {
			configured = "120"
		}
	} else if width, ok := legacyPositiveWidth(configured); ok {
		configured = strconv.FormatFloat(width, 'g', -1, 64)
	} else {
		// "0" marks an explicitly automatic legacy width. An empty baseline
		// would be indistinguishable from no baseline after the configured value
		// changes.
		configured = "0"
	}
	_, err = tx.Exec(`
		INSERT INTO settings (scope, key, value) VALUES ('repo', ?, ?)
		ON CONFLICT(scope, key) DO UPDATE SET value = excluded.value
		WHERE settings.value = ''`, baselineKey, configured)
	return err
}

func settingValueTx(tx *sql.Tx, key string) (string, bool, error) {
	var value string
	err := tx.QueryRow(`SELECT value FROM settings WHERE scope = 'repo' AND key = ?`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	return value, err == nil, err
}

func validLegacyGroupSpacing(value string) bool {
	switch value {
	case "60", "120", "180", "240":
		return true
	default:
		return false
	}
}

func validLegacyViewWidth(value string) bool {
	_, ok := legacyPositiveWidth(value)
	return ok
}

func legacyPositiveWidth(value string) (float64, bool) {
	width, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	return width, err == nil && !math.IsNaN(width) && !math.IsInf(width, 0) && width > 0
}
