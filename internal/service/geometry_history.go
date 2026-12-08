package service

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"loom/internal/store"
)

const stepGeometry = "set_geometry"

// GeometryUpdate is a complete rectangle. Nil coordinate or size pairs clear
// the stored position or size, respectively.
type GeometryUpdate struct {
	ImageID int64    `json:"imageId"`
	X       *float64 `json:"x"`
	Y       *float64 `json:"y"`
	W       *float64 `json:"w"`
	H       *float64 `json:"h"`
}

type geometryPayload struct {
	Entries            []GeometryUpdate   `json:"entries"`
	ProjectionSettings map[string]*string `json:"projectionSettings,omitempty"`
}

func projectionHistorySettingsTx(tx *sql.Tx, settings map[string]string) (map[string]*string, map[string]*string, error) {
	forward := make(map[string]*string)
	inverse := make(map[string]*string)
	legacyKeys := map[string]string{
		canvasViewLayoutWidthSetting:        CanvasLegacyViewLayoutWidthSetting,
		canvasProjectionGroupSpacingSetting: CanvasLegacyGroupSpacingSetting,
	}
	keys := make([]string, 0, len(settings)*2)
	for projectionKey, legacyKey := range legacyKeys {
		if _, ok := settings[projectionKey]; !ok {
			continue
		}
		keys = append(keys, projectionKey, legacyKey)
	}
	sort.Strings(keys)
	for _, key := range keys {
		previous, exists, err := settingValueTx(tx, key)
		if err != nil {
			return nil, nil, err
		}
		var next *string
		if value, ok := settings[key]; ok {
			next = &value
		}
		if exists == (next != nil) && (!exists || previous == *next) {
			continue
		}
		forward[key] = next
		if exists {
			value := previous
			inverse[key] = &value
		} else {
			inverse[key] = nil
		}
	}
	return forward, inverse, nil
}

func applyProjectionHistorySettingsTx(tx *sql.Tx, settings map[string]*string) error {
	keys := make([]string, 0, len(settings))
	for key := range settings {
		switch key {
		case canvasViewLayoutWidthSetting, canvasProjectionGroupSpacingSetting,
			CanvasLegacyViewLayoutWidthSetting, CanvasLegacyGroupSpacingSetting:
			keys = append(keys, key)
		default:
			return fmt.Errorf("unsupported projection history setting %q", key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := settings[key]
		if value == nil {
			if _, err := tx.Exec(`DELETE FROM settings WHERE scope = 'repo' AND key = ?`, key); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.Exec(`
			INSERT INTO settings (scope, key, value) VALUES ('repo', ?, ?)
			ON CONFLICT(scope, key) DO UPDATE SET value = excluded.value`, key, *value); err != nil {
			return err
		}
	}
	return nil
}

func validateGeometry(g GeometryUpdate) error {
	if (g.X == nil) != (g.Y == nil) || (g.W == nil) != (g.H == nil) {
		return fmt.Errorf("geometry requires complete coordinate and size pairs")
	}
	for _, v := range []*float64{g.X, g.Y, g.W, g.H} {
		if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0)) {
			return fmt.Errorf("invalid geometry")
		}
	}
	if g.W != nil && (*g.W <= 0 || *g.H <= 0) {
		return fmt.Errorf("invalid geometry size")
	}
	return nil
}

func geometryTx(tx *sql.Tx, id int64) (GeometryUpdate, error) {
	g := GeometryUpdate{ImageID: id}
	err := tx.QueryRow(`SELECT canvas_x, canvas_y, canvas_w, canvas_h FROM images WHERE id = ? AND trashed = 0 AND import_undone = 0`, id).Scan(&g.X, &g.Y, &g.W, &g.H)
	return g, err
}

func applyGeometryTx(tx *sql.Tx, entries []GeometryUpdate) error {
	seen := map[int64]bool{}
	for _, g := range entries {
		if seen[g.ImageID] {
			return fmt.Errorf("duplicate geometry image %d", g.ImageID)
		}
		seen[g.ImageID] = true
		if err := validateGeometry(g); err != nil {
			return err
		}
		if _, err := geometryTx(tx, g.ImageID); err != nil {
			return fmt.Errorf("image %d unavailable: %w", g.ImageID, err)
		}
	}
	for _, g := range entries {
		if _, err := tx.Exec(`UPDATE images SET canvas_x = ?, canvas_y = ?, canvas_w = ?, canvas_h = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, g.X, g.Y, g.W, g.H, g.ImageID); err != nil {
			return err
		}
	}
	return nil
}

// SetGeometry commits an entire gesture or arrange batch as one history entry.
func (s *ImageService) SetGeometry(path string, updates []GeometryUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	repo, unlock, err := openOperationRepo(path)
	if err != nil {
		return err
	}
	defer unlock()
	defer repo.Close()
	if err := repo.PrepareOperationLog(); err != nil {
		return err
	}
	tx, err := repo.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	before := make([]GeometryUpdate, 0, len(updates))
	for _, g := range updates {
		old, err := geometryTx(tx, g.ImageID)
		if err != nil {
			return fmt.Errorf("image %d unavailable: %w", g.ImageID, err)
		}
		before = append(before, old)
	}
	if err := applyGeometryTx(tx, updates); err != nil {
		return err
	}
	if err := graphRecord(repo, tx, stepGeometry, step(stepGeometry, geometryPayload{Entries: updates}), step(stepGeometry, geometryPayload{Entries: before})); err != nil {
		return err
	}
	return repo.CommitOperationLogTx(tx)
}

func replayGeometry(repo *store.Repo, raw json.RawMessage) error {
	var p geometryPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	tx, err := repo.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := applyGeometryTx(tx, p.Entries); err != nil {
		return err
	}
	if err := applyProjectionHistorySettingsTx(tx, p.ProjectionSettings); err != nil {
		return err
	}
	return tx.Commit()
}
