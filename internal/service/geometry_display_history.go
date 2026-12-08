package service

import (
	"fmt"
	"sort"
)

// GetGeometry returns the exact stored rectangles, including null pairs, in
// the requested order. Capture this baseline before deriving the displayed
// layout and retain it until the gesture is committed or the canvas reloads.
// It is not an atomic snapshot of the graph. For graph-derived layouts use
// GetLayoutSnapshot and SetGeometryFromDisplayAtRevision instead.
func (s *ImageService) GetGeometry(path string, ids []int64) ([]GeometryUpdate, error) {
	result := make([]GeometryUpdate, 0, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	repo, unlock, err := openOperationRepo(path)
	if err != nil {
		return nil, err
	}
	defer unlock()
	defer repo.Close()
	tx, err := repo.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return nil, fmt.Errorf("invalid or duplicate geometry image %d", id)
		}
		seen[id] = true
		g, err := geometryTx(tx, id)
		if err != nil {
			return nil, fmt.Errorf("image %d unavailable: %w", id, err)
		}
		result = append(result, g)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

func equalGeometry(a, b GeometryUpdate) bool {
	equal := func(x, y *float64) bool {
		return x == nil && y == nil || x != nil && y != nil && *x == *y
	}
	return a.ImageID == b.ImageID && equal(a.X, b.X) && equal(a.Y, b.Y) && equal(a.W, b.W) && equal(a.H, b.H)
}

// SetGeometryFromDisplay commits one gesture as one undo entry. Each slice must
// contain the same unique image IDs in the same order. expected is the last
// exact stored snapshot, before is the complete rectangle displayed at gesture
// start, and after is the complete rectangle at gesture end. Each coordinate
// and size pair may be null to clear that pair. The inverse is before, not
// expected. A visible change creates one history entry whose inverse is before.
// The legacy no-settings path treats a visible no-op as a no-op even when before
// differs from stored geometry. A settings-bearing commit also stores changed
// geometry when the visible layout itself did not change, without adding a
// visible-history entry.
//
// Capture expected before deriving the display, update it after successful
// edits or history replay, and reload on a stale error. The check protects
// target geometry, not graph changes or ABA changes that return to the same
// values. This legacy method cannot reject a graph change that occurs after
// dispatch. Mode changes alone must not call this method or write geometry.
func (s *ImageService) SetGeometryFromDisplay(path string, expected, before, after []GeometryUpdate) error {
	return s.setGeometryFromDisplay(path, nil, expected, before, after, nil)
}

// SetGeometryFromDisplayAtRevision additionally rejects any layout input
// change since GetLayoutSnapshot, including changes later undone. The caller
// must derive its display from that snapshot, reload it after writes or history
// replay, and serialize local mode changes. Changing modes cannot cancel a
// write already dispatched to the backend. Revision belongs to the same repo.
func (s *ImageService) SetGeometryFromDisplayAtRevision(path, revision string, expected, before, after []GeometryUpdate) error {
	return s.setGeometryFromDisplay(path, &revision, expected, before, after, nil)
}

// SetGeometryFromDisplayAtRevisionWithSettings commits displayed geometry,
// its undo entry, and related repository settings in one SQLite transaction.
// The commit still checks the layout revision and expected geometry when the
// displayed rectangle is unchanged. Projection metadata changes are recorded
// with geometry history for non-empty snapshots; an empty projection may
// persist settings without creating a geometry history entry.
func (s *ImageService) SetGeometryFromDisplayAtRevisionWithSettings(
	path, revision string,
	expected, before, after []GeometryUpdate,
	settings map[string]string,
) error {
	return s.setGeometryFromDisplay(path, &revision, expected, before, after, settings)
}

func (s *ImageService) setGeometryFromDisplay(
	path string,
	revision *string,
	expected, before, after []GeometryUpdate,
	settings map[string]string,
) error {
	if len(expected) != len(before) || len(before) != len(after) {
		return fmt.Errorf("geometry snapshots must have equal lengths")
	}
	if len(after) == 0 && revision == nil && len(settings) == 0 {
		return nil
	}
	settingKeys := make([]string, 0, len(settings))
	for key := range settings {
		if key == "" {
			return fmt.Errorf("setting key cannot be empty")
		}
		settingKeys = append(settingKeys, key)
	}
	sort.Strings(settingKeys)
	seen := make(map[int64]bool, len(after))
	visibleChanged := false
	storedChanged := false
	for i, g := range after {
		if g.ImageID <= 0 || seen[g.ImageID] || expected[i].ImageID != g.ImageID || before[i].ImageID != g.ImageID {
			return fmt.Errorf("invalid, duplicate or mismatched geometry image %d", g.ImageID)
		}
		seen[g.ImageID] = true
		for _, snapshot := range []GeometryUpdate{expected[i], before[i], g} {
			if err := validateGeometry(snapshot); err != nil {
				return fmt.Errorf("image %d: %w", g.ImageID, err)
			}
		}
		visibleChanged = visibleChanged || !equalGeometry(before[i], g)
		storedChanged = storedChanged || !equalGeometry(expected[i], g)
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
	if revision != nil {
		// Acquire SQLite's writer lock before reading the revision. This also
		// serializes other processes and legacy writers, not just RPCs here.
		if _, err := tx.Exec(`UPDATE layout_revision SET revision = revision WHERE singleton = 1`); err != nil {
			return err
		}
		current, err := layoutRevision(tx)
		if err != nil {
			return err
		}
		if current != *revision {
			return fmt.Errorf("stale layout revision; reload canvas")
		}
	}
	for _, want := range expected {
		got, err := geometryTx(tx, want.ImageID)
		if err != nil {
			return fmt.Errorf("image %d unavailable: %w", want.ImageID, err)
		}
		if !equalGeometry(got, want) {
			return fmt.Errorf("stale geometry for image %d; reload canvas", want.ImageID)
		}
	}
	writeStoredGeometry := visibleChanged || len(settingKeys) > 0 && storedChanged
	if !writeStoredGeometry && len(settingKeys) == 0 {
		return nil
	}
	forwardProjectionSettings, inverseProjectionSettings, err := projectionHistorySettingsTx(tx, settings)
	if err != nil {
		return err
	}
	recordHistory := visibleChanged || len(after) > 0 && len(forwardProjectionSettings) > 0
	if writeStoredGeometry {
		if err := applyGeometryTx(tx, after); err != nil {
			return err
		}
	}
	if recordHistory {
		historyAfter, historyBefore := after, before
		if !visibleChanged {
			historyAfter, historyBefore = nil, nil
		}
		if err := graphRecord(repo, tx, stepGeometry,
			step(stepGeometry, geometryPayload{Entries: historyAfter, ProjectionSettings: forwardProjectionSettings}),
			step(stepGeometry, geometryPayload{Entries: historyBefore, ProjectionSettings: inverseProjectionSettings})); err != nil {
			return err
		}
	}
	for _, key := range settingKeys {
		if _, err := tx.Exec(`
			INSERT INTO settings (scope, key, value) VALUES ('repo', ?, ?)
			ON CONFLICT(scope, key) DO UPDATE SET value = excluded.value`, key, settings[key]); err != nil {
			return fmt.Errorf("save setting %q: %w", key, err)
		}
	}
	for projectionKey, baselineKey := range map[string]string{
		canvasProjectionGroupSpacingSetting: CanvasLegacyGroupSpacingSetting,
		canvasViewLayoutWidthSetting:        CanvasLegacyViewLayoutWidthSetting,
	} {
		if _, committed := settings[projectionKey]; !committed {
			continue
		}
		if _, err := tx.Exec(`DELETE FROM settings WHERE scope = 'repo' AND key = ?`, baselineKey); err != nil {
			return fmt.Errorf("clear legacy projection setting %q: %w", baselineKey, err)
		}
	}
	if recordHistory {
		return repo.CommitOperationLogTx(tx)
	}
	return tx.Commit()
}
