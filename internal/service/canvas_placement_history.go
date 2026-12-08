package service

import (
	"fmt"
	"math"
	"os"
)

// PlaceImagesAtRevision places existing assets against a mounted Canvas layout.
// Unlike legacy PlaceImages, Undo restores the exact stored null positions.
// The caller owns the same-repository and Edit-surface checks.
func (s *ImageService) PlaceImagesAtRevision(path string, ids []int64, x, y float64, revision string) error {
	if len(ids) == 0 || math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) {
		return fmt.Errorf("placement requires assets and a finite position")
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
	if err := requireLayoutRevision(tx, &revision); err != nil {
		return err
	}
	var before, after []GeometryUpdate
	for i, id := range uniqueImageIDs(ids) {
		var filePath string
		old := GeometryUpdate{ImageID: id}
		if err := tx.QueryRow(`SELECT file_path, canvas_x, canvas_y, canvas_w, canvas_h FROM images
			WHERE id = ? AND archived = 0 AND trashed = 0 AND import_undone = 0`, id).
			Scan(&filePath, &old.X, &old.Y, &old.W, &old.H); err != nil {
			return fmt.Errorf("asset %d is unavailable: %w", id, err)
		}
		if info, err := os.Stat(filePath); err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("asset %d is unavailable", id)
		}
		if old.X != nil && old.Y != nil {
			continue // existing positions still consume a grid slot
		}
		if err := validateGeometry(old); err != nil {
			return fmt.Errorf("cannot restore prior geometry for asset %d: %w", id, err)
		}
		dx, dy := gridPosition(i)
		next := old
		newX, newY := x+dx, y+dy
		next.X, next.Y = &newX, &newY
		before, after = append(before, old), append(after, next)
	}
	if len(after) == 0 {
		return nil // no geometry, revision, or history change
	}
	if err := applyGeometryTx(tx, after); err != nil {
		return err
	}
	if err := graphRecord(repo, tx, stepGeometry, step(stepGeometry, geometryPayload{Entries: after}), step(stepGeometry, geometryPayload{Entries: before})); err != nil {
		return err
	}
	return repo.CommitOperationLogTx(tx)
}
