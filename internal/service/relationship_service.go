package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"loom/internal/store"
)

var ErrCanvasRelationshipCycle = errors.New("linking would create a cycle")

func (s *ImageService) LinkSource(repoPath string, sourceID, derivedID int64) error {
	return s.createRelationship(repoPath, sourceID, derivedID, nil)
}

// LinkSourceAtRevision creates one undoable link against the displayed graph.
func (s *ImageService) LinkSourceAtRevision(path string, source, derived int64, revision string) error {
	return s.createRelationship(path, source, derived, &revision)
}

// LinkSourceToGroup fans out a source->member edge to every member of a
// collapsed group being dropped onto — a group can never itself be the
// derived (or source) end of an edge, only its members can. See the
// edge<->group interaction rules in the spec.
func (s *ImageService) linkSourceToGroup(repoPath string, sourceID, groupID int64) error {
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return err
	}
	defer unlock()
	defer repo.Close()

	if err := repo.PrepareOperationLog(); err != nil {
		return fmt.Errorf("prepare grouped relationship history: %w", err)
	}
	tx, err := repo.DB.Begin()
	if err != nil {
		return fmt.Errorf("begin grouped relationship transaction: %w", err)
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id FROM images WHERE group_id = ? ORDER BY id`, groupID)
	if err != nil {
		return fmt.Errorf("query group members: %w", err)
	}
	var memberIDs []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("scan group member: %w", errors.Join(err, rows.Close()))
		}
		memberIDs = append(memberIDs, id)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate group members: %w", errors.Join(err, rows.Close()))
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close group member rows: %w", err)
	}
	// A set containing its source is invalid, not a request to skip that edge.
	for _, derivedID := range memberIDs {
		if derivedID == sourceID {
			return fmt.Errorf("cannot link an image to a set that contains itself")
		}
	}
	// Validate every target against the same transaction snapshot before
	// inserting anything. Existing edges are valid no-ops and are excluded
	// from the write set.
	var newLinks []store.Relationship
	for _, derivedID := range memberIDs {
		var sourceExists, targetExists int
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM images WHERE id = ? AND trashed = 0 AND import_undone = 0)`, sourceID).Scan(&sourceExists); err != nil {
			return fmt.Errorf("check relationship source: %w", err)
		}
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM images WHERE id = ? AND trashed = 0 AND import_undone = 0)`, derivedID).Scan(&targetExists); err != nil {
			return fmt.Errorf("check group member: %w", err)
		}
		if sourceExists == 0 || targetExists == 0 {
			return fmt.Errorf("relationship target does not exist")
		}
		var exists int
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM relationships WHERE source_image_id = ? AND derived_image_id = ?)`, sourceID, derivedID).Scan(&exists); err != nil {
			return fmt.Errorf("check existing relationship: %w", err)
		}
		if exists != 0 {
			continue
		}
		if err := validateRelationshipFiles(tx, sourceID, derivedID); err != nil {
			return fmt.Errorf("validate grouped relationship: %w", err)
		}
		cyclic, err := relationshipReachable(tx, derivedID, sourceID)
		if err != nil {
			return fmt.Errorf("check relationship cycle: %w", err)
		}
		if cyclic {
			return ErrCanvasRelationshipCycle
		}
	}
	for _, derivedID := range memberIDs {
		result, err := tx.Exec(`INSERT OR IGNORE INTO relationships (source_image_id, derived_image_id) VALUES (?, ?)`, sourceID, derivedID)
		if err != nil {
			return fmt.Errorf("insert grouped relationship: %w", err)
		}
		if inserted, err := result.RowsAffected(); err != nil {
			return fmt.Errorf("count inserted relationships: %w", err)
		} else if inserted != 0 {
			id, err := result.LastInsertId()
			if err != nil {
				return err
			}
			rel, err := relationshipTx(tx, id)
			if err != nil {
				return err
			}
			newLinks = append(newLinks, rel)
		}
	}
	if len(newLinks) > 0 {
		fwd, err := json.Marshal(step(stepGraphInsert, graphPayload{Relationships: newLinks}))
		if err != nil {
			return fmt.Errorf("encode grouped relationship history: %w", err)
		}
		inv, err := json.Marshal(step(stepGraphDelete, graphPayload{Relationships: newLinks}))
		if err != nil {
			return fmt.Errorf("encode grouped relationship inverse: %w", err)
		}
		if err := repo.RecordOperationInTx(tx, stepLinks, string(fwd), string(inv)); err != nil {
			return fmt.Errorf("record grouped relationship history: %w", err)
		}
	}
	if len(newLinks) == 0 {
		return tx.Commit()
	}
	if err := repo.CommitOperationLogTx(tx); err != nil {
		return fmt.Errorf("commit grouped relationship transaction: %w", err)
	}
	return nil
}

func relationshipReachable(tx *sql.Tx, from, to int64) (bool, error) {
	visited := map[int64]bool{from: true}
	queue := []int64{from}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if current == to {
			return true, nil
		}
		rows, err := tx.Query(`SELECT derived_image_id FROM relationships WHERE source_image_id = ?`, current)
		if err != nil {
			return false, fmt.Errorf("query relationship reachability: %w", err)
		}
		for rows.Next() {
			var next int64
			if err := rows.Scan(&next); err != nil {
				return false, fmt.Errorf("scan relationship reachability: %w", errors.Join(err, rows.Close()))
			}
			if !visited[next] {
				visited[next] = true
				queue = append(queue, next)
			}
		}
		err = rows.Err()
		closeErr := rows.Close()
		if err != nil || closeErr != nil {
			return false, fmt.Errorf("iterate relationship reachability: %w", errors.Join(err, closeErr))
		}
	}
	return false, nil
}

func (s *ImageService) UnlinkSource(repoPath string, relationshipID int64) error {
	return s.UnlinkSources(repoPath, []int64{relationshipID})
}
