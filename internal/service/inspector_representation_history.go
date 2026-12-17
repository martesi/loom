//go:build linux || windows

package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"loom/internal/store"
)

func (m *inspectorRepresentation) updateCatalog(ctx context.Context, tx *sql.Tx, sourceRevision int64) error {
	s := m.entry
	target := filepath.Join(m.repoPath, s.After)
	if err := checkInspectorMutationReady(tx); err != nil {
		return err
	}
	if err := checkInspectorCatalogCollision(tx, s.ID, target); err != nil {
		return err
	}
	for _, source := range []struct {
		file           *os.File
		hash, identity string
	}{{m.prior, s.BeforeHash, s.BeforeIdentity}, {m.incoming, s.IncomingHash, s.IncomingIdentity}} {
		if identity, err := representationIdentity(source.file); err != nil || identity != source.identity {
			return errors.Join(ErrStaleImagePath, err)
		}
		hash := sha256.New()
		if _, err := io.Copy(hash, exportReader{ctx, source.file}); err != nil {
			return err
		}
		if fmt.Sprintf("%x", hash.Sum(nil)) != source.hash {
			return ErrStaleImagePath
		}
	}
	info, err := m.incoming.Stat()
	if err != nil {
		return err
	}
	marker := fmt.Sprintf("stat:%d:%d", info.Size(), info.ModTime().UnixNano())
	result, err := tx.Exec(`
		UPDATE images
		SET file_path = ?, file_size = ?, thumb_path = NULL, width = NULL, height = NULL,
		    content_hash = ?, source_fingerprint = ?, source_revision = source_revision + 1,
		    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE id = ? AND file_path = ? AND source_fingerprint = ? AND trashed = 0 AND import_undone = 0
		  AND (? = 0 OR source_revision = ?)`,
		target, info.Size(), marker, s.IncomingHash, s.ID, filepath.Join(m.repoPath, s.Before),
		s.BeforeHash, sourceRevision, sourceRevision)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); n != 1 || err != nil {
		return errors.Join(ErrStaleImagePath, err)
	}
	_, err = tx.Exec(`UPDATE import_file_ownership SET active_file_identity = ?, active_sha256 = ? WHERE image_id = ?`,
		s.IncomingIdentity, s.IncomingHash, s.ID)
	return err
}

func (m *inspectorRepresentation) compensate(cause error) error {
	if err := m.rename(true); err != nil {
		return errors.Join(store.ErrMoveUnconfirmed, cause, err)
	}
	// A failed commit restored both files. The forward operation owns only
	// the generated scratch file; history replays keep both representations.
	m.stageAtStash = m.ownStage
	return cause
}

func replaceInspectorRepresentation(ctx context.Context, repo *store.Repo, asset LibraryRow, originalIdentity, extension string, data io.Reader, hash string) error {
	_, err := writeInspectorRepresentation(ctx, repo, asset, originalIdentity, extension, data, hash)
	return err
}

func writeInspectorRepresentation(ctx context.Context, repo *store.Repo, asset LibraryRow, originalIdentity, extension string, data io.Reader, hash string) (int64, error) {
	before, err := filepath.Rel(repo.Path, asset.FilePath)
	if err != nil || !filepath.IsLocal(before) {
		return 0, ErrStaleImagePath
	}
	if err := repo.PrepareOperationLog(); err != nil {
		return 0, err
	}
	tx, err := repo.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if asset.ID == 0 {
		res, err := tx.ExecContext(ctx, `INSERT INTO images(file_path, file_size, source_fingerprint, source_revision) VALUES (?, ?, ?, ?)`,
			asset.FilePath, asset.FileSize, asset.SourceFingerprint, asset.SourceRevision)
		if err != nil {
			return 0, err
		}
		asset.ID, err = res.LastInsertId()
		if err != nil {
			return 0, err
		}
	}
	oldExt := filepath.Ext(before)
	entry := inspectorRepresentationStep{
		ID: asset.ID, Before: before, After: strings.TrimSuffix(before, oldExt) + extension,
		Outgoing: "representation-" + rand.Text() + oldExt, Incoming: "representation-" + rand.Text() + extension,
		BeforeHash: asset.SourceFingerprint, IncomingHash: hash,
		BeforeIdentity: originalIdentity,
	}
	move, err := openInspectorRepresentation(repo.Path, entry, true)
	if err != nil {
		return 0, err
	}
	defer move.Close()
	if err := move.stage(data); err != nil {
		return 0, err
	}
	if err := move.updateCatalog(ctx, tx, asset.SourceRevision); err != nil {
		return 0, err
	}
	forward, _ := json.Marshal(step(stepInspectorRepresentation, move.entry))
	inverse, _ := json.Marshal(step(stepInspectorRepresentation, move.entry.inverse()))
	if err := repo.RecordOperationInTx(tx, stepInspectorRepresentation, string(forward), string(inverse)); err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := move.rename(false); err != nil {
		return 0, err
	}
	if err := repo.CommitOperationLogTx(tx); err != nil {
		return 0, move.compensate(err)
	}
	return asset.ID, nil
}

func prepareInspectorRepresentationReplay(repoPath string, tx *sql.Tx, raw json.RawMessage) (pinnedHistoryMove, error) {
	var entry inspectorRepresentationStep
	if err := json.Unmarshal(raw, &entry); err != nil {
		return nil, err
	}
	move, err := openInspectorRepresentation(repoPath, entry, false)
	if err != nil {
		return nil, err
	}
	err = move.openIncoming()
	if err == nil {
		err = move.updateCatalog(context.Background(), tx, 0)
	}
	if err != nil {
		move.Close()
		return nil, err
	}
	return move, nil
}
