package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"loom/internal/store"
)

var ErrInspectorMoveUnsupported = errors.New("guarded Inspector Move is not available on this platform")

func InspectorMoveSupported() bool { return runtime.GOOS == "windows" || runtime.GOOS == "linux" }

type inspectorMoveStep struct {
	ImageID  int64  `json:"imageId"`
	OldPath  string `json:"oldPath"`
	NewPath  string `json:"newPath"`
	Identity string `json:"identity"`
}

// InspectorMove holds the source identity and prepared paths until confirmation.
// On Windows it also holds the file and both directory chains. Close it even
// if no move was made.
type InspectorMove struct {
	repoPath string
	entry    inspectorMoveStep
	file     *os.File
	from, to *os.File
	held     []*os.File
	closed   bool
}

func (m *InspectorMove) Close() {
	for i := len(m.held) - 1; i >= 0; i-- {
		_ = m.held[i].Close()
	}
	m.held = nil
	m.file = nil
	m.closed = true
}

func PrepareInspectorMove(ctx context.Context, repoPath string, id int64, source, identity, dest string) (*InspectorMove, error) {
	if !InspectorMoveSupported() {
		return nil, ErrInspectorMoveUnsupported
	}
	newRel, err := store.MovePath(strings.TrimSpace(dest))
	if err != nil {
		return nil, err
	}
	unlock := store.LockRepoOperations(repoPath)
	defer unlock()
	repo, err := store.OpenReadOnly(ctx, repoPath)
	if err != nil {
		return nil, err
	}
	defer repo.Close()
	oldRel, err := filepath.Rel(repo.Path, source)
	if err != nil || !filepath.IsLocal(oldRel) || identity == "" {
		return nil, store.ErrMoveSourceChanged
	}
	if oldRel == newRel {
		return nil, store.ErrInvalidMovePath
	}
	return openInspectorMove(repo.Path, inspectorMoveStep{id, oldRel, newRel, identity})
}

// Apply confirms one prepared move. The writer transaction contains both the
// catalog update and history append. Any retained disk handles stay open
// through commit or compensation.
func (m *InspectorMove) Apply() (string, error) {
	if m.closed || m.entry.Identity == "" {
		return "", store.ErrMoveSourceChanged
	}
	unlock := store.LockRepoOperations(m.repoPath)
	defer unlock()
	repo, err := store.Bootstrap(m.repoPath)
	if err != nil {
		return "", err
	}
	defer repo.Close()
	return m.applyLocked(repo)
}

// applyLocked requires the caller to hold the repository operation lock.
func (m *InspectorMove) applyLocked(repo *store.Repo) (string, error) {
	if err := repo.PrepareOperationLog(); err != nil {
		return "", err
	}
	tx, err := repo.DB.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE images SET id = id WHERE 0`); err != nil {
		return "", err
	}
	if err := m.updateCatalog(tx); err != nil {
		return "", err
	}
	inverse := m.entry
	inverse.OldPath, inverse.NewPath = inverse.NewPath, inverse.OldPath
	out, _ := json.Marshal(step(stepInspectorMove, m.entry))
	back, _ := json.Marshal(step(stepInspectorMove, inverse))
	if err := repo.RecordOperationInTx(tx, stepInspectorMove, string(out), string(back)); err != nil {
		return "", fmt.Errorf("record guarded move history: %w", err)
	}
	if err := m.rename(false); err != nil {
		return "", err
	}
	if err := repo.CommitOperationLogTx(tx); err != nil {
		return "", m.compensate(fmt.Errorf("commit guarded move: %w", err))
	}
	return filepath.Join(m.repoPath, m.entry.NewPath), nil
}

func (m *InspectorMove) updateCatalog(tx *sql.Tx) error {
	if err := checkInspectorMutationReady(tx); err != nil {
		return err
	}
	oldPath, newPath := filepath.Join(m.repoPath, m.entry.OldPath), filepath.Join(m.repoPath, m.entry.NewPath)
	if err := checkInspectorCatalogCollision(tx, m.entry.ImageID, newPath); err != nil {
		return err
	}
	result, err := tx.Exec(`UPDATE images SET file_path = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE id = ? AND file_path = ? AND trashed = 0 AND import_undone = 0`, newPath, m.entry.ImageID, oldPath)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return store.ErrMoveSourceChanged
	}
	return nil
}

func checkInspectorMutationReady(tx *sql.Tx) error {
	var pending bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM import_batch_intents)`).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return errors.New("a media import is unresolved; finish it before changing files")
	}
	return nil
}

func checkInspectorCatalogCollision(tx *sql.Tx, id int64, target string) error {
	rows, err := tx.Query(`SELECT file_path FROM images WHERE id <> ?`, id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			_ = rows.Close()
			return err
		}
		if purgePathKey(target) == purgePathKey(path) {
			_ = rows.Close()
			return store.ErrMoveCollision
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	return nil
}

func prepareInspectorMoveReplay(repoPath string, tx *sql.Tx, raw json.RawMessage) (*InspectorMove, error) {
	var entry inspectorMoveStep
	if err := json.Unmarshal(raw, &entry); err != nil {
		return nil, err
	}
	move, err := openInspectorMove(repoPath, entry)
	if err != nil {
		return nil, err
	}
	if err := move.updateCatalog(tx); err != nil {
		move.Close()
		return nil, err
	}
	return move, nil
}

func (m *InspectorMove) compensate(cause error) error {
	if err := m.rename(true); err != nil {
		return errors.Join(store.ErrMoveUnconfirmed, cause, fmt.Errorf("guarded move compensation failed: %w", err))
	}
	return cause
}
