package service

import (
	"errors"
	"path/filepath"
	"strings"

	"loom/internal/store"
)

// MoveInspectorFile changes the exact registered path of one selected file.
// The identity captured for the Inspector must still match the source.
func MoveInspectorFile(repoPath string, imageID int64, expectedPath, identity, destination string) (string, error) {
	newRel, err := store.MovePath(strings.TrimSpace(destination))
	if err != nil {
		return "", err
	}
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return "", err
	}
	defer unlock()
	defer repo.Close()

	oldRel, err := filepath.Rel(repo.Path, expectedPath)
	if err != nil || !filepath.IsLocal(oldRel) {
		return "", store.ErrMoveSourceChanged
	}
	if err := repo.MoveImageExact(imageID, oldRel, newRel, identity); err != nil {
		return "", err
	}
	if oldRel == newRel {
		return "", nil
	}

	newPath := filepath.Join(repo.Path, newRel)
	forward := moveFileStepPayload{ImageID: imageID, OldPath: oldRel, NewPath: newRel, Identity: identity}
	inverse := moveFileStepPayload{ImageID: imageID, OldPath: newRel, NewPath: oldRel, Identity: identity}
	if err := recordOp(repo, stepMoveFile, step(stepMoveFile, forward), step(stepMoveFile, inverse)); err != nil {
		current, readErr := repo.GetFilePath(imageID)
		if readErr == nil && store.MoveFileIdentity(repo.Path, current) == identity {
			if current == expectedPath {
				return "", err
			}
			if current == newPath {
				return current, errors.Join(store.ErrMoveUnconfirmed, err)
			}
		}
		return "", errors.Join(store.ErrMoveUnconfirmed, err)
	}
	return newPath, nil
}
