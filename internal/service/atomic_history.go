package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"loom/internal/store"
)

type pinnedHistoryMove interface {
	Close()
	rename(reverse bool) error
	compensate(error) error
}

// Selection, replay and cursor update share one SQLite writer transaction.
func replayAtomicHistory(repo *store.Repo, redo bool) (bool, *store.Operation, []GeometryUpdate, error) {
	if err := repo.PrepareOperationLog(); err != nil {
		return true, nil, nil, err
	}
	tx, err := repo.DB.Begin()
	if err != nil {
		return true, nil, nil, err
	}
	defer tx.Rollback()
	// A deferred SQLite transaction must obtain the writer lock before any
	// reads, otherwise a second connection can commit between selection and
	// the first write (or cause a stale WAL snapshot upgrade to fail).
	if _, err := tx.Exec(`UPDATE operation_log SET seq = seq WHERE 0`); err != nil {
		return true, nil, nil, err
	}
	op, err := repo.PeekHistoryInTx(tx, redo)
	if err != nil {
		return true, nil, nil, err
	}
	if op == nil {
		return true, nil, nil, nil
	}
	raw := op.Inverse
	cursor := op.Seq - 1
	if redo {
		raw = op.Forward
		cursor = op.Seq
	}
	var s OpStep
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		// A malformed outer log entry has always been returned as an RPC error,
		// rather than as a replay failure in UndoResult.
		return true, nil, nil, err
	}
	var ids []int64
	var fileMoves []store.FileMove
	var move pinnedHistoryMove
	switch s.Kind {
	case stepGeometry, stepPositions, stepSizes:
		ids, err = applyHistoryGeometryTx(tx, s)
	case stepGraphInsert, stepGraphDelete, stepGraphReverse:
		var p graphPayload
		if err = json.Unmarshal(s.Payload, &p); err == nil {
			err = applyGraphTx(tx, s.Kind, p)
		}
	case stepSetTrashedBatch:
		fileMoves, err = applyTrashedBatchTx(repo.Path, tx, s.Payload)
	case stepInspectorMove:
		var prepared *InspectorMove
		prepared, err = prepareInspectorMoveReplay(repo.Path, tx, s.Payload)
		if prepared != nil {
			move = prepared
		}
	case stepInspectorRepresentation:
		move, err = prepareInspectorRepresentationReplay(repo.Path, tx, s.Payload)
	default:
		var handled bool
		handled, err = applyLegacyHistoryTx(tx, s)
		if !handled {
			return false, op, nil, nil
		}
	}
	if move != nil {
		defer move.Close()
	}
	if err != nil {
		return true, op, nil, compensateHistoryFileMoves(fileMoves, err)
	}
	_, err = tx.Exec(`INSERT INTO settings (scope, key, value) VALUES ('repo', 'undo_cursor', ?) ON CONFLICT(scope, key) DO UPDATE SET value = excluded.value`, strconv.FormatInt(cursor, 10))
	if err != nil {
		return true, op, nil, compensateHistoryFileMoves(fileMoves, err)
	}
	geometry, err := historyGeometryTx(tx, ids)
	if err != nil {
		return true, op, nil, compensateHistoryFileMoves(fileMoves, err)
	}
	if move != nil {
		if err := move.rename(false); err != nil {
			return true, op, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		if move != nil {
			return true, op, nil, move.compensate(err)
		}
		return true, op, nil, compensateHistoryFileMoves(fileMoves, err)
	}
	return true, op, geometry, nil
}

func compensateHistoryFileMoves(moves []store.FileMove, cause error) error {
	if len(moves) == 0 {
		return cause
	}
	if err := store.RollbackFileMoves(moves); err != nil {
		return errors.Join(cause, fmt.Errorf("history replay compensation failed: %w", err))
	}
	return cause
}

func historyGeometryTx(tx *sql.Tx, ids []int64) ([]GeometryUpdate, error) {
	var geometry []GeometryUpdate
	for _, id := range ids {
		g := GeometryUpdate{ImageID: id}
		if err := tx.QueryRow(`SELECT canvas_x, canvas_y, canvas_w, canvas_h FROM images WHERE id = ?`, id).Scan(&g.X, &g.Y, &g.W, &g.H); err != nil {
			return nil, err
		}
		geometry = append(geometry, g)
	}
	return geometry, nil
}
