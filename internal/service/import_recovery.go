package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"loom/internal/store"
)

func recoverPendingImportPublication(repo *store.Repo, batchID string) error {
	rows, err := repo.DB.Query(`SELECT target_path, anchor_path, file_identity, sha256, stage_complete, transfer_kind, original_path FROM import_batch_intent_files WHERE batch_id = ? ORDER BY ordinal`, batchID)
	if err != nil {
		return err
	}
	type item struct {
		importTransfer
		target, anchor, identity, hash string
		complete                       bool
	}
	var files []item
	for rows.Next() {
		var file item
		if err := rows.Scan(&file.target, &file.anchor, &file.identity, &file.hash, &file.complete, &file.Kind, &file.Original); err != nil {
			rows.Close()
			return err
		}
		files = append(files, file)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	var deferred error
	for _, file := range files {
		if !pathInside(filepath.Join(repo.Path, ".loom", "import-anchors"), file.anchor) || !pathInside(repo.Path, file.target) {
			return fmt.Errorf("invalid pending import path in batch %q", batchID)
		}
		if file.Kind != "" {
			if err := recoverRenamedPublication(repo.Path, file.target, file.identity, file.hash, file.importTransfer); err != nil {
				if errors.Is(err, errImportMoveRecoveryDeferred) {
					deferred = errors.Join(deferred, err)
					continue
				}
				return err
			}
		} else if _, err := os.Lstat(file.anchor); err == nil {
			if _, err := removeImportHardLink(file.anchor, file.target, file.identity, file.hash); err != nil {
				return fmt.Errorf("recover interrupted import publication: %w", err)
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := discardPendingImportStage(repo, file.anchor, file.identity, file.complete, file.hash); err != nil {
			return fmt.Errorf("clean staged import: %w", err)
		}
	}
	if deferred != nil {
		return deferred
	}
	_, err = repo.DB.Exec(`DELETE FROM import_batch_intents WHERE batch_id = ?`, batchID)
	return err
}
